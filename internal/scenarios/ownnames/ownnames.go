// Package ownnames has structs whose fields are called as the parts of the
// objects that the model makes for itself.
package ownnames

import "sync"

type plain struct{ v, e, c, a, o, n int }

type words struct{ v, e, c, a, o, n string }

type locks struct {
	v, e, c, a, o, n sync.Mutex
	count            int
}

type inner struct {
	v int
	e int
}

type outer struct{ x int }

type box struct {
	other outer
	pout  *outer
	p     plain
	w     words
	l     locks
	in    inner
	list  [2]int
	pv    *int
	pe    *int
	pc    *int
	pa    *int
	po    *int
	pn    *int
	pin   *inner
	pword *string
	plist *[2]int
	ok    bool
	sum   int
}

func fresh() *box { return &box{} }

// fields writes each field by its name.
func (b *box) fields() {
	b.p = plain{v: 1, e: 2, c: 3, a: 4, o: 5, n: 6}
	b.w = words{v: "v", e: "e", c: "c", a: "a", o: "o", n: "n"}
	b.p.v += 10
	b.p.n = b.p.v + b.p.o
	b.sum = b.p.v*100000 + b.p.e*10000 + b.p.c*1000 + b.p.a*100 + b.p.n
	b.ok = b.w.v+b.w.e+b.w.c+b.w.a+b.w.o+b.w.n == "vecaon"
}

// kept keeps the address of each, so that it lives in an object of its own.
func (b *box) kept() {
	b.pv, b.pe, b.pc, b.pa, b.po, b.pn = &b.p.v, &b.p.e, &b.p.c, &b.p.a, &b.p.o, &b.p.n
	*b.pv, *b.pe, *b.pc, *b.pa, *b.po, *b.pn = 1, 2, 3, 4, 5, 6
	b.pword = &b.w.v
	*b.pword = "w"
	b.pin = &b.in
	b.pin.v, b.pin.e = 7, 8
	b.pout = &b.other
	b.pout.x = 1
	b.plist = &b.list
	(*b.plist)[1] = 9
	b.sum = b.p.v*100000 + b.p.e*10000 + b.p.c*1000 + b.p.a*100 + b.p.o*10 + b.p.n
	b.ok = b.w.v == "w" && b.in == inner{v: 7, e: 8} && b.list == [2]int{0, 9}
}

// both keeps the address of a struct, and of a field of it.
func (b *box) both() {
	b.pin = &b.in
	b.pv = &b.in.v
	*b.pv = 3
	b.pin.e = 4
	copied := *b.pin
	copied.v = 9
	b.sum = b.in.v*100 + b.pin.v*10 + copied.v
	b.ok = b.in.e == 4 && *b.pv == 3
}

// locked takes each lock.
func (b *box) locked() {
	b.l.v.Lock()
	b.l.e.Lock()
	b.l.c.Lock()
	b.l.a.Lock()
	b.l.o.Lock()
	b.l.n.Lock()
	b.l.count++
	b.l.n.Unlock()
	b.l.o.Unlock()
	b.l.a.Unlock()
	b.l.c.Unlock()
	b.l.e.Unlock()
	b.l.v.Unlock()
	b.sum = b.l.count
}
