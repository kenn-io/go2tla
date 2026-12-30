// Package pointers holds the fixtures for pointers to values that are not
// structs: a slice, a map and an interface, and the address of a field.
package pointers

import (
	"errors"
	"sort"
	"sync"
)

type box struct {
	mu    sync.Mutex
	queue []int
	n     int
	ok    bool
}

func fresh() *box { return &box{queue: []int{1, 2}} }

// push appends through a pointer to a slice.
func push(q *[]int, v int) { *q = append(*q, v) }

// pushed appends twice to a local through its address.
func (b *box) pushed() {
	var xs []int
	push(&xs, 1)
	push(&xs, 2)
	b.n = len(xs)
}

// pushedOnce appends once.
func (b *box) pushedOnce() {
	var xs []int
	push(&xs, 1)
	b.n = len(xs)
}

// pop takes the first element off a queue through a pointer to it.
func pop(q *[]int) int {
	s := *q
	v := s[0]
	*q = s[1:]
	return v
}

// take pops from the queue under the lock.
func (b *box) take() {
	b.mu.Lock()
	defer b.mu.Unlock()
	pop(&b.queue)
	b.n = len(b.queue)
}

// takeRacy reads the queue before it locks, and writes it back after.
func (b *box) takeRacy() {
	q := b.queue
	b.mu.Lock()
	pop(&q)
	b.queue = q
	b.n = len(b.queue)
	b.mu.Unlock()
}

// set makes the map a pointer points to and puts a key in it.
func set(m *map[string]int, k string) {
	if *m == nil {
		*m = map[string]int{}
	}
	(*m)[k] = 1
}

// marked sets a key in a local map through its address.
func (b *box) marked() {
	var m map[string]int
	set(&m, "a")
	b.n = m["a"]
}

// markedOther sets another key.
func (b *box) markedOther() {
	var m map[string]int
	set(&m, "b")
	b.n = m["a"]
}

// fail stores an error through a pointer to it.
func fail(err *error) { *err = errors.New("failed") }

// failed reads an error a function stored through its address.
func (b *box) failed() {
	var err error
	fail(&err)
	b.ok = err != nil
}

// notFailed passes nothing.
func (b *box) notFailed() {
	var err error
	b.ok = err != nil
}

// named gives the address of a named result to a function that stores an
// error through it.
func (b *box) named() (err error) {
	fail(&err)
	return err
}

func (b *box) callNamed() { b.ok = b.named() != nil }

// swapped swaps through a pointer to a slice of another package's type,
// whose Swap writes into the array.
func (b *box) swapped() {
	xs := sort.IntSlice{2, 1}
	p := &xs
	p.Swap(0, 1)
	b.n = xs[0]
}

// list has a method with a value receiver.
type list []int

func (l list) size() int { return len(l) }

type sizer interface{ size() int }

// measured calls the value method through an interface that holds a
// pointer to the slice.
func (b *box) measured() {
	xs := list{1, 2}
	var s sizer = &xs
	b.n = s.size()
}

// measuredOne measures a shorter slice.
func (b *box) measuredOne() {
	xs := list{1}
	var s sizer = &xs
	b.n = s.size()
}
