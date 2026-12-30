// Package structs is a fixture for scenario checks: code that holds structs
// by value. Each method stores a number in out, and comes with a control
// that changes one thing and stores another number. The test runs every
// method for real, and requires the model to store what Go stored.
package structs

import "go.kenn.io/go2tla/internal/scenarios/structs/kept"

type point struct{ x, y int }

type line struct {
	from, to point
	name     string
}

type inner struct{ n int }

// get reads its receiver, a copy.
func (i inner) get() int { return i.n }

// bumped changes its receiver, which is its own copy, and returns it.
func (i inner) bumped() inner {
	i.n++
	return i
}

// seven never reads its receiver.
func (i inner) seven() int { return 7 }

// bump changes what its receiver points to.
func (i *inner) bump() { i.n++ }

// wrap embeds a struct by value, and link embeds a pointer to one.
type wrap struct {
	inner
	label string
}

type link struct {
	*inner
	tag string
}

type box struct {
	out    int
	at     point
	seg    line
	w      wrap
	l      link
	cur    *inner
	byName map[string]point
	tags   map[string]tag
	far    kept.Outer
}

// A copy does not follow a later write to what it was copied from.
func (b *box) copyKeeps() {
	p := point{x: 40, y: 2}
	q := p
	p.x = 100
	b.out = q.x + q.y
}

func (b *box) copyKeepsControl() {
	p := point{x: 40, y: 2}
	p.x = 100
	q := p
	b.out = q.x + q.y
}

// A field of a struct in a struct is written where it is, in a local and in
// an object.
func (b *box) nestedWrite() {
	var l line
	l.from.x = 40
	l.to = point{y: 2}
	l.name = "a"
	b.seg = l
	b.seg.to.x = 5
	b.seg.to.x -= 5
	b.out = b.seg.from.x + b.seg.to.y + b.seg.to.x + l.to.x
}

func (b *box) nestedWriteControl() {
	var l line
	l.from.x = 40
	l.to = point{y: 2}
	l.name = "a"
	b.seg = l
	b.seg.to.x = 5
	b.out = b.seg.from.x + b.seg.to.y + b.seg.to.x + l.to.x
}

// Two structs are equal when every field is, the fields of a struct in
// them too.
func (b *box) equal() {
	p, q := point{1, 2}, point{1, 2}
	first := line{from: p, name: "a"}
	second := line{from: q, name: "a"}
	if p == q && first == second && p != (point{2, 1}) {
		b.out = 42
	}
}

func (b *box) equalControl() {
	p, q := point{1, 2}, point{1, 2}
	first := line{from: p, name: "a"}
	second := line{from: q, name: "b"}
	if p == q && first == second && p != (point{2, 1}) {
		b.out = 42
	}
}

// A field of an embedded struct is read and written by its own name.
func (b *box) promotedField() {
	b.w = wrap{inner: inner{n: 40}, label: "w"}
	b.w.n += 2
	b.out = b.w.n + b.w.inner.n - 42
}

func (b *box) promotedFieldControl() {
	b.w = wrap{inner: inner{n: 40}, label: "w"}
	b.w.n += 2
	b.w.inner.n++
	b.out = b.w.n + b.w.inner.n - 42
}

// A method with a value receiver changes its own copy.
func (b *box) valueReceiver() {
	i := inner{n: 41}
	j := i.bumped()
	b.out = j.n + i.n - 41
}

func (b *box) valueReceiverControl() {
	i := inner{n: 41}
	j := i.bumped().bumped()
	b.out = j.n + i.n - 41
}

// Called through a pointer, a method with a value receiver gets a copy of
// what the pointer points to, made at the call.
func (b *box) throughAPointer() {
	b.cur.n = 41
	c := b.cur.bumped()
	b.out = c.n + b.cur.n - 41
}

func (b *box) throughAPointerControl() {
	b.cur.n = 41
	b.cur.bump()
	b.out = b.cur.get() + b.cur.n - 41
}

// A method of an embedded struct is called by its own name: on a copy of a
// struct embedded by value, and on the pointer of one embedded as a pointer.
func (b *box) promotedMethods() {
	b.w.inner.n = 20
	b.l = link{inner: &inner{n: 20}, tag: "t"}
	b.l.bump()
	b.out = b.w.get() + b.l.inner.get() + b.l.inner.n - 20
}

func (b *box) promotedMethodsControl() {
	b.w.inner.n = 20
	b.l = link{inner: &inner{n: 20}, tag: "t"}
	b.out = b.w.get() + b.l.inner.get() + b.l.inner.n - 20
}

// With the pointer embedded, the field and the methods of what it points
// to are used by their own names: b.l.n is b.l.inner.n.
func (b *box) throughAnEmbeddedPointer() {
	b.l = link{inner: &inner{n: 20}, tag: "t"}
	b.l.n++
	b.l.n += b.l.seven() - 7
	b.out = b.l.n + b.l.get()
}

