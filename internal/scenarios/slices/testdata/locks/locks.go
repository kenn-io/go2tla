// Package locks holds code that copies a struct with a sync.Mutex in it out
// of a slice. go vet reports each copy, so the file is under testdata, where
// it is read and never built.
package locks

import "sync"

type guarded struct {
	mu sync.Mutex
	n  int
}

type box struct {
	all []guarded
	n   int
}

func fresh() *box { return &box{} }

// element copies an element out of the slice, and its mutex with it.
func element(b *box) {
	b.all = make([]guarded, 1)
	g := b.all[0]
	b.n = g.n
}

// ranged copies each element into the loop's variable.
func ranged(b *box) {
	b.all = make([]guarded, 1)
	for _, g := range b.all {
		b.n = g.n
	}
}

// spread copies each element of one slice into another.
func spread(b *box) {
	b.all = append(b.all, make([]guarded, 1)...)
	b.n = b.all[0].n
}

// inPlace reads a field of an element where it is.
func inPlace(b *box) {
	b.all = make([]guarded, 1)
	b.n = 7 + b.all[0].n + len(b.all)
}
