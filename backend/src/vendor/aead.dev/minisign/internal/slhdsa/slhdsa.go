// Package slhdsa implements SLH-DSA-SHA2-128s signatures as specified in
// FIPS 205, in the pure (non-pre-hashed) mode with a context string.
//
// It implements only the single parameter set SLH-DSA-SHA2-128s, with the
// SHA-2 instantiation for security category 1. It is internal to minisign,
// which uses it for compatibility with upstream minisign 2.0. It is not a
// general-purpose SLH-DSA library.
//
// Keys and signatures are byte slices with the layouts of FIPS 205:
//
//   - A public key is PK.seed || PK.root (PublicKeySize bytes).
//   - A private key is SK.seed || SK.prf || PK.seed || PK.root (PrivateKeySize bytes).
//   - A signature is R || SIG_FORS || SIG_HT (SignatureSize bytes).
//
// Secret key material is used only as hash input and never as a table index
// or branch condition. The root comparison in verification uses
// crypto/subtle.
package slhdsa

import (
	"crypto/subtle"
	"errors"
	"io"
)

const (
	// PublicKeySize is the size of a public key, PK.seed || PK.root.
	PublicKeySize = 2 * paramN

	// PrivateKeySize is the size of a private key, SK.seed || SK.prf || PK.seed || PK.root.
	PrivateKeySize = 4 * paramN

	// SeedSize is the size of the seed that NewKeyFromSeed takes,
	// SK.seed || SK.prf || PK.seed.
	SeedSize = 3 * paramN

	// SignatureSize is the size of a signature.
	SignatureSize = paramN + paramK*forsSigBytes + paramD*xmssSigBytes

	// RandomnessSize is the size of the additional randomness that Sign accepts.
	RandomnessSize = paramN
)

var (
	errPrivateKeySize = errors.New("slhdsa: invalid private key size")
	errContextSize    = errors.New("slhdsa: context is longer than 255 bytes")
	errRandomnessSize = errors.New("slhdsa: additional randomness must be nil or 16 bytes")
)

// NewKeyFromSeed deterministically derives a key pair from seed, which must be
// SeedSize bytes long: SK.seed || SK.prf || PK.seed (slh_keygen_internal). It
// returns the public key and the private key, both as newly allocated slices.
// It panics if the length of seed is not SeedSize.
func NewKeyFromSeed(seed []byte) (publicKey, privateKey []byte) {
	if len(seed) != SeedSize {
		panic("slhdsa: invalid seed length")
	}
	privateKey = make([]byte, PrivateKeySize)
	copy(privateKey, seed)

	skSeed := privateKey[:paramN]
	pkSeed := privateKey[2*paramN : 3*paramN]

	// PK.root is the root of the top XMSS tree, which is in layer d-1 and tree 0.
	var base address
	base.setLayerTree(paramD-1, 0)
	h := newHasher(pkSeed)
	root := h.xmssTreeHash(skSeed, base, 0, nil)
	copy(privateKey[3*paramN:], root[:])

	publicKey = make([]byte, PublicKeySize)
	copy(publicKey, privateKey[2*paramN:])
	return publicKey, privateKey
}

// GenerateKey returns a new key pair. It reads SeedSize bytes from random,
// which must be a cryptographically secure source such as crypto/rand.Reader.
func GenerateKey(random io.Reader) (publicKey, privateKey []byte, err error) {
	var seed [SeedSize]byte
	if _, err := io.ReadFull(random, seed[:]); err != nil {
		return nil, nil, err
	}
	publicKey, privateKey = NewKeyFromSeed(seed[:])
	clear(seed[:])
	return publicKey, privateKey, nil
}

