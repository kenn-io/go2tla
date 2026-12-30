// Package runes holds the fixtures for a range over a string in a scenario
// check. Each function stores 42 when Go runs it, and its control stores
// another number.
package runes

type box struct {
	name string
	out  int
}

func fresh() *box { return &box{name: "héllo"} }

// sumIndexes adds the index of each character's first byte. The é takes
// two bytes, so the indexes are 0, 1, 3, 4 and 5, which add to 13.
func (b *box) sumIndexes() {
	sum := 0
	for i := range b.name {
		sum += i
	}
	b.out = sum + 29
}

// sumIndexesControl counts by characters, as if each took one byte.
func (b *box) sumIndexesControl() {
	b.name = "hello"
	b.sumIndexes()
}

// findWide stores the index and the code of the first character past
// ASCII: é is U+00E9, 233, at index 1.
func (b *box) findWide() {
	for i, r := range b.name {
		if r > 127 {
			b.out = int(r) - 192 + i
			return
		}
	}
}

// findWideControl has another wide character, ü, U+00FC, 252.
func (b *box) findWideControl() {
	b.name = "hüllo"
	b.findWide()
}

// countDigits counts the digits of a string, by value only.
func (b *box) countDigits() {
	n := 0
	for _, r := range "a1b2c3d4" {
		if r >= '0' && r <= '9' {
			n++
		}
	}
	b.out = n + 38
}

// countDigitsControl has one digit fewer.
func (b *box) countDigitsControl() {
	n := 0
	for _, r := range "a1b2c3d" {
		if r >= '0' && r <= '9' {
			n++
		}
	}
	b.out = n + 38
}

// readOnce changes the string in the loop, which Go read once before the
// first turn, so the loop still has five turns.
func (b *box) readOnce() {
	turns := 0
	for range b.name {
		b.name = "x"
		turns++
	}
	b.out = turns + 37
}

// readOnceControl starts with a string of one character.
func (b *box) readOnceControl() {
	b.name = "y"
	b.readOnce()
}

// empty has no turn.
func (b *box) empty() {
	b.name = ""
	b.out = 42
	for range b.name {
		b.out = 0
	}
}

// emptyControl has one turn.
func (b *box) emptyControl() {
	b.name = "z"
	b.out = 42
	for range b.name {
		b.out = 0
	}
}

// wideRune finds a character of four bytes: 😀 is U+1F600, 128512.
func (b *box) wideRune() {
	for i, r := range "a😀b" {
		if r == 128512 && i == 1 {
			b.out = 42
		}
	}
}

// wideRuneControl looks for it at the wrong index.
func (b *box) wideRuneControl() {
	for i, r := range "ab😀" {
		if r == 128512 && i == 1 {
			b.out = 42
		}
	}
}
