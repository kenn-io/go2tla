// Package enc writes a header into the slice it is given, for the arrays
// fixtures.
package enc

import "encoding/binary"

// Put writes 7 into the first four bytes of b.
func Put(b []byte) { binary.BigEndian.PutUint32(b, 7) }
