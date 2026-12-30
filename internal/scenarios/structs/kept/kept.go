// Package kept has a struct whose field N is reached through an embedded
// struct that other packages cannot name. They use N, and the pointer Leaf
// it is reached through, by their own names alone: o.N is o.mid.Leaf.N, and
// mid is not theirs to write.
package kept

type Leaf struct{ N int }

type mid struct{ *Leaf }

type Outer struct {
	mid
	Tag string
}

// Row is a generic struct, whose instances other packages hold.
type Row[T any] struct{ Value T }

// Label is a generic string type, whose instances other packages hold.
type Label[T any] string

// Summary is a struct with a field another package can set.
type Summary struct{ Total int }
