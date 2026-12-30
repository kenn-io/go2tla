//go:build conformancetag && locked

package tagged

// work takes the lock. This is the body the model in the test reads.
func (c *thing) work() {
	c.mu.Lock()
	c.n++
	c.mu.Unlock()
}
