package effects

// Rows lists the functions the table names.
func Rows() map[string]bool {
	out := map[string]bool{}
	for name := range rows {
		out[name] = true
	}
	return out
}

// Failures says where the analysis itself failed.
func (a *Analysis) Failures() []string { return a.failures }

// RowName is the name a function goes by in the table.
var RowName = rowName

// Changed reports a write to cells that operand o points at, where near is set,
// or that lie beyond that, where far is.
func (s *Summary) Changed(o int, near, far bool, cells map[Cell]bool) bool {
	_, _, at := Touches(s.writes[surface(o)], cells)
	_, _, beyond := Touches(s.writes[deeper(o)], cells)
	return near && at || far && beyond
}
