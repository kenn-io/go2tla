// Package hazards has one sync value in each shape modelcheck cannot follow,
// and a value in each shape it can.
package hazards

import "sync"

func work() {}

// Followed: a mutex and a Once held by value, a package variable, and a
// function made by sync.OnceFunc that is only called.
type server struct {
	mu    sync.Mutex
	once  sync.Once
	ptr   *sync.Mutex            // want `server.ptr is a pointer to a sync.Mutex, so the sync.Mutex it reaches can change; hold the value by value`
	locks map[string]*sync.Mutex // want `server.locks is a map of \*sync.Mutex, so which value a call reaches depends on the index`
	rows  []sync.RWMutex         // want `server.rows is a slice of sync.RWMutex, so which value a call reaches depends on the index`
	start *sync.Once             // want `server.start is a pointer to a sync.Once, so the sync.Once it reaches can change`
}

var global sync.Mutex

var loadOnce = sync.OnceFunc(work)

func run() { loadOnce() }

func lock(m *sync.Mutex) { // want `parameter m is a pointer to a sync.Mutex`
	m.Lock()
	m.Unlock()
}

func (s *server) reset() {
	s.mu = sync.Mutex{} // want `s.mu is assigned, and it holds a sync.Mutex, so that sync.Mutex can be a new one after it; do not overwrite a sync value`
}

type holder struct{ release func() }

func newHolder() *holder {
	return &holder{release: sync.OnceFunc(work)} // want `release is a struct field that holds a function made by sync.OnceFunc`
}

var reassigned = sync.OnceFunc(work)

func reassign() {
	reassigned = sync.OnceFunc(work) // want `reassigned is assigned, which replaces the function`
}

var captured = sync.OnceFunc(work)

func capture() {
	go func() { captured() }() // want `captured is used in a function literal, which can run it at any time`
}

func returned() func() {
	return sync.OnceFunc(work) // want `the result of sync.OnceFunc is returned, so its caller holds it as a plain function`
}

func loop() {
	for i := 0; i < 2; i++ {
		do := sync.OnceFunc(work) // want `do is declared inside a loop, so Go makes a new one on each pass`
		do()
	}
}

var config struct {
	mu *sync.Mutex // want `field mu is a pointer to a sync.Mutex`
}

func unnamed(*sync.Once) {} // want `a parameter of type \*sync.Once is a pointer to a sync.Once`

func reuse() {
	var o sync.Once
	o, n := sync.Once{}, 1 // want `o is assigned, and it holds a sync.Once`
	_, _ = &o, n
}

func ranged(values []sync.Mutex) { // want `parameter values is a slice of sync.Mutex`
	var s server
	for _, s.mu = range values { // want `s.mu is assigned, and it holds a sync.Mutex`
	}
	_ = &s
}
