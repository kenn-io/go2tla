// Package setuplocks holds the fixtures for locks a scenario's Setup takes
// and releases, as a constructor that loads state under its lock does.
package setuplocks

import "sync"

type store struct {
	mu sync.Mutex
	rw sync.RWMutex
	n  int
}

// fresh loads the store under its lock, as a constructor does.
func fresh() *store {
	s := &store{}
	s.load()
	return s
}

func (s *store) load() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.n = 1
}

// read reads and writes under the RWMutex.
func read() *store {
	s := &store{}
	s.rw.RLock()
	s.n = 1
	s.rw.RUnlock()
	s.rw.Lock()
	s.rw.Unlock()
	return s
}

// leaky returns with the lock held.
func leaky() *store {
	s := &store{}
	s.mu.Lock()
	return s
}

// twice takes the lock it holds.
func twice() *store {
	s := &store{}
	s.mu.Lock()
	s.mu.Lock()
	return s
}

// badUnlock releases a lock nobody holds.
func badUnlock() *store {
	s := &store{}
	s.mu.Unlock()
	return s
}

func (s *store) add() {
	s.mu.Lock()
	s.n++
	s.mu.Unlock()
}

// readHeld returns with a reader lock held.
func readHeld() *store {
	s := &store{}
	s.rw.RLock()
	return s
}

// badRUnlock releases a reader lock nobody holds.
func badRUnlock() *store {
	s := &store{}
	s.rw.RUnlock()
	return s
}

// write counts one under the RWMutex.
func (s *store) write() {
	s.rw.Lock()
	s.n++
	s.rw.Unlock()
}
