package structs

// token holds an array of no functions, as json.Token does, which keeps Go
// from comparing it. The array holds nothing, so the struct copies whole.
type token struct {
	kind          int
	nonComparable [0]func()
}

// copyToken copies a token and then changes the original: the copy keeps
// its kind.
func (b *box) copyToken() {
	first := token{kind: 42}
	kept := first
	first.kind = 1
	b.out = kept.kind
}

// copyTokenControl reads the original instead.
func (b *box) copyTokenControl() {
	first := token{kind: 42}
	kept := first
	first.kind = 1
	b.out = first.kind + 0*kept.kind
}
