// Package atomics holds the fixtures for sync/atomic in a scenario check.
package atomics

import (
	"regexp"
	"sync/atomic"
)

type counter struct {
	n       atomic.Int64
	plain   int64
	flag    atomic.Bool
	winners int
	got     int64
}

func fresh() *counter { return &counter{} }

// add adds 1 in one atomic step.
func (c *counter) add() { c.n.Add(1) }

// loadStore reads and writes in two steps: two callers can both read 0.
func (c *counter) loadStore() {
	old := c.n.Load()
	c.n.Store(old + 1)
}

// casAdd adds n with a compare-and-swap loop.
func (c *counter) casAdd(n int64) {
	for {
		old := c.n.Load()
		if c.n.CompareAndSwap(old, old+n) {
			return
		}
	}
}

func (c *counter) casOne() { c.casAdd(1) }
func (c *counter) casTwo() { c.casAdd(2) }

// The functions of sync/atomic on a plain field.
func (c *counter) addPlain() { atomic.AddInt64(&c.plain, 1) }

func (c *counter) loadStorePlain() {
	old := atomic.LoadInt64(&c.plain)
	atomic.StoreInt64(&c.plain, old+1)
}

// claim lets one caller win: the one whose swap of false for true worked.
func (c *counter) claim() {
	if c.flag.CompareAndSwap(false, true) {
		c.winners++
	}
}

// claimLoadStore checks and sets in two steps: both can win.
func (c *counter) claimLoadStore() {
	if !c.flag.Load() {
		c.flag.Store(true)
		c.winners++
	}
}

// results keeps what Add and Swap give back.
func (c *counter) results() {
	c.n.Add(5)
	old := c.n.Swap(7)
	c.got = old*10 + c.n.Add(1)
}

func (c *counter) and() { c.n.And(1) }

func (c *counter) idle() {}

type widths struct {
	i32  atomic.Int32
	u32  atomic.Uint32
	u64  atomic.Uint64
	big  atomic.Uint64
	n    atomic.Int64
	flag atomic.Bool
	pl   int64
	pl32 int32
	got  int64
}

func freshWidths() *widths { return &widths{} }

// started stores a value in Setup, before any caller.
func started() *widths {
	w := &widths{}
	w.n.Store(5)
	return w
}

// every uses each width and the functions on a plain field, and keeps
// what each gives back.
func (w *widths) every() {
	w.i32.Add(-3)
	w.u32.Add(4)
	w.u64.Add(5)
	old := atomic.SwapInt64(&w.pl, 3)
	swapped := atomic.CompareAndSwapInt64(&w.pl, 3, 4)
	missed := atomic.CompareAndSwapInt64(&w.pl, 3, 9)
	atomic.AddInt32(&w.pl32, 2)
	w.got = int64(w.i32.Load())*1000 + int64(w.u32.Load())*100 + int64(w.u64.Load())*10 + old + w.pl + int64(w.pl32)
	if swapped && !missed {
		w.got++
	}
}

// overflow adds past what a uint64 the model can hold.
func (w *widths) overflow() {
	w.big.Store(9223372036854775807)
	w.big.Add(9223372036854775807)
}

// addOne adds 1 to what Setup stored.
func (w *widths) addOne() { w.n.Add(1) }

// inflight counts itself in for its work, and out when it returns.
func (w *widths) inflight() {
	w.n.Add(1)
	defer w.n.Add(-1)
	w.flag.Store(true)
}

// inflightLeaky counts itself in and never out.
func (w *widths) inflightLeaky() {
	w.n.Add(1)
	w.flag.Store(true)
}

// pointers holds an atomic.Pointer through a pointer.
type pointers struct{ p *atomic.Pointer[counter] }

func freshPointers() *pointers { return &pointers{p: &atomic.Pointer[counter]{}} }

func (p *pointers) add() { p.p.Store(&counter{}) }

// clear stores nil, so a rule that wants the stored counter breaks.
func (p *pointers) clear() { p.p.Store(nil) }

// idle leaves the pointer alone.
func (p *pointers) idle() {}

// ticket carries the flag that its sender and the worker share, as a copy
// of it does too.
type ticket struct {
	id    int
	taken *atomic.Bool
}

// desk hands one ticket to two callers, and each tries to take it.
type desk struct {
	ticket  ticket
	counted *atomic.Int64
	flags   []*atomic.Bool
	winners int
}

func freshDesk() *desk {
	d := &desk{counted: &atomic.Int64{}, flags: []*atomic.Bool{{}}}
	d.ticket = ticket{id: 1, taken: new(atomic.Bool)}
	return d
}

// take passes the ticket by value, and takes it through the copy.
func (d *desk) take() { d.takeTicket(d.ticket) }

func (d *desk) takeTicket(t ticket) {
	if t.taken.CompareAndSwap(false, true) {
		d.winners++
	}
}

// takeLoadStore checks and sets in two steps, so both can win.
func (d *desk) takeLoadStore() {
	t := d.ticket
	if !t.taken.Load() {
		t.taken.Store(true)
		d.winners++
	}
}

