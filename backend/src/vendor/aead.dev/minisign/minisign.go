// Copyright (c) 2021 Andreas Auernhammer. All rights reserved.
// Use of this source code is governed by a license that can be
// found in the LICENSE file.

// Package minisign implements the minisign signature scheme.
package minisign

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"hash"
	"io"
	"strconv"
	"strings"
	"time"

	"aead.dev/minisign/internal/slhdsa"
	"golang.org/x/crypto/blake2b"
)

const (
	// EdDSA refers to the Ed25519 signature scheme.
	//
	// Minisign uses this signature scheme to sign and
	// verify (non-hashed) messages. It is also the algorithm
	// of Ed25519 public and private keys.
	EdDSA uint16 = 0x6445

	// HashEdDSA refers to a Ed25519 signature scheme
	// with pre-hashed messages.
	//
	// Minisign uses this signature scheme to sign and
	// verify message that don't fit into memory.
	HashEdDSA uint16 = 0x4445

	// SLHDSA refers to the SLH-DSA-SHA2-128s signature scheme
	// (FIPS 205) in its pure mode with the context string "minisign".
	//
	// Minisign 2.0 uses this signature scheme for its default keys.
	// A signature covers the SHA-256 digest of the message and the
	// trusted comment. Therefore, SLHDSA signatures can be computed
	// over messages of any size, just like HashEdDSA signatures.
	SLHDSA uint16 = 0x4C53
)

// slhdsaContext is the context string of SLHDSA signatures.
const slhdsaContext = "minisign"

// GenerateKey generates a new SLH-DSA-SHA2-128s public / private key pair
// using entropy from random. If random is nil, crypto/rand.Reader will be used.
//
// The returned keys have the algorithm SLHDSA, which is the default key type
// of minisign 2.0. Use GenerateEdDSAKey to generate an Ed25519 key pair instead.
func GenerateKey(random io.Reader) (PublicKey, PrivateKey, error) {
	if random == nil {
		random = rand.Reader
	}
	pub, priv, err := slhdsa.GenerateKey(random)
	if err != nil {
		return PublicKey{}, PrivateKey{}, err
	}
	publicKey, privateKey := newKeyPair(SLHDSA, pub, priv)
	return publicKey, privateKey, nil
}

// GenerateEdDSAKey generates a new Ed25519 public / private key pair
// using entropy from random. If random is nil, crypto/rand.Reader will be used.
//
// The usage of EdDSA, specifically Ed25519, is discouraged due to security concerns.
//
// The returned keys have the algorithm EdDSA. These are the keys of minisign
// 2.0 when it is used with the -E option.
func GenerateEdDSAKey(random io.Reader) (PublicKey, PrivateKey, error) {
	pub, priv, err := ed25519.GenerateKey(random)
	if err != nil {
		return PublicKey{}, PrivateKey{}, err
	}
	publicKey, privateKey := newKeyPair(EdDSA, pub, priv)
	return publicKey, privateKey, nil
}

// newKeyPair returns the public and private key with the algorithm alg.
// The key ID is the first 8 bytes of BLAKE2b-256(pub) interpreted as a
// little-endian uint64.
func newKeyPair(alg uint16, pub, priv []byte) (PublicKey, PrivateKey) {
	id := blake2b.Sum256(pub)
	publicKey := PublicKey{
		id:  binary.LittleEndian.Uint64(id[:8]),
		alg: alg,
	}
	copy(publicKey.bytes[:], pub)

	privateKey := PrivateKey{
		id:  publicKey.ID(),
		alg: alg,
	}
	copy(privateKey.bytes[:], priv)
	return publicKey, privateKey
}

// Reader is an io.Reader that reads a message
// while, at the same time, computes its digests.
//
// The Reader computes a BLAKE2b-512 digest, which is used for HashEdDSA
// signatures, and a SHA-256 digest, which is used for SLHDSA signatures.
//
// At any point, typically at the end of the message,
// Reader can sign the message digest with a private
// key or try to verify the message with a public key
// and signature.
type Reader struct {
	message       io.Reader
	blake2bDigest hash.Hash
	sha256Digest  hash.Hash
}

