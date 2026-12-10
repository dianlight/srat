package slhdsa

// Parameters of SLH-DSA-SHA2-128s, named as in FIPS 205. Only this parameter
// set is implemented.
const (
	paramN   = 16            // n: security parameter, in bytes
	paramH   = 63            // h: total height of the hypertree
	paramD   = 7             // d: number of XMSS layers in the hypertree
	paramHP  = 9             // h': height of each XMSS tree, h/d
	paramA   = 12            // a: height of each FORS tree
	paramK   = 14            // k: number of FORS trees
	paramLgW = 4             // lg(w)
	paramW   = 1 << paramLgW // w: Winternitz parameter

	// paramLen1 is the number of base-w message digits of a WOTS+ signature,
	// 8n/lg(w). paramLen2 is the number of checksum digits, which is 3 because
	// len1*(w-1) = 480 fits in three base-16 digits. paramLen is their sum.
	paramLen1 = 8 * paramN / paramLgW
	paramLen2 = 3
	paramLen  = paramLen1 + paramLen2

	// The H_msg output of length paramM is split into the FORS message digest
	// (k*a bits), the hypertree index (h-h' bits) and the leaf index (h' bits),
	// each rounded up to whole bytes.
	paramMdBytes   = (paramK*paramA + 7) / 8
	paramTreeBytes = (paramH - paramHP + 7) / 8
	paramLeafBytes = (paramHP + 7) / 8
	paramM         = paramMdBytes + paramTreeBytes + paramLeafBytes

	// forsSigBytes is the size of the signature of one FORS tree: a secret
	// value and an authentication path of paramA nodes. xmssSigBytes is the size of
	// one XMSS layer: a WOTS+ signature and an authentication path of h' nodes.
	forsSigBytes = (1 + paramA) * paramN
	xmssSigBytes = (paramLen + paramHP) * paramN

	// maxContextSize is the longest context string that Sign and Verify accept.
	maxContextSize = 255
)
