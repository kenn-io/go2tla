// Package mixed holds programs whose paths leave values of different kinds in
// one place of the model, which the checker must never order (see boxes.go in
// internal/extract). The generated programs of TestPlacesThatHoldEveryKind, in
// the root package, cover the kinds and the places. These are the ones people
// met.
package mixed

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"go.kenn.io/go2tla"
	number "go.kenn.io/go2tla/internal/scenarios/mixed/number/ids"
	text "go.kenn.io/go2tla/internal/scenarios/mixed/text/ids"
	"go.kenn.io/go2tla/internal/scenariotest"
)

type closedDB struct{}

func (closedDB) Begin(context.Context) (pgx.Tx, error) { return nil, context.Canceled }

// The model once held an interface as a record with the fields t and v, and
// the checker orders a record's fields as it first met their names, which a
// field of the scenario's own could be.
type shelf struct{ v int }

func newShelf() *shelf { return &shelf{} }

func (s *shelf) look() {
	_ = pgx.BeginFunc(context.Background(), closedDB{}, func(pgx.Tx) error { return nil })
	s.v = 1
}

func looked(s *shelf) bool    { return !modelcheck.Done("a") || s.v == 1 }
func notLooked(s *shelf) bool { return s.v == 0 }

// Each of these keeps a number or a text in an interface, and forgets which.
type value struct {
	v     int
	picks map[int]bool
	kept  any
}

type kindThenValue struct {
	t, v  int
	picks map[int]bool
	kept  any
}

type valueThenKind struct {
	v, t  int
	picks map[int]bool
	kept  any
}

func newValue() *value { return &value{picks: map[int]bool{0: true, 1: true}} }

func newKindThenValue() *kindThenValue {
	return &kindThenValue{picks: map[int]bool{0: true, 1: true}}
}

func newValueThenKind() *valueThenKind {
	return &valueThenKind{picks: map[int]bool{0: true, 1: true}}
}

func pick(picks map[int]bool) int {
	for n := range picks {
		return n
	}
	return 0
}

func (s *value) keep() {
	n := pick(s.picks)
	if n == 0 {
		s.kept = 7
	} else {
		s.kept = "a"
	}
	n = 0
	for range 2 {
	}
	s.v = 1
}

func (s *kindThenValue) keep() {
	n := pick(s.picks)
	if n == 0 {
		s.kept = 7
	} else {
		s.kept = "a"
	}
	n = 0
	for range 2 {
	}
	s.v = 1
}

func (s *valueThenKind) keep() {
	n := pick(s.picks)
	if n == 0 {
		s.kept = 7
	} else {
		s.kept = "a"
	}
	n = 0
	for range 2 {
	}
	s.v = 1
}

func valueRule(s *value) bool                   { return !modelcheck.Done("a") || s.v == 1 }
func valueBroken(s *value) bool                 { return s.v == 0 }
func kindThenValueRule(s *kindThenValue) bool   { return !modelcheck.Done("a") || s.v == 1 }
func kindThenValueBroken(s *kindThenValue) bool { return s.v == 0 }
func valueThenKindRule(s *valueThenKind) bool   { return !modelcheck.Done("a") || s.v == 1 }
func valueThenKindBroken(s *valueThenKind) bool { return s.v == 0 }

func TestAFieldNamedAsThePartsOfAnInterface(t *testing.T) {
	t.Run("a library call", func(t *testing.T) {
		held(t, newShelf, (*shelf).look, looked, notLooked)
	})
	t.Run("v", func(t *testing.T) {
		held(t, newValue, (*value).keep, valueRule, valueBroken)
	})
	t.Run("t then v", func(t *testing.T) {
		held(t, newKindThenValue, (*kindThenValue).keep, kindThenValueRule, kindThenValueBroken)
	})
	t.Run("v then t", func(t *testing.T) {
		held(t, newValueThenKind, (*valueThenKind).keep, valueThenKindRule, valueThenKindBroken)
	})
}

// held requires a rule to hold and another to be broken, so a pass is not one
// of a model that does nothing.
func held[T any](t *testing.T, setup func() T, run func(T), rule, broken func(T) bool) {
	t.Helper()
	check := modelcheck.Scenario[T]{Setup: setup, Actors: map[string]func(T){"a": run}, Rules: map[string]func(T) bool{"Holds": rule}}
	check.Verify(t, "")
	check.Rules = map[string]func(T) bool{"Broken": broken}
	check.ExpectViolation(t, "", "Broken")
}

type page struct {
	text string
	ok   bool
}

