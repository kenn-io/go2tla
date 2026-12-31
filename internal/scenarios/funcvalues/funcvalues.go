// Package funcvalues holds the fixtures for calls through values that hold
// a function, which the scenario's own code made.
package funcvalues

import (
	"sync"
	"time"
)

type store struct {
	mu    sync.Mutex
	n     int
	now   func() int
	clock func() time.Time
	next  func()
	hook  func() int
	take  func(int) int
	list  []int
	at    int
	ok    bool
}

func fresh() *store { return &store{} }

// guarded calls hook only where it is set, which no code of the package
// does, as an optional hook a caller outside the package may set.
func (s *store) guarded() {
	if s.hook != nil {
		s.at = s.hook()
	} else {
		s.at = 5
	}
}

// unguarded calls hook, which is nil.
func (s *store) unguarded() { s.at = s.hook() }

// takeFirst calls take, which is nil, with the first of an empty list: Go
// reads the argument first, and its index panics.
func (s *store) takeFirst() { s.at = s.take(s.list[0]) }

// withClock is a constructor that sets the func fields.
func withClock() *store {
	s := &store{now: func() int { return 5 }, clock: time.Now}
	s.next = s.bump
	return s
}

func (s *store) bump() { s.n++ }

// lock takes the lock and gives back the function that releases it.
func (s *store) lock() func() {
	s.mu.Lock()
	return func() { s.mu.Unlock() }
}

// leaky gives back a function that forgets to release the lock.
func (s *store) leaky() func() {
	s.mu.Lock()
	return func() {}
}

// add counts one under the lock, released through the value lock gave.
func (s *store) add() {
	unlock := s.lock()
	defer unlock()
	s.n++
}

// addLeaky counts one and never releases the lock.
func (s *store) addLeaky() {
	unlock := s.leaky()
	defer unlock()
	s.n++
}

// with runs f under the lock.
func (s *store) with(f func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f()
}

// addWith counts one through a callback run under the lock.
func (s *store) addWith() { s.with(func() { s.n++ }) }

// counted counts twice through a closure that changes a local.
func (s *store) counted() {
	count := 0
	inc := func() { count++ }
	inc()
	inc()
	s.n = count
}

// stamp reads the time the constructor's func field gives.
func (s *store) stamp() { s.at = s.now() }

// step calls the method value the constructor stored.
func (s *store) step() { s.next() }

// read calls a function of another package held in a field.
func (s *store) read() { s.ok = !s.clock().IsZero() }

// callNil calls a func field no code set.
func (s *store) callNil() { s.next() }

// recurse calls a closure that calls itself.
func (s *store) recurse() {
	var walk func(n int)
	walk = func(n int) {
		if n > 0 {
			walk(n - 1)
		}
	}
	walk(2)
}

// zeroClock is a constructor whose clock gives the zero time.
func zeroClock() *store { return &store{clock: func() time.Time { return time.Time{} }} }

// safe is a method that does nothing on a nil store.
func (s *store) safe() {
	if s == nil {
		return
	}
	s.n++
}

// nilMethod makes a method value on a nil pointer, which Go allows, and
// calls it.
func (s *store) nilMethod() {
	var p *store
	f := p.safe
	f()
	s.ok = true
}

// nested calls a literal from inside another of the same type.
func (s *store) nested() {
	leaf := func() { s.n++ }
	outer := func() { leaf() }
	outer()
}

// addImmediate releases the lock through the function lock gives, called
// where it is made.
func (s *store) addImmediate() {
	defer s.lock()()
	s.n++
}

type runner struct{ cb func() }

func (r *runner) run() { r.cb() }

// throughRunner calls a method value whose receiver holds a literal.
func (s *store) throughRunner() {
	f := (&runner{cb: func() { s.n++ }}).run
	f()
}

type worker interface{ work() }

func (s *store) work() {}

// interfaceMethod makes a method value of an interface.
func (s *store) interfaceMethod() {
	var w worker = s
	f := w.work
	f()
}

// chain holds func fields that call one another in turn, as layered
// hooks do. Each is read from where it is set, so reading run follows the
// chain once.
type chain struct {
	f1, f2, f3, f4, f5, f6, f7, f8, f9, f10 func()
	n                                       int
}

