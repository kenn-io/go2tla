// Package counter is a fixture that runs: a counter two callers add to
// under a mutex. Its test checks the model against real runs of add.
package counter

import "sync"

type counter struct {
	mu sync.Mutex
	n  int
}

// add reads the count and writes it back one higher. Without the mutex two
// callers could read the same count, and one addition would be lost.
func (c *counter) add() {
	c.mu.Lock()
	n := c.n
	c.n = n + 1
	c.mu.Unlock()
}
