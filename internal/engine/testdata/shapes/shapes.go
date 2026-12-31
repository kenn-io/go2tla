// Package shapes is a fixture: each place a mutex or a Once can be, those
// the check follows and those it refuses.
package shapes

import "sync"

func read() int   { return 0 }
func write(n int) {}
func work()       {}

// Accepted: a package variable, a field of a package variable, a field of a
// pointer receiver, a field of a field held by value, an embedded mutex, and
// a field of a pointer parameter.

var mu sync.Mutex

func global() {
	mu.Lock()
	n := read()
	write(n + 1)
	mu.Unlock()
}

var registry struct {
	mu sync.Mutex
	n  int
}

func globalField() {
	registry.mu.Lock()
	n := read()
	write(n + 1)
	registry.mu.Unlock()
}

type state struct{ mu sync.Mutex }

type server struct {
	state state
	once  sync.Once
	inner *state
	locks map[string]*sync.Mutex
	ptr   *sync.Mutex
}

func (s *server) nested() {
	s.state.mu.Lock()
	n := read()
	write(n + 1)
	s.state.mu.Unlock()
}

type guarded struct{ sync.Mutex }

func (g *guarded) embedded() {
	g.Lock()
	n := read()
	write(n + 1)
	g.Unlock()
}

func param(s *state) {
	s.mu.Lock()
	n := read()
	write(n + 1)
	s.mu.Unlock()
}

func (s *server) start() { s.once.Do(work) }

// Refused: a pointer after the root, a map element, a local, a call result,
// a value receiver, a pointer to the mutex itself, and an embedded pointer.

func (s *server) throughPointer() {
	s.inner.mu.Lock()
	s.inner.mu.Unlock()
}

func (s *server) element(key string) {
	s.locks[key].Lock()
	s.locks[key].Unlock()
}

func local() {
	var l sync.Mutex
	l.Lock()
	l.Unlock()
}

func (s *server) get() *state { return &s.state }

func (s *server) result() {
	s.get().mu.Lock()
	s.get().mu.Unlock()
}

func (s server) copied() {
	s.state.mu.Lock()
	s.state.mu.Unlock()
}

func (s *server) pointer() {
	s.ptr.Lock()
	s.ptr.Unlock()
}

func bare(m *sync.Mutex) {
	m.Lock()
	m.Unlock()
}

type outer struct{ *state }

func (o *outer) embeddedPointer() {
	o.mu.Lock()
	o.mu.Unlock()
}

// Writes that replace a value the check follows.

func (s *server) reassign(other *server) {
	s.state.mu.Lock()
	s = other
	s.state.mu.Unlock()
}

func (s *server) overwrite() {
	s.state.mu.Lock()
	s.state = state{}
	s.state.mu.Unlock()
}

// The four shapes of an earlier review, with a Once.

type onceBox struct{ once sync.Once }

type onceOuter struct{ *onceBox }

func (o *onceOuter) throughEmbedded(next *onceBox) {
	o.once.Do(work)
	o.onceBox = next
	o.once.Do(work)
}

type wrap struct{ h onceBox }

func enclosing(b *wrap) {
	p := &b.h
	p.once.Do(work)
	*b = wrap{}
	p.once.Do(work)
}

type box[T any] struct{ v T }

func zeroBox[T any](b *box[T]) {
	*b = box[T]{}
}

func generic(b *box[sync.Once]) {
	b.v.Do(work)
	zeroBox(b)
	b.v.Do(work)
}

func (b *onceBox) twice() {
	b.once.Do(work)
	b.reset()
	b.once.Do(work)
}
