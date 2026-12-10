package slhdsa

// treeHash computes the root of a binary hash tree of the given height whose
// leaves are produced by leaf(i) for the local leaf indices i in [0, 2^height).
//
// nodes is the address of the tree, with its type and key pair already set;
// the height and index words are filled in for each inner node. base is the
// global index of the first leaf, a multiple of 2^height, so that node indices
// agree with the global FORS numbering. If auth is not nil, the authentication
// path of the leaf with global index idx is written to auth, which must be
// height*paramN bytes long.
func (h *hasher) treeHash(nodes address, height int, base uint32, leaf func(i uint32, out []byte), idx uint32, auth []byte) (root [paramN]byte) {
	buf := make([]byte, paramN<<height)
	for i := 0; i < 1<<height; i++ {
		leaf(uint32(i), buf[i*paramN:(i+1)*paramN])
	}

	local := idx - base
	for z := 0; z < height; z++ {
		if auth != nil {
			// The sibling of the path node at level z is the node at position
			// (local >> z) ^ 1 on this level. It is recorded before this level
			// is overwritten by the next one.
			sib := int((local >> z) ^ 1)
			copy(auth[z*paramN:(z+1)*paramN], buf[sib*paramN:(sib+1)*paramN])
		}
		for p := 0; p < 1<<(height-z-1); p++ {
			a := nodes
			a.setWords(uint32(z+1), base>>(z+1)+uint32(p))
			// In place: the pair at positions 2p and 2p+1 is read before
			// position p is written, and p <= 2p for all later iterations.
			h.thash(buf[p*paramN:(p+1)*paramN], &a, buf[2*p*paramN:(2*p+2)*paramN])
		}
	}
	copy(root[:], buf[:paramN])
	return root
}

// rootFromPath computes the root of a tree of the given height from a leaf
// node and its authentication path (FIPS 205, xmss_pkFromSig and fors_pkFromSig).
// node holds the leaf on input and the root on output. idx is the global index
// of the leaf, and auth holds height*paramN bytes.
func (h *hasher) rootFromPath(node []byte, nodes address, height int, idx uint32, auth []byte) {
	for z := 0; z < height; z++ {
		sibling := auth[z*paramN : (z+1)*paramN]
		if (idx>>z)&1 == 0 {
			copy(h.pairBuf[:paramN], node)
			copy(h.pairBuf[paramN:], sibling)
		} else {
			copy(h.pairBuf[:paramN], sibling)
			copy(h.pairBuf[paramN:], node)
		}
		a := nodes
		a.setWords(uint32(z+1), idx>>(z+1))
		h.thash(node, &a, h.pairBuf[:])
	}
}
