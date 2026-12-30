package stores

import "io"

type LiteralSink interface{ SaveLiteralSink(ref string) error }

func SaveLiteralSink(st LiteralSink) error { return st.SaveLiteralSink("1") }

var LiteralSinkWrites int

type sink struct{}

func (sink) Write(p []byte) (int, error) {
	LiteralSinkWrites++
	return len(p), nil
}

type sinkwrite struct{ log func(string) }

func NewLiteralSink() LiteralSink {
	return &sinkwrite{log: func(ref string) { _, _ = io.WriteString(sink{}, ref) }}
}

func (s *sinkwrite) SaveLiteralSink(ref string) error { s.log(ref); return nil }

type ZeroSink interface{ SaveZeroSink(ref string) error }

func SaveZeroSink(st ZeroSink) error { return st.SaveZeroSink("1") }

var ZeroSinkWrites int

type zeroSink struct{}

func (zeroSink) Write(p []byte) (int, error) {
	ZeroSinkWrites++
	return len(p), nil
}

type zerosink struct{ log func(string) }

func NewZeroSink() ZeroSink {
	return &zerosink{log: func(ref string) {
		var dst zeroSink
		_, _ = io.WriteString(dst, ref)
		_, _ = io.WriteString(new(zeroSink), ref)
	}}
}

func (s *zerosink) SaveZeroSink(ref string) error { s.log(ref); return nil }

type PointerSink interface{ SavePointerSink(ref string) error }

func SavePointerSink(st PointerSink) error { return st.SavePointerSink("1") }

var PointerSinkWrites int

type pointerSink struct{}

func (*pointerSink) Write(p []byte) (int, error) {
	PointerSinkWrites++
	return len(p), nil
}

type newsink struct{ log func(string) }

func NewPointerSink() PointerSink {
	return &newsink{log: func(ref string) { _, _ = io.WriteString(new(pointerSink), ref) }}
}

func (s *newsink) SavePointerSink(ref string) error { s.log(ref); return nil }
