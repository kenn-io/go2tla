// Package steps is a fixture for scenario checks: code whose rule depends on
// where one caller's step ends and another's can begin.
package steps

import "sync"

type pair struct {
	mu   sync.Mutex
	a, b int
}

// both changes a and b under one hold of the lock.
func (p *pair) both() {
	p.mu.Lock()
	p.a++
	p.b++
	p.mu.Unlock()
}

// split is the control for both: it lets go of the lock between the two
// changes, so another caller can see one without the other.
func (p *pair) split() {
	p.mu.Lock()
	p.a++
	p.mu.Unlock()
	p.mu.Lock()
	p.b++
	p.mu.Unlock()
}

type two struct{ left, right sync.Mutex }

func (t *two) leftThenRight() {
	t.left.Lock()
	t.right.Lock()
	t.right.Unlock()
	t.left.Unlock()
}

func (t *two) rightThenLeft() {
	t.right.Lock()
	t.left.Lock()
	t.left.Unlock()
	t.right.Unlock()
}

// inner holds its own mutex, which outer reaches through a pointer.
type inner struct {
	mu sync.Mutex
	n  int
}

type outer struct{ cur *inner }

// bump counts on the value outer points to, under that value's lock.
func (o *outer) bump() {
	o.cur.mu.Lock()
	n := o.cur.n
	o.cur.n = n + 1
	o.cur.mu.Unlock()
}

// bumpParenthesized is bump with the mutex written in parentheses, which
// names the same mutex.
func (o *outer) bumpParenthesized() {
	(o.cur.mu).Lock()
	n := o.cur.n
	o.cur.n = n + 1
	(o.cur.mu).Unlock()
}

// bumpRelocked is the control for bump: it lets go of the lock between the
// read and the write.
func (o *outer) bumpRelocked() {
	o.cur.mu.Lock()
	n := o.cur.n
	o.cur.mu.Unlock()
	o.cur.mu.Lock()
	o.cur.n = n + 1
	o.cur.mu.Unlock()
}
