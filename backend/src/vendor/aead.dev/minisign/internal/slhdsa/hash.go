package slhdsa

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding"
	"encoding/binary"
	"hash"
)

// hasher evaluates the SHA-2 category 1 tweakable hash functions of FIPS 205,
// section 11.2.1, for one PK.seed:
//
//	F, H, T_l and PRF = Trunc_n(SHA-256(PK.seed || 0^(64-n) || ADRSc || M))
//
// The first 64-byte block of every such hash is PK.seed || 0^(64-n), so its
// SHA-256 state is computed once and restored for each call. A hasher also
// owns scratch buffers, so it must not be used from several goroutines.
type hasher struct {
	d     hash.Hash
	bu    encoding.BinaryUnmarshaler
	state []byte // marshaled SHA-256 state after the PK.seed block

	adrs address
	sum  [sha256.Size]byte

	// Scratch buffers, kept in the struct so that passing them to the hash
	// interface does not allocate.
	wotsNodes [paramLen * paramN]byte
	pairBuf   [2 * paramN]byte
}

// newHasher returns a hasher for the public seed pkSeed, which must be paramN bytes.
func newHasher(pkSeed []byte) *hasher {
	d := sha256.New()
	var block [64]byte
	copy(block[:], pkSeed)
	d.Write(block[:])

	state, err := d.(encoding.BinaryMarshaler).MarshalBinary()
	if err != nil {
		// Marshaling a SHA-256 digest cannot fail.
		panic("slhdsa: " + err.Error())
	}
	return &hasher{
		d:     d,
		bu:    d.(encoding.BinaryUnmarshaler),
		state: state,
	}
}

// thash sets out[:paramN] to Trunc_n(SHA-256(PK.seed || 0^(64-n) || adrs || in)).
// It computes F, H, T_l and PRF, depending on the length and meaning of in.
// The input may alias out.
func (h *hasher) thash(out []byte, adrs *address, in []byte) {
	if err := h.bu.UnmarshalBinary(h.state); err != nil {
		// The state was produced by MarshalBinary, so this cannot fail.
		panic("slhdsa: " + err.Error())
	}
	h.adrs = *adrs
	h.d.Write(h.adrs[:])
	h.d.Write(in)
	h.d.Sum(h.sum[:0])
	copy(out, h.sum[:paramN])
}

// prfMsg sets r to PRF_msg(skPRF, optRand, m) = Trunc_n(HMAC-SHA-256(skPRF, optRand || m)).
// The output r is paramN bytes.
func prfMsg(r, skPRF, optRand, m []byte) {
	mac := hmac.New(sha256.New, skPRF)
	mac.Write(optRand)
	mac.Write(m)
	copy(r, mac.Sum(nil))
}

// hMsg sets out to H_msg(r, pkSeed, pkRoot, m), which is
// MGF1-SHA-256(r || pkSeed || SHA-256(r || pkSeed || pkRoot || m), len(out)).
func hMsg(out, r, pkSeed, pkRoot, m []byte) {
	inner := sha256.New()
	inner.Write(r)
	inner.Write(pkSeed)
	inner.Write(pkRoot)
	inner.Write(m)

	var seed [2*paramN + sha256.Size]byte
	copy(seed[:], r)
	copy(seed[paramN:], pkSeed)
	copy(seed[2*paramN:], inner.Sum(nil))

	// MGF1 with SHA-256: the counter is appended to seed as a 4-byte big-endian integer.
	var counter [4]byte
	h := sha256.New()
	for i := uint32(0); len(out) > 0; i++ {
		binary.BigEndian.PutUint32(counter[:], i)
		h.Reset()
		h.Write(seed[:])
		h.Write(counter[:])
		n := copy(out, h.Sum(nil))
		out = out[n:]
	}
}

// splitDigest splits the paramM-byte output of H_msg into the FORS message
// digest md, the hypertree index idxTree and the leaf index idxLeaf
// (slh_sign_internal).
func splitDigest(digest []byte) (md []byte, idxTree uint64, idxLeaf uint32) {
	md = digest[:paramMdBytes]
	for _, b := range digest[paramMdBytes : paramMdBytes+paramTreeBytes] {
		idxTree = idxTree<<8 | uint64(b)
	}
	idxTree &= 1<<(paramH-paramHP) - 1

	for _, b := range digest[paramMdBytes+paramTreeBytes:] {
		idxLeaf = idxLeaf<<8 | uint32(b)
	}
	idxLeaf &= 1<<paramHP - 1
	return md, idxTree, idxLeaf
}
