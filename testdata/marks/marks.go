package m

import "sync"

type box struct {
	mu sync.Mutex
	n  int
	ok bool
}

func (b *box) add() {
	b.mu.Lock()
	b.n++
	b.mu.Unlock()
}

func (b *box) bump() {
	b.mu.Lock()
	b.mu.Unlock()
}

func (b *box) loops(xs []int) {
	for range xs {
		b.n++
	}
	for {
		if b.ok {
			return
		}
	}
}

func (b *box) stacked() {
	defer b.done()
	defer b.mu.Unlock()
	b.mu.Lock()
}

func (b *box) done() {}

func (b *box) nested(xs []int) {
	xs[b.index()] = b.value()
	b.use(b.index())
}

var load = sync.OnceValues(func() (int, error) { return 1, nil })

func (b *box) loaded() bool {
	n, err := load()
	if err != nil || n == 0 {
		return false
	}
	if b.mu.TryLock() {
		b.mu.Unlock()
		return true
	}
	return false
}

func (b *box) serve() {
	b.mu.Lock()
	defer b.mu.Unlock()
	for {
		b.n++
	}
}

type shared struct {
	rw   sync.RWMutex
	once sync.Once
	n    int
}

func (s *shared) write() {
	s.rw.Lock()
	s.n++
	s.rw.Unlock()
}

func (s *shared) start() {
	s.once.Do(s.setup)
}

func (s *shared) setup() {}

func (b *box) closing() {
	defer b.bump()
	b.n++
}

func (b *box) route(kind int) {
	switch kind {
	default:
		b.n--
		fallthrough
	case 1:
		b.n++
	case 2, b.index():
		b.n = 0
	}
}

func (b *box) each(yield func(int) bool) {
	for i := range 3 {
		if !yield(i) {
			return
		}
	}
}

func (b *box) over(xs []int, byName map[string]int, ch chan int, held *[2]int) {
	for range b.each {
		b.n++
	}
	for range xs {
		b.n++
	}
	for range byName {
		b.n++
	}
	for range ch {
		b.n++
	}
	for range held {
		b.n++
	}
	for range 3 {
		b.n++
	}
	for range "abc" {
		b.n++
	}
}

func (b *box) tries() bool {
	if b.mu.TryLock() {
		b.mu.Unlock()
	}
	switch b.mu.TryLock() {
	case true:
		b.mu.Unlock()
	}
	got := b.mu.TryLock()
	if got {
		b.mu.Unlock()
	}
	b.mu.TryLock()
	return b.mu.TryLock()
}

func (b *box) harmless(xs []int) {
	b.use(len(xs))
	b.use(int(int64(b.n)))
	defer b.use(b.index())
}

func (b *box) outer() {
	on := b.ok
	b.check(on, &b.ok)
}

func (b *box) check(enabled bool, flag *bool) {
	if enabled {
		b.n++
	}
	if *flag {
		b.n++
	}
}

func (b *box) sealed() {
	defer func() {
		b.n++
	}()
	b.mu.Lock()
	b.mu.Unlock()
}

func (b *box) triesLast()  { defer b.mu.TryLock() }
func (b *box) triesLater() { defer b.mu.TryLock(); defer b.mu.Lock() }

func (b *box) index() int { return 0 }
func (b *box) value() int { return 0 }
func (b *box) use(int)    {}
