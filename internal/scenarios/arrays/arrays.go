// Package arrays holds the fixtures for arrays: an element read and
// stored, and a slice of an array, which shares it.
package arrays

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"

	"go.kenn.io/go2tla/internal/scenarios/arrays/enc"
	"io"
	"slices"
	"strings"
	"sync"
)

// ID is an array, as a uuid.UUID is.
type ID [4]byte

type entry struct{ id ID }

// level is generic: an instance of it is an integer type of its own.
type level[T any] int

// links reaches itself through its elements.
type links [2]*links

type box struct {
	mu     sync.Mutex
	counts [2]int
	id     ID
	rows   []entry
	next   links
	n, m   int
	same   bool
}

func fresh() *box { return &box{id: ID{1, 2, 3, 4}, rows: []entry{{ID{1, 2, 3, 4}}}} }

// elements stores into a local array and reads it back.
func (b *box) elements() {
	var id ID
	i := 2
	id[i] = 7
	id[0]++
	id[3] += id[i]
	b.n = int(id[0])*100 + int(id[2])*10 + int(id[3])
}

// elementsControl stores into another place.
func (b *box) elementsControl() {
	var id ID
	id[1] = 7
	b.n = int(id[0])*100 + int(id[2])*10 + int(id[3])
}

// sliceShares stores through a slice of a local array, and into the array
// where the slice sees it.
func (b *box) sliceShares() {
	var hdr [4]byte
	s := hdr[1:3]
	s[0] = 9
	hdr[2] = 5
	b.n = int(hdr[1])*10 + int(s[1])
	b.m = len(s)*10 + len(hdr[1:])
}

// sliceCopies copies the array before it slices it, so nothing is shared.
func (b *box) sliceCopies() {
	var hdr [4]byte
	copied := hdr
	s := copied[1:3]
	s[0] = 9
	b.n = int(hdr[1])*10 + int(s[1])
	b.m = 23
}

// filled reads into a slice of a local array, as a decoder of a header
// does, and keeps the byte it read.
func (b *box) filled() {
	var value ID
	if _, err := io.ReadFull(strings.NewReader("abcd"), value[:]); err != nil {
		return
	}
	b.n = int(value[2])
}

// encoded writes an integer into a slice of a local array, as a frame
// header is written.
func (b *box) encoded() {
	var hdr [5]byte
	binary.BigEndian.PutUint32(hdr[1:], 7)
	b.n = int(hdr[4])
}

// hashed compares an array a call of another package gives.
func (b *box) hashed() {
	sum := sha256.Sum256([]byte("a"))
	b.same = sum == [32]byte{}
	b.n = int(sum[0])
}

// compared gives a field's array to a call outside the package, which
// reads a copy of it.
func (b *box) compared() {
	b.same = slices.Equal(b.id[:], []byte{1, 2, 3, 4}) && slices.Equal(b.rows[0].id[1:3], []byte{2, 3})
}

// ordered gives slices of arrays in fields to calls that read them.
func (b *box) ordered() {
	text := hex.EncodeToString(b.id[:])
	b.same = bytes.Compare(b.id[:], b.rows[0].id[:]) == 0 && text != ""
	b.n = len(append([]byte{0}, b.id[1:]...)) + len(string(b.id[:2]))
}

// comparedControl compares other bytes.
func (b *box) comparedControl() {
	b.same = slices.Equal(b.id[:], []byte{1, 2, 3, 5})
}

// pointed reads an array through a pointer to it after a store through a
// slice of it.
func (b *box) pointed() {
	x := [2]int{}
	p := &x
	s := x[:]
	s[0] = 4
	b.n = (*p)[0]
}

// bump counts under the lock.
func (b *box) bump() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.counts[1]++
	b.n = b.counts[1]
}

// bumpRacy counts without the lock.
func (b *box) bumpRacy() {
	n := b.counts[1]
	b.mu.Lock()
	b.mu.Unlock()
	b.counts[1] = n + 1
	b.n = b.counts[1]
}

// outOfRange reads past the end.
func (b *box) outOfRange() {
	var id ID
	i := 5
	b.n = int(id[i])
}

// sliceOutOfRange slices past the end.
func (b *box) sliceOutOfRange() {
	var id ID
	i := 5
	b.n = len(id[:i])
}

// keptSlice keeps a slice of a field's array, which would share it.
func (b *box) keptSlice() {
	s := b.id[:]
	b.n = len(s)
}

// ranged ranges over an array.
func (b *box) ranged() {
	for _, v := range b.id {
		b.n += int(v)
	}
}

// named stores through a slice of its named result, which shares the
// result's array.
func (b *box) named() (id ID) {
	s := id[:]
	s[0] = 4
	return id
}

func (b *box) callNamed() {
	id := b.named()
	b.n = int(id[0])
}

// converted converts a slice of a field's array to a slice type, which
// shares the array.
func (b *box) converted() {
	s := []byte(b.id[:])
	s[0] = 9
	b.n = int(b.id[0])
}

// swapped stores into an element that another store of the statement
// helps find.
func (b *box) swapped() {
	var a [2]int
	i := 0
	i, a[i] = 1, 7
	b.n = a[0] + i
}

// searched runs a function that writes into the field's array between the
// reads: the slice shares the array, so the search finds what it wrote.
func (b *box) searched() {
	b.same = slices.ContainsFunc(b.id[:], func(v byte) bool {
		b.id[1] = 9
		return v == 9
	})
}

// searchedCopy searches a copy of the array, which the write does not
// reach.
func (b *box) searchedCopy() {
	id := b.id
	b.same = slices.ContainsFunc(id[:], func(v byte) bool {
		b.id[1] = 9
		return v == 9
	})
}

// helped gives a slice of a local array to a function of the module that
// writes into it.
func (b *box) helped() {
	var hdr [4]byte
	enc.Put(hdr[:])
	b.n = int(hdr[3])
}

// pointers compares arrays of a type the model does not hold.
func (b *box) pointers() {
	var a [1]uintptr
	b.same = a == [1]uintptr{0}
}

// linked reads an array of a type that reaches itself.
func (b *box) linked() { b.same = b.next[0] == nil }

// leveled compares arrays of an instance of a generic type, which hold
// the same number.
func (b *box) leveled() {
	var a [1]level[int]
	b.same = a == [1]level[int]{0}
}

// leveledControl compares them with another number.
func (b *box) leveledControl() {
	var a [1]level[int]
	b.same = a == [1]level[int]{1}
}
