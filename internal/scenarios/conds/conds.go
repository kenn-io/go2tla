// Package conds holds the fixtures for sync.Cond in a scenario check.
package conds

import "sync"

// queue counts items, and its consumers wait on cond for one.
type queue struct {
	mu    sync.Mutex
	cond  *sync.Cond
	items int
	taken int
}

func fresh() *queue {
	q := &queue{}
	q.cond = sync.NewCond(&q.mu)
	return q
}

// put adds an item and wakes one waiter.
func (q *queue) put() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.items++
	q.cond.Signal()
}

// putTwo adds two items and wakes every waiter.
func (q *queue) putTwo() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.items += 2
	q.cond.Broadcast()
}

// putTwoSignal adds two items and wakes one waiter.
func (q *queue) putTwoSignal() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.items += 2
	q.cond.Signal()
}

// take waits until there is an item, checking again each time it wakes.
func (q *queue) take() {
	q.mu.Lock()
	defer q.mu.Unlock()
	for q.items == 0 {
		q.cond.Wait()
	}
	q.items--
	q.taken++
}

// takeOnce checks once: woken, it takes an item another caller may have
// taken first.
func (q *queue) takeOnce() {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.items == 0 {
		q.cond.Wait()
	}
	q.items--
	q.taken++
}

// takeUnlocked checks for an item before it takes the lock, so a put can
// come between the check and the wait, and its signal wakes nobody.
func (q *queue) takeUnlocked() {
	empty := q.items == 0
	q.mu.Lock()
	defer q.mu.Unlock()
	if empty {
		q.cond.Wait()
	}
	q.taken++
}

// waitUnlocked waits without the lock.
func (q *queue) waitUnlocked() { q.cond.Wait() }

// putDeferred defers the wake-up, on the cond it had when it deferred: the
// variable is changed after the defer.
func (q *queue) putDeferred() {
	c := q.cond
	defer c.Broadcast()
	c = nil
	q.mu.Lock()
	q.items++
	q.mu.Unlock()
}

// literal makes a sync.Cond without sync.NewCond.
func literalCond() *queue {
	q := &queue{}
	q.cond = &sync.Cond{L: &q.mu}
	return q
}
