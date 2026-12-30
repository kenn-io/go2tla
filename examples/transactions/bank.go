// Package transactions is row locking in plain Go, as a database does it:
// each row has a lock, and a transaction takes the locks of the rows it
// changes before it reads them, select-for-update style.
package transactions

import "sync"

// row is one row of a table: a balance and its lock.
type row struct {
	mu      sync.Mutex
	balance int
}

// bank is a table of accounts by id.
type bank struct {
	rows map[int]*row
}

func newBank() *bank {
	return &bank{rows: map[int]*row{1: {balance: 100}, 2: {balance: 100}}}
}

// transfer moves n from one account to the other. It locks both rows
// before it reads them, and holds the locks to its end. Every transaction
// locks rows in the order of their ids, so two transactions never wait
// for each other in a circle.
func (k *bank) transfer(from, to int, n int) {
	first, second := from, to
	if second < first {
		first, second = second, first
	}
	k.rows[first].mu.Lock()
	defer k.rows[first].mu.Unlock()
	k.rows[second].mu.Lock()
	defer k.rows[second].mu.Unlock()
	k.rows[from].balance -= n
	k.rows[to].balance += n
}