func (b *box) throughAnEmbeddedPointerControl() {
	b.l = link{inner: &inner{n: 20}, tag: "t"}
	b.l.n++
	b.l.n += b.l.seven() - 6
	b.out = b.l.n + b.l.get()
}

// A struct read from a map is a copy, and one stored in a map is too.
func (b *box) inAMap() {
	b.byName = map[string]point{"a": {x: 40}}
	p := b.byName["a"]
	p.y = 2
	b.byName["b"] = p
	p.y = 9
	b.out = b.byName["b"].x + b.byName["b"].y + b.byName["a"].y + b.byName["c"].x
}

func (b *box) inAMapControl() {
	b.byName = map[string]point{"a": {x: 40}}
	p := b.byName["a"]
	p.y = 2
	b.byName["a"] = p
	b.byName["b"] = p
	b.out = b.byName["b"].x + b.byName["b"].y + b.byName["a"].y + b.byName["c"].x
}

func moved(p point, by int) point {
	p.x += by
	return p
}

// A struct passed to a function, and one a function returns, is a copy.
func (b *box) passed() {
	p := point{x: 2}
	q := moved(p, 40)
	b.out = q.x + p.x - 2
}

func (b *box) passedControl() {
	p := point{x: 2}
	p = moved(p, 40)
	b.out = p.x + p.x - 2
}

// A struct that was never given a value has every field at zero, and a
// field can be read from a struct as it is written.
func (b *box) zeroAndLiteral() {
	var p point
	var l line
	b.out = p.x + l.to.y + point{x: 42}.x
}

func (b *box) zeroAndLiteralControl() {
	var p point
	var l line
	b.out = p.x + l.to.y + point{x: 41}.x
}

// The fields of one struct trade their values in one statement.
func (b *box) swap() {
	p := point{x: 2, y: 40}
	p.x, p.y = p.y, p.x
	b.at = p
	b.at.x, b.at.y = b.at.y+b.at.x, b.at.x
	b.out = b.at.x + b.at.y - 40
}

func (b *box) swapControl() {
	p := point{x: 2, y: 40}
	p.x, p.y = p.y, p.x
	b.at = p
	b.at.x = b.at.y + b.at.x
	b.at.y = b.at.x
	b.out = b.at.x + b.at.y - 40
}

// A method with a value receiver called on a nil pointer stops the program
// at the call, though the method never reads its receiver.
func (b *box) valueReceiverOnNil() {
	b.cur = nil
	b.out = b.cur.seven()
}

// A field read through an embedded pointer that is nil stops the program.
func (b *box) fieldThroughNil() {
	b.l = link{tag: "t"}
	b.out = b.l.n
}

// A method with a pointer receiver is called on an embedded pointer that is
// nil, and stops the program where it reads through it.
func (b *box) methodThroughNil() {
	b.l = link{tag: "t"}
	b.l.bump()
}

// The embedded pointer is in a struct of another package, behind an
// embedded field this package may not name. Its field is used by its own
// name all the same.
func (b *box) throughAnotherPackage() {
	b.far.Leaf = &kept.Leaf{N: 41}
	b.far.N++
	b.out = b.far.N
}

func (b *box) throughAnotherPackageControl() {
	b.far.Leaf = &kept.Leaf{N: 41}
	b.out = b.far.N
}

type small struct{ n int8 }

func (b *box) no() bool  { return false }
func (b *box) yes() bool { return true }

// The right side of a false && is not evaluated, so neither is the
// conversion in it, which leaves the range of int8.
func (b *box) skippedConversion() {
	v := 300
	n, ok := b.out, b.no() && small{n: int8(v)}.n == 0
	if !ok {
		b.out = n + 42
	}
}

// With the left side true, Go converts, and the model cannot follow it.
func (b *box) reachedConversion() {
	v := 300
	n, ok := b.out, b.yes() && small{n: int8(v)}.n == 0
	if !ok {
		b.out = n + 42
	}
}

// tag embeds a pointer, so a field of it is reached through the pointer,
// also in a map's entry.
type tag struct{ *cell }

func (b *box) throughAMapEntry() {
	b.tags = map[string]tag{"k": {&cell{}}}
	b.tags["k"].n = 42
	b.out = b.tags["k"].n
}

func (b *box) throughAMapEntryControl() {
	b.tags = map[string]tag{"k": {&cell{}}}
	b.tags["k"].n = 41
	b.out = b.tags["k"].n
}

// With no map, the entry reads as the zero tag, whose pointer is nil: the
// store before it is done, and the program stops at the nil pointer.
func (b *box) throughANilMap() {
	b.out, b.tags["k"].n = 42, 1
}

func (b *box) tagOf() tag { return b.tags["k"] }

// A call's result is no place to assign into, but its embedded pointer is.
func (b *box) throughACallResult() {
	b.tags = map[string]tag{"k": {&cell{}}}
	b.tagOf().n = 42
	b.out = b.tags["k"].n
}

func (b *box) throughACallResultControl() {
	b.tags = map[string]tag{"k": {&cell{}}}
	b.tagOf().n = 40
	b.out = b.tags["k"].n
}
