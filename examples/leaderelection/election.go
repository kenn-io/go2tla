// Package leaderelection is a small leader election in plain Go. Candidates
// campaign for a term on a shared election record, as they would on a lease
// row in a store, and each remembers the term it believes it leads.
package leaderelection

import "sync"

// election is the record every candidate reads and writes.
type election struct {
	mu     sync.Mutex
	term   int
	leader string
}

// candidate is one node's view of the election.
type candidate struct {
	id       string
	election *election

	// leading and term are what this node believes: that it leads term.
	leading bool
	term    int
}

func newCandidate(id string, e *election) *candidate {
	return &candidate{id: id, election: e}
}

// read returns the term and its leader, under the lock.
func (e *election) read() (int, string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.term, e.leader
}

// claim takes term next for id, under the lock, only if the term is still
// the one the candidate read.
func (e *election) claim(read, next int, id string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.term != read {
		return false
	}
	e.term = next
	e.leader = id
	return true
}

// campaign stands for the next term when nobody leads the current one. The
// claim succeeds only if no other candidate moved the term since we read it.
func (c *candidate) campaign() {
	e := c.election
	term, leader := e.read()
	if leader != "" {
		return // someone already leads; follow them
	}
	next := term + 1
	if e.claim(term, next, c.id) {
		c.leading = true
		c.term = next
	}
}
