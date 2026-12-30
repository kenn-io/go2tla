package values

// This file holds fixtures added after calls.go, so that the lines of
// calls.go, which the tests name, stay where they are.

// boxPointer is an alias of a pointer to box. A method declared on it is a
// method of box with a pointer receiver.
type boxPointer = *box

func (b boxPointer) add(n int) { b.out += n }

// A method declared on an alias of a pointer is called like any method
// with a pointer receiver: it changes what the pointer points to.
func (b *box) methodOnAPointerAlias() {
	b.add(40)
	b.add(2)
}

func (b *box) methodOnAPointerAliasControl() {
	b.add(40)
}
