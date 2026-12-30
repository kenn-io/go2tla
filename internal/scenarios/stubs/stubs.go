// Package stubs holds the fixtures for calls the check cannot read, which
// a stub stands in for, and for the calls of the standard library it reads
// with none.
package stubs

import (
	"errors"
	"fmt"
	"math/rand"
	"strconv"
	"time"
)

// Clock is an interface no type of the package implements.
type Clock interface{ Now() int }

// Namer has an implementer in the package, label, and one outside it,
// time.Month.
type Namer interface{ String() string }

type label struct{ text string }

func (l *label) String() string { return "label " + l.text }

type box struct {
	namer Namer
	clock Clock
	out   int
	text  string
	ok    bool
}

func fresh() *box { return &box{} }

// roll takes a random number below 10.
func (b *box) roll() { b.out = rand.Intn(10) }

// tick reads the clock.
func (b *box) tick() { b.out = b.clock.Now() }

// failures makes errors and compares them.
func (b *box) failures() {
	e := errors.New("taken")
	f := e
	g := errors.New("taken")
	b.ok = e == f && e != g && e != nil && e.Error() == "taken"
}

// texts builds text with fmt.Sprintf and strconv.Itoa.
func (b *box) texts() {
	b.text = fmt.Sprintf("leader %s/%d %t %v%%", "a", 3, true, 4) + strconv.Itoa(42)
}

// hex uses a verb the check does not read.
func (b *box) hex() { b.text = fmt.Sprintf("%x", "ab") }

// named calls String on what the namer holds: a label of the package, or
// a time.Month of another.
func (b *box) named() { b.text = b.namer.String() }

func labelled() *box { return &box{namer: &label{text: "x"}} }

func monthly() *box { return &box{namer: time.March} }

// wrapped describes an error with fmt.Sprint, which takes a variable
// number of arguments.
func (b *box) wrapped() { b.text = describe("jobs", errors.New("taken")) }

// describe is a function of the package that a stub can stand in for.
func describe(group string, err error) string {
	return fmt.Sprint("campaign ", group, ": ", err)
}

// level formats itself with Format, which fmt.Sprintf calls for %v.
type level int

func (v level) Format(f fmt.State, verb rune) { fmt.Fprint(f, "high") }

func (b *box) leveled() { b.text = fmt.Sprintf("%v", level(2)) }

// leaseID and term have no methods, so fmt.Sprintf prints what they are
// made of.
type (
	leaseID string
	term    int
)

func (b *box) ids() { b.text = fmt.Sprintf("%s-%d", leaseID("x"), term(3)) }

// counter has a method only on its pointer, which fmt does not call: it
// prints as the number it is.
type counter int

func (c *counter) bump() { *c++ }

func (b *box) counters() { b.text = fmt.Sprintf("%d", counter(1)) }

// count takes a variable number of arguments.
func count(xs ...any) int { return len(xs) }

func (b *box) counted() { b.out = count(1) }

// gauge has a method with a value receiver, called through a nil pointer.
type gauge struct{ n int }

func (g gauge) read() int { return g.n }

func (b *box) nilRead() {
	var g *gauge
	b.out = g.read()
}
