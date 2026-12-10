package slhdsa

// forsIndices writes the k indices of a bits each, read from the big-endian
// bit string md, to indices (FIPS 205 base_2b).
func forsIndices(indices *[paramK]uint32, md []byte) {
	for i := 0; i < paramK; i++ {
		var v uint32
		for j := 0; j < paramA; j++ {
			bit := i*paramA + j
			bitValue := (md[bit>>3] >> (7 - uint(bit&7))) & 1
			v = v<<1 | uint32(bitValue)
		}
		indices[i] = v
	}
}

// forsSecret sets out to the FORS secret value of the global leaf index idx
// under key pair keyPair (FIPS 205, fors_SKgen). base holds the layer and tree address.
func (h *hasher) forsSecret(out, skSeed []byte, base address, keyPair, idx uint32) {
	adrs := base.typed(addrForsPRF, keyPair)
	adrs.setWords(0, idx)
	h.thash(out, &adrs, skSeed)
}

// forsLeaf sets out to the height-0 node of the FORS tree for the global leaf
// index idx under key pair keyPair (FIPS 205, fors_node with z = 0).
func (h *hasher) forsLeaf(out, skSeed []byte, base address, keyPair, idx uint32) {
	h.forsSecret(out, skSeed, base, keyPair, idx)
	adrs := base.typed(addrForsTree, keyPair)
	adrs.setWords(0, idx)
	h.thash(out, &adrs, out)
}

// forsSign sets sig to the FORS signature of the message digest md under key
// pair keyPair, and returns the FORS public key (FIPS 205, fors_sign and
// fors_pkGen). sig is paramK*forsSigBytes bytes. Each tree contributes its
// secret value followed by an authentication path of paramA nodes.
func (h *hasher) forsSign(sig, md, skSeed []byte, base address, keyPair uint32) [paramN]byte {
	var indices [paramK]uint32
	forsIndices(&indices, md)

	var roots [paramK * paramN]byte
	for i := 0; i < paramK; i++ {
		first := uint32(i) << paramA // global index of the first leaf of tree i
		idx := first + indices[i]
		treeSig := sig[i*forsSigBytes : (i+1)*forsSigBytes]

		h.forsSecret(treeSig[:paramN], skSeed, base, keyPair, idx)
		leaf := func(j uint32, out []byte) {
			h.forsLeaf(out, skSeed, base, keyPair, first+j)
		}
		nodes := base.typed(addrForsTree, keyPair)
		root := h.treeHash(nodes, paramA, first, leaf, idx, treeSig[paramN:])
		copy(roots[i*paramN:(i+1)*paramN], root[:])
	}

	var pk [paramN]byte
	rootsAdrs := base.typed(addrForsRoots, keyPair)
	h.thash(pk[:], &rootsAdrs, roots[:])
	return pk
}

// forsPKFromSig returns the FORS public key that the signature sig and the
// message digest md imply under key pair keyPair (FIPS 205, fors_pkFromSig).
func (h *hasher) forsPKFromSig(sig, md []byte, base address, keyPair uint32) [paramN]byte {
	var indices [paramK]uint32
	forsIndices(&indices, md)

	var roots [paramK * paramN]byte
	for i := 0; i < paramK; i++ {
		idx := uint32(i)<<paramA + indices[i]
		treeSig := sig[i*forsSigBytes : (i+1)*forsSigBytes]

		var node [paramN]byte
		leafAdrs := base.typed(addrForsTree, keyPair)
		leafAdrs.setWords(0, idx)
		h.thash(node[:], &leafAdrs, treeSig[:paramN])

		nodes := base.typed(addrForsTree, keyPair)
		h.rootFromPath(node[:], nodes, paramA, idx, treeSig[paramN:])
		copy(roots[i*paramN:(i+1)*paramN], node[:])
	}

	var pk [paramN]byte
	rootsAdrs := base.typed(addrForsRoots, keyPair)
	h.thash(pk[:], &rootsAdrs, roots[:])
	return pk
}