func label(text string) string {
	_, err := strconv.Atoi(text)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(text)
}

func count(text string) int {
	n, err := strconv.Atoi(text)
	if err != nil {
		return 0
	}
	return n
}

// fill calls two helpers whose frames have as many slots as each other. They
// share a place in the model, since fill has more than 32 slots. Where Atoi
// fails label returns early, so one path is in count while another is still in
// label.
func (p *page) fill() {
	_ = label(p.text)
	_ = count(p.text)
	// These only bring the function over 32 slots.
	c, d, e, f, g, h, i, j := 0, 0, 0, 0, 0, 0, 0, 0
	k, l, m, n, o, q, r, s := 0, 0, 0, 0, 0, 0, 0, 0
	_, _, _, _, _, _, _, _ = c, d, e, f, g, h, i, j
	_, _, _, _, _, _, _, _ = k, l, m, n, o, q, r, s
	p.ok = true
}

func newPage() *page           { return &page{text: "x"} }
func filledIn(p *page) bool    { return !modelcheck.Done("a") || p.ok }
func neverFilled(p *page) bool { return !p.ok }

func TestHelpersWhoseFramesShareAPlace(t *testing.T) {
	held(t, newPage, (*page).fill, filledIn, neverFilled)
}

type token struct{ issued int64 }

func newToken() *token { return &token{} }

func (k *token) stamp(text string) {
	if _, err := strconv.Atoi(text); err == nil {
		k.issued = time.Now().Unix()
	}
	for range 2 {
	}
}

// A number the check does not know stands where a plain number may, so nothing
// can come before it to tell the two apart. The check ends there, and never
// passes.
func TestAnUnknownNumberBesideAKnownOne(t *testing.T) {
	check := modelcheck.Scenario[*token]{
		Setup:  newToken,
		Actors: map[string]func(*token){"a": func(k *token) { k.stamp("x") }},
		Rules:  map[string]func(*token) bool{"Any": func(*token) bool { return true }},
	}
	scenariotest.UnfinishedBecause(t, check, "", "reads time.Time.Unix at", "which the check does not know: give time.Now a stub")
}

// lists makes a list of a number or of a text at one place of a generic
// function, and forgets which.
type lists struct {
	picks map[int]bool
	made  int
}

func newLists() *lists          { return &lists{picks: map[int]bool{0: true, 1: true}} }
func listed(l *lists) bool      { return !modelcheck.Done("a") || l.made == 1 }
func neverListed(l *lists) bool { return l.made == 0 }
func list[T any](v T) int       { return len([]T{v}) }

// The two types have one name in packages of one name.
func (l *lists) ofIDs() {
	n, made := pick(l.picks), 0
	if n == 0 {
		made = list(number.ID(7))
	} else {
		made = list(text.ID("a"))
	}
	n = 0
	for range 2 {
	}
	l.made = made
}

// oneRow is rows with one row, which nothing scans.
type oneRow struct {
	pgx.Rows
	read bool
}

func (r *oneRow) Close()     {}
func (r *oneRow) Err() error { return nil }
func (r *oneRow) Next() bool {
	more := !r.read
	r.read = true
	return more
}

// collect's function captures nothing: an object for what it captured would
// tell the two types apart by itself.
func collect[T any]() int {
	all, _ := pgx.CollectRows(&oneRow{}, func(pgx.CollectableRow) (T, error) {
		var zero T
		return zero, nil
	})
	return len(all)
}

func (l *lists) ofRows() {
	n, made := pick(l.picks), 0
	if n == 0 {
		made = collect[int]()
	} else {
		made = collect[string]()
	}
	n = 0
	for range 2 {
	}
	l.made = made
}

// Each of these declares a type named key, so the two print alike.
func listNumber() int { type key int; return list(key(7)) }
func listText() int   { type key string; return list(key("a")) }

func (l *lists) ofLocalTypes() {
	n, made := pick(l.picks), 0
	if n == 0 {
		made = listNumber()
	} else {
		made = listText()
	}
	n = 0
	for range 2 {
	}
	l.made = made
}

type holder[T any] struct{ v T }

func hold[T any](v T) int {
	h := &holder[T]{v}
	_ = h
	return 1
}

func holdNumber() int { type key int; return hold(key(7)) }
func holdText() int   { type key string; return hold(key("a")) }

func (l *lists) ofGenericStructs() {
	n, made := pick(l.picks), 0
	if n == 0 {
		made = holdNumber()
	} else {
		made = holdText()
	}
	n = 0
	for range 2 {
	}
	l.made = made
}

