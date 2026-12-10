// Copyright (c) 2021 Andreas Auernhammer. All rights reserved.
// Use of this source code is governed by a license that can be
// found in the LICENSE file.

package minisign

import (
	"crypto"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"

	"aead.dev/minisign/internal/slhdsa"
	"golang.org/x/crypto/blake2b"
	"golang.org/x/crypto/scrypt"
)

// PrivateKeyFromFile reads and decrypts the private key
// file with the given password.
func PrivateKeyFromFile(password, path string) (PrivateKey, error) {
	bytes, err := os.ReadFile(path)
	if err != nil {
		return PrivateKey{}, err
	}
	return DecryptKey(password, bytes)
}

// PrivateKey is a minisign private key.
//
// A private key can sign messages to prove their origin and authenticity.
// Its algorithm is either EdDSA (Ed25519) or SLHDSA (SLH-DSA-SHA2-128s).
//
// PrivateKey implements the crypto.Signer interface.
type PrivateKey struct {
	_ [0]func() // prevent direct comparison: p1 == p2.

	id    uint64
	alg   uint16
	bytes [ed25519.PrivateKeySize]byte
}

var _ crypto.Signer = (*PrivateKey)(nil) // compiler check

// The assignment below fails to compile unless the SLH-DSA private key has the
// same size as the Ed25519 private key. A negative difference is an invalid
// array length. A positive difference gives a type that [0]struct{} cannot hold.
// The 158 byte private key blob (privateKeySize) assumes the same size.
var _ [0]struct{} = [slhdsa.PrivateKeySize - ed25519.PrivateKeySize]struct{}{}

// ID returns the 64 bit key ID.
func (p PrivateKey) ID() uint64 { return p.id }

// Algorithm returns the signature algorithm of the private key.
// It is either EdDSA or SLHDSA.
func (p PrivateKey) Algorithm() uint16 { return p.alg }

// Public returns the corresponding public key.
func (p PrivateKey) Public() crypto.PublicKey {
	var bytes [ed25519.PublicKeySize]byte
	copy(bytes[:], p.bytes[32:])

	return PublicKey{
		id:    p.ID(),
		alg:   p.alg,
		bytes: bytes,
	}
}

// Sign signs the given message.
//
// The opts determine how the message is hashed:
//   - For an Ed25519 key, opts is crypto.Hash(0) to signal that message
//     is the raw message, which is signed with the EdDSA scheme. Or, opts is
//     crypto.BLAKE2b_512 to signal that message is a BLAKE2b-512 digest of
//     the message, which must be 64 bytes long, and which is signed with the
//     HashEdDSA scheme.
//   - For an SLH-DSA key, opts is crypto.Hash(0) to signal that message is
//     the raw message, which Sign hashes with SHA-256. Or, opts is crypto.SHA256
//     to signal that message is a SHA-256 digest of the message, which must be
//     32 bytes long.
//
// Any other combination of key and opts returns an error.
//
// Ed25519 signatures are deterministic, so no randomness is necessary.
// SLH-DSA signatures use 16 bytes of randomness read from random. If random
// is nil, crypto/rand.Reader is used.
func (p PrivateKey) Sign(random io.Reader, message []byte, opts crypto.SignerOpts) (signature []byte, err error) {
	trustedComment, untrustedComment := defaultComments(p)
	h := opts.HashFunc()
	switch {
	case h == crypto.Hash(0):
		return sign(p, message, trustedComment, untrustedComment, false, random)
	case h == crypto.BLAKE2b_512 && p.alg == EdDSA:
		return sign(p, message, trustedComment, untrustedComment, true, random)
	case h == crypto.SHA256 && p.alg == SLHDSA:
		return sign(p, message, trustedComment, untrustedComment, true, random)
	default:
		return nil, errors.New("minisign: cannot sign messages hashed with " + strconv.Itoa(int(h)))
	}
}

// Equal returns true if and only if p and x have equivalent values.
func (p PrivateKey) Equal(x crypto.PrivateKey) bool {
	xx, ok := x.(PrivateKey)
	if !ok {
		return false
	}
	return p.id == xx.id && p.alg == xx.alg && subtle.ConstantTimeCompare(p.bytes[:], xx.bytes[:]) == 1
}

