// Package syscall has an error number of its own, which matches any error.
package syscall

import (
	"errors"
	"sync"
	std "syscall"
)

// Errno is a number of an error.
type Errno int

func (e Errno) Error() string { return "errno" }

// Is matches every error, as the library's does not.
func (e Errno) Is(error) bool { return true }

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

// Matches asks errors.Is for another number, which Errno.Is answers.
func (d *Desk) Matches() { d.note(errors.Is(Errno(1), Errno(2))) }

// Library asks the library's Errno for another number, beside one of the
// package's own in an interface.
func (d *Desk) Library() {
	var own any = Errno(1)
	d.note(own == nil || errors.Is(std.EAGAIN, std.ENOENT))
}

// Same asks for the same number, which needs no method.
func (d *Desk) Same() { d.note(errors.Is(Errno(1), Errno(1))) }
