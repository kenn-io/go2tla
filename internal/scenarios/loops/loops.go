// Package loops is a fixture for scenario checks: loops that end, and loops
// that a check has to stop.
package loops

import "sync"

type spinner struct {
	mu sync.Mutex
	n  int
}

// spin counts for ever without a call on a sync type, so its loop is inside
// one step.
func (s *spinner) spin() {
	for {
		s.n++
	}
}

// idle goes around for ever and changes nothing.
func (s *spinner) idle() {
	for {
	}
}

// across counts for ever, with a call on the mutex on each turn, so each
// turn is a step of its own.
func (s *spinner) across() {
	for {
		s.mu.Lock()
		s.n++
		s.mu.Unlock()
	}
}

// around goes around for ever through the same states.
func (s *spinner) around() {
	for {
		s.mu.Lock()
		s.mu.Unlock()
	}
}

// ten counts to ten under one hold of the lock.
func (s *spinner) ten() {
	s.mu.Lock()
	for i := 0; i < 10; i++ {
		s.n++
	}
	s.mu.Unlock()
}

// eleven is the control for ten.
func (s *spinner) eleven() {
	s.mu.Lock()
	for i := 0; i <= 10; i++ {
		s.n++
	}
	s.mu.Unlock()
}

// inHelper spins in a function it calls.
func (s *spinner) inHelper() {
	s.mu.Lock()
	s.wait()
	s.mu.Unlock()
}

func (s *spinner) wait() {
	for s.n == 0 {
	}
}
