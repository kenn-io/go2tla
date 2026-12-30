package slices

import "slices"

// search asks whether and where slices hold values: 4 is in the list at
// 2, 1 first at 1, 9 nowhere, and "b" in the names.
func (b *box) search() {
	list := []int{3, 1, 4, 1, 5}
	names := []string{"a", "b"}
	var none []int
	if slices.Contains(list, 4) && slices.Contains(names, "b") && !slices.Contains(none, 0) {
		b.out = slices.Index(list, 4)*10 + slices.Index(list, 1) + slices.Index(list, 9) + 22
	}
}

// searchControl looks for 5, at 4, and for 3, at 0.
func (b *box) searchControl() {
	list := []int{3, 1, 4, 1, 5}
	names := []string{"a", "b"}
	var none []int
	if slices.Contains(list, 5) && slices.Contains(names, "b") && !slices.Contains(none, 0) {
		b.out = slices.Index(list, 5)*10 + slices.Index(list, 3) + slices.Index(list, 9) + 22
	}
}

// searchAbsent asks for a name the slice does not hold.
func (b *box) searchAbsent() {
	names := []string{"a", "b"}
	b.out = 42
	if slices.Contains(names, "c") {
		b.out = 0
	}
}

// searchAbsentControl asks for one it holds.
func (b *box) searchAbsentControl() {
	names := []string{"a", "b"}
	b.out = 42
	if slices.Contains(names, "a") {
		b.out = 0
	}
}
