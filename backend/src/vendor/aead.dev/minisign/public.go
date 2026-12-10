// Copyright (c) 2021 Andreas Auernhammer. All rights reserved.
// Use of this source code is governed by a license that can be
// found in the LICENSE file.

package minisign

import (
	"crypto"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"strconv"

	"aead.dev/minisign/internal/slhdsa"
)

// publicKeySize is the size of the binary public key: the 2 byte algorithm,
// the 8 byte key ID and the public key. The key array of PublicKey is sized
// for Ed25519, so the size check below must hold for SLH-DSA keys too.
const publicKeySize = 2 + 8 + ed25519.PublicKeySize

// The assignment below fails to compile unless the SLH-DSA public key has the
// same size as the Ed25519 public key. A negative difference is an invalid
// array length. A positive difference gives a type that [0]struct{} cannot hold.
var _ [0]struct{} = [slhdsa.PublicKeySize - ed25519.PublicKeySize]struct{}{}

// PublicKeyFromFile reads a PublicKey from the given file.
func PublicKeyFromFile(filename string) (PublicKey, error) {
	bytes, err := os.ReadFile(filename)
	if err != nil {
		return PublicKey{}, err
	}

	var key PublicKey
	if err = key.UnmarshalText(bytes); err != nil {
		return PublicKey{}, err
	}
	return key, nil
}

// PublicKey is a minisign public key.
//
// A public key is used to verify whether messages
// have been signed with the corresponding private
// key. Its algorithm is either EdDSA (Ed25519) or
// SLHDSA (SLH-DSA-SHA2-128s).
type PublicKey struct {
	_ [0]func() // prevent direct comparison: p1 == p2.

	id    uint64
	alg   uint16
	bytes [ed25519.PublicKeySize]byte
}

// ID returns the 64 bit key ID.
func (p PublicKey) ID() uint64 { return p.id }

// Algorithm returns the signature algorithm of the public key.
// It is either EdDSA or SLHDSA.
func (p PublicKey) Algorithm() uint16 { return p.alg }

// Equal returns true if and only if p and x have equivalent values.
func (p PublicKey) Equal(x crypto.PublicKey) bool {
	xx, ok := x.(PublicKey)
	if !ok {
		return false
	}
	return p.id == xx.id && p.alg == xx.alg && p.bytes == xx.bytes
}

// String returns a base64 string representation of the PublicKey p.
func (p PublicKey) String() string {
	var bytes [publicKeySize]byte
	binary.LittleEndian.PutUint16(bytes[:2], p.alg)
	binary.LittleEndian.PutUint64(bytes[2:10], p.ID())
	copy(bytes[10:], p.bytes[:])

	return base64.StdEncoding.EncodeToString(bytes[:])
}

// MarshalText returns a textual representation of the PublicKey p.
//
// It returns an error if the algorithm of p is neither EdDSA nor SLHDSA.
func (p PublicKey) MarshalText() ([]byte, error) {
	// Like minisign 2.0, the key ID is printed with 16 hex digits, and the key
	// line ends with a newline. Both hold for EdDSA and SLHDSA keys.
	var comment string
	switch p.alg {
	case EdDSA:
		comment = fmt.Sprintf("untrusted comment: minisign public key %016X", p.ID())
	case SLHDSA:
		comment = fmt.Sprintf("untrusted comment: minisign2 public key %016X", p.ID())
	default:
		return nil, errors.New("minisign: invalid public key algorithm " + strconv.Itoa(int(p.alg)))
	}

	s := make([]byte, 0, len(comment)+1+base64.StdEncoding.EncodedLen(publicKeySize)+1)
	s = append(s, comment...)
	s = append(s, '\n')
	s = append(s, p.String()...)
	s = append(s, '\n')
	return s, nil
}

// UnmarshalText decodes a textual representation of a public key into p.
//
// It returns an error in case of a malformed key, or if the key is
// neither an EdDSA nor an SLHDSA key.
func (p *PublicKey) UnmarshalText(text []byte) error {
	text = trimUntrustedComment(text)
	bytes := make([]byte, base64.StdEncoding.DecodedLen(len(text)))
	n, err := base64.StdEncoding.Decode(bytes, text)
	if err != nil {
		return fmt.Errorf("minisign: invalid public key: %v", err)
	}
	bytes = bytes[:n] // Adjust since text may contain '\r' or '\n' which would have been ignored during decoding.

	if n = len(bytes); n != publicKeySize {
		return errors.New("minisign: invalid public key length " + strconv.Itoa(n))
	}
	alg := binary.LittleEndian.Uint16(bytes[:2])
	if !isKeyAlgorithm(alg) {
		return errors.New("minisign: invalid public key algorithm " + strconv.Itoa(int(alg)))
	}

	p.alg = alg
	p.id = binary.LittleEndian.Uint64(bytes[2:10])
	copy(p.bytes[:], bytes[10:])
	return nil
}