// MarshalText returns a textual representation of the private key.
//
// For password-protected private keys refer to [EncryptKey].
//
// It returns an error if the algorithm of p is neither EdDSA nor SLHDSA.
func (p PrivateKey) MarshalText() ([]byte, error) {
	if !isKeyAlgorithm(p.alg) {
		return nil, errors.New("minisign: invalid private key algorithm " + strconv.Itoa(int(p.alg)))
	}

	// A non-encrypted private key has the same format as an encrypted one.
	// However, the salt, and auth. tag are set to all zero.
	var b [privateKeySize]byte

	binary.LittleEndian.PutUint16(b[:], p.alg)
	binary.LittleEndian.PutUint16(b[2:], algorithmNone)
	binary.LittleEndian.PutUint16(b[4:], algorithmBlake2b)

	binary.LittleEndian.PutUint64(b[54:], p.id)
	copy(b[62:], p.bytes[:])

	// minisign 2.0 writes a checksum for both key types. For an unencrypted key
	// it verifies the checksum only if the key is an SLH-DSA key, and it rejects
	// an SLH-DSA key without a valid checksum. Encrypted keys are always verified
	// after decryption. Therefore, the checksum is set for SLH-DSA keys. Ed25519
	// keys keep the all-zero checksum, which this package has always written
	// for unencrypted keys, for compatibility with its existing output.
	if p.alg == SLHDSA {
		chk := keyChecksum(p.alg, b[54:126])
		copy(b[126:], chk[:])
	}
	return encodePrivateKey(p.alg, b[:]), nil
}

// UnmarshalText decodes a textual representation of the private key into p.
//
// It returns an error if the private key is encrypted. For decrypting
// password-protected private keys refer to [DecryptKey].
func (p *PrivateKey) UnmarshalText(text []byte) error {
	text = trimUntrustedComment(text)
	b := make([]byte, base64.StdEncoding.DecodedLen(len(text)))
	n, err := base64.StdEncoding.Decode(b, text)
	if err != nil {
		return fmt.Errorf("minisign: invalid private key: %v", err)
	}
	b = b[:n]

	if len(b) != privateKeySize {
		return errors.New("minisign: invalid private key")
	}

	var (
		kType = binary.LittleEndian.Uint16(b)
		kdf   = binary.LittleEndian.Uint16(b[2:])
		hType = binary.LittleEndian.Uint16(b[4:])
		key   = b[54:126]
		chk   = b[126:158]
	)
	if !isKeyAlgorithm(kType) {
		return fmt.Errorf("minisign: invalid private key: invalid key type '%d'", kType)
	}
	if kdf == algorithmScrypt {
		return errors.New("minisign: private key is encrypted")
	}
	if kdf != algorithmNone {
		return fmt.Errorf("minisign: invalid private key: invalid KDF '%d'", kdf)
	}
	if hType != algorithmBlake2b {
		return fmt.Errorf("minisign: invalid private key: invalid hash type '%d'", hType)
	}
	if kType == SLHDSA {
		if sum := keyChecksum(kType, key); subtle.ConstantTimeCompare(sum[:], chk) != 1 {
			return errors.New("minisign: invalid private key: invalid checksum")
		}
	}

	p.alg = kType
	p.id = binary.LittleEndian.Uint64(key)
	copy(p.bytes[:], key[8:])
	return nil
}

const (
	algorithmNone    = 0x0000 // hex value for KDF when key is not encrypted
	algorithmScrypt  = 0x6353 // hex value for "Sc"
	algorithmBlake2b = 0x3242 // hex value for "B2"

	scryptOpsLimit = 0x2000000  // max. Scrypt ops limit based on libsodium
	scryptMemLimit = 0x40000000 // max. Scrypt mem limit based on libsodium

	privateKeySize = 158 // 2 + 2 + 2 + 32 + 8 + 8 + 104
)

// EncryptKey encrypts the private key with the given password
// using some entropy from the RNG of the OS.
func EncryptKey(password string, privateKey PrivateKey) ([]byte, error) {
	const ( // TODO(aead): Callers may want to customize the cost parameters
		defaultOps = 33554432   // libsodium OPS_LIMIT_SENSITIVE
		defaultMem = 1073741824 // libsodium MEM_LIMIT_SENSITIVE
	)
	return encryptPrivateKey(password, privateKey, defaultOps, defaultMem)
}

