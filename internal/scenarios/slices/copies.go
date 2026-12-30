package slices

// copyShort copies into a buffer shorter than what it copies, as a Read
// does: it copies 2 and gives 2.
func (b *box) copyShort() {
	buf := make([]int, 2)
	n := copy(buf, []int{30, 8, 100})
	b.out = n + buf[0] + buf[1] + 2
}

// copyShortControl copies into a buffer of 3, which takes the 100 too.
func (b *box) copyShortControl() {
	buf := make([]int, 3)
	n := copy(buf, []int{30, 8, 100})
	b.out = n + buf[0] + buf[1] + 2
}

// copyOverlap shifts a slice right by one in place, as an insert into a
// sorted history does. Go copies as if through a buffer, so it gives
// 1, 1, 2, 3 and not 1, 1, 1, 1.
func (b *box) copyOverlap() {
	h := []int{1, 2, 3, 4}
	copy(h[1:], h)
	b.out = h[0] + h[1]*10 + h[2] + h[3]*10 - 1
}

// copyOverlapControl shifts left instead: 2, 3, 4, 4.
func (b *box) copyOverlapControl() {
	h := []int{1, 2, 3, 4}
	copy(h, h[1:])
	b.out = h[0] + h[1]*10 + h[2] + h[3]*10 - 1
}

// copyText copies the bytes of a string into a []byte that shares its
// array with another slice.
func (b *box) copyText() {
	raw := make([]byte, 4)
	head := raw[:2]
	copy(raw[1:], "*$")
	b.out = int(head[1]) + int(raw[2]) - 0x24
}

// copyTextControl copies one byte further on.
func (b *box) copyTextControl() {
	raw := make([]byte, 4)
	head := raw[:2]
	copy(raw[2:], "*$")
	b.out = int(head[1]) + int(raw[2]) - 0x24
}

// copyNil copies into a nil slice, which takes nothing.
func (b *box) copyNil() {
	var dst []int
	b.out = copy(dst, []int{1}) + 42
}

// copyNilControl copies into a slice of one.
func (b *box) copyNilControl() {
	dst := []int{0}
	b.out = copy(dst, []int{1}) + 42
}

// clearPart clears the first element of a slice through another slice of
// its array.
func (b *box) clearPart() {
	s := []int{5, 40, 2}
	clear(s[:1])
	b.out = s[0] + s[1] + s[2]
}

// clearPartControl clears the last element.
func (b *box) clearPartControl() {
	s := []int{5, 40, 2}
	clear(s[2:])
	b.out = s[0] + s[1] + s[2]
}

// clearChunks clears a slice of slices, as a buffer of chunks is released.
func (b *box) clearChunks() {
	chunks := [][]int{{1}, nil}
	clear(chunks)
	var none []int
	clear(none)
	b.out = len(chunks) + len(chunks[0]) + 40
}

// clearChunksControl clears none of them.
func (b *box) clearChunksControl() {
	chunks := [][]int{{1}, nil}
	clear(chunks[:0])
	var none []int
	clear(none)
	b.out = len(chunks) + len(chunks[0]) + 40
}

type message struct{ id int }

// clonedNil clones a slice with append([]T(nil), s...), so a store into
// the clone leaves the original alone.
func (b *box) clonedNil() {
	original := []message{{id: 42}}
	clone := append([]message(nil), original...)
	clone[0].id = 1
	b.out = original[0].id
}

// clonedNilControl shares the original's array instead.
func (b *box) clonedNilControl() {
	original := []message{{id: 42}}
	clone := original[:]
	clone[0].id = 1
	b.out = original[0].id
}

// emptyClone clones an empty slice, which gives nil, as append of nothing
// to nil does.
func (b *box) emptyClone() {
	var original []message
	clone := append([]message(nil), original...)
	if clone == nil {
		b.out = 42
	}
}

// emptyCloneControl clones a slice of one.
func (b *box) emptyCloneControl() {
	original := []message{{}}
	clone := append([]message(nil), original...)
	if clone == nil {
		b.out = 42
	}
}
