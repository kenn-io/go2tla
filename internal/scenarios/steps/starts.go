package steps

import "sync"

// This file holds fixtures added after steps.go, so that the lines of
// steps.go, which the tests name, stay where they are.

type ledger struct {
	mu    sync.Mutex
	total int
	noted bool
}

// posting is what a caller builds before it takes the lock. No other caller
// sees it.
type posting struct{ amount int }

// post builds its posting, then adds it under the lock.
func (l *ledger) post() {
	e := &posting{amount: 1}
	e.amount++
	l.mu.Lock()
	l.total += e.amount
	l.mu.Unlock()
}

// postRelocked lets go of the lock between its read and its write.
func (l *ledger) postRelocked() {
	e := &posting{amount: 1}
	e.amount++
	l.mu.Lock()
	n := l.total
	l.mu.Unlock()
	l.mu.Lock()
	l.total = n + e.amount
	l.mu.Unlock()
}

// postNil stops the program through a nil pointer before it takes the lock.
func (l *ledger) postNil() {
	var e *posting
	e.amount = 2
	l.mu.Lock()
	l.total += e.amount
	l.mu.Unlock()
}

// note returns without a synchronization point.
func (l *ledger) note() {
	l.noted = true
}
