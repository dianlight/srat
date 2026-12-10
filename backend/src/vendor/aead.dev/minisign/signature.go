// Copyright (c) 2021 Andreas Auernhammer. All rights reserved.
// Use of this source code is governed by a license that can be
// found in the LICENSE file.

package minisign

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"

	"aead.dev/minisign/internal/slhdsa"
)

// SignatureFromFile reads a Signature from the given file.
func SignatureFromFile(filename string) (Signature, error) {
	data, err := os.ReadFile(filename)
	if err != nil {
		return Signature{}, err
	}

	var signature Signature
	if err = signature.UnmarshalText(data); err != nil {
		return Signature{}, err
	}
	return signature, nil
}

// Signature is a structured representation of a minisign
// signature.
//
// A signature is generated when signing a message with
// a private key:
//
//	signature = Sign(privateKey, message)
//
// The signature of a message can then be verified with the
// corresponding public key:
//
//	if Verify(publicKey, message, signature) {
//	   // => signature is valid
//	   // => message has been signed with correspoding private key
//	}
type Signature struct {
	_ [0]func() // enforce named assignment and prevent direct comparison

	// Algorithm is the signature algorithm. It is one of EdDSA,
	// HashEdDSA or SLHDSA.
	Algorithm uint16

	// KeyID may be the 64 bit ID of the private key that was used
	// to produce this signature. It can be used to identify the
	// corresponding public key that can verify the signature.
	//
	// However, key IDs are random identifiers and not protected at all.
	// A key ID is just a hint to quickly identify a public key candidate.
	KeyID uint64

	// TrustedComment is a comment that has been signed and is
	// verified during signature verification.
	TrustedComment string

	// UntrustedComment is a comment that has not been signed
	// and is not verified during signature verification.
	//
	// It must not be considered authentic - in contrast to the
	// TrustedComment.
	UntrustedComment string

	// Signature is the signature of the message that has been signed.
	//
	// For EdDSA and HashEdDSA it is an Ed25519 signature, which has
	// 64 bytes. For SLHDSA it is an SLH-DSA-SHA2-128s signature, which
	// has 7856 bytes and also covers the TrustedComment.
	Signature []byte

	// CommentSignature is the Ed25519 signature of Signature
	// concatenated with the TrustedComment:
	//
	//    CommentSignature = ed25519.Sign(PrivateKey, Signature || TrustedComment)
	//
	// It is used to verify that the TrustedComment is authentic.
	// CommentSignature is not used by SLHDSA signatures, which
	// cover the TrustedComment in Signature, and is zero for them.
	CommentSignature [ed25519.SignatureSize]byte
}

// String returns a string representation of the Signature s.
//
// In contrast to MarshalText, String does not fail if s is
// not a valid minisign signature.
func (s Signature) String() string {
	return string(encodeSignature(&s))
}

// Equal reports whether s and x have equivalent values.
//
// The untrusted comments of two equivalent signatures may differ.
// The CommentSignature of SLHDSA signatures is ignored.
func (s Signature) Equal(x Signature) bool {
	if s.Algorithm != x.Algorithm || s.KeyID != x.KeyID || s.TrustedComment != x.TrustedComment {
		return false
	}
	if !bytes.Equal(s.Signature, x.Signature) {
		return false
	}
	return s.Algorithm == SLHDSA || s.CommentSignature == x.CommentSignature
}

// MarshalText returns a textual representation of the Signature s.
//
// It returns an error if s cannot be a valid signature, for example
// when s.Algorithm is not one of EdDSA, HashEdDSA or SLHDSA, or when
// the length of s.Signature does not match s.Algorithm.
func (s Signature) MarshalText() ([]byte, error) {
	size, ok := signatureSize(s.Algorithm)
	if !ok {
		return nil, errors.New("minisign: invalid signature algorithm " + strconv.Itoa(int(s.Algorithm)))
	}
	if n := len(s.Signature); n != size {
		return nil, errors.New("minisign: invalid signature length " + strconv.Itoa(n))
	}
	return encodeSignature(&s), nil
}

