package values

// seventeen makes one object more than one caller may make at one place.
func (b *box) seventeen() {
	var last *node
	for i := 0; i < 17; i++ {
		last = &node{value: i, next: last}
	}
	b.out = last.value
}

// sixteen makes as many as one caller may.
func (b *box) sixteen() {
	var last *node
	for i := 0; i < 16; i++ {
		last = &node{value: i, next: last}
	}
	b.out = last.value + 27
}

func (b *box) sixteenControl() {
	var last *node
	for i := 0; i < 15; i++ {
		last = &node{value: i, next: last}
	}
	b.out = last.value + 27
}

// Rounding this division down gives -2, and 1500000000 * -2 does not fit in
// the 32 bits the checker computes in. Go's quotient and remainder do.
func (b *box) largeDivision() {
	x := -2000000000
	y := 1500000000
	b.out = x/y + x%y + 500000043
}

func (b *box) largeDivisionControl() {
	x := -2000000000
	y := 1000000000
	b.out = x/y + x%y + 500000043
}
