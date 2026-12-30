// Package libappends holds scenarios that call a library function that
// appends into a slice, as strconv.AppendInt does, and may so write into
// the room past the slice's length.
package libappends

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/pem"
	"strconv"
	"unicode/utf16"

	"google.golang.org/protobuf/encoding/protowire"
)

type box struct {
	n    int
	done bool
}

func fresh() *box { return &box{} }

// Each of these writes into b's array, and Go reads what it wrote.

func (s *box) hexInto() {
	b := []byte{2, 3, 4, 5}
	_ = hex.AppendEncode(b[:0], []byte{0xab})
	s.n = int(b[0])
	s.done = true
}

func (s *box) base64Into() {
	b := []byte{2, 3, 4, 5}
	_ = base64.StdEncoding.AppendEncode(b[:0], []byte{0xab})
	s.n = int(b[0])
	s.done = true
}

func (s *box) varintInto() {
	b := []byte{2, 3, 4, 5}
	_ = protowire.AppendVarint(b[:0], 7)
	s.n = int(b[0])
	s.done = true
}

func (s *box) uint32Into() {
	b := []byte{2, 3, 4, 5}
	_ = binary.LittleEndian.AppendUint32(b[:0], 7)
	s.n = int(b[0])
	s.done = true
}

func (s *box) trimmedInto() {
	b := []byte{2, 3, 4, 5}
	dst := bytes.TrimSpace(b)
	_ = hex.AppendEncode(dst[:0], []byte{0xab})
	s.n = int(b[0])
	s.done = true
}

// dropped grows buf in its own room and drops the result, so buf's length
// stays 0 while its array holds what the call wrote.
func (s *box) dropped() {
	buf := make([]byte, 0, 4)
	_ = strconv.AppendInt(buf, 55, 10)
	s.n = int(buf[:4][0])
	s.done = true
}

// leaked grows buf in place while view, an earlier reslice, still shares
// its array.
func (s *box) leaked() {
	buf := make([]byte, 0, 8)
	buf = append(buf, 2)
	view := buf[:5]
	buf = strconv.AppendInt(buf, 55, 10)
	s.n = int(view[1])
	s.done = true
}

// kept keeps what the call gives back, which shares buf's array, in out,
// and an append to buf then writes over it.
func (s *box) kept() {
	buf := make([]byte, 0, 4)
	var out []byte
	out = strconv.AppendInt(buf, 55, 10)
	buf = append(buf, 9)
	s.n = int(out[0])
	s.done = true
}

// reassigned sets the local it grows to b's array before it grows it.
func (s *box) reassigned() {
	b := []byte{2, 3, 4, 5}
	buf := make([]byte, 0, 4)
	buf = b[:0]
	buf = strconv.AppendInt(buf, 55, 10)
	s.n = int(b[0])
	s.done = true
}

// Each of these writes into no array another name holds.

// material grows a slice it made in place and only reads it after.
func (s *box) material() {
	key := "k"
	material := append([]byte(key), 1)
	material = binary.LittleEndian.AppendUint64(material, 7)
	digest := sha256.Sum256(material)
	s.n = len(digest) + len(key)
	s.done = true
}

// encodedFrom gives b as the source, which the call reads, and nil as the
// destination.
func (s *box) encodedFrom() {
	b := []byte{2, 3, 4, 5}
	_ = hex.AppendEncode(nil, b)
	s.n = int(b[0])
	s.done = true
}

// trimmed gives b to a function that reads it.
func (s *box) trimmed() {
	b := []byte{2, 3, 4, 5}
	_ = bytes.TrimSpace(b)
	s.n = int(b[0])
	s.done = true
}

// nilChecked compares the slice it made with nil, which keeps nothing.
func (s *box) nilChecked() {
	var buf []byte
	if buf == nil {
		buf = make([]byte, 0, 8)
	}
	buf = strconv.AppendInt(buf, 7, 10)
	digest := sha256.Sum256(buf)
	s.n = len(digest)
	s.done = true
}

// encodedAfter grows a slice it made, then gives it as the source of
// another append, which reads it.
func (s *box) encodedAfter() {
	material := append([]byte("k"), 1)
	material = binary.LittleEndian.AppendUint64(material, 7)
	_ = hex.AppendEncode(nil, material)
	digest := sha256.Sum256(material)
	s.n = len(digest)
	s.done = true
}

// base64Owned and varintOwned grow a slice they made with an append
// method or a function of protowire.
func (s *box) base64Owned() {
	buf := make([]byte, 0, 16)
	buf = base64.StdEncoding.AppendEncode(buf, []byte{1})
	digest := sha256.Sum256(buf)
	s.n = len(digest)
	s.done = true
}

func (s *box) varintOwned() {
	buf := make([]byte, 0, 16)
	buf = protowire.AppendVarint(buf, 7)
	digest := sha256.Sum256(buf)
	s.n = len(digest)
	s.done = true
}

// replaced gives b to bytes.ReplaceAll, which gives back a copy.
func (s *box) replaced() {
	b := []byte{2, 3, 4, 5}
	_ = bytes.ReplaceAll(b, []byte{3}, []byte{9})
	s.n = int(b[0])
	s.done = true
}

// offList grows a slice it made with an append function off the list of
// growers, which may give back memory another operand holds.
func (s *box) offList() {
	buf := make([]uint16, 0, 4)
	buf = utf16.AppendRune(buf, 'x')
	s.n = len(buf)
	s.done = true
}

// methodExpr grows buf by a method expression, which takes the receiver
// first, and keeps what it gives back in out, which shares buf's array:
// an append to buf then writes over out[0].
func (s *box) methodExpr() {
	buf := make([]byte, 0, 8)
	var out []byte
	out = (*base64.Encoding).AppendEncode(base64.StdEncoding, buf, []byte{1})
	buf = append(buf, 9)
	s.n = int(out[0])
	s.done = true
}

// decoded gives b to pem.Decode, which reads it and gives back the rest
// of it, a slice of b.
func (s *box) decoded() {
	b := []byte{2, 3, 4, 5}
	_, _ = pem.Decode(b)
	s.n = int(b[0])
	s.done = true
}
