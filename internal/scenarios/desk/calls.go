package desk

import "sync"

// Hall is worked on by methods with a lock of their own, one call after another.
type Hall struct {
	mu    sync.Mutex
	items []int
	count int
	code  byte
	word  struct{ a, b int }
}

// Rounds calls one method in a loop, so that a step can end in one call of it
// and start in the call before.
func (h *Hall) Rounds() {
	for _, n := range h.items {
		h.round(n)
	}
}

func (h *Hall) round(n int) {
	h.mu.Lock()
	ok := n > 0
	at := h
	if ok {
		at.count++
	}
	h.mu.Unlock()
}

// Visits does the same with a deferred unlock.
func (h *Hall) Visits() {
	for _, n := range h.items {
		h.visit(n)
	}
}

func (h *Hall) visit(n int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	seen := n + h.count
	h.count = seen
}

// Rewrite gives a slice, and a struct, its contents on several lines.
func (h *Hall) Rewrite() {
	h.mu.Lock()
	h.items[0] = 8
	h.items = h.items[:2]
	h.items[1] = 9
	h.word.a = 4
	h.word.b = 7
	h.mu.Unlock()
}

// Sum uses a result in a sum, and then gives another field the same number.
func (h *Hall) Sum() {
	h.count = h.fetch() + h.zero()
	h.code = 1
}

func (h *Hall) fetch() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.items[0]
}

func (h *Hall) zero() int {
	h.mu.Lock()
	h.mu.Unlock()
	return 3
}

// Private has a lock of its own, which no one else has.
func (h *Hall) Private() {
	var mu sync.RWMutex
	mu.Lock()
	h.count++
	mu.Unlock()
}

// Twice takes a lock of its own again.
func (h *Hall) Twice() {
	var mu sync.Mutex
	mu.Lock()
	mu.Lock()
}

// Enter takes the lock of the hall.
func (h *Hall) Enter() { h.mu.Lock() }

// Compare acts on two reads that did not belong together. The first is used up
// before it has a name.
func (h *Hall) Compare() {
	if h.first() != h.last() {
		h.mu.Lock()
		h.code = 1
		h.mu.Unlock()
	}
}

func (h *Hall) first() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.count
}

func (h *Hall) last() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.word.a
}

// Raise changes both.
func (h *Hall) Raise() {
	h.mu.Lock()
	h.count, h.word.a = 1, 1
	h.mu.Unlock()
}

// Offers gives a parameter a zero, which the function may assign later.
func (h *Hall) Offers() {
	h.mu.Lock()
	h.offer(0)
}

func (h *Hall) offer(n int) {
	if h.code > 9 {
		n = 1
	}
	h.mu.Unlock()
	h.count = n
}

// key reaches a lock through a struct of its own.
type key struct{ to *vault }

type vault struct {
	mu   sync.RWMutex
	gold int
}

func (k key) put() {
	k.to.mu.Lock()
	k.to.gold = 1
	k.to.mu.Unlock()
}

// Store puts something in through a key.
func (v *vault) Store() {
	k := key{to: v}
	k.put()
}

// Look takes the lock to read, twice.
func (v *vault) Look() {
	v.mu.RLock()
	v.mu.RLock()
	v.mu.RUnlock()
	v.mu.RUnlock()
}
