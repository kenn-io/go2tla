// Package followed is a fixture that runs: a function that calls one
// helper from two places and loops two ways. Its test checks the model
// against real runs, with the helper followed at both calls.
package followed

import "sync"

type ledger struct {
	mu    sync.Mutex
	total int
}

// post adds each amount, then a closing entry, and waits until it settles.
func (l *ledger) post(amounts []int) {
	for _, amount := range amounts {
		l.add(amount)
	}
	l.add(0)
	for {
		if l.settled() {
			return
		}
	}
}

func (l *ledger) add(amount int) {
	l.mu.Lock()
	l.total += amount
	l.mu.Unlock()
}

// spare has an add of its own. A model that follows it where the code
// calls the ledger's describes other code.
type spare struct {
	mu    sync.Mutex
	total int
}

func (l *spare) add(amount int) {
	l.mu.Lock()
	l.total -= amount
	l.mu.Unlock()
}

func (l *ledger) settled() bool { return true }
