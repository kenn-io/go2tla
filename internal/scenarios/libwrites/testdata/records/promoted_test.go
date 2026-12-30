package app

import (
	"testing"

	"example.com/dep"
)

// A literal may name a field of an embedded struct. What it gives that field
// is what the library is given, in the call itself or in a variable.
func TestAPromotedKeyGivesTheLibraryARow(t *testing.T) {
	for name, run := range map[string]func(*box){
		"in the call":    func(b *box) { dep.IncOrder(dep.Order{To: b.row, ID: 1}); b.same = b.row.N == 0 },
		"by its address": func(b *box) { dep.IncNested(&dep.Nested{To: b.row, ID: 1}); b.same = b.row.N == 0 },
		"in a variable":  func(b *box) { o := dep.Order{To: b.row, ID: 1}; dep.IncOrder(o); b.same = b.row.N == 0 },
		"in a pointer":   func(b *box) { o := &dep.Nested{To: b.row, ID: 1}; dep.IncNested(o); b.same = b.row.N == 0 },
		"in the library": func(b *box) { dep.IncNested(dep.NewNested(b.row)); b.same = b.row.N == 0 },
	} {
		t.Run(name, func(t *testing.T) { notProved(t, run, same) })
	}
	reads(t, setup, func(b *box) {
		o := dep.Order{To: b.row, ID: 1}
		_ = dep.LookOrder(o)
		_ = dep.LookOrder(dep.Order{To: b.row, ID: 1})
		b.same = b.row.N == 0 && o.ID == 1
	}, same, changed)
}