// encryptPrivateKey encrypts the private key with the given password and
// the KDF cost parameters ops and mem.
func encryptPrivateKey(password string, privateKey PrivateKey, ops, mem uint64) ([]byte, error) {
	if !isKeyAlgorithm(privateKey.alg) {
		return nil, errors.New("minisign: invalid private key algorithm " + strconv.Itoa(int(privateKey.alg)))
	}

	var privateKeyBytes [72]byte
	binary.LittleEndian.PutUint64(privateKeyBytes[:], privateKey.ID())
	copy(privateKeyBytes[8:], privateKey.bytes[:])

	var salt [32]byte
	if _, err := io.ReadFull(rand.Reader, salt[:]); err != nil {
		return nil, err
	}

	var blob [privateKeySize]byte
	binary.LittleEndian.PutUint16(blob[0:], privateKey.alg)
	binary.LittleEndian.PutUint16(blob[2:], algorithmScrypt)
	binary.LittleEndian.PutUint16(blob[4:], algorithmBlake2b)

	copy(blob[6:38], salt[:])
	binary.LittleEndian.PutUint64(blob[38:], ops)
	binary.LittleEndian.PutUint64(blob[46:], mem)
	copy(blob[54:], encryptKey(password, salt[:], ops, mem, privateKey.alg, privateKeyBytes[:]))
	return encodePrivateKey(privateKey.alg, blob[:]), nil
}

// IsEncrypted reports whether the private key is encrypted.
func IsEncrypted(privateKey []byte) bool {
	privateKey = trimUntrustedComment(privateKey)
	bytes := make([]byte, base64.StdEncoding.DecodedLen(len(privateKey)))
	n, err := base64.StdEncoding.Decode(bytes, privateKey)
	if err != nil {
		return false
	}
	bytes = bytes[:n]

	return len(bytes) >= 4 && binary.LittleEndian.Uint16(bytes[2:]) == algorithmScrypt
}

var errDecrypt = errors.New("minisign: decryption failed")

// DecryptKey tries to decrypt the encrypted private key with
// the given password.
//
// It supports EdDSA and SLHDSA private keys.
func DecryptKey(password string, privateKey []byte) (PrivateKey, error) {
	privateKey = trimUntrustedComment(privateKey)
	b := make([]byte, base64.StdEncoding.DecodedLen(len(privateKey)))
	n, err := base64.StdEncoding.Decode(b, privateKey)
	if err != nil {
		return PrivateKey{}, err
	}
	b = b[:n]

	if len(b) != privateKeySize {
		return PrivateKey{}, errDecrypt
	}
	var (
		kType      = binary.LittleEndian.Uint16(b)
		kdf        = binary.LittleEndian.Uint16(b[2:])
		hType      = binary.LittleEndian.Uint16(b[4:])
		salt       = b[6:38]
		scryptOps  = binary.LittleEndian.Uint64(b[38:])
		scryptMem  = binary.LittleEndian.Uint64(b[46:])
		ciphertext = b[54:]
	)
	if !isKeyAlgorithm(kType) {
		return PrivateKey{}, errDecrypt
	}
	if kdf != algorithmScrypt {
		return PrivateKey{}, errDecrypt
	}
	if hType != algorithmBlake2b {
		return PrivateKey{}, errDecrypt
	}
	if scryptOps > scryptOpsLimit {
		return PrivateKey{}, errDecrypt
	}
	if scryptMem > scryptMemLimit {
		return PrivateKey{}, errDecrypt
	}

	plaintext, err := decryptKey(password, salt, scryptOps, scryptMem, kType, ciphertext)
	if err != nil {
		return PrivateKey{}, err
	}

	key := PrivateKey{
		id:  binary.LittleEndian.Uint64(plaintext),
		alg: kType,
	}
	copy(key.bytes[:], plaintext[8:])
	return key, nil
}

// encryptKey encrypts the plaintext and returns a ciphertext by:
//  1. tag        = BLAKE2b-256(alg || plaintext)
//  2. keystream  = Scrypt(password, salt, convert(ops, mem))
//  3. ciphertext = (plaintext || tag) ⊕ keystream
//
// Therefore, decryptKey converts the ops and mem cost parameters
// to the (N, r, p)-tuple expected by Scrypt.
//
// The plaintext must be a private key ID concatenated with a raw
// private key, and therefore, 72 bytes long. The alg is the signature
// algorithm of the key, e.g. EdDSA.
func encryptKey(password string, salt []byte, ops, mem uint64, alg uint16, plaintext []byte) []byte {
	const (
		plaintextLen  = 72
		ciphertextLen = 104
	)

	N, r, p := convertScryptParameters(ops, mem)
	keystream, err := scrypt.Key([]byte(password), salt, N, r, p, ciphertextLen)
	if err != nil {
		panic(err)
	}

	tag := keyChecksum(alg, plaintext)

	var ciphertext [ciphertextLen]byte
	copy(ciphertext[:plaintextLen], plaintext)
	copy(ciphertext[plaintextLen:], tag[:])

	for i, k := range keystream {
		ciphertext[i] ^= k
	}
	return ciphertext[:]
}