// NewReader returns a new Reader that reads from r
// and computes digests of the read data.
func NewReader(r io.Reader) *Reader {
	h, err := blake2b.New512(nil)
	if err != nil {
		panic(err)
	}
	return &Reader{
		message:       r,
		blake2bDigest: h,
		sha256Digest:  sha256.New(),
	}
}

// Read reads from the underlying io.Reader as specified
// by the io.Reader interface.
func (r *Reader) Read(p []byte) (int, error) {
	n, err := r.message.Read(p)
	r.blake2bDigest.Write(p[:n])
	r.sha256Digest.Write(p[:n])
	return n, err
}

// Sign signs whatever has been read from the underlying
// io.Reader up to this point in time with the given private
// key.
//
// It behaves like SignWithComments but uses some generic comments.
// Sign panics if privateKey is not a valid private key, for example
// if it is the zero value.
func (r *Reader) Sign(privateKey PrivateKey) []byte {
	trustedComment, untrustedComment := defaultComments(privateKey)
	return r.SignWithComments(privateKey, trustedComment, untrustedComment)
}

// SignWithComments signs whatever has been read from the underlying
// io.Reader up to this point in time with the given private key.
//
// The trustedComment as well as the untrustedComment are embedded into the
// returned signature. The trustedComment is signed and will be checked
// when the signature is verified. The untrustedComment is not signed and
// must not be trusted.
//
// SignWithComments computes the digest as a snapshot. So, it is possible
// to create multiple signatures of different message prefixes by reading
// up to a certain byte, signing this message prefix, and then continue
// reading.
//
// For an Ed25519 key, the signature is a HashEdDSA signature over the
// BLAKE2b-512 digest. For an SLH-DSA key, the signature is an SLHDSA
// signature over the SHA-256 digest. SignWithComments panics if privateKey
// is not a valid private key, for example if it is the zero value.
func (r *Reader) SignWithComments(privateKey PrivateKey, trustedComment, untrustedComment string) []byte {
	var digest []byte
	switch privateKey.alg {
	case SLHDSA:
		digest = r.sha256Digest.Sum(nil)
	default:
		digest = r.blake2bDigest.Sum(nil)
	}
	return mustSign(privateKey, digest, trustedComment, untrustedComment, true)
}

// Verify checks whether whatever has been read from the underlying
// io.Reader up to this point in time is authentic by verifying it
// with the given public key and signature.
//
// Verify only verifies HashEdDSA and SLHDSA signatures, i.e. signatures
// produced by Reader.Sign or Reader.SignWithComments. It returns false
// for legacy EdDSA signatures, which cover the raw message. Those must be
// verified with the package-level Verify function on the complete message.
//
// Verify computes the digest as a snapshot. Therefore, Verify can
// verify any signature produced by Reader.Sign or Reader.SignWithComments,
// including signatures of partial messages, given the correct
// public key and signature.
func (r *Reader) Verify(publicKey PublicKey, signature []byte) bool {
	var s Signature
	if err := s.UnmarshalText(signature); err != nil {
		return false
	}
	switch s.Algorithm {
	case HashEdDSA:
		return verifyEdDSA(publicKey, &s, r.blake2bDigest.Sum(nil))
	case SLHDSA:
		return verifySLHDSA(publicKey, &s, r.sha256Digest.Sum(nil))
	default:
		return false
	}
}

// Sign signs the given message with the private key.
//
// It behaves like SignWithComments with some generic comments.
// Sign panics if privateKey is not a valid private key, for example
// if it is the zero value.
func Sign(privateKey PrivateKey, message []byte) []byte {
	trustedComment, untrustedComment := defaultComments(privateKey)
	return SignWithComments(privateKey, message, trustedComment, untrustedComment)
}

