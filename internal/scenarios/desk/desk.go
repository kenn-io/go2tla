// Package desk holds code whose steps once named a line that could not have
// made a change, or a value that nothing had given.
package desk

import (
	"sync"
	"time"
)

type shelf struct {
	mu    sync.Mutex
	books int
}

func (s *shelf) put() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.books++
}

type Desk struct {
	mu     sync.Mutex
	front  shelf // held by value: its receiver is &d.front
	byName map[string]int
	byRow  map[int]int
	open   map[string]time.Time
	ends   time.Time
	closed bool
	late   int
	got    int

	left, right chan int
	raw         []byte
	now         func() time.Time
}

func (d *Desk) Put() { d.front.put() }

func (d *Desk) Count() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.byName["ann"]++
	d.byRow[7]++
}

func (d *Desk) Close() {
	d.mu.Lock()
	if d.ends.After(d.now()) {
		d.closed = true
	}
	d.mu.Unlock()
}

func (d *Desk) Sweep() {
	d.mu.Lock()
	defer d.mu.Unlock()
	for name := range d.open {
		delete(d.open, name)
	}
}

// Overdue reads the machine's clock, which the model keeps as a value of its
// own.
func (d *Desk) Overdue() {
	started := time.Now()
	d.mu.Lock()
	d.late = 5
	if time.Since(started) >= time.Hour {
		d.closed = true
	}
	d.mu.Unlock()
}

// Swap has two variables that live in objects of their own.
func (d *Desk) Swap() {
	var a, b int
	p, q := &a, &b
	d.mu.Lock()
	a = 1
	b = 2
	d.mu.Unlock()
	d.mu.Lock()
	d.late = *p + *q
	d.mu.Unlock()
}

// Look may go around the line that gives ok a value.
func (d *Desk) Look() {
	d.mu.Lock()
	var ok bool
	if d.closed {
		ok = d.late > 0
	}
	d.mu.Unlock()
	d.mu.Lock()
	if !ok {
		d.late++
	}
	d.mu.Unlock()
}

type card struct {
	id, year int
	name     string
}

// scan fills what it is given, as a database driver does.
func scan(dest ...any) {
	for i, to := range dest {
		switch to := to.(type) {
		case *int:
			if i == 0 {
				*to = 7
			}
		case *string:
			*to = "ann"
		}
	}
}

// Load gives away the addresses of a struct's fields, one of which stays zero.
func (d *Desk) Load() {
	var c card
	scan(&c.id, &c.year, &c.name)
	d.mu.Lock()
	d.late = c.id + c.year
	d.mu.Unlock()
}

// Offer sends to a caller that waits already, on either of two channels, and
// does the same on two lines. With no one there it lets a later one go on.
func (d *Desk) Offer() {
	select {
	case d.left <- 1:
		d.late = 5
	case d.right <- 1:
		d.late = 5
	default:
		close(d.left)
	}
}

// Take waits on both of the channels Offer sends on.
func (d *Desk) Take() {
	select {
	case <-d.left:
		d.got = 1
	case <-d.right:
		d.got = 2
	}
}

// Start does the same on two lines, and starts a goroutine after the second.
func (d *Desk) Start() {
	select {
	case <-d.left:
		d.late = 5
	case <-d.right:
		d.late = 5
		go d.finish()
	}
	d.mu.Lock()
	d.mu.Unlock()
}

func (d *Desk) finish() {
	d.mu.Lock()
	d.got = 2
	d.mu.Unlock()
}

// Measure makes a text of bytes, which no state has.
func (d *Desk) Measure() {
	if len(string(d.raw)) == 2 {
		d.late = 5
	}
}
