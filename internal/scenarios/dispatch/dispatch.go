// Package dispatch holds the fixtures for methods called on an interface
// in a scenario check.
package dispatch

import (
	"reflect"
	"sync"
	"time"
)

// Store is what a counter keeps its count in.
type Store interface {
	Get() int
	Set(n int)
}

// memStore keeps the count in memory, behind a lock.
type memStore struct {
	mu sync.Mutex
	n  int
}

func (m *memStore) Get() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.n
}

func (m *memStore) Set(n int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.n = n
}

// doubled keeps twice what it is given, and its methods take it by value
// where they only read.
type doubled struct{ n int }

func (d doubled) Get() int   { return d.n / 2 }
func (d *doubled) Set(n int) { d.n = n * 2 }

// clockStore is the Store the program runs with: it stamps each write
// with what time.After gives, which the check cannot read.
type clockStore struct {
	mu      sync.Mutex
	n       int
	written int64
}

func (c *clockStore) Get() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.n
}

func (c *clockStore) Set(n int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.n = n
	c.written = int64(len(time.After(0)))
}

// counter adds to whatever Store it was given.
type counter struct {
	store Store
	seen  int
}

func withMem() *counter     { return &counter{store: &memStore{}} }
func withDoubled() *counter { return &counter{store: &doubled{}} }
func withNothing() *counter { return &counter{} }
func withClock() *counter   { return &counter{store: &clockStore{}} }

// add reads the count and writes one more.
func (c *counter) add() {
	c.store.Set(c.store.Get() + 1)
	c.seen = c.store.Get()
}

// Reader is an interface no type of the package implements. Its method is
// given the scenario's own value.
type Reader interface{ Read(o *outside) int }

type outside struct {
	r Reader
	n int
}

func freshOutside() *outside { return &outside{} }

func (o *outside) read() { o.n = o.r.Read(o) }

// deferSet sets the store it has at the defer, though the field is
// replaced after.
func (c *counter) deferSet() {
	defer c.store.Set(5)
	c.store = &doubled{}
}

// wrapper forwards to the Store it wraps.
type wrapper struct{ inner Store }

func (w *wrapper) Get() int  { return w.inner.Get() }
func (w *wrapper) Set(n int) { w.inner.Set(n) }

func withWrapper() *counter { return &counter{store: &wrapper{inner: &memStore{}}} }

// outer gets its methods from the memStore it embeds.
type outer struct{ *memStore }

func withOuter() *counter { return &counter{store: &outer{memStore: &memStore{}}} }

// Getter is read by value.
type Getter interface{ Get() int }

type fixed struct{ n int }

func (f fixed) Get() int { return f.n }

type safe struct{}

func (s *safe) Get() int {
	if s == nil {
		return 7
	}
	return 1
}

type holder struct {
	g   Getter
	got int
}

func heldValue() *holder { return &holder{g: fixed{n: 3}} }
func nilFixed() *holder  { var f *fixed; return &holder{g: f} }
func nilSafe() *holder   { var s *safe; return &holder{g: s} }
func (h *holder) get()   { h.got = h.g.Get() }

// Namer is implemented by a type of the package and by time.Duration.
type Namer interface{ String() string }

type local struct{}

func (local) String() string { return "local" }

type named struct {
	n   Namer
	got string
}

func heldKind() *named  { return &named{n: reflect.Slice} }
func heldMonth() *named { return &named{n: time.May} }
func heldLocal() *named { return &named{n: local{}} }
func (n *named) name()  { n.got = n.n.String() }

// capped passes the store an argument the check does not read.
type capped struct {
	store Store
	list  []int
}

func withCapped() *capped { return &capped{store: &memStore{}} }
func (c *capped) set()    { c.store.Set(cap(c.list)) }

// Sizer has a production implementer the check cannot read, aProd, which
// keeps a text in a local named r, and a fake, fake, whose named result r
// is an integer.
type Sizer interface{ Size() int }

type aProd struct{ at int64 }

func (p *aProd) Size() int {
	r := "x"
	p.at = int64(len(time.After(0)))
	return len(r)
}

type fake struct{ calls int }

func (f *fake) Size() (r int) { return }

type sized struct {
	s   Sizer
	got int
}

// withFake puts a fake in the interface in every run. The check reads the
// method of aProd too, since code it reads puts one there.
func withFake() *sized {
	s := &sized{s: &fake{}, got: 9}
	if s.got == 0 {
		s.s = &aProd{}
	}
	return s
}

func (s *sized) size() { s.got = s.s.Size() }

func addOnce(c *counter) { c.add() }
