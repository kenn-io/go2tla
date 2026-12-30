// Package fieldcells holds the fixtures that test the layout of fields
// that live in cells of their own. A test of the extract package says
// which fields do, before code that keeps a field's address is read.
package fieldcells

import "go.kenn.io/go2tla/internal/scenarios/fieldcells/helper"

// Inner is a struct held by value in Box, whose field B lives in a cell
// named after Box's object, as "/A.B".
type Inner struct {
	B int
	C string
}

// Org is a struct field of Box that lives in a cell, an object that holds
// its record, whose field ID lives in a cell of its own.
type Org struct {
	Done bool
	ID   int
}

// Box holds the fields: N, A.B, Org and Org.ID live in cells.
type Box struct {
	N      int
	A      Inner
	Org    Org
	Others int
	OK     bool
	Part   struct{ N int }
}

// NewBox makes a Box.
func NewBox() *Box { return &Box{} }

// Global is a package variable of Box, made before Setup.
var Global Box

// Sum reads every field of a copy of the box.
func (b Box) Sum() int { return b.N*1000 + b.A.B*100 + b.Org.ID*10 + len(b.A.C) }

// Fields writes and reads each field where it is.
func (b *Box) Fields() {
	b.N = 3
	b.A.B = 4
	b.A.C = "c"
	b.Org.Done = true
	b.Org.ID = 5
	b.Others = b.N*1000 + b.A.B*100 + b.Org.ID*10 + len(b.A.C)
	b.OK = b.Org.Done
}

// Whole reads the box and a struct in it whole, changes the copies, and
// stores them back.
func (b *Box) Whole() {
	b.Fields()
	first := b.Sum()
	var s Summer = b
	viaInterface := s.Sum()
	c := *b
	c.N++
	c.Org.ID++
	a := b.A
	a.B += 10
	*b = c
	b.A = a
	b.OK = c.N == 4 && b.A.B == 14 && b.Org.ID == 6 && first == viaInterface
	b.Others = first*100000 + b.Sum()
}

// Summer is what Sum is a method of.
type Summer interface{ Sum() int }

// Loop copies a variable of a for loop, which lives in an object, into
// the next turn's.
func (b *Box) Loop() {
	var last *Box
	for x := (Box{}); x.Others < 2; x.Others++ {
		x.N += 10
		x.A.B++
		last = &x
	}
	b.Others = last.N*100 + last.A.B
	b.OK = last.Others == 1
}

// Made makes new boxes with &Box{...} and new, and copies one into b.
func (b *Box) Made() {
	p := &Box{N: 7, A: Inner{B: 8}, Org: Org{ID: 9}}
	q := new(Box)
	q.N = p.N + 1
	*b = *p
	b.Others = q.N*1000 + p.Sum()
	b.OK = b.Sum() == p.Sum()
}

// Local takes the address of a local box, which then lives in an object.
func (b *Box) Local() {
	var s Box
	s.N = 2
	s.A.B = 3
	q := &s
	q.N++
	q.Org.ID = 4
	b.Others = s.Sum()
	b.OK = s.N == 3
}

// Shared writes and reads the package variable.
func (b *Box) Shared() {
	Global.N = 9
	Global.A.B = 1
	b.Others = Global.Sum()
	b.OK = Global.N == 9
}

// Read is a rule that reads the fields where they live, once Fields ran.
func Read(b *Box) bool { return !b.OK || b.N == 3 && b.A.B == 4 && b.Org.ID == 5 && b.Org.Done }

// Unread is Read's control: it expects N unwritten.
func Unread(b *Box) bool { return !b.OK || b.N == 0 }

// Copied is a rule that copies a struct whose field lives in a cell.
func Copied(b *Box) bool {
	a := b.A
	return !b.OK || a.B == 4
}

// CopiedStale is Copied's control: it expects the field unwritten.
func CopiedStale(b *Box) bool {
	a := b.A
	return !b.OK || a.B == 0
}

// Filled has a function of another package of the module write a field
// that lives in a cell.
func (b *Box) Filled() {
	helper.Fill(&b.Part)
	b.Others = b.Part.N
	b.OK = true
}

// NilPair assigns through a nil pointer in an assignment of two, which
// stops the program.
func (b *Box) NilPair() {
	var q *Box
	x := 0
	x, q.N = 1, 2
	b.Others = x
}

// Blanked has a field named _ of a struct whose field lives in a cell.
type Blanked struct {
	A Inner
	_ Inner
}

// Blank makes one and writes the field.
func (b *Box) Blank() {
	p := &Blanked{}
	p.A.B = 6
	b.Others = p.A.B
	b.OK = true
}

// Paren takes the address of N in parentheses, as another name for it.
func (b *Box) Paren() {
	p := (&b.N)
	*p = 3
	b.OK = true
}
