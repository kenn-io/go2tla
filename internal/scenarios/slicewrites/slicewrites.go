// Package slicewrites holds the fixtures for stores into an element of a
// slice.
package slicewrites

import (
	"sync"
	"sync/atomic"
)

type row struct {
	state string
	n     int
}

type guarded struct {
	mu sync.Mutex
	n  int64
}

type box struct {
	locks []guarded
	rows  []row
	list  []int
	// What the rules read: the elements after the actor ran.
	first, second string
	a, b          int
}

// note copies the elements the rules read.
func (b *box) note() {
	b.first, b.second = b.rows[0].state, b.rows[1].state
	b.a, b.b = b.list[0], b.list[1]
}

func fresh() *box { return &box{rows: []row{{}, {}}, list: []int{1, 2}} }

// mark sets a field of each element.
func (b *box) mark() {
	for i := range b.rows {
		b.rows[i].state = "done"
	}
	b.note()
}

// bump adds to one element and sets another.
func (b *box) bump() {
	b.list[0]++
	b.list[1] = 5
	b.note()
}

// alias writes through another slice of the same array.
func (b *box) alias() {
	other := b.list
	other[0] = 9
	b.note()
}

// outOfRange writes past the end.
func (b *box) outOfRange() { b.list[5] = 1 }

// pair stores into an element beside another store.
func (b *box) pair() {
	i := 0
	i, b.list[i] = 1, 7
	_ = i
}

// lockElement locks a mutex in an element of a slice.
func (b *box) lockElement() {
	b.locks = make([]guarded, 1)
	b.locks[0].mu.Lock()
	b.locks[0].mu.Unlock()
}

// addElement adds atomically to an integer in an element of a slice.
func (b *box) addElement() {
	b.locks = make([]guarded, 1)
	atomic.AddInt64(&b.locks[0].n, 1)
}

// swap swaps two elements in one statement.
func (b *box) swap() {
	b.list[0], b.list[1] = b.list[1], b.list[0]
	b.note()
	b.first = "x"
}

// fields sets two fields of one element in one statement.
func (b *box) fields() {
	b.rows[0].state, b.rows[0].n = "x", 3
	b.note()
	b.a = b.rows[0].n
	b.second = "y"
}

// sameName assigns a local named as a field beside a store into the field.
func (b *box) sameName() {
	list := 0
	list, b.list[0] = 1, 9
	b.note()
	b.b = list
	b.first = "x"
}

// throughPointer sets two fields of an element through a pointer to it in
// one statement.
func (b *box) throughPointer() {
	r := &b.rows[1]
	r.state, r.n = "y", 4
	b.note()
	b.b = b.rows[1].n
	b.first = "x"
}
