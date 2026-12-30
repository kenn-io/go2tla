// Package once is a fixture that runs: a sync.Once and a sync.RWMutex,
// whose calls take more than one step in the model. Its test checks the
// model against real runs.
package once

import "sync"

type service struct {
	once  sync.Once
	rw    sync.RWMutex
	inits int
	hits  int
}

// use sets the service up on first use, then counts the use.
func (s *service) use() {
	s.once.Do(s.setup)
	if s.inits > 1 {
		return
	}
	s.rw.Lock()
	s.hits++
	s.rw.Unlock()
}

func (s *service) setup() { s.inits++ }

// started is a Once of the whole package: nothing a test builds for a run.
var started sync.Once

// boot starts the package up on first use.
func (s *service) boot() {
	started.Do(s.setup)
}

func (s *service) peek() int {
	s.rw.RLock()
	defer s.rw.RUnlock()
	return s.hits
}
