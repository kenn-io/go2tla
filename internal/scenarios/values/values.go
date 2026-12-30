// Package values is a fixture for scenario checks. Each method stores a
// number in out by way of one Go construct, and comes with a control that
// changes that construct alone and stores another number. The test runs
// every method for real, and requires the model to store what Go stored.
package values

type box struct{ out int }

type node struct {
	value int
	next  *node
}

const limit = 16

func (b *box) ifElse() {
	x := 7
	if x > 5 {
		b.out = 42
	} else {
		b.out = 1
	}
}

func (b *box) ifElseControl() {
	x := 7
	if x < 5 {
		b.out = 42
	} else {
		b.out = 1
	}
}

func (b *box) forLoop() {
	for i := 0; i < 7; i++ {
		b.out += 6
	}
}

func (b *box) forLoopControl() {
	for i := 0; i <= 7; i++ {
		b.out += 6
	}
}

func (b *box) continued() {
	for i := 0; i < 10; i++ {
		if i == 3 {
			continue
		}
		b.out += i
	}
}

func (b *box) continuedControl() {
	for i := 0; i < 10; i++ {
		if i == 3 {
			break
		}
		b.out += i
	}
}

func (b *box) switchValue() {
	kind := 2
	switch kind {
	case 1:
		b.out = 1
	case 2, 4:
		b.out = 40
		fallthrough
	case 3:
		b.out += 2
	default:
		b.out = 5
	}
}

func (b *box) switchValueControl() {
	kind := 2
	switch kind {
	case 1:
		b.out = 1
	case 2, 4:
		b.out = 40
	case 3:
		b.out += 2
	default:
		b.out = 5
	}
}

func (b *box) switchDefault() {
	kind := 9
	switch kind {
	case 1:
		b.out = 1
	default:
		b.out = 42
	case 2:
		b.out = 2
	}
}

func (b *box) switchDefaultControl() {
	kind := 2
	switch kind {
	case 1:
		b.out = 1
	default:
		b.out = 42
	case 2:
		b.out = 2
	}
}

func (b *box) switchConditions() {
	x := 7
	switch {
	case x > 10:
		b.out = 1
	case x > 5:
		b.out = 42
	default:
		b.out = 3
	}
}

func (b *box) switchConditionsControl() {
	x := 7
	switch {
	case x > 10:
		b.out = 1
	case x > 8:
		b.out = 42
	default:
		b.out = 3
	}
}

func (b *box) switchInit() {
	switch x := 6; x * 7 {
	case 42:
		b.out = x * 7
	}
}

func (b *box) switchInitControl() {
	switch x := 5; x * 7 {
	case 35:
		b.out = x * 7
	}
}

func (b *box) labeledBreak() {
outer:
	for i := 0; i < 10; i++ {
		for j := 0; j < 10; j++ {
			if i == 4 && j == 2 {
				break outer
			}
			b.out++
		}
	}
}

func (b *box) labeledBreakControl() {
	for i := 0; i < 10; i++ {
		for j := 0; j < 10; j++ {
			if i == 4 && j == 2 {
				break
			}
			b.out++
		}
	}
}

// The right side of && is not read when the left side is false: reading it
// here would be a nil pointer dereference.
func (b *box) shortCircuit() {
	var p *box
	if p != nil && p.out > 0 {
		b.out = 1
	} else {
		b.out = 42
	}
}

func (b *box) shortCircuitControl() {
	var p *box
	if p == nil || p.out > 0 {
		b.out = 1
	} else {
		b.out = 42
	}
}

// The same, where the condition is a value and not a branch.
func (b *box) shortCircuitValue() {
	var p *box
	positive := p != nil && p.out > 0
	empty := p == nil || p.out == 0
	if !positive && empty {
		b.out = 42
	}
}

func (b *box) shortCircuitValueControl() {
	p := b
	positive := p != nil && p.out > 0
	empty := p == nil || p.out == 0
	if !positive && !empty {
		b.out = 42
	} else {
		b.out = 2
	}
}

// Go's division rounds toward zero, and the remainder has the sign of the
// dividend.
func (b *box) division() {
	x := -7
	y := 2
	b.out = x/y*-10 + x%y + 13
}

func (b *box) divisionControl() {
	x := -7
	y := -2
	b.out = x/y*-10 + x%y + 13
}

// The smallest 32-bit integer divides without leaving the range on the way.
func (b *box) smallestInteger() {
	x := -2147483647
	x--
	b.out = x/2 + 1073741824 + 42 + x%2
}

