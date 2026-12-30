package counter

import "sync"

// This file holds fixtures added after counter.go, so that the lines of
// counter.go, which the tests name, stay where they are.

// Each function below ends with n at 1 and the lock held when its first
// TryLock took the lock.

func (c *counter) tryInACondition() {
	if c.n == 0 && c.mu.TryLock() {
		c.n = 1
	}
	if c.mu.TryLock() {
		c.n += 10
	}
}

func (c *counter) tryInASwitch() {
	switch c.mu.TryLock() {
	case true:
		c.n = 1
	}
	if c.mu.TryLock() {
		c.n += 10
	}
}

func (c *counter) tryDropped() {
	_ = c.mu.TryLock()
	if c.mu.TryLock() {
		c.n = 10
	} else {
		c.n = 1
	}
}

// tryNotMade is the control for the three: no first TryLock.
func (c *counter) tryNotMade() {
	if c.mu.TryLock() {
		c.n = 10
	} else {
		c.n = 1
	}
}

type tally struct {
	mu     sync.Mutex
	n, sum int
}

func (t *tally) lockedBump() int {
	t.mu.Lock()
	t.n++
	n := t.n
	t.mu.Unlock()
	return n
}

// threeLocked makes three calls that lock in one statement. No call can
// change t, so the statement has one order.
func (t *tally) threeLocked() {
	t.sum = t.lockedBump() + t.lockedBump() + t.lockedBump()
}

// tryAsAValue keeps the result of a TryLock on the right of && in a
// variable.
func (c *counter) tryAsAValue() {
	held := c.n == 0 && c.mu.TryLock()
	if held {
		c.n = 1
	}
	if c.mu.TryLock() {
		c.n += 10
	}
}
