package values

import "sync"

// This file holds more forms of the constructs in values.go. They are here
// so that the lines of values.go, which the tests name, stay where they are.

// Integers of every width, each inside its range.
func (b *box) widths() {
	var a int16 = 300
	var c int32 = 70000
	var d int64 = 5
	var e uint16 = 60000
	var f uint32 = 100000
	var g uint64 = 7
	b.out = int(a) + int(c) - int(e) - int(f) + int(d*int64(g)) + 89707
}

func (b *box) widthsControl() {
	var a int16 = 300
	var c int32 = 70000
	var d int64 = 6
	var e uint16 = 60000
	var f uint32 = 100000
	var g uint64 = 7
	b.out = int(a) + int(c) - int(e) - int(f) + int(d*int64(g)) + 89707
}

// Two variables in one declaration.
func (b *box) twoInOneDeclaration() {
	var x, y int
	x = 40
	y = 2
	b.out = x + y
}

func (b *box) twoInOneDeclarationControl() {
	var x, y int
	x = 40
	b.out = x + y
}

// continue with a label goes on with the loop the label names.
func (b *box) labeledContinue() {
outer:
	for i := 0; i < 6; i++ {
		for j := 0; j < 10; j++ {
			if j == 7 {
				continue outer
			}
			b.out++
		}
	}
}

func (b *box) labeledContinueControl() {
	for i := 0; i < 6; i++ {
		for j := 0; j < 10; j++ {
			if j == 7 {
				continue
			}
			b.out++
		}
	}
}

// A plus sign in front of a value changes nothing.
func (b *box) unaryPlus() {
	x := 42
	b.out = +x
}

func (b *box) unaryPlusControl() {
	x := 42
	b.out = -x
}

// A struct literal may give its fields in order, without their names.
func (b *box) positional() {
	n := &node{40, nil}
	m := &node{2, n}
	b.out = m.value + m.next.value
}

func (b *box) positionalControl() {
	n := &node{40, nil}
	m := &node{n.value, n}
	b.out = m.value + m.next.value
}

// Two objects made on one line are two objects.
func (b *box) twoOnOneLine() {
	n := &node{value: 40, next: &node{value: 2}}
	b.out = n.value + n.next.value
}

func (b *box) twoOnOneLineControl() {
	n := &node{value: 40, next: &node{value: 3}}
	b.out = n.value + n.next.value
}

// A mutex declared in the function is taken and freed like any other.
func (b *box) localMutex() {
	var mu sync.Mutex
	mu.Lock()
	b.out += 40
	// The mutex is held, so TryLock fails.
	if mu.TryLock() {
		b.out += 100
	}
	mu.Unlock()
	mu.Lock()
	b.out += 2
	mu.Unlock()
}

func (b *box) localMutexControl() {
	var mu sync.Mutex
	mu.Lock()
	b.out += 40
	// The mutex is held, so TryLock fails, and the control counts the
	// failure.
	if !mu.TryLock() {
		b.out += 100
	}
	mu.Unlock()
	mu.Lock()
	b.out += 2
	mu.Unlock()
}

func (b *box) int8Underflow() {
	var x int8 = -128
	x--
	b.out = int(x)
}

func (b *box) int16Overflow() {
	var x int16 = 32767
	x++
	b.out = int(x)
}

func (b *box) uint16Overflow() {
	var x uint16 = 65535
	x++
	b.out = int(x)
}

func (b *box) uint64Underflow() {
	var x uint64
	x--
	b.out = int(x % 100)
}

// clamped calls max inside min and min inside max, on either side.
func (b *box) clamped() {
	x := 50
	b.out = min(max(x, 10), 42) + max(0, min(x, max(-3, -7))) + max(min(1, 2, 3), 1) - 1
}

func (b *box) clampedControl() {
	x := 50
	b.out = min(max(x, 10), 41) + max(0, min(x, max(-3, -7))) + max(min(1, 2, 3), 1) - 1
}
