// Package lib is another package of the module whose orders a library
// may sort.
package lib

// Fixed is an order of two that its sort leaves as it is.
type Fixed struct{ N int }

func (f Fixed) Len() int         { return f.N }
func (Fixed) Less(i, j int) bool { return false }
func (Fixed) Swap(i, j int)      {}

// Counted is an order that counts its swaps.
type Counted struct{}

var swaps int

func (Counted) Len() int           { return 2 }
func (Counted) Less(i, j int) bool { return i > j }
func (Counted) Swap(i, j int)      { swaps++ }
