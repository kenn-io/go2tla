// Package text holds the fixtures for strings: constants with any
// character, len, and conversions between strings and bytes.
package text

import "log"

type hostname string

type box struct {
	name  string
	other string
	short string
	data  []byte
	sizer sizer
	// What the rules read.
	out  string
	host hostname
	n    int
	b    int
}

func fresh() *box {
	return &box{name: "héllo", other: "a\r\n", short: "hi", data: []byte{104, 105}}
}

// plain holds only ASCII, so the model's text has no other character but
// the ones the code under check writes.
func plain() *box { return &box{short: "hi", data: []byte{104, 105}} }

// constantRoundTrip turns the bytes of a constant with a character past
// ASCII back into text.
func (b *box) constantRoundTrip() {
	raw := []byte("é")
	b.n = len(string(raw))
}

// constantRoundTripControl turns an ASCII constant back.
func (b *box) constantRoundTripControl() {
	raw := []byte("e")
	b.n = len(string(raw))
}

// separated joins two parts with a NUL, as a key of two parts is made.
func (b *box) separated() {
	b.out = "hub" + "\x00" + "project"
	b.n = len(b.out)
}

// separatedControl joins them with a space.
func (b *box) separatedControl() {
	b.out = "hub" + " " + "project"
	b.n = len(b.out)
}

// counted counts the bytes of a string with a character past ASCII.
func (b *box) counted() { b.n = len(b.name) }

// countedControl counts a string with none.
func (b *box) countedControl() { b.n = len(b.other) }

// toBytes reads the bytes of a string: é is two.
func (b *box) toBytes() {
	bytes := []byte(b.name)
	b.n = len(bytes)
	b.b = int(bytes[2])
}

// toBytesControl reads the bytes of a constant.
func (b *box) toBytesControl() {
	bytes := []byte("hi")
	b.n = len(bytes)
	b.b = int(bytes[1])
}

// roundTrip turns text into bytes, changes one, and turns it back.
func (b *box) roundTrip() {
	bytes := []byte(b.name)
	bytes[0] = 'j'
	b.out = string(bytes)
	b.host = hostname(b.data)
}

// roundTripControl turns it back unchanged.
func (b *box) roundTripControl() {
	bytes := []byte(b.name)
	b.out = string(bytes)
	b.host = hostname(b.data)
}

// appended appends bytes to the bytes of a constant, as a signed message
// is made.
func (b *box) appended() {
	message := append([]byte("v1:"), b.data...)
	b.out = string(message)
}

// appendedControl appends nothing.
func (b *box) appendedControl() {
	message := append([]byte("v1:"), b.data[:0]...)
	b.out = string(message)
}

// character makes text of a rune.
func (b *box) character() {
	r := rune(233)
	b.out = string(r) + string(rune(b.data[0]))
}

// characterControl makes another.
func (b *box) characterControl() {
	r := rune(101)
	b.out = string(r) + string(rune(b.data[0]))
}

// noCharacter makes text of a code that is no character: U+FFFD, three
// bytes.
func (b *box) noCharacter() { b.n = len(string(rune(b.n - 1))) }

// notUTF8 makes text of a byte that is no character.
func (b *box) notUTF8() {
	b.data[0] = 255
	b.out = string(b.data)
}

func at(i int) int { return i }

// logged logs a byte past the end of the bytes of a string.
func (b *box) logged() { log.Print([]byte(b.short)[at(2)]) }

// loggedControl logs the last.
func (b *box) loggedControl() {
	log.Print([]byte(b.short)[at(1)])
	b.n = 1
}

// replacement makes text of the bytes of U+FFFD, which no constant holds.
func (b *box) replacement() {
	raw := []byte{239, 191, 189}
	b.n = len(string(raw))
}

// A sizer counts bytes: one way or another.
type sizer interface{ size(data []byte) int }

type padded struct{ unused int }

func (*padded) size(data []byte) int { return len(data) + 100 }

type exact struct{ unused int }

func (*exact) size(data []byte) int { return len(data) }

// sizedExactly has the second implementation of the interface.
func sizedExactly() *box { return &box{short: "hi", sizer: &exact{}} }

// sizedPadded has the first.
func sizedPadded() *box { return &box{short: "hi", sizer: &padded{}} }

// sized gives the bytes of a string to a method of an interface.
func (b *box) sized() { b.n = b.sizer.size([]byte(b.short)) }

// lowered lowers the ASCII letters of a string a byte at a time, as a
// hostname is canonicalized.
func (b *box) lowered() {
	s := "HiX"
	out := make([]byte, len(s))
	for i := range len(s) {
		c := s[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		out[i] = c
	}
	b.out = string(out)
}

// loweredControl lowers another last letter.
func (b *box) loweredControl() {
	s := "HiY"
	out := make([]byte, len(s))
	for i := range len(s) {
		c := s[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		out[i] = c
	}
	b.out = string(out)
}

// wideBytes reads the two bytes of é, 195 and 169, by index.
func (b *box) wideBytes() {
	b.n = int(b.name[1])
	b.b = int(b.name[2])
}

// wideBytesControl reads the bytes after them, l and l.
func (b *box) wideBytesControl() {
	b.n = int(b.name[3])
	b.b = int(b.name[4])
}

// sliced cuts a string by bytes: é takes two, so name[:3] is "hé".
func (b *box) sliced() {
	at := 3
	b.out = b.name[:at] + "-" + b.name[at:]
}

// slicedControl cuts after the first byte.
func (b *box) slicedControl() {
	at := 1
	b.out = b.name[:at] + "-" + b.name[at:]
}

// appendedText appends the bytes of strings, a constant and a field, to a
// []byte.
func (b *box) appendedText() {
	body := []byte("{")
	body = append(body, b.name...)
	body = append(body, `"}`...)
	b.out = string(body)
}

// appendedTextControl appends another field.
func (b *box) appendedTextControl() {
	body := []byte("{")
	body = append(body, b.short...)
	body = append(body, `"}`...)
	b.out = string(body)
}

// cut cuts é in two, which makes text that is not UTF-8.
func (b *box) cut() {
	at := 2
	b.out = b.name[:at]
}

// indexPast reads a byte past the end.
func (b *box) indexPast() {
	at := 5
	b.n = int(b.short[at])
}

// slicePast slices past the end.
func (b *box) slicePast() {
	at := 5
	b.out = b.short[:at]
}

// sliceBackward slices with its bounds the wrong way round.
func (b *box) sliceBackward() {
	lo, hi := 2, 1
	b.out = b.short[lo:hi]
}

// ordered sets a bit for each comparison of strings that holds, over pairs
// Go orders by their bytes: a prefix first, upper case before lower case,
// a character of several bytes after every ASCII one, and two equal ones.
func (b *box) ordered() {
	pairs := [][2]string{{"a", "b"}, {"ab", "a"}, {"B", "a"}, {"é", "z"}, {b.short, "hi"}}
	for i, p := range pairs {
		if p[0] < p[1] {
			b.n += 1 << (4 * i)
		}
		if p[0] <= p[1] {
			b.n += 2 << (4 * i)
		}
		if p[0] > p[1] {
			b.n += 4 << (4 * i)
		}
		if p[0] >= p[1] {
			b.n += 8 << (4 * i)
		}
	}
}
