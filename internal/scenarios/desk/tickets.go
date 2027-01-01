package desk

import (
	"sync"
	"sync/atomic"
)

// Office hands out tickets through an interface, and runs a function with one.
type Office struct {
	mu     sync.Mutex
	issued atomic.Int64
	seats  int
	last   int64
	source source
	rep    report
}

type source interface{ begin() (ticket, error) }

type ticket interface{ number() int64 }

type paper struct{ office *Office }

func (p *paper) number() int64 { return 1 }

func (o *Office) begin() (ticket, error) { return &paper{office: o}, nil }

func newOffice() *Office {
	o := &Office{seats: 2}
	o.source = o
	return o
}

type claim struct{ id, of int64 }

func (o *Office) next() int64 { return o.issued.Add(1) }

// Work claims in a loop.
func (o *Office) Work() {
	for range 2 {
		if !o.claim() {
			return
		}
	}
}

func (o *Office) claim() bool {
	c := &claim{of: 4, id: o.next()}
	claimed := false
	err := o.within(o.source, func(t *paper) error {
		o.mu.Lock()
		defer o.mu.Unlock()
		if o.seats > 0 {
			o.seats--
			o.last = c.id
			claimed = true
		}
		return nil
	})
	return err == nil && claimed
}

func (o *Office) within(s source, run func(*paper) error) error {
	raw, _ := s.begin()
	p, ok := raw.(*paper)
	if !ok {
		panic("no ticket")
	}
	err := run(p)
	p.office.finish()
	return err
}

func (o *Office) finish() {
	o.mu.Lock()
	o.mu.Unlock()
}

type report struct {
	title        string
	seats, taken int
	last         int64
}

// Tell returns a value of many parts from under a lock.
func (o *Office) Tell() { _ = o.report() }

func (o *Office) report() report {
	o.mu.Lock()
	defer o.mu.Unlock()
	r := report{title: "the office  (at noon)", seats: o.seats, taken: 7, last: 12}
	return r
}

// Copy returns a copy, from under the lock too.
func (o *Office) Copy() { _ = o.copied() }

func (o *Office) copied() []int {
	o.mu.Lock()
	defer o.mu.Unlock()
	src := []int{1000, 2000, 3000, 4000, 5000, 6000, 7000, 8000}
	return append([]int{}, src...)
}

// Same returns the list itself.
func (o *Office) Same() { _ = o.itself() }

func (o *Office) itself() []int {
	o.mu.Lock()
	defer o.mu.Unlock()
	src := []int{1000, 2000, 3000, 4000, 5000, 6000, 7000, 8000}
	return src
}

// Defers gives a deferred call the report that it returns, and no variable has it.
func (o *Office) Defers() { _ = o.deferred() }

func (o *Office) deferred() report {
	o.mu.Lock()
	o.rep = report{title: "the office at noon", seats: 2, taken: 7, last: 12}
	defer o.mu.Unlock()
	defer func(x report) { o.seats = x.seats }(o.rep)
	return o.rep
}
