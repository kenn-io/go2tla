package values

import "image"

// pairAlias is another name for a struct type that has no name of its own.
// An object is named by its type, so GoObjects does not take this name.
type pairAlias = struct{ value int }

func (b *box) makesThroughAnAliasOfNoName() {
	p := &pairAlias{value: 1}
	b.out = p.value + 41
}

// spelledOut makes a value of that same type, written out.
func (b *box) spelledOut() {
	p := &struct{ value int }{value: 1}
	b.out = p.value + 41
}

// pointAlias is another name for a struct type of another package.
type pointAlias = image.Point

func (b *box) makesAPointOfAnotherPackage() {
	p := &pointAlias{X: 1}
	b.out = p.X + 41
}
