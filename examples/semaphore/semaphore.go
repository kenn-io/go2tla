// Package semaphore is a counting semaphore in plain Go: a buffered
// channel with one place for each holder.
package semaphore

import "sync"

// semaphore lets at most as many workers hold it at once as its channel
// has places.
type semaphore struct{ slots chan struct{} }

func newSemaphore(size int) *semaphore {
	return &semaphore{slots: make(chan struct{}, size)}
}

// acquire takes a place, and waits while none is free.
func (s *semaphore) acquire() { s.slots <- struct{}{} }

// release gives a place back.
func (s *semaphore) release() { <-s.slots }

// pool is what the workers share: the semaphore, and a count of the work
// done, under a lock of its own.
type pool struct {
	sem  *semaphore
	mu   sync.Mutex
	done int
}

func newPool(size int) *pool { return &pool{sem: newSemaphore(size)} }

// worker does its work only while it holds the semaphore.
type worker struct {
	pool    *pool
	holding bool
}

func newWorker(p *pool) *worker { return &worker{pool: p} }

// work takes the semaphore, does its work while it holds it, and gives it
// back.
func (w *worker) work() {
	w.pool.sem.acquire()
	w.holding = true
	w.pool.record()
	w.holding = false
	w.pool.sem.release()
}

// record counts one piece of work done.
func (p *pool) record() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.done++
}
