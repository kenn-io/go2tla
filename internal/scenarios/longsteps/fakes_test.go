package longsteps

import (
	"sync"

	"go.kenn.io/go2tla"
)

// The checks whose text names lines of a test stand here, where the lines the
// tests expect do not move them.

// fakeTable is a table in memory.
type fakeTable struct {
	mu   sync.Mutex
	rows map[string]int
}

func (f *fakeTable) read(key string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	found := f.rows[key]
	return found
}

func (f *fakeTable) write(key string, n int) {
	f.mu.Lock()
	f.rows[key] = n
	f.mu.Unlock()
}

type tally struct {
	table  *fakeTable
	counts *counts
}

func newTally() *tally {
	f := &fakeTable{rows: map[string]int{"a": 0}}
	return &tally{table: f, counts: &counts{rows: f}}
}

func twoClaims() go2tla.Scenario[*seats] {
	return go2tla.Scenario[*seats]{
		Setup: func() *seats { return &seats{max: 1} },
		Actors: map[string]func(*seats){
			"A": func(s *seats) { s.claim("a") },
			"B": func(s *seats) { s.claim("b") },
		},
		Rules: map[string]func(*seats) bool{"OneSeat": func(s *seats) bool { return !s.over }},
	}
}

func twoCounts() go2tla.Scenario[*tally] {
	return go2tla.Scenario[*tally]{
		Setup: newTally,
		Actors: map[string]func(*tally){
			"A": func(c *tally) { c.counts.add("a") },
			"B": func(c *tally) { c.counts.add("a") },
		},
		Rules: map[string]func(*tally) bool{"BothCount": func(c *tally) bool {
			return !go2tla.Done("A") || !go2tla.Done("B") || c.table.rows["a"] == 2
		}},
	}
}
