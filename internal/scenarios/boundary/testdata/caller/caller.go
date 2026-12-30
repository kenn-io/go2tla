package caller

import (
	"context"
	"log"
	"sync"
	"time"

	"go.kenn.io/go2tla"

	"go.kenn.io/go2tla/internal/scenarios/boundary/testdata/library"
)

type box struct {
	a, b int
	p    *candidate
	ok   bool
}

func setup() *box    { return &box{} }
func unequal(b *box) { b.ok = library.Two() != library.Other() }
func greater(b *box) { one := library.One(); b.ok = library.Other() > one }
func disjunction(b *box) {
	s, one := library.Other(), library.One()
	b.ok = s == -1 || s == 0 || s == one
}
func overwrite(b *box) {
	b.ok = library.Two() == 2
	if library.Other() == 2 {
		b.ok = false
	}
}
func independent(b *box) { b.a = library.Two(); b.b = library.Other() }
func rule(b *box) bool   { return b.a != b.b }
func alias(b *box)       { p := &b.a; *p = library.Two(); b.ok = b.a != library.Other() }
func helper(n int) int   { return n }
func argument(b *box)    { b.ok = helper(library.Two()) != library.Other() }
func threshold(b *box)   { b.ok = library.Large(library.Other()) }
func timeout(b *box) {
	ctx, cancel := context.WithTimeout(context.Background(), 0)
	expired := ctx.Err() != nil
	cancel()
	b.ok = library.Forward(expired)
}
func after(b *box) {
	b.a = library.Two()
	start := time.Now()
	if time.Now().Equal(start) {
		b.a = 0
	}
}

func setupFollowed() *box { return &box{a: library.Two()} }
func first(b *box)        { b.a = library.Two() }
func second(b *box)       { b.a = library.Other() }
func stub() int           { return library.Number() }
func split(b *box) bool {
	return !modelcheck.Done("a") || b.b == -1 || b.b == 0 || (b.b == 1 && b.a == 1)
}
func readA(b *box) bool { return b.a == 2 }
func readB(b *box) bool { return b.b == 2 }
func complete(b *box) {
	if library.Other() == 2 {
		return
	}
	b.a = 2
}
func completed(b *box) bool { return !modelcheck.Done("a") || b.a == 2 }
func choose(b *box) {
	b.a = library.Two()
	switch library.Other() {
	case 2:
		b.a = 0
	}
}
func waiting(b *box) {
	ctx, cancel := context.WithTimeout(context.Background(), 0)
	b.a = library.Two()
	select {
	case <-ctx.Done():
		b.a = 0
	default:
	}
	cancel()
}

func exitElse(b *box) {
	b.a = library.Two()
	if library.Other() == 2 {
	} else {
		return
	}
	b.a = 0
}
func exitSwitch(b *box) {
	b.a = library.Two()
	switch library.Other() {
	case 2:
	default:
		return
	}
	b.a = 0
}
func stored(b *box) { f := helper; b.ok = f(library.Two()) != library.Other() }
func choice(b *box) {
	b.a = library.Two()
	f := func() {}
	if library.Other() == 2 {
		f = func() { b.a = 0 }
	}
	f()
}
func last(ns ...int) int   { return ns[len(ns)-1] }
func packed(b *box)        { b.ok = last(0, library.Other()) != library.Two() }
func worker(b *box, n int) { b.a = n }
func spawned(b *box)       { b.a = library.Two(); go worker(b, library.Other()) }
func address(b *box) *int  { return &b.a }
func returned(b *box)      { p := address(b); *p = library.Other(); b.ok = b.a != library.Two() }
func removed(b *box) {
	m := map[int]int{2: 2}
	delete(m, library.Other())
	b.ok = m[2] != library.Two()
}
func copied(b *box)   { s := []int{0}; copy(s, []int{library.Other()}); b.ok = s[0] != library.Two() }
func selected(b *box) { f := library.Two; b.a = f(); b.ok = b.a != library.Other() }
func loops(b *box) {
	b.a = library.Two()
	for i := 0; i < b.a; i++ {
	}
	for j := 0; j < library.Other(); j++ {
	}
}

func skip(b *box) {
	for i := 0; i < 2; i++ {
		if library.Other() == 2 {
			continue
		}
		b.ok = library.Two() == 2
	}
}
func logging(b *box) { log.Print(library.Two()); b.a = 2 }

var offset int

func global(b *box) { b.a = library.Two() + offset }

func outer(b *box)     { b.a = library.Outer() }
func replacement() int { return 3 }

func namedAddr(b *box) (p *int)     { p = &b.a; return }
func tupleAddr(b *box) (*int, bool) { return &b.a, true }
func namedWrite(b *box)             { p := namedAddr(b); *p = library.Other(); b.ok = b.a != library.Two() }
func tupleWrite(b *box)             { p, _ := tupleAddr(b); *p = library.Other(); b.ok = b.a != library.Two() }

var table = map[int]int{}
var shared = table

func globalWrite(b *box) { shared[0] = library.Other(); b.ok = table[0] != library.Two() }
func launched(b *box) {
	var group sync.WaitGroup
	b.a = library.Two()
	if library.Other() == 2 {
		group.Go(func() { b.a = 0 })
	}
	group.Wait()
}
func pair() (int, int)          { return 0, library.Other() }
func tail(_ int, ns ...int) int { return ns[0] }
func forwarded(b *box)          { b.ok = tail(pair()) != library.Two() }
func repeat(b *box) {
	for i := 0; i < 2; i++ {
		b.a += library.Two()
		if library.Other() == 2 {
			break
		}
	}
}
func separateBreak(b *box) {
	for i := 0; i < 2; i++ {
		if library.Other() == 2 {
			break
		}
	}
	b.a = library.Two()
}

