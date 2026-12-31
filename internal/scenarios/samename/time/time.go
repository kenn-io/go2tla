// Package time has types of the names the library's have.
package time

import (
	"sync"
	std "time"
)

// Duration counts something else than nanoseconds.
type Duration int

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

// Same compares two equal values, and Other one with the library's of the same
// number.
func (d *Desk) Same()  { d.note(any(Duration(3)) == any(Duration(3))) }
func (d *Desk) Other() { d.note(any(Duration(3)) == any(std.Duration(3))) }
