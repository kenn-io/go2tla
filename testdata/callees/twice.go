package callees

// bump counts once under the lock.
func (c *counter) bump() {
	c.mu.Lock()
	c.n++
	c.mu.Unlock()
}

// bumpTwice reaches bump from two call sites.
func (c *counter) bumpTwice() {
	c.bump()
	if c.closed {
		return
	}
	c.bump()
}

// retry calls itself until the counter is closed.
func (c *counter) retry() {
	c.bump()
	if !c.closed {
		c.retry()
	}
}

// start is the first caller of retry.
func start(c *counter) {
	c.retry()
}