func (b *box) smallestIntegerControl() {
	x := -2147483647
	x--
	b.out = x/4 + 1073741824 + 42 + x%2
}

func (b *box) operators() {
	x := 7
	x += 5
	x *= 9
	x -= 3
	x /= 2
	x %= 47
	x--
	x--
	b.out = -x + 45
}

func (b *box) operatorsControl() {
	x := 7
	x += 5
	x *= 9
	x -= 3
	x /= 3
	x %= 47
	x--
	x--
	b.out = -x + 45
}

func (b *box) narrowIntegers() {
	var u uint8 = 200
	u += 55
	x := 100
	y := int8(x)
	b.out = int(u) - 213 + int(y) - 100
}

func (b *box) narrowIntegersControl() {
	var u uint8 = 200
	u += 54
	x := 100
	y := int8(x)
	b.out = int(u) - 213 + int(y) - 100
}

func (b *box) namedConstant() {
	n := 16
	if n >= limit {
		b.out = 42
	} else {
		b.out = 1
	}
}

func (b *box) namedConstantControl() {
	n := 16
	if n > limit {
		b.out = 42
	} else {
		b.out = 1
	}
}

func (b *box) stringEquality() {
	s := "app"
	other := "other"
	if s == "app" && s != other {
		b.out = 42
	} else {
		b.out = 1
	}
}

func (b *box) stringEqualityControl() {
	s := "app"
	other := "app"
	if s == "app" && s != other {
		b.out = 42
	} else {
		b.out = 1
	}
}

func (b *box) booleans() {
	yes := true
	no := false
	if (yes || no) && !no == yes {
		b.out = 42
	} else {
		b.out = 1
	}
}

func (b *box) booleansControl() {
	yes := true
	no := false
	if (yes && no) || !no != yes {
		b.out = 42
	} else {
		b.out = 1
	}
}

// A name declared again in an inner block is another variable.
func (b *box) shadowed() {
	n := 42
	if b.out == 0 {
		n := 2
		b.out = n
	}
	b.out = n
}

func (b *box) shadowedControl() {
	n := 42
	if b.out == 0 {
		n = 2
		b.out = n
	}
	b.out = n
}

// A var declaration without a value sets its variable to zero each time it
// runs.
func (b *box) declaredInLoop() {
	for i := 0; i < 3; i++ {
		var n int
		n += 14
		b.out += n
	}
}

func (b *box) declaredInLoopControl() {
	var n int
	for i := 0; i < 3; i++ {
		n += 14
		b.out += n
	}
}

func (b *box) pointers() {
	first := &node{value: 40}
	second := &node{value: 2, next: first}
	if second.next == first && first.next == nil {
		b.out = second.next.value + second.value
	}
}

func (b *box) pointersControl() {
	first := &node{value: 40}
	second := &node{value: 2, next: first}
	if second.next != first || first.next != nil {
		b.out = second.next.value + second.value
	} else {
		b.out = 1
	}
}

// Two objects made at one place are two objects.
func (b *box) twoObjects() {
	var last *node
	for i := 0; i < 2; i++ {
		made := &node{value: 21, next: last}
		last = made
	}
	last.value = 20
	b.out = last.value + last.next.value + 1
}

func (b *box) twoObjectsControl() {
	made := &node{value: 21}
	last := made
	last.value = 20
	b.out = last.value + made.value + 1
}

// What follows stops a Go program, or leaves what the model follows.

func (b *box) nilRead() {
	var p *node
	b.out = p.value
}

func (b *box) nilWrite() {
	var p *node
	p.value = 1
}

func (b *box) divideByZero() {
	zero := 0
	b.out = 42 / zero
}

func (b *box) remainderByZero() {
	zero := 0
	b.out = 42 % zero
}

func (b *box) int8Overflow() {
	var x int8 = 127
	x++
	b.out = int(x)
}

func (b *box) uintUnderflow() {
	var x uint
	x--
	b.out = int(x)
}

func (b *box) narrowingConversion() {
	x := 300
	b.out = int(uint8(x))
}

// Go computes this. The checker adds in 32 bits, so the model cannot.
func (b *box) aboveTheCheckersRange() {
	x := 2147483647
	x++
	b.out = x
}

// A division on the right of an assignment stops the program before the nil
// pointer on its left does.
func (b *box) divideBeforeTheStore() {
	var p *node
	zero := 0
	p.value = 1 / zero
}
