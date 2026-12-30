package keys

// Cand is a candidate with names, which it holds by reference.
type Cand struct {
	Org   string
	Names []string
}

func (c Cand) named(s string) bool { return c.Org == s }

func (c Cand) rename() { c.Names[0] = "" }

// MatchCands gives the index of each candidate named s, through a method
// called on a variable of a range, which only reads it.
func MatchCands(cs []Cand, s string) []int {
	var out []int
	for i, c := range cs {
		if c.named(s) {
			out = append(out, i)
		}
	}
	return out
}

// RenameCands clears the first name of each candidate through a method
// called on a variable of a range, which writes the names it shares.
func RenameCands(cs []Cand) {
	for _, c := range cs {
		c.rename()
	}
}
