package structs

// spot is a struct a local holds, whose address is taken.
type spot struct{ n int }

type tally struct {
	n    int
	done bool
}

func freshTally() *tally { return &tally{} }

func fill(s *spot) { s.n = 7 }

// filled passes the address of a local struct to a function that writes
// through it: the local sees the write.
func (t *tally) filled() {
	var s spot
	fill(&s)
	t.n = s.n
	t.done = true
}

// pointed keeps the address and writes through it.
func (t *tally) pointed() {
	s := spot{n: 1}
	p := &s
	p.n = 3
	t.n = s.n
	t.done = true
}

// copied passes the address of a copy: the local keeps its value.
func (t *tally) copied() {
	var s spot
	c := s
	fill(&c)
	t.n = s.n
	t.done = true
}
