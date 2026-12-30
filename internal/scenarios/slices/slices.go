// Package slices is a fixture for scenario checks: code that keeps its data
// in slices. Each method stores a number in out, and comes with a control
// that changes one thing and stores another number. The test runs every
// method for real, and requires the model to store what Go stored.
package slices

import "sync"

type item struct{ n int }

type box struct {
	mu    sync.Mutex
	out   int
	list  []int
	items []item
	byKey map[string]int
	named map[string][]int
}

// A nil slice has no elements, and append gives it some.
func (b *box) appendToNil() {
	var s []int
	if s == nil && len(s) == 0 {
		s = append(s, 40)
		s = append(s, 1, 1)
	}
	if s != nil {
		b.out = s[0] + s[1] + s[2] + len(s) - 3
	}
}

func (b *box) appendToNilControl() {
	var s []int
	if s == nil && len(s) == 0 {
		s = append(s, 40)
		s = append(s, 1)
	}
	if s != nil {
		b.out = s[0] + s[1] + len(s)
	}
}

// A slice as it is written holds its elements, and is not nil when it has
// none.
func (b *box) literal() {
	s := []int{30, 10}
	empty := []int{}
	if empty != nil {
		b.out = s[0] + s[1] + len(s) + len(empty)
	}
}

func (b *box) literalControl() {
	s := []int{30, 10, 1}
	empty := []int{}
	if empty != nil {
		b.out = s[0] + s[1] + len(s) + len(empty)
	}
}

// make gives a slice of zeros of the length it is asked for.
func (b *box) made() {
	s := make([]int, 2)
	t := make([]int, 0, 3)
	b.out = len(s)*20 + s[0] + s[1] + len(t) + 2
}

func (b *box) madeControl() {
	s := make([]int, 3)
	t := make([]int, 0, 3)
	b.out = len(s)*20 + s[0] + s[1] + len(t) + 2
}

// A loop over a slice has a turn for each element, with its index.
func (b *box) ranged() {
	s := []int{10, 20, 9}
	for i, v := range s {
		b.out += v + i
	}
}

func (b *box) rangedControl() {
	s := []int{10, 20, 9}
	for i := range s {
		b.out += i
	}
}

// An append within the capacity of the array writes into the array, so two
// slices of one array see it: second's element is where first's is.
func (b *box) sharedArray() {
	a := make([]int, 0, 2)
	first := append(a, 1)
	second := append(a, 2)
	b.out = first[0]*20 + second[0]
}

// With no room, each append gets an array of its own.
func (b *box) sharedArrayControl() {
	a := make([]int, 0, 0)
	first := append(a, 1)
	second := append(a, 2)
	b.out = first[0]*20 + second[0]
}

// The loop reads its slice once: an append to the variable adds no turn.
// Each turn reads its element from the array as it is then, so it sees what
// an append through another slice of the array wrote there.
func (b *box) rangeReadsOnce() {
	a := make([]int, 1, 3)
	s := append(a, 1, 1)
	for i, v := range s {
		s = append(s, 100)
		if i == 0 {
			a = append(a, 39)
		}
		b.out += v
	}
	b.out += len(s) - 4
}

func (b *box) rangeReadsOnceControl() {
	a := make([]int, 1, 3)
	s := append(a, 1, 1)
	for _, v := range s {
		s = append(s, 100)
		b.out += v
	}
	b.out += len(s) - 4
}

// append with nothing to add gives back what it was given: nil stays nil.
func (b *box) appendNothing() {
	var s, none []int
	s = append(s, none...)
	t := []int{40, 2}
	t = append(t, s...)
	if s == nil {
		b.out = t[0] + t[1] + len(t) - 2
	}
}

func (b *box) appendNothingControl() {
	var s []int
	s = append(s, 1)
	t := []int{40, 2}
	t = append(t, s...)
	if s != nil {
		b.out = t[0] + t[1] + len(t) - 2
	}
}

// The elements of another slice are appended one by one.
func (b *box) appendAll() {
	s := []int{40}
	t := []int{1, 1}
	s = append(s, t...)
	b.out = s[0] + s[1] + s[2]
}

func (b *box) appendAllControl() {
	s := []int{40}
	t := []int{1, 1}
	s = append(s, t[0])
	b.out = s[0] + s[1]
}

// A slice in a field, a slice of structs, and slices in a map.
func (b *box) kept() {
	b.list = append(b.list, 30)
	b.items = append(b.items, item{n: 10})
	b.named = map[string][]int{"a": {1}}
	b.named["a"] = append(b.named["a"], 1)
	b.out = b.list[0] + b.items[0].n + b.named["a"][0] + b.named["a"][1] + len(b.named["b"])
}

