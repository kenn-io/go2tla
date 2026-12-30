// Package shapes has one function for each place a probe can go, and for
// the places it cannot.
package shapes

import "sync"

type box struct {
	mu sync.Mutex
	rw sync.RWMutex
	n  int
	ok bool
}

func (b *box) statement() {
	b.mu.Lock()
	b.n++
	b.mu.Unlock()
}

func (b *box) deferred() {
	b.mu.Lock()
	defer b.mu.Unlock()
	defer b.done()
	defer func() {
		b.n++
	}()
}

func (b *box) value() bool {
	if b.mu.TryLock() {
		return true
	}
	ok := b.rw.TryRLock()
	return ok
}

func (b *box) conditions(xs []int) int {
	if b.ok && b.n > 0 {
		b.n--
	}
	for b.n < 3 {
		b.n++
	}
	for range xs {
		b.n++
	}
	for {
		if b.ok {
			return b.n
		}
		b.ok = true
	}
}

func (b *box) calls(xs []int) (int, error) {
	b.helper()
	xs[b.index()] = b.one()
	if b.check() {
		b.n++
	}
	n, err := b.two()
	defer b.helper()
	switch {
	case b.ok:
		b.helper()
	}
	return n, err
}

func (b *box) refused() {
	for ; b.n < 3; b.mu.Unlock() {
		b.mu.Lock()
	}
	if n, err := b.two(); err == nil {
		b.n = n
	}
	go b.helper()
}

type starter struct {
	once sync.Once
	n    int
}

func (s *starter) setup() { s.n++ }

func (s *starter) choose(kind string, done chan bool) {
	s.once.Do(s.setup)
	switch kind {
	case "stop":
		s.n = 0
	case "start", "restart":
		s.n++
	default:
	}
	select {
	case <-done:
	default:
		s.n--
	}
}

type flag bool

func (b *box) typed(enabled flag) int {
	if enabled {
		return 1
	}
	// One operand has a type of its own and the other has none.
	if enabled && b.n > 1 {
		return 2
	}
	return 0
}

func (b *box) grouped() int {
	var (
		n, _ = b.two()
		m, _ = b.two()
	)
	return n + m
}

func (b *box) both() (int, error) {
	return b.two()
}

func (b *box) spread(count int, sure bool) {
	switch count {
	case 1,
		2:
		b.n++
	case 3 +
		4, 9:
		b.n++
	}
	switch sure {
	case 1 < 2, false:
		b.n++
	}
}

type level int

type failure struct{}

func (*failure) Error() string { return "" }

// kinds switches on values whose cases are of another kind, which Go
// compares all the same.
func (b *box) kinds(held any, list []int, failed error, first, second *failure) {
	const low, high level = 1, 2
	switch held {
	case low, high:
		b.n++
	}
	switch list {
	case nil, nil:
		b.n++
	}
	switch failed {
	case first, second:
		b.n++
	}
}

func (b *box) scaled(n int) {
	switch scale := 2; n * scale {
	case 1, 2:
		b.n++
	}
}

func (b *box) done()             {}
func (b *box) helper()           {}
func (b *box) index() int        { return 0 }
func (b *box) one() int          { return 1 }
func (b *box) check() bool       { return b.ok }
func (b *box) two() (int, error) { return 2, nil }