func TestAPlaceThatMakesListsOfTwoTypes(t *testing.T) {
	t.Run("types two functions declare", func(t *testing.T) {
		held(t, newLists, (*lists).ofLocalTypes, listed, neverListed)
	})
	t.Run("structs of types two functions declare", func(t *testing.T) {
		held(t, newLists, (*lists).ofGenericStructs, listed, neverListed)
	})
	t.Run("types of one name", func(t *testing.T) {
		held(t, newLists, (*lists).ofIDs, listed, neverListed)
	})
	t.Run("collected rows", func(t *testing.T) {
		held(t, newLists, (*lists).ofRows, listed, neverListed)
	})
}

// masks runs code of a generic function read with two types that print alike.
type masks struct {
	low, high int
	sum       int
	c         chan int
	picks     map[int]bool
	zero      bool
	done      bool
}

func newMasks() *masks {
	return &masks{c: make(chan int, 2), picks: map[int]bool{0: true, 1: true}}
}

func mask[T ~uint8 | ~uint16]() func() int {
	return func() int {
		var z T
		return int(^z)
	}
}

// ones is called by a literal, which passes its own type on.
func ones[T ~uint8 | ~uint16]() int {
	var z T
	return int(^z)
}

func maskByCall[T ~uint8 | ~uint16]() func() int { return func() int { return ones[T]() } }

func low() func() int  { type ID uint8; return mask[ID]() }
func high() func() int { type ID uint16; return mask[ID]() }

func (m *masks) call() {
	m.low, m.high = low()(), high()()
	m.done = true
}

func lowByCall() func() int  { type ID uint8; return maskByCall[ID]() }
func highByCall() func() int { type ID uint16; return maskByCall[ID]() }

func (m *masks) callThrough() {
	m.low, m.high = lowByCall()(), highByCall()()
	m.done = true
}

func send[T ~uint8 | ~uint16](c chan int) {
	var z T
	c <- int(^z)
}

func startSend[T ~uint8 | ~uint16](c chan int) { go send[T](c) }

func sendLow(c chan int)  { type ID uint8; startSend[ID](c) }
func sendHigh(c chan int) { type ID uint16; startSend[ID](c) }

func (m *masks) start() {
	sendLow(m.c)
	sendHigh(m.c)
	one := <-m.c
	two := <-m.c
	m.sum = one + two
	m.done = true
}

func empty[T comparable](x T) func() bool {
	return func() bool {
		var z T
		return x == z
	}
}

func emptyNumber() bool { type ID int; return empty(ID(0))() }
func emptyText() bool   { type ID string; return empty(ID(""))() }

func (m *masks) compare() {
	n := pick(m.picks)
	if n == 0 {
		m.zero = emptyNumber()
	} else {
		m.zero = emptyText()
	}
	n = 0
	for range 2 {
	}
	m.done = true
}

// Each value and each go statement runs code read with its own type. The code
// of the first type once ran for both, and a rule Go breaks was proved.
func TestCodeReadWithTypesThatPrintAlike(t *testing.T) {
	m := newMasks()
	m.call()
	m.start()
	m.compare()
	if m.low != 255 || m.high != 65535 || m.sum != 65790 || !m.zero {
		t.Fatalf("Go gives %+v", *m)
	}
	for name, run := range map[string]func(*masks){"a function literal": (*masks).call, "a call in a literal": (*masks).callThrough} {
		t.Run(name, func(t *testing.T) {
			held(t, newMasks, run,
				func(m *masks) bool { return !m.done || m.low == 255 && m.high == 65535 },
				func(m *masks) bool { return !m.done || m.low == m.high })
		})
	}
	t.Run("a goroutine", func(t *testing.T) {
		held(t, newMasks, (*masks).start,
			func(m *masks) bool { return !m.done || m.sum == 65790 },
			func(m *masks) bool { return !m.done || m.sum == 510 })
	})
	t.Run("a captured value", func(t *testing.T) {
		held(t, newMasks, (*masks).compare,
			func(m *masks) bool { return !m.done || m.zero },
			func(m *masks) bool { return !m.done || !m.zero })
	})
}

// ID prints as the types of one name that functions of the package declare.
type ID int

// keeps makes a holder of a type named ID, and says so.
type keeps struct{ made bool }

func newKeeps() *keeps  { return &keeps{} }
func (k *keeps) own()   { _ = hold(ID(7)); k.made = true }
func holdOther() int    { type ID string; return hold(ID("a")) }
func (k *keeps) other() { _ = holdOther(); k.made = true }

