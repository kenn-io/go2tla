// Package rules holds the fixtures for rules written in Go.
package rules

import "sync"

type cell struct {
	v     int
	owner string
}

// row is what a map holds for each name, as a struct.
type row struct {
	state string
	n     int
}

type box struct {
	mu    sync.Mutex
	n     int
	cells []*cell
	ratio float64
	tally map[string]int
	flags map[string]bool
	names map[string]string
	owner map[string]*cell
	rows  map[string]row
}

func fresh() *box { return &box{} }

// add puts a cell of v in the box, and counts it, under the lock.
func (b *box) add(v int, owner string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.n++
	b.cells = append(b.cells, &cell{v: v, owner: owner})
}

func (b *box) addOne() { b.add(1, "one") }
func (b *box) addTwo() { b.add(2, "two") }

// addNegative makes a cell that breaks the rule that every value is
// positive.
func (b *box) addNegative() { b.add(-1, "neg") }

func (b *box) addThree() { b.add(3, "three") }

// count adds one to the tally of x, under the lock.
func (b *box) count() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.tally == nil {
		b.tally = map[string]int{}
	}
	b.tally["x"]++
}

// mark sets entries of every kind under the key y, under the lock.
func (b *box) mark() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.flags = map[string]bool{"y": true}
	b.names = map[string]string{"y": "set"}
	b.owner = map[string]*cell{"y": {v: 1}}
}

// run sets the row of a to running, then to succeeded, under the lock.
func (b *box) run() {
	b.mu.Lock()
	if b.rows == nil {
		b.rows = map[string]row{}
	}
	b.rows["a"] = row{state: "running", n: 1}
	b.mu.Unlock()
	b.mu.Lock()
	b.rows["a"] = row{state: "succeeded", n: 2}
	b.mu.Unlock()
}

// runFailing ends the row of a failed.
func (b *box) runFailing() {
	b.mu.Lock()
	b.rows = map[string]row{"a": {state: "failed", n: 2}}
	b.mu.Unlock()
}