// SignWithComments signs the given message with the private key.
//
// The trustedComment as well as the untrustedComment are embedded
// into the returned signature. The trustedComment is signed and
// will be checked when the signature is verified.
// The untrustedComment is not signed and must not be trusted.
//
// An Ed25519 key produces a legacy EdDSA signature over the raw message.
// An SLH-DSA key produces an SLHDSA signature over the SHA-256 digest of
// the message, which uses fresh randomness from crypto/rand.
//
// SignWithComments panics if privateKey is not a valid private key, for
// example if it is the zero value, or if crypto/rand fails.
func SignWithComments(privateKey PrivateKey, message []byte, trustedComment, untrustedComment string) []byte {
	return mustSign(privateKey, message, trustedComment, untrustedComment, false)
}

// Verify checks whether message is authentic by verifying
// it with the given public key and signature. It returns
// true if and only if the signature verification is successful.
//
// Verify accepts the following signatures:
//   - EdDSA signatures, which cover the raw message.
//   - HashEdDSA signatures, where Verify hashes the message with BLAKE2b-512.
//   - SLHDSA signatures, where Verify hashes the message with SHA-256.
//
// The algorithm of the signature must match the algorithm of the public key:
// EdDSA and HashEdDSA signatures require an Ed25519 public key, and SLHDSA
// signatures require an SLH-DSA public key.
func Verify(publicKey PublicKey, message, signature []byte) bool {
	var s Signature
	if err := s.UnmarshalText(signature); err != nil {
		return false
	}
	switch s.Algorithm {
	case EdDSA:
		return verifyEdDSA(publicKey, &s, message)
	case HashEdDSA:
		digest := blake2b.Sum512(message)
		return verifyEdDSA(publicKey, &s, digest[:])
	case SLHDSA:
		digest := sha256.Sum256(message)
		return verifySLHDSA(publicKey, &s, digest[:])
	default:
		return false
	}
}

// defaultComments returns the trusted and untrusted comments that Sign and
// Reader.Sign use for signatures made with privateKey.
func defaultComments(privateKey PrivateKey) (trustedComment, untrustedComment string) {
	trustedComment = "timestamp:" + strconv.FormatInt(time.Now().Unix(), 10)
	if privateKey.alg == SLHDSA {
		return trustedComment, "signature from minisign2 secret key"
	}
	return trustedComment, "signature from private key: " + strings.ToUpper(strconv.FormatUint(privateKey.ID(), 16))
}

// mustSign calls sign with crypto/rand.Reader and panics on error.
func mustSign(privateKey PrivateKey, message []byte, trustedComment, untrustedComment string, isHashed bool) []byte {
	signature, err := sign(privateKey, message, trustedComment, untrustedComment, isHashed, rand.Reader)
	if err != nil {
		panic(err)
	}
	return signature
}

// sign signs message with privateKey and returns the textual signature.
//
// If isHashed is false, message is the raw message. Otherwise, message is
// the digest of the message: the BLAKE2b-512 digest for an EdDSA key, or the
// SHA-256 digest for an SLH-DSA key. An SLH-DSA key uses the random bytes
// from random, or crypto/rand.Reader if random is nil.
func sign(privateKey PrivateKey, message []byte, trustedComment, untrustedComment string, isHashed bool, random io.Reader) ([]byte, error) {
	switch privateKey.alg {
	case EdDSA:
		algorithm := EdDSA
		if isHashed {
			if n := len(message); n != blake2b.Size {
				return nil, errors.New("minisign: invalid message length " + strconv.Itoa(n))
			}
			algorithm = HashEdDSA
		}
		return signEdDSA(privateKey, algorithm, message, trustedComment, untrustedComment), nil
	case SLHDSA:
		if isHashed {
			if n := len(message); n != sha256.Size {
				return nil, errors.New("minisign: invalid message length " + strconv.Itoa(n))
			}
		} else {
			digest := sha256.Sum256(message)
			message = digest[:]
		}
		if random == nil {
			random = rand.Reader
		}
		return signSLHDSA(privateKey, message, trustedComment, untrustedComment, random)
	default:
		return nil, errors.New("minisign: invalid private key algorithm " + strconv.Itoa(int(privateKey.alg)))
	}
}

