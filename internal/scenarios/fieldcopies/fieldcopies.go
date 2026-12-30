// Package fieldcopies holds the fixtures for the address of a field of a
// local struct of another package, including reads after a pointer write.
package fieldcopies

import (
	"net/http"
	"sync"
	"sync/atomic"
)

type box struct {
	mu  sync.Mutex
	age atomic.Pointer[int]
	n   int
	m   int
}

func fresh() *box { return &box{} }

func cookie() (http.Cookie, error) { return http.Cookie{Name: "a", MaxAge: 7}, nil }

// keep stores the address of a field of a cookie it decoded and does not
// read again, as a reporter keeps a recovery state's time.
func (b *box) keep() {
	b.mu.Lock()
	var c http.Cookie
	var err error
	c, err = cookie()
	if err == nil {
		b.age.Store(&c.MaxAge)
	}
	if p := b.age.Load(); p != nil {
		b.n = *p
	}
	b.mu.Unlock()
}

// readFirst reads the cookie in an earlier statement and in the condition
// of the if that keeps the address, as a reporter reads a recovery state's
// page limit and checks its time before it keeps the time. It then writes
// 9 through the pointer.
func (b *box) readFirst() {
	b.mu.Lock()
	var c http.Cookie
	var err error
	c, err = cookie()
	if err == nil {
		b.n = c.MaxAge
		if c.MaxAge != 0 {
			b.age.Store(&c.MaxAge)
		}
	}
	if p := b.age.Load(); p != nil {
		*p = 9
		b.m = *p
	}
	b.mu.Unlock()
}

// readBack writes through the pointer it kept, and then reads the field.
func (b *box) readBack() {
	b.mu.Lock()
	c, _ := cookie()
	b.age.Store(&c.MaxAge)
	*b.age.Load() = 9
	b.n = c.MaxAge
	b.mu.Unlock()
}

// captured reads the field through a closure it made before the address.
func (b *box) captured() {
	b.mu.Lock()
	c, _ := cookie()
	age := func() int { return c.MaxAge }
	b.age.Store(&c.MaxAge)
	*b.age.Load() = 9
	b.n = age()
	b.mu.Unlock()
}

// looped takes the address of the field again on each turn of a loop
// around it, which the cookie is declared outside of.
func (b *box) looped() {
	b.mu.Lock()
	var c http.Cookie
	for i := range 2 {
		c.MaxAge = i
		b.age.Store(&c.MaxAge)
	}
	b.n = *b.age.Load()
	b.mu.Unlock()
}

// aliased takes the field's address twice, so the pointer it keeps and
// the one it made first share the field.
func (b *box) aliased() {
	b.mu.Lock()
	c, _ := cookie()
	p := &c.MaxAge
	b.age.Store(&c.MaxAge)
	*p = 9
	b.n = *b.age.Load()
	b.mu.Unlock()
}

// named keeps the address of a field of its named result, which a bare
// return reads after the write through it.
func (b *box) named() (c http.Cookie) {
	c, _ = cookie()
	b.age.Store(&c.MaxAge)
	*b.age.Load() = 9
	return
}

func (b *box) namedRun() {
	b.mu.Lock()
	b.n = b.named().MaxAge
	b.mu.Unlock()
}

// header keeps the address of a field of a cookie the loop's header
// declares, which its condition reads on the next turn.
func (b *box) header() {
	b.mu.Lock()
	for c, _ := cookie(); c.MaxAge == 7; {
		b.age.Store(&c.MaxAge)
		*b.age.Load() = 9
	}
	b.n = *b.age.Load()
	b.mu.Unlock()
}

// sameStore writes the field in the assignment that takes its address.
func (b *box) sameStore() {
	b.mu.Lock()
	c, _ := cookie()
	var p *int
	c.MaxAge, p = 9, &c.MaxAge
	b.age.Store(p)
	b.n = *p
	b.mu.Unlock()
}

// cfg wraps a cookie, and cfgPtr names a pointer to it.
type cfg struct{ http.Cookie }

type cfgPtr = *cfg

// change writes the field through its receiver, a cfgPtr, and reads p.
func (c cfgPtr) change(p *int) int {
	c.MaxAge = 9
	return *p
}

// aliasReceiver gives a method whose receiver is a pointer, named by an
// alias, the struct whose field's address it is also given.
func (b *box) aliasReceiver() {
	b.mu.Lock()
	ck, _ := cookie()
	c := cfg{ck}
	b.n = c.change(&c.MaxAge)
	b.mu.Unlock()
}

// put keeps p, writes 9 through it, and gives 9.
func (b *box) put(p *int) int {
	b.age.Store(p)
	*p = 9
	return 9
}

// sameExpression reads the field to the left of the call that writes it:
// Go reads c.MaxAge after put runs, and n is 18.
func (b *box) sameExpression() {
	b.mu.Lock()
	c, _ := cookie()
	b.n = c.MaxAge + b.put(&c.MaxAge)
	b.mu.Unlock()
}

// switchCase compares the field with what the call that writes it gives:
// Go reads c.MaxAge after put runs, so the case is taken.
func (b *box) switchCase() {
	b.mu.Lock()
	c, _ := cookie()
	switch {
	case c.MaxAge == b.put(&c.MaxAge):
		b.n = 9
	default:
		b.n = 7
	}
	b.mu.Unlock()
}

// show reads the cookie it is given when it runs.
func (b *box) show(c *http.Cookie) { b.n = c.MaxAge }

// deferred defers a call that reads the cookie at return, after the
// write through the kept pointer.
func (b *box) deferred() {
	b.mu.Lock()
	defer b.mu.Unlock()
	c, _ := cookie()
	defer b.show(&c)
	b.put(&c.MaxAge)
}

// jumped reads the field, then writes it through the kept pointer and goes
// back to the read: Go reads 9 the second time.
func (b *box) jumped() {
	b.mu.Lock()
	c, _ := cookie()
	turns := 0
again:
	b.n = c.MaxAge
	if turns == 0 {
		turns++
		b.put(&c.MaxAge)
		goto again
	}
	b.mu.Unlock()
}

// switched takes the address in a case of a switch the cookie is declared
// outside of.
func (b *box) switched() {
	b.mu.Lock()
	c, _ := cookie()
	switch {
	case b.n == 0:
		b.n = b.put(&c.MaxAge)
	}
	b.mu.Unlock()
}