func (b *box) keptControl() {
	b.list = append(b.list, 30)
	b.items = append(b.items, item{n: 10})
	b.named = map[string][]int{"a": {1}}
	b.named["b"] = append(b.named["a"], 1)
	b.out = b.list[0] + b.items[0].n + b.named["a"][0] + len(b.named["a"]) + len(b.named["b"])
}

// An index past the end stops the program.
func (b *box) pastTheEnd() {
	s := []int{1}
	i := 1
	b.out = s[i]
}

// So does one below zero, and an index into a nil slice.
func (b *box) belowZero() {
	s := []int{1}
	i := 0
	i--
	b.out = s[i]
}

func (b *box) intoNil() {
	var s []int
	i := 0
	b.out = s[i]
}

// make stops the program when its length is below zero, and when it is
// above its capacity.
func (b *box) makeBelowZero() {
	n := 0
	n--
	b.out = len(make([]int, n))
}

func (b *box) makeAboveCapacity() {
	n := 2
	b.out = len(make([]int, n, n-1))
}

// Go does not say how much room append leaves when it moves a slice to a
// new array. With room, the two appends below write one element of one
// array, and the later one stays. With none, each gets an array of its own.
func (b *box) openCapacity() {
	var x []int
	x = append(x, 1)
	y := x
	x = append(x, 2)
	y = append(y, 3)
	b.out = x[1] + len(y) - 2
}

// The read of first[0] comes after the append beside it, and
// the append writes that element.
func (b *box) readBesideAnAppend() {
	a := make([]int, 0, 1)
	first := append(a, 1)
	b.out = first[0] + append(a, 2)[0]
}

// collect appends every key of the map under one hold of the lock, in the
// order the loop produces them.
func (b *box) collect() {
	b.mu.Lock()
	for _, v := range b.byKey {
		b.list = append(b.list, v)
	}
	b.mu.Unlock()
}

type cell struct{ n int }

// Only a slice with no array is nil: one written empty or made empty has an
// array. A store through a pointer kept in a slice writes the object.
func (b *box) compared() {
	var s []int
	empty := []int{}
	made := make([]int, 0)
	none := append(s, empty...)
	if s == nil && empty != nil && made != nil && none == nil {
		b.out = 40
	}
	cells := []*cell{{n: 1}}
	cells[0].n = 2
	b.list = append(b.list, 5)
	b.list = nil
	b.out += cells[0].n + len(b.list)
}

func (b *box) comparedControl() {
	var s []int
	empty := []int{}
	made := make([]int, 0)
	none := append(s, 1)
	if s == nil && empty != nil && made != nil && none == nil {
		b.out = 40
	}
	cells := []*cell{{n: 1}}
	cells[0].n = 2
	b.list = append(b.list, 5)
	b.out += cells[0].n + len(b.list)
}

// collectUntil stops at the key with the value 7, so its orders end at
// different turns: the ones that meet 7 early end while the others go on.
func (b *box) collectUntil() {
	b.mu.Lock()
	for _, v := range b.byKey {
		b.list = append(b.list, v)
		if v == 7 {
			break
		}
	}
	b.mu.Unlock()
}

// array is a struct with the name of no other thing: its objects are the
// structs, and not the arrays of the slices it holds.
type array struct{ list []int }

func (b *box) arrays() {
	a := &array{}
	a.list = append(a.list, 1)
	b.out = len(a.list)
}

func (b *box) arraysControl() {
	a, c := &array{}, &array{}
	a.list = append(a.list, 1)
	c.list = append(c.list, 1)
	b.out = len(a.list) + len(c.list)
}

// One append moves 16 times, as many arrays as one place may make. The
// seventeenth time it has nothing to add, so it makes nothing.
func (b *box) sixteenMoves() {
	one := []int{1}
	var none []int
	for i := range 17 {
		add := one
		if i == 16 {
			add = none
		}
		var s []int
		s = append(s, add...)
		b.out += len(s)
	}
}

// The control moves the seventeenth time too.
func (b *box) seventeenMoves() {
	one := []int{1}
	for range 17 {
		var s []int
		s = append(s, one...)
		b.out += len(s)
	}
}

// Three appends to one slice whose capacity Go leaves open. Where the first
// moved, the array had no room for a second element, and the other two move
// as well: 2, 3 and 4. Where it stayed, all three write one element, and the
// last one, 4, is what each reads.
func (b *box) aliases() {
	var a []int
	a = append(a, 1)
	p := append(a, 2)
	x := append(a, 3)
	q := append(a, 4)
	b.out = p[1]*100 + x[1]*10 + q[1]
}
