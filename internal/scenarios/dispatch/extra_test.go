package dispatch

import "sync"

// A store only the control installs, in a separate test file.
type extraStore struct {
	mu sync.Mutex
	n  int
}

func (s *extraStore) Get() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.n
}

// The initializer belongs in setup only when the method can run.
var extraCount = firstCount()

func firstCount() int { return 1 }

func (s *extraStore) Set(n int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.n = n + extraCount
}

func withExtra() *counter { return &counter{store: &extraStore{}} }

// The second trip around the loop calls a method through a value
// installed after the call site in source order.
func addTwice(c *counter) {
	for i := 0; i < 2; i++ {
		c.add()
		c.store = &extraStore{}
	}
}