// signEdDSA returns an EdDSA or HashEdDSA signature of message. The comment
// signature covers the message signature and the trusted comment.
func signEdDSA(privateKey PrivateKey, algorithm uint16, message []byte, trustedComment, untrustedComment string) []byte {
	secretKey := ed25519.PrivateKey(privateKey.bytes[:])
	msgSignature := ed25519.Sign(secretKey, message)

	globalMessage := make([]byte, 0, len(msgSignature)+len(trustedComment))
	globalMessage = append(globalMessage, msgSignature...)
	globalMessage = append(globalMessage, trustedComment...)
	commentSignature := ed25519.Sign(secretKey, globalMessage)

	signature := Signature{
		Algorithm: algorithm,
		KeyID:     privateKey.ID(),

		TrustedComment:   trustedComment,
		UntrustedComment: untrustedComment,
		Signature:        msgSignature,
	}
	copy(signature.CommentSignature[:], commentSignature)

	text, err := signature.MarshalText()
	if err != nil {
		panic(err)
	}
	return text
}

// signSLHDSA returns an SLHDSA signature of the digest, which is the SHA-256
// digest of the message. The signed message is digest || trustedComment.
func signSLHDSA(privateKey PrivateKey, digest []byte, trustedComment, untrustedComment string, random io.Reader) ([]byte, error) {
	var addRandom [slhdsa.RandomnessSize]byte
	if _, err := io.ReadFull(random, addRandom[:]); err != nil {
		return nil, err
	}

	message := make([]byte, 0, len(digest)+len(trustedComment))
	message = append(message, digest...)
	message = append(message, trustedComment...)

	sig, err := slhdsa.Sign(privateKey.bytes[:], message, []byte(slhdsaContext), addRandom[:])
	if err != nil {
		return nil, err
	}
	signature := Signature{
		Algorithm: SLHDSA,
		KeyID:     privateKey.ID(),

		TrustedComment:   trustedComment,
		UntrustedComment: untrustedComment,
		Signature:        sig,
	}
	return signature.MarshalText()
}

// verifyEdDSA reports whether s is a valid EdDSA or HashEdDSA signature of
// message under publicKey. The message is the raw message for EdDSA and the
// BLAKE2b-512 digest for HashEdDSA.
func verifyEdDSA(publicKey PublicKey, s *Signature, message []byte) bool {
	if publicKey.alg != EdDSA || s.KeyID != publicKey.ID() {
		return false
	}
	if !ed25519.Verify(ed25519.PublicKey(publicKey.bytes[:]), message, s.Signature) {
		return false
	}
	globalMessage := make([]byte, 0, len(s.Signature)+len(s.TrustedComment))
	globalMessage = append(globalMessage, s.Signature...)
	globalMessage = append(globalMessage, s.TrustedComment...)
	return ed25519.Verify(ed25519.PublicKey(publicKey.bytes[:]), globalMessage, s.CommentSignature[:])
}

// verifySLHDSA reports whether s is a valid SLHDSA signature of the digest
// under publicKey. The digest is the SHA-256 digest of the message.
func verifySLHDSA(publicKey PublicKey, s *Signature, digest []byte) bool {
	if publicKey.alg != SLHDSA || s.KeyID != publicKey.ID() {
		return false
	}
	message := make([]byte, 0, len(digest)+len(s.TrustedComment))
	message = append(message, digest...)
	message = append(message, s.TrustedComment...)
	return slhdsa.Verify(publicKey.bytes[:], message, []byte(slhdsaContext), s.Signature)
}

// trimUntrustedComment returns text with a potential
// untrusted comment line.
func trimUntrustedComment(text []byte) []byte {
	s := bytes.SplitN(text, []byte{'\n'}, 2)
	if len(s) == 2 && strings.HasPrefix(string(s[0]), "untrusted comment: ") {
		return s[1]
	}
	return s[0]
}