// count adds through a pointer made by &atomic.Int64{}: one caller sees 2.
func (d *desk) count() {
	if d.counted.Add(1) == 2 {
		d.winners++
	}
}

// countLoadStore adds in two steps, so both can see 1.
func (d *desk) countLoadStore() {
	n := d.counted.Load() + 1
	d.counted.Store(n)
	if n == 2 {
		d.winners++
	}
}

// takeFlag takes a flag made in a slice literal that leaves out the &.
func (d *desk) takeFlag() {
	if d.flags[0].CompareAndSwap(false, true) {
		d.winners++
	}
}

// takeNil calls a method on a nil *atomic.Bool.
func (d *desk) takeNil() {
	var t ticket
	t.taken.Store(true)
}

// inflightPlain counts itself in and out with the functions on a plain
// field.
func (w *widths) inflightPlain() {
	atomic.AddInt64(&w.pl, 1)
	defer atomic.AddInt64(&w.pl, -1)
	w.flag.Store(true)
}

func (w *widths) inflightPlainLeaky() {
	atomic.AddInt64(&w.pl, 1)
	w.flag.Store(true)
}

// service is what a registry publishes.
type service struct{ n int }

// registry holds the service it published in an atomic.Pointer, as a
// daemon publishes a part it builds once.
type registry struct {
	current   atomic.Pointer[service]
	published int
	ok        bool
}

func freshRegistry() *registry { return &registry{} }

// running is a registry whose Setup published a service.
func running() *registry {
	r := &registry{}
	r.current.Store(&service{n: 1})
	return r
}

// publish publishes a service where none is: one caller's swap works.
func (r *registry) publish() {
	if r.current.CompareAndSwap(nil, &service{}) {
		r.published++
	}
}

// publishLoadStore checks and publishes in two steps: both callers can.
func (r *registry) publishLoadStore() {
	if r.current.Load() == nil {
		r.current.Store(&service{})
		r.published++
	}
}

// use counts on the service published, where there is one.
func (r *registry) use() {
	if s := r.current.Load(); s != nil {
		s.n++
		r.ok = s.n == 2
	}
}

// retire takes the service out and keeps whether there was one.
func (r *registry) retire() {
	old := r.current.Swap(nil)
	r.ok = old != nil && r.current.Load() == nil
}

// owners holds a pointer to a map, swapped whole.
type owners struct {
	names atomic.Pointer[map[string]bool]
	ok    bool
}

func freshOwners() *owners { return &owners{} }

func (o *owners) has() { o.ok = (*o.names.Load())["a"] }

// publishA stores a map that holds "a", then reads it back.
func (o *owners) publishA() {
	o.names.Store(&map[string]bool{"a": true})
	o.has()
}

// publishB stores a map that holds only "b".
func (o *owners) publishB() {
	o.names.Store(&map[string]bool{"b": true})
	o.has()
}

// patterns holds a pattern another package compiles.
type patterns struct {
	current atomic.Pointer[regexp.Regexp]
	first   *regexp.Regexp
	ok      bool
}

func freshPatterns() *patterns { return &patterns{} }

// replace swaps the pattern only where it is still the one it compiled
// first: Go's swap compares two patterns and fails.
func (p *patterns) replace() {
	p.current.Store(regexp.MustCompile("a"))
	p.ok = p.current.CompareAndSwap(regexp.MustCompile("a"), regexp.MustCompile("b"))
}

// publish compiles a pattern where none is.
func (p *patterns) publish() { p.ok = p.current.CompareAndSwap(nil, regexp.MustCompile("a")) }

// replaceThroughFunc is replace with the swap kept as a func.
func (p *patterns) replaceThroughFunc() {
	cas := p.current.CompareAndSwap
	p.current.Store(regexp.MustCompile("a"))
	p.ok = cas(regexp.MustCompile("a"), regexp.MustCompile("b"))
}

// publishThroughFunc is publish with the swap kept as a func.
func (p *patterns) publishThroughFunc() {
	cas := p.current.CompareAndSwap
	p.ok = cas(nil, regexp.MustCompile("a"))
}

// samePattern compares what it stored with another pattern: Go tells the
// two apart.
func (p *patterns) samePattern() {
	p.current.Store(regexp.MustCompile("a"))
	p.ok = p.current.Load() == regexp.MustCompile("b")
}

// samePatternControl compares what it stored with the pattern it stored.
func (p *patterns) samePatternControl() {
	re := regexp.MustCompile("a")
	p.current.Store(re)
	p.ok = p.current.Load() == re
}

// stored keeps whether a pattern is stored.
func (p *patterns) stored() {
	p.current.Store(regexp.MustCompile("a"))
	p.ok = p.current.Load() != nil
}

func (p *patterns) idle() {}

// same compares what it loads with the service it stored, and with
// another.
func (r *registry) same() {
	s := &service{}
	r.current.Store(s)
	r.ok = r.current.Load() == s
}

func (r *registry) other() {
	r.current.Store(&service{})
	r.ok = r.current.Load() == &service{}
}
