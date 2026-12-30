package values

// This file holds fixtures added after values.go, so that the lines of
// values.go, which the tests name, stay where they are.

type nodeAlias = node

// The loop here ends before the integer leaves its range.
func (b *box) overflowAfterALoop() {
	for i := 0; i < 1; i++ {
		b.out++
	}
	var x int8 = 127
	x++
	b.out = int(x)
}

func (b *box) makesANode() {
	n := &node{value: 1}
	b.out = n.value + 41
}

// makesThroughAnAlias makes a node by another name of its type.
func (b *box) makesThroughAnAlias() {
	n := &nodeAlias{value: 1}
	b.out = n.value + 41
}

func setupThatPanics() *box {
	var p *node
	b := &box{}
	b.out = p.value
	return b
}

// setupThatNeverEnds is read and never run.
func setupThatNeverEnds() *box {
	b := &box{}
	for b.out == 0 {
		b.out = 0
	}
	return b
}

func setupThatMakesTooMany() *box {
	b := &box{}
	var last *node
	for i := 0; i < 17; i++ {
		last = &node{value: i, next: last}
	}
	b.out = last.value
	return b
}

// A value read only to be dropped is still read.
func (b *box) discardedNilRead() {
	var p *node
	_ = p.value
	b.out = 42
}
