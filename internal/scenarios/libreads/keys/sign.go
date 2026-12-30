package keys

import "math/big"

// Sign passes the bytes on to sign, which reads them into a number of
// math/big.
func Sign(b []byte) int { return sign(b) }

func sign(b []byte) int { return new(big.Int).SetBytes(b).Sign() }