// UnmarshalText decodes a textual representation of a signature into s.
//
// It returns an error in case of a malformed signature. An SLHDSA
// signature consists of three lines: the untrusted comment, the
// signature and the trusted comment. An EdDSA or HashEdDSA signature
// has a fourth line with the comment signature.
func (s *Signature) UnmarshalText(text []byte) error {
	lines := strings.SplitN(string(text), "\n", 4)
	if len(lines) < 3 {
		return errors.New("minisign: invalid signature")
	}

	var (
		untrustedComment = strings.TrimRight(lines[0], "\r")
		encodedSignature = lines[1]
		trustedComment   = strings.TrimRight(lines[2], "\r")
	)
	if !strings.HasPrefix(untrustedComment, "untrusted comment: ") {
		return errors.New("minisign: invalid signature: invalid untrusted comment")
	}
	if !strings.HasPrefix(trustedComment, "trusted comment: ") {
		return errors.New("minisign: invalid signature: invalid trusted comment")
	}

	rawSignature, err := base64.StdEncoding.DecodeString(encodedSignature)
	if err != nil {
		return fmt.Errorf("minisign: invalid signature: %v", err)
	}
	if n := len(rawSignature); n < 2+8 {
		return errors.New("minisign: invalid signature length " + strconv.Itoa(n))
	}
	var (
		algorithm = binary.LittleEndian.Uint16(rawSignature[:2])
		keyID     = binary.LittleEndian.Uint64(rawSignature[2:10])
		signature = rawSignature[10:]
	)
	size, ok := signatureSize(algorithm)
	if !ok {
		return errors.New("minisign: invalid signature: invalid algorithm " + strconv.Itoa(int(algorithm)))
	}
	if n := len(signature); n != size {
		return errors.New("minisign: invalid signature length " + strconv.Itoa(n))
	}

	var commentSignature [ed25519.SignatureSize]byte
	if algorithm == SLHDSA {
		// The SLHDSA signature covers the trusted comment. A line after
		// the trusted comment is not part of the signature.
		if len(lines) == 4 && strings.TrimRight(lines[3], "\r\n") != "" {
			return errors.New("minisign: invalid signature: unexpected line after the trusted comment")
		}
	} else {
		if len(lines) != 4 {
			return errors.New("minisign: invalid signature")
		}
		rawCommentSignature, err := base64.StdEncoding.DecodeString(lines[3])
		if err != nil {
			return fmt.Errorf("minisign: invalid signature: %v", err)
		}
		if n := len(rawCommentSignature); n != ed25519.SignatureSize {
			return errors.New("minisign: invalid comment signature length " + strconv.Itoa(n))
		}
		copy(commentSignature[:], rawCommentSignature)
	}

	s.Algorithm = algorithm
	s.KeyID = keyID
	s.TrustedComment = strings.TrimPrefix(trustedComment, "trusted comment: ")
	s.UntrustedComment = strings.TrimPrefix(untrustedComment, "untrusted comment: ")
	// Copy the signature, so that it does not share the decoded buffer.
	s.Signature = make([]byte, len(signature))
	copy(s.Signature, signature)
	s.CommentSignature = commentSignature
	return nil
}

// signatureSize returns the size of the signature for the algorithm alg.
// It returns false if alg is not a signature algorithm.
func signatureSize(alg uint16) (int, bool) {
	switch alg {
	case EdDSA, HashEdDSA:
		return ed25519.SignatureSize, true
	case SLHDSA:
		return slhdsa.SignatureSize, true
	default:
		return 0, false
	}
}

// encodeSignature encodes s into its textual representation. It does
// not validate s.
func encodeSignature(s *Signature) []byte {
	raw := make([]byte, 2+8+len(s.Signature))
	binary.LittleEndian.PutUint16(raw[:2], s.Algorithm)
	binary.LittleEndian.PutUint64(raw[2:10], s.KeyID)
	copy(raw[10:], s.Signature)

	b := make([]byte, 0, 228+len(s.TrustedComment)+len(s.UntrustedComment)+len(s.Signature)) // Size of a signature in text format
	b = append(b, "untrusted comment: "...)
	b = append(b, s.UntrustedComment...)
	b = append(b, '\n')
	b = append(b, base64.StdEncoding.EncodeToString(raw)...)
	b = append(b, '\n')

	b = append(b, "trusted comment: "...)
	b = append(b, s.TrustedComment...)
	b = append(b, '\n')
	if s.Algorithm == SLHDSA {
		return b
	}
	b = append(b, base64.StdEncoding.EncodeToString(s.CommentSignature[:])...)
	return append(b, '\n')
}
