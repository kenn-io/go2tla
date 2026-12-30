package globals

import "slices"

var numbers = []int{2, 3, 4}
var moreNumbers = map[string][]int{"a": {2, 3, 4}}

func even(n int) bool { return n%2 == 0 }

func (b *box) explicitReads() {
	copy := slices.Clone[[]int](numbers)
	copy[0] = 9
	if slices.ContainsFunc[[]int, int](numbers, even) && slices.IndexFunc[[]int](numbers, even) == 0 {
		b.n = numbers[0] + slices.IndexFunc[[]int, int](copy, even)
	}
	b.done = true
}

func (b *box) inferredReads() {
	copy := slices.Clone(moreNumbers["a"])
	copy[0] = 9
	if slices.ContainsFunc(moreNumbers["a"], even) {
		b.n = moreNumbers["a"][0] + slices.IndexFunc(copy, even)
	}
	b.done = true
}

func (b *box) plainReads() {
	values := []int{2, 3, 4}
	copy := []int{9, 3, 4}
	for i, n := range copy {
		if even(n) {
			b.n = values[0] + i
			break
		}
	}
	b.done = true
}

type mutableRow struct{ data []int }

var rowsToCopy = []mutableRow{{data: []int{7}}}
var rowsToSearch = []mutableRow{{data: []int{7}}}

func (b *box) copiedAlias() {
	clone := slices.Clone(rowsToCopy)
	clone[0].data[0] = 4
	b.n = rowsToCopy[0].data[0]
}
func (b *box) retainedElement() {
	var kept []int
	_ = slices.ContainsFunc[[]mutableRow](rowsToSearch, func(r mutableRow) bool { kept = r.data; return true })
	kept[0] = 4
	b.n = rowsToSearch[0].data[0]
}
