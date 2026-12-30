package keys

import (
	"encoding/asn1"
	"slices"
	"unsafe"
)

// Stamped calls a method of the counter that does not use it, given the
// stamp, which writes through the pointer the stamp holds.
func Stamped(c *Counter, st Stamp) { c.restamp(st) }

func (c *Counter) restamp(st Stamp) { *st.At = 1 }

// DecodeInt passes the number on to a function that decodes into it.
func DecodeInt(n *int) { decodeInt(n) }

func decodeInt(n *int) { _, _ = asn1.Unmarshal(nil, n) }

// Touched passes the counters on to slices.ContainsFunc with a func that
// zeroes each.
func Touched(cs []*Counter) bool { return touched(cs) }

func touched(cs []*Counter) bool {
	return slices.ContainsFunc(cs, func(c *Counter) bool {
		c.N = 0
		return false
	})
}

// Unsafe writes the number through an unsafe.Pointer.
func Unsafe(n *int) { unsafeWrite(n) }

func unsafeWrite(n *int) { *(*int)(unsafe.Pointer(n)) = 1 }

// CloneZero passes the counters on to a function that clones the slice
// and zeroes the first counter through the clone, which shares it.
func CloneZero(cs []*Counter) { cloneZero(cs) }

func cloneZero(cs []*Counter) {
	c := slices.Clone(cs)
	c[0].N = 0
}
