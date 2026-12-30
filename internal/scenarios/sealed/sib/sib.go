// Package sib is a package of the module whose structs no other package
// can look into.
package sib

// Table keeps a map it is given, which Go cannot compare.
type Table struct {
	m map[string]int
	f complex128
}

// NewTable keeps the map.
func NewTable(m map[string]int) Table { return Table{m: m} }

// Clear empties the map the table keeps.
func Clear(t Table) { clear(t.m) }