// decryptKey decrypts the ciphertext and returns a plaintext by:
//  1. keystream        = Scrypt(password, salt, convert(ops, mem))
//  2. plaintext || tag = ciphertext ⊕ keystream
//  3. Check that: tag == BLAKE2b-256(alg || plaintext)
//
// Therefore, decryptKey converts the ops and mem cost parameters to
// the (N, r, p)-tuple expected by Scrypt.
//
// It returns an error if the ciphertext is not valid - i.e. if the
// tag does not match the BLAKE2b-256 hash value.
func decryptKey(password string, salt []byte, ops, mem uint64, alg uint16, ciphertext []byte) ([]byte, error) {
	const (
		plaintextLen  = 72
		ciphertextLen = 104
	)
	if len(ciphertext) != ciphertextLen {
		return nil, errDecrypt
	}

	N, r, p := convertScryptParameters(ops, mem)
	keystream, err := scrypt.Key([]byte(password), salt, N, r, p, ciphertextLen)
	if err != nil {
		return nil, err
	}

	var plaintext [ciphertextLen]byte
	for i, k := range keystream {
		plaintext[i] = ciphertext[i] ^ k
	}
	var (
		privateKeyBytes = plaintext[:plaintextLen]
		tag             = plaintext[plaintextLen:]
	)

	if sum := keyChecksum(alg, privateKeyBytes); subtle.ConstantTimeCompare(sum[:], tag) != 1 {
		return nil, errDecrypt
	}
	return privateKeyBytes, nil
}

// keyChecksum returns the checksum BLAKE2b-256(alg || plaintext) of a
// private key, where plaintext is the key ID concatenated with the raw
// private key, 72 bytes long in total. The alg is the 2 byte signature
// algorithm of the key, e.g. EdDSA.
func keyChecksum(alg uint16, plaintext []byte) [blake2b.Size256]byte {
	const plaintextLen = 72
	if len(plaintext) != plaintextLen {
		panic("minisign: invalid private key length " + strconv.Itoa(len(plaintext)))
	}

	var message [2 + plaintextLen]byte
	binary.LittleEndian.PutUint16(message[:2], alg)
	copy(message[2:], plaintext)
	return blake2b.Sum256(message[:])
}

// isKeyAlgorithm reports whether alg is the algorithm of a private or
// public key. Public and private keys are either EdDSA or SLHDSA keys.
func isKeyAlgorithm(alg uint16) bool {
	return alg == EdDSA || alg == SLHDSA
}

// encodePrivateKey returns the textual representation of the private key
// blob, whose first two bytes are the algorithm alg.
func encodePrivateKey(alg uint16, blob []byte) []byte {
	// It seems odd that the comment says: "encrypted secret key".
	// However, the original C implementation behaves like this.
	comment := "untrusted comment: minisign encrypted secret key\n"
	if alg == SLHDSA {
		comment = "untrusted comment: minisign2 encrypted secret key\n"
	}

	encodedBytes := make([]byte, 0, len(comment)+base64.StdEncoding.EncodedLen(len(blob))+1)
	encodedBytes = append(encodedBytes, comment...)
	encodedBytes = append(encodedBytes, base64.StdEncoding.EncodeToString(blob)...)
	// minisign 2.0 terminates the key line with a newline, for both key types.
	encodedBytes = append(encodedBytes, '\n')
	return encodedBytes
}

// convertScryptParameters converts the operational and memory cost
// to the Scrypt parameters N, r and p.
//
// N is the overall memory / CPU cost and r * p has to be lower then
// 2³⁰. Refer to the scrypt.Key docs for more information.
func convertScryptParameters(ops, mem uint64) (N, r, p int) {
	const (
		minOps = 1 << 15
		maxRP  = 0x3fffffff
	)
	if ops < minOps {
		ops = minOps
	}

	if ops < mem/32 {
		r, p = 8, 1
		for n := 1; n < 63; n++ {
			if N = 1 << n; uint64(N) > (ops / (8 * uint64(r))) {
				break
			}
		}
	} else {
		r = 8
		for n := 1; n < 63; n++ {
			if N = 1 << n; uint64(N) > (mem / (256 * uint64(r))) {
				break
			}
		}
		if rp := (ops / 4) / uint64(N); rp < maxRP {
			p = int(rp) / r
		} else {
			p = maxRP / r
		}
	}
	return N, r, p
}
