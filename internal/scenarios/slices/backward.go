package slices

import "slices"

// backward ranges over a slice from its last element, as a proxy reads a
// forwarded-for list from the nearest hop: it takes the first even number
// from the end, 4, with its index, 3, and stops.
func (b *box) backward() {
	hops := []int{2, 7, 9, 4, 5}
	for i, hop := range slices.Backward(hops) {
		if hop%2 == 0 {
			b.out = i*10 + hop + 8
			break
		}
	}
}

// backwardControl ranges forward, and takes the 2 at index 0.
func (b *box) backwardControl() {
	hops := []int{2, 7, 9, 4, 5}
	for i, hop := range hops {
		if hop%2 == 0 {
			b.out = i*10 + hop + 8
			break
		}
	}
}

// backwardOnce reads the slice once, before the first turn: an append in
// the body adds no turn, as with a range over the slice itself.
func (b *box) backwardOnce() {
	held := []int{1, 2}
	turns := 0
	for _, n := range slices.Backward(held) {
		held = append(held, n)
		turns++
	}
	b.out = turns*20 + len(held) - 2
}

// backwardOnceControl starts with three elements.
func (b *box) backwardOnceControl() {
	held := []int{1, 2, 3}
	turns := 0
	for _, n := range slices.Backward(held) {
		held = append(held, n)
		turns++
	}
	b.out = turns*20 + len(held) - 2
}

// hopTable is a package table that nothing changes.
var hopTable = []int{2, 7, 9, 4, 5}

// backwardTable ranges over a package table from its last element.
func (b *box) backwardTable() {
	for i, hop := range slices.Backward(hopTable) {
		if hop%2 == 0 {
			b.out = i*10 + hop + 8
			break
		}
	}
}

// backwardTableControl ranges over it forward.
func (b *box) backwardTableControl() {
	for i, hop := range hopTable {
		if hop%2 == 0 {
			b.out = i*10 + hop + 8
			break
		}
	}
}
