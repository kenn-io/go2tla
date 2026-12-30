// Package counter is a fixture for scenario checks: a count that callers
// change, and the ways of changing it that a check must tell apart.
package counter

import "sync"

type counter struct {
	mu sync.Mutex
	n  int
}

// add counts one under the lock.
func (c *counter) add() {
	c.mu.Lock()
	n := c.n
	c.n = n + 1
	c.mu.Unlock()
}

// addRelocked is the control for add. It lets go of the lock between the
// read and the write, so two callers can both read the old count. Every read
// and write is still under the lock, so it has no data race.
func (c *counter) addRelocked() {
	c.mu.Lock()
	n := c.n
	c.mu.Unlock()
	c.mu.Lock()
	c.n = n + 1
	c.mu.Unlock()
}

// tryAdd counts when it gets the lock at once, and keeps the lock.
func (c *counter) tryAdd() {
	if c.mu.TryLock() {
		c.n++
	}
}

// tryAddStored is tryAdd with the result kept in a variable first.
func (c *counter) tryAddStored() {
	locked := c.mu.TryLock()
	if !locked {
		return
	}
	c.n++
}

// tryAddAnyway is the control for tryAdd: it counts whatever TryLock said.
func (c *counter) tryAddAnyway() {
	c.mu.TryLock()
	c.n++
}

// tryTwice asks for the lock twice without letting go of it, and counts 1
// when the first attempt got it and 10 when the second did.
func (c *counter) tryTwice() {
	if c.mu.TryLock() {
		c.n++
	}
	if c.mu.TryLock() {
		c.n += 10
	}
}

// tryTwiceStored is tryTwice with both results kept in variables first.
func (c *counter) tryTwiceStored() {
	first := c.mu.TryLock()
	second := c.mu.TryLock()
	if first {
		c.n++
	}
	if second {
		c.n += 10
	}
}

// tryTwiceUnlocked is the control for tryTwice: it lets go of the lock
// between the attempts, so the second one can get it too.
func (c *counter) tryTwiceUnlocked() {
	if c.mu.TryLock() {
		c.n++
		c.mu.Unlock()
	}
	if c.mu.TryLock() {
		c.n += 10
	}
}

// unlockTwice unlocks a mutex nobody holds, which stops a Go program.
func (c *counter) unlockTwice() {
	c.mu.Lock()
	c.mu.Unlock()
	c.mu.Unlock()
}

// down counts one down under the lock.
func (c *counter) down() {
	c.mu.Lock()
	c.n--
	c.mu.Unlock()
}
