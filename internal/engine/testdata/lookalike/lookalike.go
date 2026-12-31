// Package lookalike is a fixture: types whose methods are spelled like a
// sync.Mutex's and mean something else.
package lookalike

import (
	"sync"
	"sync/atomic"
)

// gate has a Lock and an Unlock that keep nobody out.
type gate struct{ entered int }

func (g *gate) Lock()   { g.entered++ }
func (g *gate) Unlock() {}

type ledger struct {
	mu      gate
	balance int
}

func (l *ledger) deposit() {
	l.mu.Lock()
	balance := l.balance
	l.balance = balance + 1
	l.mu.Unlock()
}

// keyed hands out one lock per key and returns the function that releases it.
type keyed struct {
	mu    sync.Mutex
	locks map[string]*sync.Mutex
}

func (k *keyed) Lock(key string) func() {
	k.mu.Lock()
	lock, ok := k.locks[key]
	if !ok {
		lock = new(sync.Mutex)
		k.locks[key] = lock
	}
	k.mu.Unlock()
	lock.Lock()
	return lock.Unlock
}

type merges struct {
	locks  keyed
	merged map[string]int
}

func (m *merges) merge(key string) {
	release := m.locks.Lock(key)
	defer release()
	n := m.merged[key]
	m.merged[key] = n + 1
}

// vault guards its balance with a reader lock declared as one.
type vault struct {
	mu      sync.RWMutex
	balance int
}

func (v *vault) deposit() {
	v.mu.Lock()
	balance := v.balance
	v.balance = balance + 1
	v.mu.Unlock()
}

// lastLocked is shared by every caller, so it does not say what this
// caller's TryLock returned.
var lastLocked bool

type job struct {
	mu    sync.Mutex
	busy  atomic.Bool
	ready bool
}

// whenIdle reads the flag as one part of its condition.
func (j *job) whenIdle() {
	if j.ready && !j.busy.Load() {
		j.cycle()
	}
}

func (j *job) cycle() {}

func (j *job) runShared() {
	lastLocked = j.mu.TryLock()
	if !lastLocked {
		return
	}
	j.cycle()
	j.mu.Unlock()
}

// runFresh declares its result again on each pass. The zero value of the
// second pass is not what the first pass's TryLock returned.
func (j *job) runFresh() {
	for j.more() {
		j.next()
		var locked bool
		if j.first() {
			locked = j.mu.TryLock()
		}
		if locked {
			continue
		}
		j.cycle()
	}
}

func (j *job) more() bool  { return true }
func (j *job) next()       {}
func (j *job) first() bool { return true }

// runParens stores the second result through a parenthesized name.
func (j *job) runParens() {
	locked := j.mu.TryLock()
	if locked {
		j.mu.Unlock()
	}
	(locked) = j.mu.TryLock()
	if !locked {
		return
	}
	j.cycle()
	j.mu.Unlock()
}

// openGate returns a gate, which only looks like a mutex.
func openGate() *gate { return &gate{} }

func gated() {
	openGate().Lock()
	openGate().Unlock()
}

type boxes struct{ locks map[string]*sync.Mutex }

// byKey locks the mutex it looks up for the key.
func (b *boxes) byKey(key string) {
	b.locks[key].Lock()
	b.locks[key].Unlock()
}

type muBox struct{ mu sync.Mutex }

func (m *muBox) get() *sync.Mutex { return &m.mu }

// byCall locks the mutex a method returns.
func (m *muBox) byCall() {
	m.get().Lock()
	m.get().Unlock()
}

// onceLocal makes its Once on each call, so each caller has its own.
func onceLocal(work func()) {
	do := sync.OnceFunc(work)
	do()
}

// Two types that each embed a sync.Mutex have one mutex each.
type openCounter struct {
	sync.Mutex
	n int
}

type closeCounter struct {
	sync.Mutex
	shared *openCounter
}

func (c *openCounter) open() {
	c.Lock()
	n := c.n
	c.n = n + 1
	c.Unlock()
}

func (c *closeCounter) close() {
	c.Lock()
	n := c.shared.n
	c.shared.n = n - 1
	c.Unlock()
}

// Two types that each embed one base type by value have a base each.
type base struct{ mu sync.Mutex }

type baseOpener struct {
	base
	n int
}

type baseCloser struct {
	base
	shared *baseOpener
}

func (c *baseOpener) open() {
	c.mu.Lock()
	n := c.n
	c.n = n + 1
	c.mu.Unlock()
}

func (c *baseCloser) close() {
	c.mu.Lock()
	n := c.shared.n
	c.shared.n = n - 1
	c.mu.Unlock()
}

// shadow locks its own mutex, then the session's under the same spelling.
type session struct {
	mu  sync.Mutex
	srv *server
}

type server struct {
	mu    sync.Mutex
	conns int
}

func (s *server) shadow(sess *session) {
	s.mu.Lock()
	s.mu.Unlock()
	{
		s := sess
		s.mu.Lock()
		n := s.srv.conns
		s.srv.conns = n + 1
		s.mu.Unlock()
	}
}

// svc releases once in one constructor, and not in the other.
type svc struct{ release func() }

func newOnce(work func()) *svc  { return &svc{release: sync.OnceFunc(work)} }
func newPlain(work func()) *svc { return &svc{work} }

func (s *svc) stop() { s.release() }

type account struct {
	mu      sync.Mutex
	balance int
}

// audit locks two accounts in turn. They are two values of one type.
func audit(a, b *account) {
	a.mu.Lock()
	a.balance++
	a.mu.Unlock()
	b.mu.Lock()
	b.balance--
	b.mu.Unlock()
}

// waiter waits on a condition whose lock is its own mutex. Wait unlocks the
// mutex while it waits.
type waiter struct {
	mu    sync.Mutex
	ready *sync.Cond
}

func (w *waiter) work() {}

func (w *waiter) take() {
	w.mu.Lock()
	w.ready.Wait()
	w.work()
	w.mu.Unlock()
}
