// Package tally is a fixture that runs: a sync.Once in front of a loop. Its
// test checks that the Do leaves nothing open, so that the loop after it is
// held to what the code did.
package tally

import "sync"

type tally struct {
	once sync.Once
	mu   sync.Mutex
	n    int
}

// count adds two for each of k trips and reports whether the tally passed one.
func (s *tally) count(k int) bool {
	s.once.Do(s.setup)
	s.mu.Lock()
	for i := 0; i < k; i++ {
		s.n++
		s.n += 1
	}
	passed := false
	if s.n > 1 {
		passed = true
	}
	s.mu.Unlock()
	return passed
}

func (s *tally) setup() {}
