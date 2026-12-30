// Package subslices holds the fixtures for s[lo:hi], a slice of a slice.
package subslices

type box struct {
	list []int
	none []int
	path []string
	// What the rules read.
	out  int
	word string
	n    int
}

func fresh() *box { return &box{list: []int{1, 2, 3, 4}, path: []string{"", "docs", "site"}} }

// sum adds the elements of a slice.
func sum(xs []int) int {
	total := 0
	for _, x := range xs {
		total += x
	}
	return total
}

// tail reads a slice that starts inside its array: 2 + 3 + 4 is 9, and the
// first of them is 2.
func (b *box) tail() {
	rest := b.list[1:]
	b.out = sum(rest)*10 + rest[0]
	b.n = len(rest)
}

// tailControl starts one element later: 3 + 4 is 7, and the first is 3.
func (b *box) tailControl() {
	rest := b.list[2:]
	b.out = sum(rest)*10 + rest[0]
	b.n = len(rest)
}

// middle reads s[1:3]: 2 and 3.
func (b *box) middle() {
	mid := b.list[1:3]
	b.out = mid[0]*10 + mid[1]
	b.n = len(mid)
}

// head reads s[:2]: 1 and 2.
func (b *box) head() {
	first := b.list[:2]
	b.out = first[0]*10 + first[1]
	b.n = len(first)
}

// path reads the parts of a path after its first, as a router does.
func (b *box) walk() {
	for _, part := range b.path[1:] {
		b.word += part + "/"
	}
}

// store writes through a slice of the array, and the original sees it.
func (b *box) store() {
	rest := b.list[2:]
	rest[0] = 30
	b.out = b.list[2]
}

// appendInto appends to a short slice of an array with room: the append
// writes into the array, over the element the original holds there.
func (b *box) appendInto() {
	first := b.list[:1]
	first = append(first, 20)
	b.out = b.list[1]
	b.n = len(first)
}

// appendAtOffset appends to a slice that starts inside its array and has
// room past its end: the append writes the element after it, and the
// elements before the slice keep theirs.
func (b *box) appendAtOffset() {
	mid := b.list[1:2]
	mid = append(mid, 30)
	b.out = b.list[2]
	b.n = b.list[0]*10 + b.list[1]
}

// appendMoves appends to a slice that has no room left past its end: the
// append moves it to a new array, and the original keeps its element.
func (b *box) appendMoves() {
	full := b.list[2:]
	full = append(full, 5)
	full[0] = 30
	b.out = b.list[2]
	b.n = len(full)
}

// regrow cuts a slice to nothing and takes its elements back, which its
// capacity allows.
func (b *box) regrow() {
	none := b.list[:0]
	b.n = len(none)
	back := none[:3]
	b.out = back[2]
}

// ofNil slices a nil slice to nothing, which is nil.
func (b *box) ofNil() {
	if b.none[0:0] == nil {
		b.out = 1
	}
	if b.list[0:0] != nil {
		b.n = 1
	}
}

func at(i int) int { return i }

// pastCapacity reaches past the capacity.
func (b *box) pastCapacity() { _ = b.list[:at(6)] }

// lowPastHigh starts after it ends.
func (b *box) lowPastHigh() { _ = b.list[at(3):at(2)] }

// lowPastLength starts past the length, where the end is the length.
func (b *box) lowPastLength() { _ = b.list[at(5):] }

// belowZero starts below zero.
func (b *box) belowZero() { _ = b.list[at(-1):] }

// highBelowZero ends below zero.
func (b *box) highBelowZero() { _ = b.list[:at(-1)] }

// unknownRoom reaches past the elements of a slice an append moved.
func (b *box) unknownRoom() {
	var grown []int
	grown = append(grown, 1)
	_ = grown[:at(2)]
}

// retained slices a slice whose array an append moved away from, up to
// room a later append may have found in it.
func (b *box) retained() {
	var grown []int
	grown = append(grown, 1)
	kept := grown
	grown = append(grown, 2, 3)
	b.n = len(grown)
	again := kept[:at(2)]
	b.out = again[1]
}

// withCapacity limits the capacity of the slice it makes.
func (b *box) withCapacity() { _ = b.list[1:2:3] }
