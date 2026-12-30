package values

// setBits sets the version bits of a UUID, as uuid.New does. 0x9a & 0x0f is
// 0x0a, and | 0x40 makes 0x4a, 74.
func (b *box) setBits() {
	value := []byte{0x9a}
	value[0] = (value[0] & 0x0f) | 0x40
	b.out = int(value[0]) - 32
}

// setBitsControl keeps one more bit, 0x1f, so 0x5a, 90.
func (b *box) setBitsControl() {
	value := []byte{0x9a}
	value[0] = (value[0] & 0x1f) | 0x40
	b.out = int(value[0]) - 32
}

// negativeBits reads the bits of negative numbers as Go does, in two's
// complement: -6 & 7 is 2, -6 | 3 is -5, -6 ^ 5 is -1 and -6 &^ 3 is -8.
func (b *box) negativeBits() {
	x := -6
	b.out = (x & 7) + (x | 3) + (x ^ 5) + (x &^ 3) + 54
}

// negativeBitsControl starts from -7: 1, -5, -4 and -8.
func (b *box) negativeBitsControl() {
	x := -7
	b.out = (x & 7) + (x | 3) + (x ^ 5) + (x &^ 3) + 54
}

// shifts shifts both ways: 5 << 3 is 40, -9 >> 1 rounds down to -5, and a
// count past the width gives 0, or -1 for a negative number.
func (b *box) shifts() {
	x, y, n, wide := 5, -9, uint(3), uint(70)
	b.out = (x << n) + (y >> 1) + (x << wide) + (y >> wide) + 8
}

// shiftsControl shifts x by 2: 20.
func (b *box) shiftsControl() {
	x, y, n, wide := 5, -9, uint(2), uint(70)
	b.out = (x << n) + (y >> 1) + (x << wide) + (y >> wide) + 8
}

// complements reads ^x: -x - 1 in an int, and 255 - x in a byte.
func (b *box) complements() {
	x, y := 5, byte(200)
	b.out = ^x + int(^y) - 7
}

// complementsControl has y one larger.
func (b *box) complementsControl() {
	x, y := 5, byte(201)
	b.out = ^x + int(^y) - 7
}

// bitAssignments are the operator assignments of the bit operators. Each
// one changes the result: without any one of them it is another number.
func (b *box) bitAssignments() {
	flags := 0b0000
	flags |= 0b0011  // 3
	flags &= 0b1001  // 1
	flags ^= 0b0110  // 7
	flags &^= 0b0100 // 3
	flags <<= 2      // 12
	flags >>= 1      // 6
	b.out = flags + 36
}

// bitAssignmentsControl sets one more bit at the start: flags ends at 22,
// and it stores 58.
func (b *box) bitAssignmentsControl() {
	flags := 0b1000
	flags |= 0b0011
	flags &= 0b1001
	flags ^= 0b0110
	flags &^= 0b0100
	flags <<= 2
	flags >>= 1
	b.out = flags + 36
}

// shiftNegative shifts by a negative count, which stops the program.
func (b *box) shiftNegative() {
	n := -1
	b.out = 1 << n
}

// shiftOut shifts a bit out of a byte, where Go drops it.
func (b *box) shiftOut() {
	x, n := byte(0x81), 1
	b.out = int(x << n)
}
