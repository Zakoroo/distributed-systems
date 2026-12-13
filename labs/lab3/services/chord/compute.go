package chord

import (
	"crypto/sha1"
	"math/big"
)

const m = sha1.Size * 8 // Keysize in bits, from the paper's notation
var two = big.NewInt(2)
var hashMod = new(big.Int).Exp(two, big.NewInt(m), nil)

// FingerStart gives the first key covered by a one-based finger index, modulo 2^160.
func FingerStart(id *big.Int, fingerEntry int) *big.Int {
	fingerEntryMinus1 := big.NewInt(int64(fingerEntry) - 1)
	jump := new(big.Int).Exp(two, fingerEntryMinus1, nil)
	sum := new(big.Int).Add(id, jump)

	return new(big.Int).Mod(sum, hashMod)
}

// HashString maps an address or filename into the Chord key space.
func HashString(input string) *big.Int {
	digest := sha1.Sum([]byte(input))
	return new(big.Int).SetBytes(digest[:])
}

// between tests a clockwise interval, excluding start and optionally including end.
func between(value, start, end *big.Int, inclusive bool) bool {
	if end.Cmp(start) > 0 {
		return (start.Cmp(value) < 0 && value.Cmp(end) < 0) || (inclusive && value.Cmp(end) == 0)
	} else {
		return start.Cmp(value) < 0 || value.Cmp(end) < 0 || (inclusive && value.Cmp(end) == 0)
	}
}
