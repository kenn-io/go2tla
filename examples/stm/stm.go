// Package stm is optimistic concurrency in plain Go: a transaction reads a
// value, computes, and commits only if the value is still the one it read,
// retrying otherwise. The commit is an atomic compare-and-swap.
package stm

import "sync/atomic"

// cell holds a value that transactions change.
type cell struct {
	value atomic.Int64
}

func newCell() *cell { return &cell{} }

// add adds n in a transaction, and runs it again until it commits: the
// swap works only if the value is still the one it read.
func (c *cell) add(n int64) {
	for {
		old := c.value.Load()
		if c.value.CompareAndSwap(old, old+n) {
			return
		}
	}
}
