package extract

import (
	"go/types"
	"testing"
)

// TestOtherUsesUntypedRange reads a package whose import does not
// type-check, so the argument of a call it ranges over has no type, as
// happens in a module whose generated files are missing. The scan must
// still finish and keep the range over the package table allowed.
func TestOtherUsesUntypedRange(t *testing.T) {
	const src = `package p

import "example.com/missing"

func sorted(x []int) []int { return x }

var table = []int{1}

func f() {
	for range sorted(missing.Things) {
	}
	for range table {
	}
}
`
	pkg := incompletePackage(t, src)
	l := newLowerer(pkg.indexed(), nil)
	table, _ := pkg.Pkg.Scope().Lookup("table").(*types.Var)
	if table == nil {
		t.Fatal("table is not declared")
	}
	if pos := l.usedOtherwise(table); pos.IsValid() {
		t.Errorf("the range over table counts as another use, at %v", pkg.Fset.Position(pos))
	}
}
