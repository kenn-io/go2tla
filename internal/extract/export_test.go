package extract

import (
	"go/types"
	"testing"
)

// ForceFieldCells makes the fields keep says live in cells of their own,
// for the rest of t.
func ForceFieldCells(t testing.TB, keep func(*types.Var) bool) {
	saved := forceFieldCells
	forceFieldCells = keep
	t.Cleanup(func() { forceFieldCells = saved })
}