// These keep the address of a holder that is a field of a struct with no name.
func ownField() bool {
	s := &struct{ h holder[ID] }{h: holder[ID]{7}}
	p := &s.h
	return p != nil
}

func fieldOther() bool {
	type ID string
	s := &struct{ h holder[ID] }{h: holder[ID]{"a"}}
	p := &s.h
	return p != nil
}

func (k *keeps) ownField()   { k.made = ownField() }
func (k *keeps) otherField() { k.made = fieldOther() }

func anyHolder(k *keeps) bool {
	for _, h := range modelcheck.All[*holder[ID]]() {
		if h != nil {
			return true
		}
	}
	return !k.made
}
func noHolder(k *keeps) bool {
	for _, h := range modelcheck.All[*holder[ID]]() {
		if h != nil {
			return false
		}
	}
	return true
}

// A rule over every holder of an ID does not count one of another type that
// prints the same. The check says so and does not pass.
func TestARuleOverATypeThatPrintsAsAnother(t *testing.T) {
	for name, runs := range map[string][2]func(*keeps){
		"an object of its own": {(*keeps).own, (*keeps).other},
		"a field":              {(*keeps).ownField, (*keeps).otherField},
	} {
		t.Run(name, func(t *testing.T) {
			held(t, newKeeps, runs[0], anyHolder, noHolder)
			check := modelcheck.Scenario[*keeps]{Setup: newKeeps, Actors: map[string]func(*keeps){"a": runs[1]}, Rules: map[string]func(*keeps) bool{"Any": anyHolder}}
			err := check.Check(t.Context(), "")
			if err == nil || !strings.Contains(err.Error(), "modelcheck.All[*holder[ID]]() cannot tell the objects of this type from those of another the scenario makes") {
				t.Errorf("want the rule refused, got: %v", err)
			}
		})
	}
}

// Box is a generic struct, whose type argument the code writes in two ways:
// byte is another name of uint8.
type Box[T any] struct{ N int }

type boxes struct {
	A, B, C *Box[struct{ X uint8 }]
	done    bool
}

func newBoxes() *boxes { return &boxes{} }

func boxMaker[T any]() func(int) *Box[T] {
	return func(n int) *Box[T] { return &Box[T]{n} }
}

func (b *boxes) makeByCall() {
	b.A = boxMaker[struct{ X byte }]()(1)
	b.B = boxMaker[struct{ X uint8 }]()(2)
	b.C = &Box[struct{ X uint8 }]{3}
	b.done = true
}

func (b *boxes) makeDirectly() {
	b.A = &Box[struct{ X uint8 }]{1}
	b.B = &Box[struct{ X byte }]{2}
	b.C = &Box[struct{ X uint8 }]{3}
	b.done = true
}

func atMostThree(*boxes) bool {
	for _, x := range modelcheck.All[*Box[struct{ X uint8 }]]() {
		if x.N > 3 {
			return false
		}
	}
	return true
}

func noTwo(*boxes) bool {
	for _, x := range modelcheck.All[*Box[struct{ X uint8 }]]() {
		if x.N == 2 {
			return false
		}
	}
	return true
}

func noTwoByte(*boxes) bool {
	for _, x := range modelcheck.All[*Box[struct{ X byte }]]() {
		if x.N == 2 {
			return false
		}
	}
	return true
}

// A rule over every object of a type finds each, however the code and the
// rule write the type, and a contract may write it as the code does.
func TestARuleFindsATypeWrittenInTwoWays(t *testing.T) {
	for name, run := range map[string]func(*boxes){"in a shared literal": (*boxes).makeByCall, "directly": (*boxes).makeDirectly} {
		t.Run(name, func(t *testing.T) {
			held(t, newBoxes, run, atMostThree, noTwo)
			held(t, newBoxes, run, atMostThree, noTwoByte)
			check := modelcheck.Scenario[*boxes]{Setup: newBoxes, Actors: map[string]func(*boxes){"a": run}}
			for _, spelled := range []string{"Box[struct{X byte}]", "Box[struct{X uint8}]"} {
				contract := scenariotest.Contract(t, "Boxes", "EXTENDS GoData, FiniteSets\nThree == GoDone(\"a\") => Cardinality(GoObjects(\""+spelled+"\")) = 3\n", "INVARIANT Three")
				check.Verify(t, contract)
				broken := scenariotest.Contract(t, "Boxes", "EXTENDS GoData, FiniteSets\nTwo == GoDone(\"a\") => Cardinality(GoObjects(\""+spelled+"\")) = 2\n", "INVARIANT Two")
				check.ExpectViolation(t, broken, "Two")
			}
		})
	}
}
