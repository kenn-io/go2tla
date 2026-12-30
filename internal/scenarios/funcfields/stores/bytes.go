package stores

import (
	"bytes"
	"unicode/utf8"
)

type Wiped interface{ SaveWiped(ref string) error }

func SaveWiped(st Wiped) error { return st.SaveWiped("1") }

type wiped struct {
	buf  []byte
	wipe func([]byte)
}

func NewWiped() Wiped { return &wiped{buf: []byte{1}, wipe: wipe} }

func WipedFirst(st Wiped) byte { return st.(*wiped).buf[0] }

func wipe(b []byte) { b[0] = 0 }

func (s *wiped) SaveWiped(string) error { s.wipe(s.buf); return nil }

type Variadic interface{ SaveVariadic(ref string) error }

func SaveVariadic(st Variadic) error { return st.SaveVariadic("1") }

type variadic struct {
	buf  []byte
	wipe func(...[]byte)
}

func NewVariadic() Variadic {
	return &variadic{buf: []byte{1}, wipe: func(bs ...[]byte) { bs[1][0] = 0 }}
}

func VariadicFirst(st Variadic) byte { return st.(*variadic).buf[0] }

func (s *variadic) SaveVariadic(string) error { s.wipe(nil, s.buf); return nil }

type Filled interface{ SaveFilled(ref string) error }

func SaveFilled(st Filled) error { return st.SaveFilled("1") }

type filled struct {
	buf  []byte
	fill func([]byte)
}

func NewFilled() Filled { return &filled{buf: []byte{1}, fill: func(p []byte) { copy(p, "x") }} }

func FilledFirst(st Filled) byte { return st.(*filled).buf[0] }

func (s *filled) SaveFilled(string) error { s.fill(s.buf); return nil }

type BufferWrite interface{ SaveBufferWrite(ref string) error }

func SaveBufferWrite(st BufferWrite) error { return st.SaveBufferWrite("1") }

type bufwrite struct {
	buf   []byte
	write func([]byte)
}

func NewBufferWrite() BufferWrite {
	buf := []byte{1, 2}
	w := bytes.NewBuffer(buf[:0])
	return &bufwrite{buf: buf, write: func(p []byte) { w.Write(p) }}
}

func BufferWriteFirst(st BufferWrite) byte { return st.(*bufwrite).buf[0] }

func (s *bufwrite) SaveBufferWrite(string) error { s.write([]byte{0}); return nil }

type BufferWrap interface{ SaveBufferWrap(ref string) error }

func SaveBufferWrap(st BufferWrap) error { return st.SaveBufferWrap("1") }

type bufwrap struct {
	buf  []byte
	fill func([]byte)
}

func NewBufferWrap() BufferWrap {
	return &bufwrap{buf: []byte{1}, fill: func(p []byte) {
		w := bytes.NewBuffer(p)
		w.Reset()
		_ = w.WriteByte('x')
	}}
}

func BufferWrapFirst(st BufferWrap) byte { return st.(*bufwrap).buf[0] }

func (s *bufwrap) SaveBufferWrap(string) error { s.fill(s.buf); return nil }

type Elided interface{ SaveElided(ref string) error }

func SaveElided(st Elided) error { return st.SaveElided("1") }

type elided struct {
	buf  []byte
	wipe func([]byte) int
}

// This elided pointer literal stores a second function despite NewElided.
var made = []*elided{{buf: []byte{1}, wipe: func(b []byte) int {
	b[0] = 0
	return 0
}}}

func NewElided() Elided { return &elided{buf: []byte{1}, wipe: utf8.RuneCount} }

func Made() Elided { return made[0] }

func ElidedFirst(st Elided) byte { return st.(*elided).buf[0] }

func (s *elided) SaveElided(string) error { _ = s.wipe(s.buf); return nil }
