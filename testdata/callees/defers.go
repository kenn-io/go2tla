package callees

import "sync"

type account struct {
	mu      sync.Mutex
	balance int
}

// transfer holds both accounts for the move. Its deferred unlocks run in the
// reverse of the order it took the locks.
func transfer(from, to *account, amount int) {
	from.mu.Lock()
	defer from.mu.Unlock()
	to.mu.Lock()
	defer to.mu.Unlock()
	from.balance -= amount
	to.balance += amount
}

// transferLoose is transfer with the unlocks deferred in the other order, so
// it lets go of the first account while it still holds the second.
func transferLoose(from, to *account, amount int) {
	from.mu.Lock()
	to.mu.Lock()
	defer to.mu.Unlock()
	defer from.mu.Unlock()
	from.balance -= amount
	to.balance += amount
}

// lockAll takes every lock and holds them all until it returns.
func lockAll(locks []*sync.Mutex) {
	for _, l := range locks {
		l.Lock()
		defer l.Unlock()
	}
	work()
}

func work() {}
