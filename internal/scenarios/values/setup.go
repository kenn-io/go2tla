package values

// This file holds fixtures of Setup added after objects.go, so that the
// lines of objects.go, which the tests name, stay where they are.

// setupNamedThenPanics gives its result an object and stops after that.
func setupNamedThenPanics() (b *box) {
	var p *node
	b = &box{}
	b.out = p.value
	return b
}

// setupNil ends, and returns no object.
func setupNil() *box { return nil }

// storeOne stores through the pointer it is called on.
func (b *box) storeOne() { b.out = 1 }
