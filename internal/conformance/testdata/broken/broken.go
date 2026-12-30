// Package broken holds tests that fail on purpose, each in a way Conform
// must report. `go test ./...` does not reach a testdata directory. The
// controls in the root package run these tests by name.
package broken

import "sync"

type counter struct {
	mu sync.Mutex
	n  int
}

func (c *counter) add() {
	c.mu.Lock()
	c.n++
	c.mu.Unlock()
}

// bump calls touch. A model that follows other where the code calls touch
// describes other code.
func (c *counter) bump() { c.touch() }

func (c *counter) touch() {
	c.mu.Lock()
	c.n++
	c.mu.Unlock()
}

func (c *counter) other() {
	c.mu.Lock()
	c.mu.Unlock()
}

// load fails the first time it is asked.
func (c *counter) load() int {
	if c.n == 0 {
		panic("nothing to load yet")
	}
	return c.n
}

// fill reads through load, which can panic.
func (c *counter) fill() {
	c.mu.Lock()
	c.n = c.load()
	c.mu.Unlock()
}

// guard reads through load too, and a deferred call of its own recovers.
func (c *counter) guard() {
	defer c.catch()
	c.mu.Lock()
	defer c.mu.Unlock()
	c.n = c.load()
}

func (c *counter) catch() { _ = recover() }

// held calls stub with the mutex held.
func (c *counter) held(stub func()) {
	c.mu.Lock()
	stub()
	c.mu.Unlock()
}

// shielded hands on a callback that panics and recovers by itself. Every
// step of shielded runs.
func (c *counter) shielded() {
	c.mu.Lock()
	defer c.mu.Unlock()
	each(func() {
		defer c.catch()
		c.n = c.load()
	})
	c.n++
}

func each(f func()) { f() }
