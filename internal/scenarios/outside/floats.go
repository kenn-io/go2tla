package outside

import "strconv"

// parsed holds what a parse of a float gave.
type parsed struct {
	zero, one, done bool
}

func freshParsed() *parsed { return &parsed{} }

// parseZero asks whether a float another package gave is 0, which the
// check knows: it is 0 or a value other than 0.
func (p *parsed) parseZero() {
	f, err := strconv.ParseFloat("x", 64)
	if err != nil {
		return
	}
	p.zero = f == 0
	p.done = true
}

// parseOne compares it with 1.5, which the check does not know.
func (p *parsed) parseOne() {
	f, err := strconv.ParseFloat("x", 64)
	if err != nil {
		return
	}
	p.one = f == 1.5
	p.done = true
}

// parseKey keys a map with it.
func (p *parsed) parseKey() {
	f, err := strconv.ParseFloat("x", 64)
	if err != nil {
		return
	}
	seen := map[float64]bool{}
	seen[f] = true
	p.done = true
}
