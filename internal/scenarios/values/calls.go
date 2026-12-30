package values

func double(n int) int { return n * 2 }

func (b *box) callResult() { b.out = double(21) }

func (b *box) callResultControl() { b.out = double(20) }

func divmod(a, c int) (int, int) { return a / c, a % c }

// The two results are used in ways that tell them apart: the other way
// round, the sum would be another number.
func (b *box) twoResults() {
	q, r := divmod(85, 2)
	b.out = q - r + 1
}

func (b *box) twoResultsControl() {
	q, r := divmod(85, 3)
	b.out = q - r + 1
}

func (b *box) empty() bool { return b.out == 0 }

func (b *box) callCondition() {
	if b.empty() {
		b.out = 42
	} else {
		b.out = 1
	}
}

func (b *box) callConditionControl() {
	if !b.empty() {
		b.out = 42
	} else {
		b.out = 1
	}
}

func next(n int) (result int) {
	result = n + 1
	return
}

func (b *box) namedResult() { b.out = next(41) }

func (b *box) namedResultControl() { b.out = next(40) }

func doubleThenTwo(n int) int {
	m := double(n)
	return m + 2
}

func (b *box) callInACall() { b.out = doubleThenTwo(20) }

func (b *box) callInACallControl() { b.out = doubleThenTwo(19) }

// A function called twice keeps nothing from its first run.
func (b *box) calledTwice() {
	x := double(10)
	y := double(11)
	b.out = x + y
}

func (b *box) calledTwiceControl() {
	x := double(10)
	y := double(10)
	b.out = x + y
}

// A named result is zero each time its function starts, also when one call
// in a loop runs the function again and again.
func tick() (n int) {
	n++
	return
}

func (b *box) calledInALoop() {
	for i := 0; i < 6; i++ {
		n := tick()
		b.out += n * 7
	}
}

func (b *box) calledInALoopControl() {
	for i := 0; i < 5; i++ {
		n := tick()
		b.out += n * 7
	}
}

func firstSquareOver(limit int) int {
	for i := 0; ; i++ {
		if i*i > limit {
			return i
		}
	}
}

func (b *box) returnFromALoop() { b.out = firstSquareOver(1700) }

func (b *box) returnFromALoopControl() { b.out = firstSquareOver(1800) }

// An argument is a copy: what the function assigns to its parameter stays
// there. Through a pointer it reaches what the caller has.
func reset(n int) { n = 0; _ = n }

func resetBox(b *box) { b.out = 0 }

func (b *box) argumentCopy() {
	b.out = 42
	reset(b.out)
}

func (b *box) argumentCopyControl() {
	b.out = 42
	resetBox(b)
}

// A call inside a call, and a call inside a larger expression: Go runs the
// calls in the order written.
func (b *box) nestedCalls() { b.out = double(double(10)) + 2 }

func (b *box) nestedCallsControl() { b.out = double(double(9)) + 2 }

// A call's result goes to a field of an object.
func (b *box) resultToAField() {
	n := &node{}
	n.value = double(21)
	b.out = n.value
}

func (b *box) resultToAFieldControl() {
	n := &node{}
	n.value = double(20)
	b.out = n.value
}

// An operand that uses a call's result: the division, and the field read.
func (b *box) self() *box { return b }

func (b *box) usesAResult() {
	b.out = 84 / double(1)
	b.out = b.self().out
}

func (b *box) usesAResultControl() {
	b.out = 84 / double(2)
	b.out = b.self().out
}

// The place of an increment is evaluated once: one object is made.
func (b *box) incrementsANewObject() {
	(&node{value: 41}).value++
	b.out = 42
}

func (b *box) addsToANewObject() {
	(&node{value: 40}).value += double(1)
	b.out = 42
}

// The right side of && is read after the left side, and only when the left
// side is true. A read through a pointer on the left and a division on the
// right have one order, and the read through the nil pointer is never made.
func (b *box) guardedValue() {
	n := &node{value: 2}
	ok := n.next == nil && 84/n.value == 42
	if ok {
		b.out = 42
	}
}

func (b *box) guardedValueControl() {
	n := &node{value: 2}
	ok := n.next != nil && 84/n.next.value == 42
	if ok {
		b.out = 42
	}
}

func nothingToDo() {}

// A function with no parameter, no result and no variable.
func (b *box) callsAnEmptyFunction() {
	nothingToDo()
	b.out = 42
}

func (b *box) callsAnEmptyFunctionControl() {
	nothingToDo()
	b.out = 41
}

func pairOf(n *node) (*node, int) { return n, 42 }

// The object a field is in is found before the statement assigns the
// pointer to it, so the 42 goes to the object p pointed to first.
func (b *box) resultPlaceBeforeItsPointer() {
	old := &node{}
	other := &node{value: 7}
	p := old
	p, p.value = pairOf(other)
	b.out = old.value + p.value - 7
}

func (b *box) resultPlaceBeforeItsPointerControl() {
	old := &node{}
	other := &node{value: 7}
	p := old
	p = other
	p.value = 42
	b.out = old.value + p.value - 7
}

// p is nil when the statement starts, so the store through it stops the
// program, though the statement has given p an object by then.
func (b *box) resultPlaceThroughNil() {
	var p *node
	other := &node{}
	p, p.value = pairOf(other)
	b.out = p.value
}
