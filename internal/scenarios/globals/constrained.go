package globals

import "slices"

var sliceTable = []int{3, 4}
var elementTable = []int{3, 4}

func isFour(n int) bool { return n == 4 }

func containsFour[S ~[]int](s S) bool { return slices.ContainsFunc(s, isFour) }

func matchesInteger[E ~int](s []E, match func(E) bool) bool {
	return slices.ContainsFunc(s, match)
}

func (b *box) constrainedSlice() {
	if containsFour(sliceTable) {
		b.n = 4
	}
	b.done = true
}

// The package-wide table analysis must also account for a generic
// search by a caller outside the scenario.
func searchElements(match func(int) bool) bool {
	return matchesInteger(elementTable, match)
}

func (b *box) constrainedElement() {
	if slices.ContainsFunc(elementTable, isFour) {
		b.n = 4
	}
	b.done = true
}

var mutableTable = [][]int{{4}}

func matchesSlice[E ~[]int](s []E, match func(E) bool) bool {
	return slices.ContainsFunc(s, match)
}

func (b *box) mutableElements() {
	_ = matchesSlice(mutableTable, func(row []int) bool { row[0]++; return true })
	b.n = mutableTable[0][0]
}

var unionTable = []int{3, 4}

func matchesUnion[E ~int | ~string](s []E, match func(E) bool) bool {
	return slices.ContainsFunc(s, match)
}

func (b *box) constrainedUnion() {
	if matchesUnion(unionTable, isFour) {
		b.n = 4
	}
	b.done = true
}

var mixedTable = []int{3, 4}

func matchesMixed[E ~int | ~[]int](s []E, match func(E) bool) bool {
	return slices.ContainsFunc(s, match)
}

func (b *box) mixedElements() {
	_ = matchesMixed(mixedTable, isFour)
}
