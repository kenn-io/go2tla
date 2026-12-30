// Package libwrites holds scenarios that call a package of the module
// whose functions call methods of library types on what they are given.
package libwrites

import (
	"net/http"
	"time"

	"go.kenn.io/go2tla/internal/scenarios/libwrites/helper"
)

type box struct {
	n    int
	done bool
	s    *helper.Stamped
	p    *helper.Pool
	l    *helper.Logged
	h    *helper.Holder
	t    time.Time
	cnt  *helper.Counting
}

func fresh() *box {
	return &box{s: &helper.Stamped{}, p: &helper.Pool{}, l: &helper.Logged{}, h: &helper.Holder{}, cnt: &helper.Counting{}}
}

func (s *box) forward()     { b := []byte{2}; helper.Forward(b); s.n = int(b[0]); s.done = true }
func (s *box) local()       { b := []byte{2}; helper.Local(b); s.n = int(b[0]); s.done = true }
func (s *box) measure()     { b := []byte{2}; helper.Measure(b); s.n = int(b[0]); s.done = true }
func (s *box) withoutData() { b := []byte{2}; helper.WithoutData(b); s.n = int(b[0]); s.done = true }
func (s *box) authorize() {
	h := http.Header{}
	helper.Authorize(h)
	s.n = len(h)
	s.done = true
}
func (s *box) stamp() { helper.Stamp(s.s); s.done = true }
func (s *box) open()  { s.p.N = 2; helper.Open(s.p); s.n = s.p.N; s.done = true }

func two(s *box) bool        { return !s.done || s.n == 2 }
func one(s *box) bool        { return !s.done || s.n == 1 }
func (s *box) digest()       { b := []byte{2}; helper.Digest(b); s.n = int(b[0]); s.done = true }
func (s *box) clone()        { b := []byte{2}; helper.CloneBytes(b); s.n = int(b[0]); s.done = true }
func (s *box) ping()         { s.p.N = 2; helper.Ping(s.p); s.n = s.p.N; s.done = true }
func (s *box) observe()      { s.l.N = 2; helper.Observe(s.l); s.n = s.l.N; s.done = true }
func (s *box) stampDirect()  { helper.StampDirect(s.s); s.done = true }
func (s *box) encoded()      { b := []byte{2}; helper.Encoded(b); s.n = int(b[0]); s.done = true }
func (s *box) copied()       { b := []byte{2}; helper.Copied(b); s.n = int(b[0]); s.done = true }
func (s *box) trimmed()      { b := []byte{2}; helper.Trimmed(b); s.n = int(b[0]); s.done = true }
func (s *box) trimmedSlice() { b := []byte{2}; helper.TrimmedSlice(b); s.n = int(b[0]); s.done = true }
func (s *box) trimmedLocal() { b := []byte{2}; helper.TrimmedLocal(b); s.n = int(b[0]); s.done = true }
func (s *box) measureTrimmed() {
	b := []byte{2}
	helper.MeasureTrimmed(b)
	s.n = int(b[0])
	s.done = true
}
func (s *box) encode() {
	p := helper.Proof{Keys: []string{"a", "b"}}
	_ = helper.Encode(p)
	s.n = len(p.Keys)
	s.done = true
}
func (s *box) split()   { b := []byte{2}; helper.Split(b); s.n = int(b[0]); s.done = true }
func (s *box) grown()   { b := []byte{2}; helper.Grown(b); s.n = int(b[0]); s.done = true }
func (s *box) clipped() { b := []byte{2}; helper.Clipped(b); s.n = int(b[0]); s.done = true }
func (s *box) normalize() {
	c := helper.Labelled{Text: "b a", Items: []int{2}}
	_ = helper.Normalize(c)
	s.n = c.Items[0]
	s.done = true
}
func (s *box) restamp() { helper.Restamp(helper.Stamp2{Time: &s.t}); s.done = true }
func (s *box) reset() {
	helper.Reset(s.t)
	s.n = 2
	if !s.t.IsZero() {
		s.n = 1
	}
	s.done = true
}
func (s *box) grownExplicit() {
	b := []byte{2}
	helper.GrownExplicit(b)
	s.n = int(b[0])
	s.done = true
}
func (s *box) stats()   { s.h.N = 2; helper.Stats(s.h); s.n = s.h.N; s.done = true }
func (s *box) decoded() { b := []byte{'2'}; helper.Decoded(b); s.n = int(b[0] - '0'); s.done = true }
func (s *box) decodedText() {
	b := []byte{'2'}
	helper.DecodedText(b)
	s.n = int(b[0] - '0')
	s.done = true
}
func (s *box) readOf() { b := []byte{2}; helper.ReadOf(b); s.n = int(b[0]); s.done = true }
func (s *box) bufferDecoded() {
	b := []byte{'2'}
	helper.BufferDecoded(b)
	s.n = int(b[0] - '0')
	s.done = true
}
func (s *box) filledFrom() { b := []byte{2}; helper.FilledFrom(b); s.n = int(b[0]); s.done = true }
func (s *box) decodedLocal() {
	b := []byte{'2'}
	helper.DecodedLocal(b)
	s.n = int(b[0] - '0')
	s.done = true
}
func (s *box) readFullOf() { b := []byte{2}; helper.ReadFullOf(b); s.n = int(b[0]); s.done = true }
func (s *box) fallback()   { helper.Fallback(s.cnt); s.n = s.cnt.N; s.done = true }
func (s *box) csvOf()      { b := []byte{'2'}; helper.CSVOf(b); s.n = int(b[0] - '0'); s.done = true }
func (s *box) bufferedOf() { b := []byte{2}; helper.BufferedOf(b); s.n = int(b[0]); s.done = true }
