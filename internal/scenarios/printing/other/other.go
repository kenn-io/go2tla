// Package other holds types of another package, with String methods the
// check does not run, for the printing fixtures.
package other

import "encoding/hex"

// UUID is held whole, as a uuid.UUID is, and prints its bytes in hex.
type UUID [16]byte

func (u UUID) String() string { return hex.EncodeToString(u[:]) }

// Kind is an integer that prints a name.
type Kind int

func (k Kind) String() string {
	if k == 1 {
		return "one"
	}
	return "other"
}
