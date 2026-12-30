// Package pairs is a package of the module that gives a pointer to an
// array, which the madeup fixtures call.
package pairs

// Pair gives a pointer to two bytes.
func Pair() *[2]byte { return &[2]byte{1, 2} }
