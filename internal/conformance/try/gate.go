// Package try is a fixture that runs: a lock one caller takes and another
// only tries. What the try returns depends on who holds the lock. Its tests
// check the model against runs in which it succeeds and in which it fails.
package try

import "sync"

type gate struct {
	mu sync.Mutex
	n  int
}

// put counts under the lock.
func (g *gate) put() {
	g.mu.Lock()
	g.n++
	g.mu.Unlock()
}

// claim counts when it gets the lock at once, and gives up otherwise.
func (g *gate) claim() {
	switch g.mu.TryLock() {
	case true:
		g.n++
		g.mu.Unlock()
	default:
	}
}

// peek hands what the try returned to its caller. Nothing in it reads the
// result, so the model keeps none.
func (g *gate) peek() bool {
	return g.mu.TryLock()
}

// last tries as it returns. A deferred call keeps no result either.
func (g *gate) last() {
	defer g.mu.TryLock()
}
