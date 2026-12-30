package callbacks

import "slices"

// tail holds a slice whose fixtures sort or search only past its first
// element, so a sort or search that forgot the slice's offset would change
// or read that element.
type tail struct {
	xs   []int
	ok   bool
	done bool
}

func fresher() *tail { return &tail{xs: []int{7, 9, 4, 2}} }

// tailSorted reports the order a sort of all but the first element gives.
func (t *tail) tailSorted() bool {
	return t.xs[0] == 7 && t.xs[1] == 2 && t.xs[2] == 4 && t.xs[3] == 9
}

// sortTail sorts all but the first element: 7 stays first.
func (t *tail) sortTail() {
	slices.Sort(t.xs[1:])
	t.ok = t.tailSorted()
	t.done = true
}

// sortAll sorts the whole slice, which moves 7.
func (t *tail) sortAll() {
	slices.Sort(t.xs)
	t.ok = t.tailSorted()
	t.done = true
}

// searchTail looks for 7 past the first element, where it is not.
func (t *tail) searchTail() {
	t.ok = slices.ContainsFunc(t.xs[1:], func(x int) bool { return x == 7 })
	t.done = true
}

// searchAll looks for 7 in the whole slice, where it is.
func (t *tail) searchAll() {
	t.ok = slices.ContainsFunc(t.xs, func(x int) bool { return x == 7 })
	t.done = true
}
