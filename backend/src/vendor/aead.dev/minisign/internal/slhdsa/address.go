package slhdsa

import "encoding/binary"

// Address types of FIPS 205.
const (
	addrWOTSHash  = 0
	addrWOTSPK    = 1
	addrTree      = 2
	addrForsTree  = 3
	addrForsRoots = 4
	addrWOTSPRF   = 5
	addrForsPRF   = 6
)

// adrsSize is the size of the compressed address ADRSc that the SHA-2
// instantiation of FIPS 205 hashes.
const adrsSize = 22

// address is the 22-byte compressed address ADRSc that is hashed together with
// every call to F, H, T_l and PRF. Its fields are:
//
//	[0]      layer address
//	[1:9]    tree address
//	[9]      address type
//	[10:14]  key pair address
//	[14:18]  word 2: chain address (WOTS+) or tree height (trees)
//	[18:22]  word 3: hash address (WOTS+) or tree index (trees)
type address [adrsSize]byte

// setLayerTree sets the layer and tree address and clears all other fields.
func (a *address) setLayerTree(layer uint8, tree uint64) {
	a[0] = layer
	binary.BigEndian.PutUint64(a[1:9], tree)
	clear(a[9:])
}

// typed returns a copy of a with the address type set, the key pair address
// set, and the words that follow the type cleared. This is the combination of
// setTypeAndClear and setKeyPairAddress from FIPS 205.
func (a address) typed(typ uint8, keyPair uint32) address {
	a[9] = typ
	clear(a[10:])
	binary.BigEndian.PutUint32(a[10:14], keyPair)
	return a
}

// setWords sets word 2 and word 3 of the address.
func (a *address) setWords(word2, word3 uint32) {
	binary.BigEndian.PutUint32(a[14:18], word2)
	binary.BigEndian.PutUint32(a[18:22], word3)
}
