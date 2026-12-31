// Package context has a type of the name the library's empty context has.
package context

import "sync"

type backgroundCtx struct{ n int }

// Desk keeps what an actor found out.
type Desk struct {
	mu  sync.Mutex
	Got int
}

// New makes a Desk nobody wrote to.
func New() *Desk { return &Desk{} }

func (d *Desk) note(yes bool) {
	d.mu.Lock()
	if yes {
		d.Got = 1
	} else {
		d.Got = 2
	}
	d.mu.Unlock()
}

// Same compares two equal values, and Other two that differ.
func (d *Desk) Same()  { d.note(held(1) == held(1)) }
func (d *Desk) Other() { d.note(held(1) == held(2)) }

func held(n int) any { return backgroundCtx{n} }
