// Package methodexprs holds the fixtures for method expressions, as
// (*box).add or tally.sum: a method used as a function that takes what it
// is called on first.
package methodexprs

import (
	"net/netip"
	"slices"
	"sync"
)

type box struct {
	mu    sync.Mutex
	pause sync.Mutex
	n     int
	// apply is set to a method expression by withApply.
	apply func(*box)
	// check is set to a method expression of another package.
	check func(netip.Addr) bool
	items []item
	addrs []netip.Addr
	// What the rules read.
	ok   bool
	done bool
}

func fresh() *box { return &box{} }

func withApply() *box {
	return &box{apply: (*box).add, check: netip.Addr.IsValid, items: []item{{3}, {1}, {2}}}
}

func withRacy() *box {
	return &box{apply: (*box).addRacy, check: netip.Addr.IsValid, items: []item{{3}, {1}, {2}}}
}

// add counts one under the lock. It reads the count, passes a
// synchronization point, then writes it back, so only the lock keeps two
// callers from losing an update.
func (b *box) add() {
	b.mu.Lock()
	defer b.mu.Unlock()
	n := b.n
	b.pause.Lock()
	b.pause.Unlock()
	b.n = n + 1
}

// addRacy is add without the lock.
func (b *box) addRacy() {
	n := b.n
	b.pause.Lock()
	b.pause.Unlock()
	b.n = n + 1
}

// direct calls add through its type.
func (b *box) direct() { (*box).add(b) }

// directRacy calls addRacy through its type.
func (b *box) directRacy() { (*box).addRacy(b) }

// throughField calls the method expression a constructor set.
func (b *box) throughField() { b.apply(b) }

// throughLocal calls a method expression kept in a local.
func (b *box) throughLocal() {
	f := (*box).add
	f(b)
}

// throughLocalRacy is throughLocal with addRacy.
func (b *box) throughLocalRacy() {
	f := (*box).addRacy
	f(b)
}

type tally struct{ a, b int }

func (t tally) sum() int           { return t.a + t.b }
func (t tally) plus(n int) int     { return t.a + t.b + n }
func (t *tally) grow(n int)        { t.a += n }
func (t tally) both() (int, error) { return t.a + t.b, nil }

// sums calls a value method through its type on a value, through the
// pointer type on a pointer, and with an argument after the receiver.
func (b *box) sums() {
	t := tally{1, 2}
	p := &tally{3, 4}
	b.n = tally.sum(t) + (*tally).sum(p) + tally.plus(t, 10)
}

// grows calls a pointer method through its type: it changes what the
// pointer points to.
func (b *box) grows() {
	t := &tally{1, 2}
	(*tally).grow(t, 5)
	b.n = t.a
}

// pair takes both results of a method expression.
func (b *box) pair() {
	n, err := tally.both(tally{2, 2})
	b.ok = err == nil
	b.n = n
}

// valid calls a method of another package through its type, as a value
// and directly: the outside call policy gives either answer.
func (b *box) valid() {
	var a netip.Addr
	if b.check(a) && netip.Addr.IsValid(a) {
		b.ok = true
	}
	b.done = true
}

type item struct{ rank int }

func (a item) compare(c item) int { return a.rank - c.rank }
func (a item) reverse(c item) int { return c.rank - a.rank }

// sorted sorts by a method expression of the package.
func (b *box) sorted() {
	slices.SortFunc(b.items, item.compare)
	b.ok = b.items[0].rank == 1 && b.items[2].rank == 3
	b.done = true
}

// reversed sorts by the reverse order.
func (b *box) reversed() {
	slices.SortFunc(b.items, item.reverse)
	b.ok = b.items[0].rank == 1 && b.items[2].rank == 3
	b.done = true
}

type inner struct{ n int }

func (i inner) get() int { return i.n }

type outer struct{ inner }

// promoted keeps a method expression an embedded field brings along.
func (b *box) promoted() {
	f := outer.get
	b.n = f(outer{inner{7}})
}

// promotedCall calls one directly.
func (b *box) promotedCall() {
	b.n = outer.get(outer{inner{7}})
}

// deferred defers a method expression's call.
func (b *box) deferred() {
	defer (*box).add(b)
	b.n = 10
}

// throughPointer keeps a value method through the pointer type.
func (b *box) throughPointer() {
	f := (*tally).sum
	b.n = f(&tally{1, 2})
}

type list[T any] struct{ items []T }

func (l list[T]) size() int { return len(l.items) }

// generic keeps a method expression of a generic type.
func (b *box) generic() {
	f := list[int].size
	b.n = f(list[int]{items: []int{1, 2, 3}})
}

// withAddrs holds two addresses, the second the zero one.
func withAddrs() *box {
	return &box{addrs: []netip.Addr{netip.AddrFrom4([4]byte{10, 0, 0, 1}), {}}}
}

// sortedOutside sorts by a method of another package, which the outside
// call policy answers. Go puts the zero address first, so it no longer
// stays second.
func (b *box) sortedOutside() {
	slices.SortFunc(b.addrs, netip.Addr.Compare)
	b.ok = b.addrs[1] == netip.Addr{}
	b.done = true
}

type shower interface{ show() int }

func (t tally) show() int { return t.a }

// throughInterface calls an interface's method through its type.
func (b *box) throughInterface() {
	b.n = shower.show(tally{1, 2})
}

// interfaceValue keeps one as a value.
func (b *box) interfaceValue() {
	f := shower.show
	b.n = f(tally{1, 2})
}
