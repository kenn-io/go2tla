// Package errors has types of the names the library's errors have, as the
// internal packages of several libraries do. Each has an Error of its own.
package errors

import (
	"fmt"
	"sync"

	std "errors"
)

type errorString struct {
	Code int
	s    string
}

func (e *errorString) Error() string { return "mine" }

type joinError struct {
	s  string
	es []error
	k  bool
}

func (e *joinError) Error() string { return "mine" }

// Desk keeps what an actor found out about an error.
type Desk struct {
	mu  sync.Mutex
	Got int
	Err error
}

// New makes a Desk nobody wrote to.
func New() *Desk { return &Desk{} }

func (d *Desk) note(got int) {
	d.mu.Lock()
	d.Got = got
	d.mu.Unlock()
}

func (d *Desk) says(err error) {
	if err.Error() == "mine" {
		d.note(1)
	} else {
		d.note(2)
	}
}

// Plain, Joined and Library ask an error for its text.
func (d *Desk) Plain()   { d.says(&errorString{Code: 7, s: "other"}) }
func (d *Desk) Joined()  { d.says(&joinError{s: "other", k: true}) }
func (d *Desk) Library() { d.says(std.New("other")) }

// Tells sorts the two kinds of error in one switch.
func (d *Desk) Tells() {
	sum := 0
	for _, err := range []error{std.New("mine"), &errorString{s: "mine"}} {
		sum *= 2
		switch err.(type) {
		case *errorString:
			sum++
		}
	}
	d.note(sum)
}

// Asserted asks whether an error of the library is the package's own. No value
// of the package's type is ever put in an interface.
func (d *Desk) Asserted() {
	err := std.New("x")
	if _, mine := err.(*errorString); mine {
		d.note(1)
	} else {
		d.note(2)
	}
}

// Keep stores an error of the package's own, and Ask one of the library, which it
// asks for the package's type.
func (d *Desk) Keep() { d.keep(&errorString{Code: 7}) }

func (d *Desk) Ask() {
	err := std.New("x")
	d.keep(err)
	_, mine := err.(*errorString)
	if mine {
		d.note(1)
	}
}

func (d *Desk) keep(err error) {
	d.mu.Lock()
	d.Err = err
	d.mu.Unlock()
}

// Printed keeps whether fmt gives both types the name Go does.
func (d *Desk) Printed() {
	var own error = &errorString{}
	if fmt.Sprintf("%T", own) == "*errors.errorString" {
		d.note(1)
	} else {
		d.note(2)
	}
}
