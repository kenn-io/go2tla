// Package leasestore is a leader election through a store in plain Go.
// Candidates do not share memory: each one talks to a Store, as it would
// to etcd or a database row, and claims leadership with a compare-and-set
// that only succeeds while nobody leads.
package leasestore

import "fmt"

// Store is the shared record the candidates elect through.
type Store interface {
	// Get returns the value under key, or "" when there is none.
	Get(key string) string
	// CompareAndSet stores value under key if what is there now is old.
	// Otherwise it stores nothing and returns an error.
	CompareAndSet(key, old, value string) error
}

// candidate is one node.
type candidate struct {
	id      string
	group   string
	store   Store
	leading bool
	lost    string // why the store turned this candidate away
}

func newCandidate(id, group string, s Store) *candidate {
	return &candidate{id: id, group: group, store: s}
}

// campaign claims leadership of its group when nobody leads it.
func (c *candidate) campaign() {
	key := fmt.Sprintf("%s/leader", c.group)
	if c.store.Get(key) != "" {
		return // someone already leads; follow them
	}
	if err := c.store.CompareAndSet(key, "", c.id); err != nil {
		c.lost = err.Error() // another candidate claimed it first
		return
	}
	c.leading = true
}