type number int

func (n number) value() int { return int(n) }
func expression(b *box)     { f := number.value; b.ok = f(number(library.Two())) != library.Other() }

type dict map[int]int

func (d dict) set(n int) { d[0] = n }
func bound(b *box)       { d := dict{}; f := d.set; f(library.Other()); b.ok = d[0] != library.Two() }
func detached(b *box) {
	b.a = library.Two()
	go func() {
		for i := 0; i < library.Other(); i++ {
		}
	}()
}

func labeled(b *box) {
outer:
	for i := 0; i < 2; i++ {
		for j := 0; j < 2; j++ {
			if library.Other() == 2 {
				break outer
			}
		}
		b.a = library.Two()
	}
}
func (d dict) fill() { d[0] = library.Other() }
func boundLaunch(b *box) {
	d := dict{}
	var wg sync.WaitGroup
	wg.Go(d.fill)
	wg.Wait()
	b.ok = d[0] != library.Two()
}
func setStub(d dict, n int) { d[0] = n }
func early(b *box) {
	for i := 0; i < 2; i++ {
		b.a += library.Two()
		if library.Other() == 2 {
			return
		}
	}
}

type setter func(int)

func converted(b *box) {
	d := dict{}
	f := setter(d.set)
	f(library.Other())
	b.ok = d[0] != library.Two()
}
func writePair(b *box, a, n int) { b.a = a; b.b = n }
func independentLaunch(b *box)   { go writePair(b, library.Two(), library.Other()) }

type candidate struct{ n int }

func allocateCandidate(b *box) {
	b.a = library.Two()
	if library.Other() == 2 {
		item := &candidate{}
		b.ok = item != nil
	}
}
func allCandidates(b *box) bool {
	for _, item := range modelcheck.All[*candidate]() {
		if item.n == 0 && b.a == 2 {
			return false
		}
	}
	return true
}
func allBoxes(_ *box) bool {
	for _, item := range modelcheck.All[*box]() {
		if item.a == item.b {
			return false
		}
	}
	return true
}

func (number) tail(_ int, ns ...int) int { return ns[0] }
func methodPair(b *box)                  { b.ok = number(0).tail(pair()) != library.Two() }
func unboxWorker(b *box, x any, a, n int, group *sync.WaitGroup) {
	defer group.Done()
	b.a = a
	d, ok := x.(dict)
	if !ok {
		return
	}
	d[0] = n
}
func boxedWorker(b *box) {
	d := dict{}
	var group sync.WaitGroup
	group.Add(1)
	go unboxWorker(b, d, library.Two(), library.Other(), &group)
	group.Wait()
	b.ok = d[0] != b.a
}
func byteCopy(b *box) {
	s := "xx"
	p := []byte(s)
	if library.Other() == 2 {
		p[0] = 'y'
	}
	b.ok = len(s) == library.Two()
}

type holder struct{ item candidate }

func fieldCell(b *box) {
	b.a = library.Two()
	if library.Other() == 2 {
		h := &holder{}
		b.p = &h.item
	}
}
func escapedRange(b *box) {
	b.a = library.Two()
	xs := []candidate{}
	if library.Other() == 2 {
		xs = append(xs, candidate{})
	}
	for _, item := range xs {
		b.p = &item
	}
}
func keep(b *box, v candidate) { b.p = &v }
func drop(*box, candidate)     {}
func escapedParam(b *box) {
	b.a = library.Two()
	f := drop
	if library.Other() == 2 {
		f = keep
	}
	f(b, candidate{})
}
func beforeCond(b *box) {
	b.a = library.Two()
	if item := (&candidate{}); library.Other() == 2 {
		b.p = item
	}
}

type wrapper struct{ d dict }

func switchWorker(b *box, x any, a, n int, group *sync.WaitGroup) {
	defer group.Done()
	b.a = a
	switch d := x.(type) {
	case dict:
		d[0] = n
	}
}
func wrappedWorker(b *box, x any, a, n int, group *sync.WaitGroup) {
	defer group.Done()
	b.a = a
	h, ok := x.(wrapper)
	if !ok {
		return
	}
	h.d[0] = n
}
func switched(b *box) {
	d := dict{}
	var group sync.WaitGroup
	group.Add(1)
	go switchWorker(b, d, library.Two(), library.Other(), &group)
	group.Wait()
	b.ok = d[0] != b.a
}
func wrapped(b *box) {
	d := dict{}
	var group sync.WaitGroup
	group.Add(1)
	go wrappedWorker(b, wrapper{d}, library.Two(), library.Other(), &group)
	group.Wait()
	b.ok = d[0] != b.a
}
func localHolder(b *box) {
	b.a = library.Two()
	if library.Other() == 2 {
		var h holder
		b.p = &h.item
	}
}
func condition(b *box) bool {
	b.a += library.Two()
	b.b++
	return b.b < 2
}
func conditionLoop(b *box) {
	for condition(b) {
		if library.Other() == 2 {
			break
		}
	}
}

func importedError(b *box)  { b.ok = library.Two() == 2 && library.StartupErr != nil }
func sentinel(b *box)       { b.ok = library.Two() == 2 && context.Canceled != nil }
func importedReader(b *box) { b.ok = library.Two() == 2 && library.StartupReader != nil }