func newChain() *chain {
	c := &chain{}
	c.f1 = func() { c.f2() }
	c.f2 = func() { c.f3() }
	c.f3 = func() { c.f4() }
	c.f4 = func() { c.f5() }
	c.f5 = func() { c.f6() }
	c.f6 = func() { c.f7() }
	c.f7 = func() { c.f8() }
	c.f8 = func() { c.f9() }
	c.f9 = func() { c.f10() }
	c.f10 = func() { c.n++ }
	return c
}

func (c *chain) run() { c.f1() }

// unknownSource calls a func value taken out of a map, which the check
// does not follow.
func (s *store) unknownSource() {
	hooks := map[string]func(){"a": s.bump}
	f := hooks["a"]
	f()
}

// throughPositional calls a callback a struct literal sets in order.
func (s *store) throughPositional() {
	r := &runner{func() { s.n++ }}
	r.run()
}

type hook func()

// converted calls a method value converted to a named func type.
func (s *store) converted() {
	f := hook(s.bump)
	f()
}

type doer interface{ do(f func()) }

func (s *store) do(f func()) { f() }

// throughInterface passes a callback through an interface's method.
func (s *store) throughInterface() {
	var d doer = s
	d.do(func() { s.n++ })
}

// acquire takes the lock and gives back its release and an error.
func (s *store) acquire() (func(), error) {
	s.mu.Lock()
	return func() { s.mu.Unlock() }, nil
}

// addAcquired counts one between acquire and the release it gave.
func (s *store) addAcquired() {
	release, err := s.acquire()
	if err != nil {
		return
	}
	defer release()
	s.n++
}

// acquireBoth gives back one release for each of two locks it takes.
func (s *store) acquireBoth() (func(), func()) {
	s.mu.Lock()
	return func() { s.mu.Unlock() }, func() { s.n++ }
}

// pair calls both functions acquireBoth gave, through one helper.
func (s *store) pair() {
	release, count := s.acquireBoth()
	s.call(count)
	s.call(release)
}

func (s *store) call(f func()) { f() }

// forward passes on what acquire gives, as a wrapper does.
func (s *store) forward() (func(), error) { return s.acquire() }

// addForwarded counts one between forward and the release it passed on.
func (s *store) addForwarded() {
	release, err := s.forward()
	if err != nil {
		return
	}
	defer release()
	s.n++
}

// locker is an interface whose method gives back a release.
type locker interface{ acquire() (func(), error) }

type guard struct{ s *store }

func (g *guard) acquire() (func(), error) {
	g.s.mu.Lock()
	return func() { g.s.mu.Unlock() }, nil
}

// leakyGuard gives back a release that forgets the lock.
type leakyGuard struct{ s *store }

func (g *leakyGuard) acquire() (func(), error) {
	g.s.mu.Lock()
	return func() {}, nil
}

// addThrough counts one between the release an interface's method
// gives and its call.
func addThrough(s *store, l locker) {
	release, err := l.acquire()
	if err != nil {
		return
	}
	defer release()
	s.n++
}

func (s *store) addGuarded() { addThrough(s, &guard{s: s}) }

// addDirect calls guard's acquire directly, not through the interface.
func (s *store) addDirect() {
	g := &guard{s: s}
	release, err := g.acquire()
	if err != nil {
		return
	}
	defer release()
	s.n++
}
func (s *store) addLeaky2() { addThrough(s, &leakyGuard{s: s}) }

// wrappedGuard brings guard's acquire along from an embedded field, which
// an interface call does not follow; nothing uses it.
type wrappedGuard struct{ *guard }

var _ locker = wrappedGuard{}

// A var declaration takes both results just as a short declaration does.
func (s *store) declaredPair() {
	var release, count = s.acquireBoth()
	count()
	release()
}

type size int64

func (n size) large() bool { return n > 1<<30 }

// largeMethod keeps a method value made on an integer past 32 bits.
func (s *store) largeMethod() {
	n := size(1 << 32)
	check := n.large
	n = 1
	s.ok = check() && !n.large()
}
