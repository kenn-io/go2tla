// Package cells holds the fixtures for pointers to booleans, integers,
// strings and values held whole.
package cells

import (
	"net/netip"
	"time"
)

// id is held whole, as a uuid.UUID is.
type id [16]byte

// request carries a pointer to an id, as a request's optional field does.
type request struct {
	name  string
	owner *id
}

type box struct {
	text  string
	n     int
	flag  *bool
	owner *id
	ok    bool
	when  *time.Time
}

func fresh() *box { return &box{} }

// take copies the request whole and keeps its owner.
func (b *box) take(r request) { b.owner = r.owner }

// shared writes through &n, which is n.
func (b *box) shared() {
	n := 1
	p := &n
	*p = 2
	b.n = n
}

// flagged makes a *bool with new(true).
func (b *box) flagged() {
	b.flag = new(true)
	b.ok = *b.flag
}

// owned passes a request that holds &x, and reads the owner back.
func (b *box) owned() {
	x := id{1}
	b.take(request{name: "a", owner: &x})
	b.ok = b.owner != nil && *b.owner == x
}

// zeroed makes a pointer with new(T), which holds the zero value.
func (b *box) zeroed() {
	p := new(int)
	b.n = *p + 3
}

// nilRead reads through a nil pointer.
func (b *box) nilRead() { b.ok = *b.owner == id{} }

// code is an integer type of the package with a value method.
type code int

func (c code) twice() int { return int(c) * 2 }

// literal makes a cell with &id{1}.
func (b *box) literal() {
	p := &id{1}
	b.ok = *p == id{1}
}

// methods call value methods through cells: one of the package, one the
// check reads exactly and one of another package.
func (b *box) methods() {
	c := code(3)
	p := &c
	b.n = p.twice()
	t := new(time.Time)
	d := new(time.Duration)
	b.text = d.String()
	b.ok = t.IsZero()
}

// nilMethod calls a value method through a nil cell.
func (b *box) nilMethod() {
	var p *code
	b.n = p.twice()
}

// loopAddress takes the address of a variable of a for loop with no post
// statement.
func (b *box) loopAddress() {
	for i := 0; i < 2; {
		p := &i
		*p++
	}
}

// resultAddress takes the address of a named result.
func (b *box) resultAddress() (n int) {
	p := &n
	*p = 1
	return n
}

func (b *box) callResultAddress() { b.n = b.resultAddress() }

// resultDeferred returns 1 into a named result whose address it took, and
// the deferred function then adds to it through the pointer and by name.
func (b *box) resultDeferred() (n int) {
	p := &n
	defer func() {
		*p++
		n++
	}()
	return 1
}

func (b *box) callResultDeferred() { b.n = b.resultDeferred() }

// resultBare sets a named result through its address and returns bare.
func (b *box) resultBare() (n int, ok bool) {
	p := &n
	*p = 2
	ok = true
	return
}

func (b *box) callResultBare() { b.n, b.ok = b.resultBare() }

// resultRecovered sets a named result through its address in the deferred
// function that stops its panic.
func (b *box) resultRecovered() (n int) {
	p := &n
	defer func() {
		if recover() != nil {
			*p = 2
		}
	}()
	panic("stop")
}

func (b *box) callResultRecovered() { b.n = b.resultRecovered() }

// resultEach is called twice: each call has a result of its own, which
// starts at zero.
func (b *box) resultEach() (n int) {
	p := &n
	*p += 1
	return
}

func (b *box) callResultEach() {
	b.resultEach()
	b.n = b.resultEach()
}

// build makes a box through a pointer to where it is kept.
func build(to **box) { *to = &box{n: 1} }

// built is a Setup that gives the address of its named result to the
// function that makes what it returns.
func built() (b *box) {
	build(&b)
	return
}

// counted adds one to what Setup made.
func (b *box) counted() { b.n++ }

// addrAddress takes the address of a value of another package held whole.
func (b *box) addrAddress() {
	var a netip.Addr
	p := &a
	b.ok = p != nil
}

// elided makes pointers to ids inside a slice literal, leaving out &id.
func (b *box) elided() {
	ids := []*id{{1}}
	b.ok = ids[0] != nil
}
