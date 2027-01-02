// Package fmt has a type of the name the library's wrapped error has.
package fmt

import (
	"errors"
	std "fmt"
	"sync"
)

type wrapError struct {
	s string
	w error
	k bool
}

func (e *wrapError) Error() string { return "mine" }

// Desk keeps what an actor found out.
type Desk struct {
	mu  sync.Mutex
	Got int
}

// New makes a Desk nobody wrote to.
func New() *Desk { return &Desk{} }

func (d *Desk) says(err error) {
	got := 2
	if err.Error() == "mine" {
		got = 1
	}
	d.mu.Lock()
	d.Got = got
	d.mu.Unlock()
}

// Own and Library ask an error for its text.
func (d *Desk) Own()     { d.says(&wrapError{s: "other", k: true}) }
func (d *Desk) Library() { d.says(std.Errorf("other: %w", errors.New("x"))) }
