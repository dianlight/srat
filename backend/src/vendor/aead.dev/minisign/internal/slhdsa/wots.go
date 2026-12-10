package slhdsa

// wotsDigits writes the paramLen base-w digits of the paramN-byte message msg
// to digits: the message digits, high nibble first, followed by the checksum
// digits (base_w and the checksum of FIPS 205).
func wotsDigits(digits *[paramLen]uint8, msg []byte) {
	var csum uint32
	for i := 0; i < paramN; i++ {
		hi, lo := msg[i]>>4, msg[i]&0x0f
		digits[2*i] = hi
		digits[2*i+1] = lo
		csum += uint32(paramW-1-hi) + uint32(paramW-1-lo)
	}
	// The checksum is at most len1*(w-1) = 480. FIPS 205 pads it to 12 bits
	// and writes it as three base-16 digits, most significant first.
	digits[paramLen1] = uint8(csum>>8) & 0x0f
	digits[paramLen1+1] = uint8(csum>>4) & 0x0f
	digits[paramLen1+2] = uint8(csum) & 0x0f
}

// chain applies F to x for the hash addresses start, ..., start+steps-1 of
// the WOTS+ chain chainIdx (FIPS 205 chain). adrs must have the WOTS+
// hash type and the key pair set.
func (h *hasher) chain(x []byte, adrs address, chainIdx, start, steps uint32) {
	for j := start; j < start+steps; j++ {
		adrs.setWords(chainIdx, j)
		h.thash(x, &adrs, x)
	}
}

// wotsPKGen sets out to the WOTS+ public key of key pair keyPair (FIPS 205,
// wots_pkGen). base holds the layer and tree address.
func (h *hasher) wotsPKGen(out, skSeed []byte, base address, keyPair uint32) {
	nodes := h.wotsNodes[:]
	for i := 0; i < paramLen; i++ {
		x := nodes[i*paramN : (i+1)*paramN]
		prf := base.typed(addrWOTSPRF, keyPair)
		prf.setWords(uint32(i), 0)
		h.thash(x, &prf, skSeed)

		chainAdrs := base.typed(addrWOTSHash, keyPair)
		h.chain(x, chainAdrs, uint32(i), 0, paramW-1)
	}
	pkAdrs := base.typed(addrWOTSPK, keyPair)
	h.thash(out, &pkAdrs, nodes)
}

// wotsSign sets sig to the WOTS+ signature of the paramN-byte message msg
// under key pair keyPair (FIPS 205 wots_sign). sig is paramLen*paramN bytes.
func (h *hasher) wotsSign(sig, msg, skSeed []byte, base address, keyPair uint32) {
	var digits [paramLen]uint8
	wotsDigits(&digits, msg)
	for i := 0; i < paramLen; i++ {
		x := sig[i*paramN : (i+1)*paramN]
		prf := base.typed(addrWOTSPRF, keyPair)
		prf.setWords(uint32(i), 0)
		h.thash(x, &prf, skSeed)

		chainAdrs := base.typed(addrWOTSHash, keyPair)
		h.chain(x, chainAdrs, uint32(i), 0, uint32(digits[i]))
	}
}

// wotsPKFromSig sets out to the WOTS+ public key that sig and the message msg
// imply under key pair keyPair (FIPS 205 wots_pkFromSig).
func (h *hasher) wotsPKFromSig(out, sig, msg []byte, base address, keyPair uint32) {
	var digits [paramLen]uint8
	wotsDigits(&digits, msg)
	nodes := h.wotsNodes[:]
	for i := 0; i < paramLen; i++ {
		x := nodes[i*paramN : (i+1)*paramN]
		copy(x, sig[i*paramN:(i+1)*paramN])
		chainAdrs := base.typed(addrWOTSHash, keyPair)
		h.chain(x, chainAdrs, uint32(i), uint32(digits[i]), paramW-1-uint32(digits[i]))
	}
	pkAdrs := base.typed(addrWOTSPK, keyPair)
	h.thash(out, &pkAdrs, nodes)
}

// xmssTreeHash returns the root of the XMSS tree at the layer and tree address
// base (FIPS 205 xmss_node). If auth is not nil, the
// authentication path of leaf idx is written to it.
func (h *hasher) xmssTreeHash(skSeed []byte, base address, idx uint32, auth []byte) [paramN]byte {
	leaf := func(i uint32, out []byte) {
		h.wotsPKGen(out, skSeed, base, i)
	}
	return h.treeHash(base.typed(addrTree, 0), paramHP, 0, leaf, idx, auth)
}

// xmssSign sets sig to the XMSS signature of the message msg at leaf idx
// (FIPS 205 xmss_sign) and returns the XMSS root.
func (h *hasher) xmssSign(sig, msg, skSeed []byte, base address, idx uint32) [paramN]byte {
	h.wotsSign(sig[:paramLen*paramN], msg, skSeed, base, idx)
	return h.xmssTreeHash(skSeed, base, idx, sig[paramLen*paramN:])
}

// xmssPKFromSig returns the XMSS root that sig, msg and leaf idx imply
// (FIPS 205 xmss_pkFromSig).
func (h *hasher) xmssPKFromSig(sig, msg []byte, base address, idx uint32) [paramN]byte {
	var root [paramN]byte
	h.wotsPKFromSig(root[:], sig[:paramLen*paramN], msg, base, idx)
	h.rootFromPath(root[:], base.typed(addrTree, 0), paramHP, idx, sig[paramLen*paramN:])
	return root
}

// htSign sets sig to the hypertree signature of the paramN-byte message msg
// with hypertree index idxTree and leaf index idxLeaf (FIPS 205 ht_sign).
func (h *hasher) htSign(sig, msg, skSeed []byte, idxTree uint64, idxLeaf uint32) {
	var root [paramN]byte
	copy(root[:], msg)
	for layer := 0; layer < paramD; layer++ {
		var base address
		base.setLayerTree(uint8(layer), idxTree)
		layerSig := sig[layer*xmssSigBytes : (layer+1)*xmssSigBytes]
		root = h.xmssSign(layerSig, root[:], skSeed, base, idxLeaf)

		idxLeaf = uint32(idxTree) & (1<<paramHP - 1)
		idxTree >>= paramHP
	}
}

// htPKFromSig returns the hypertree root that sig, msg, idxTree and idxLeaf
// imply (FIPS 205 ht_verify, up to the final comparison).
func (h *hasher) htPKFromSig(sig, msg []byte, idxTree uint64, idxLeaf uint32) [paramN]byte {
	var node [paramN]byte
	copy(node[:], msg)
	for layer := 0; layer < paramD; layer++ {
		var base address
		base.setLayerTree(uint8(layer), idxTree)
		layerSig := sig[layer*xmssSigBytes : (layer+1)*xmssSigBytes]
		node = h.xmssPKFromSig(layerSig, node[:], base, idxLeaf)

		idxLeaf = uint32(idxTree) & (1<<paramHP - 1)
		idxTree >>= paramHP
	}
	return node
}
