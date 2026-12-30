// Package atomicvalues holds the fixtures for an operation of a typed
// atomic passed as a func, as a worker gives its reporter
// w.reporting.Store.
package atomicvalues

import (
	"sync"
	"sync/atomic"
)

// reporter keeps the funcs it is given and calls them later.
type reporter struct {
	set func(bool)
	get func() int64
	put func(int64)
}

// flag embeds an atomic, whose methods are promoted.
type flag struct{ atomic.Bool }

// status is what a worker reports through an atomic.Pointer.
type status struct{ up bool }

type box struct {
	mu        sync.Mutex
	reporting atomic.Bool
	count     atomic.Int64
	last      atomic.Pointer[status]
	direct    atomic.Int64
	ptr       *atomic.Bool
	wrapped   flag
	rep       *reporter
	seen      bool
	a, b      int64
	got       int64
	swapped   bool
	unlock    func()
}

func fresh() *box {
	b := &box{}
	b.rep = &reporter{set: b.reporting.Store, get: b.count.Load, put: b.count.Store}
	return b
}

// report sets the flag through the func the reporter keeps, and reads it.
func (b *box) report() {
	b.rep.set(true)
	b.seen = b.reporting.Load()
}

// bumpA and bumpB each load the count and store one more through the
// reporter's funcs: two steps, between which the other may run.
func (b *box) bumpA() { n := b.rep.get(); b.rep.put(n + 1); b.a = n + 1 }
func (b *box) bumpB() { n := b.rep.get(); b.rep.put(n + 1); b.b = n + 1 }

// bumpLockedA and bumpLockedB do the same under the lock.
func (b *box) bumpLockedA() {
	b.mu.Lock()
	n := b.rep.get()
	b.rep.put(n + 1)
	b.a = n + 1
	b.mu.Unlock()
}

func (b *box) bumpLockedB() {
	b.mu.Lock()
	n := b.rep.get()
	b.rep.put(n + 1)
	b.b = n + 1
	b.mu.Unlock()
}

// publish stores a status through the Store of an atomic.Pointer kept as a
// func, and reads it back through its Load.
func (b *box) publish() {
	put := b.last.Store
	get := b.last.Load
	put(&status{up: true})
	if s := get(); s != nil {
		b.seen = s.up
	}
}

// storeNil makes a method value on a nil pointer to an atomic, which Go
// allows, and calls it, which stops the program.
func (b *box) storeNil() {
	set := b.ptr.Store
	set(true)
}

// storeThrough makes the same method value on a pointer that is set.
func (b *box) storeThrough() {
	b.ptr = &atomic.Bool{}
	set := b.ptr.Store
	set(true)
	b.seen = b.ptr.Load()
}

// bumpDirect calls the atomic's Add directly, inside parentheses, which
// keeps no method value.
func (b *box) bumpDirect() { (b.direct.Add)(1) }

// keepUnlock keeps a method value of a mutex.
func (b *box) keepUnlock() {
	b.unlock = b.mu.Unlock
	b.mu.Lock()
	b.unlock()
}

// storeLocal makes a method value of a local atomic.
func (b *box) storeLocal() {
	var local atomic.Bool
	set := local.Store
	set(true)
	b.seen = local.Load()
}

// storeEmbedded makes a method value of an atomic an embedded field
// promotes.
func (b *box) storeEmbedded() {
	set := b.wrapped.Store
	set(true)
}
