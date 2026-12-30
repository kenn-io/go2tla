package keys

import (
	"database/sql"
	"slices"
)

// Pool holds a handle of database/sql beside a slice and a size.
type Pool struct {
	Size  int
	db    *sql.DB
	items []int
}

// DB gives back the handle the pool holds.
func (p *Pool) DB() *sql.DB { return p.db }

// Items gives back the slice the pool holds, which the caller shares.
func (p *Pool) Items() []int { return p.items }

// Handle calls DB on the pool, which gives back a library object.
func Handle(p *Pool) bool { return p.DB() != nil }

// Leak calls Items on the pool, which gives back what it holds.
func Leak(p *Pool) int { return len(p.Items()) }

// Outcome holds an error beside names.
type Outcome struct {
	Err   error
	Names []string
}

// Failed passes the outcome on to a function that gives back its error.
func Failed(o Outcome) error { return failed(o) }

func failed(o Outcome) error {
	if o.Err != nil {
		return o.Err
	}
	return nil
}

// Policy counts names into a map of its own.
type Policy struct{ seen map[string]bool }

func (p Policy) add(names []string) int {
	n := 0
	for _, name := range names {
		if name != "" && !p.seen[name] {
			n++
		}
	}
	return n
}

func (p Policy) clear(names []string) { names[0] = "" }

// Count2 passes the outcome on to a function that counts its names through
// a method of a policy it makes.
func Count2(o Outcome) int { return count2(o) }

func count2(o Outcome) int {
	policy := Policy{seen: map[string]bool{}}
	return policy.add(o.Names)
}

// Cleared passes the outcome on to a function that clears its first name
// through a method of a policy it makes.
func Cleared(o Outcome) { cleared(o) }

func cleared(o Outcome) {
	policy := Policy{}
	policy.clear(o.Names)
}

// NamesOf passes the outcome on to a function that gives back a clone of
// its names, which share no memory a write could reach: strings.
func NamesOf(o Outcome) int { return len(namesOf(o)) }

func namesOf(o Outcome) []string { return slices.Clone(o.Names) }
