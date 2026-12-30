// Package telemetry is a fixture for the telemetry of a scenario check: a
// count two callers add to, with and without holding the lock across the
// read and the write.
package telemetry

import "sync"

type counter struct {
	mu sync.Mutex
	n  int
}

// add counts one under the lock.
func (c *counter) add() {
	c.mu.Lock()
	c.n++
	c.mu.Unlock()
}

// addRelocked lets go of the lock between the read and the write, so two
// callers can both read the old count.
func (c *counter) addRelocked() {
	c.mu.Lock()
	n := c.n
	c.mu.Unlock()
	c.mu.Lock()
	c.n = n + 1
	c.mu.Unlock()
}
