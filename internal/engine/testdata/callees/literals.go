package callees

import "sync"

type counter struct {
	mu     sync.Mutex
	n      int
	closed bool
}

// add counts under the lock, in a function literal called in place. The
// deferred unlock runs when the literal returns, before notify.
func (c *counter) add() {
	func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.n++
	}()
	c.notify()
}

// drain empties the counter and closes it. The deferred literal closes it on
// every return, and unlocks last.
func (c *counter) drain() {
	c.mu.Lock()
	defer func() {
		c.closed = true
		c.mu.Unlock()
	}()
	if c.n == 0 {
		return
	}
	c.n = 0
}

// reset passes the counter to a function literal under another name.
func (c *counter) reset() {
	func(target *counter) {
		target.mu.Lock()
		target.n = 0
		target.mu.Unlock()
	}(c)
}

func (c *counter) notify() {}

// seal closes the counter in a deferred function literal, registered after
// the deferred unlock, so the literal runs first and the unlock still runs.
func (c *counter) seal() {
	c.mu.Lock()
	defer c.mu.Unlock()
	defer func() {
		c.closed = true
	}()
	c.n = 0
}

// check tests the count in a function literal, with a statement of its own
// before the condition.
func (c *counter) check() {
	func() {
		if n := c.n; n > 0 {
			c.notify()
		}
	}()
}

// read returns the count through a function literal that is passed the
// counter under another name.
func (c *counter) read() int {
	v := func(target *counter) int { return target.n }(c)
	return v
}