// Sign returns the pure SLH-DSA signature of message under privateKey with the
// context string context (slh_sign, FIPS 205 Algorithm 22). The context must be
// at most 255 bytes long.
//
// If addRandom is nil, the signature is deterministic. Otherwise addRandom must
// be exactly RandomnessSize bytes of fresh randomness, which gives a randomized
// signature. A non-nil addRandom of any other length, including an empty one,
// is an error. Both variants verify with Verify.
func Sign(privateKey, message, context, addRandom []byte) ([]byte, error) {
	if len(privateKey) != PrivateKeySize {
		return nil, errPrivateKeySize
	}
	if len(context) > maxContextSize {
		return nil, errContextSize
	}
	if addRandom != nil && len(addRandom) != RandomnessSize {
		return nil, errRandomnessSize
	}
	return signInternal(pureEncode(message, context), privateKey, addRandom), nil
}

// Verify reports whether signature is a valid pure SLH-DSA signature of message
// under publicKey with the context string context (slh_verify, FIPS 205
// Algorithm 24). It returns false for any malformed input, including a public
// key or signature of the wrong length and a context longer than 255 bytes.
func Verify(publicKey, message, context, signature []byte) bool {
	if len(publicKey) != PublicKeySize || len(signature) != SignatureSize || len(context) > maxContextSize {
		return false
	}
	return verifyInternal(pureEncode(message, context), publicKey, signature)
}

// pureEncode returns M' = 0x00 || len(ctx) || ctx || msg, the message encoding
// of the pure mode (slh_sign and slh_verify). len(ctx) must be at most 255.
func pureEncode(msg, ctx []byte) []byte {
	m := make([]byte, 0, 2+len(ctx)+len(msg))
	m = append(m, 0, byte(len(ctx)))
	m = append(m, ctx...)
	return append(m, msg...)
}

// signInternal signs the encoded message m (slh_sign_internal, FIPS 205
// Algorithm 19). The signature is R || SIG_FORS || SIG_HT, and sk is a private
// key. If addRand is nil, opt_rand is PK.seed and the signature is
// deterministic. Otherwise addRand must be RandomnessSize bytes.
func signInternal(m, sk, addRand []byte) []byte {
	skSeed := sk[:paramN]
	skPRF := sk[paramN : 2*paramN]
	pkSeed := sk[2*paramN : 3*paramN]
	pkRoot := sk[3*paramN : 4*paramN]

	optRand := addRand
	if optRand == nil {
		optRand = pkSeed
	}

	sig := make([]byte, SignatureSize)
	r := sig[:paramN]
	prfMsg(r, skPRF, optRand, m)

	var digest [paramM]byte
	hMsg(digest[:], r, pkSeed, pkRoot, m)
	md, idxTree, idxLeaf := splitDigest(digest[:])

	h := newHasher(pkSeed)
	var base address
	base.setLayerTree(0, idxTree)
	forsEnd := paramN + paramK*forsSigBytes
	forsPK := h.forsSign(sig[paramN:forsEnd], md, skSeed, base, idxLeaf)
	h.htSign(sig[forsEnd:], forsPK[:], skSeed, idxTree, idxLeaf)
	return sig
}

// verifyInternal reports whether sig is a valid signature of the encoded
// message m under the public key pk (slh_verify_internal, FIPS 205 Algorithm 20).
// It returns false if pk or sig has the wrong length.
func verifyInternal(m, pk, sig []byte) bool {
	if len(pk) != PublicKeySize || len(sig) != SignatureSize {
		return false
	}
	pkSeed := pk[:paramN]
	pkRoot := pk[paramN:]

	r := sig[:paramN]
	var digest [paramM]byte
	hMsg(digest[:], r, pkSeed, pkRoot, m)
	md, idxTree, idxLeaf := splitDigest(digest[:])

	h := newHasher(pkSeed)
	var base address
	base.setLayerTree(0, idxTree)
	forsEnd := paramN + paramK*forsSigBytes
	forsPK := h.forsPKFromSig(sig[paramN:forsEnd], md, base, idxLeaf)
	root := h.htPKFromSig(sig[forsEnd:], forsPK[:], idxTree, idxLeaf)
	return subtle.ConstantTimeCompare(root[:], pkRoot) == 1
}
