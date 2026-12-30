package stores

import (
	"bytes"
	"io"
	"os"
)

type Array interface{ SaveArray(ref string) error }

func SaveArray(st Array) error { return st.SaveArray("1") }

type arrayptr struct{ size func([]byte) int }

func NewArray() Array {
	return &arrayptr{size: func(p []byte) int {
		a := (*[4]byte)(p)
		return len(a)
	}}
}

func (s *arrayptr) SaveArray(ref string) error { _ = s.size([]byte(ref)); return nil }

type Exit interface{ SaveExit(ref string) error }

func SaveExit(st Exit) error { return st.SaveExit("1") }

type exiter struct{ quit func(int) }

func NewExit() Exit { return &exiter{quit: os.Exit} }

func (s *exiter) SaveExit(ref string) error {
	if ref == "" {
		s.quit(1)
	}
	return nil
}

type NilWriter interface{ SaveNilWriter(ref string) error }

func SaveNilWriter(st NilWriter) error { return st.SaveNilWriter("1") }

type nilwriter struct{ log func(string) }

func NewNilWriter() NilWriter {
	return &nilwriter{log: func(ref string) {
		var w io.Writer
		if ref == "" {
			w = new(bytes.Buffer)
		}
		_, _ = w.Write([]byte(ref))
	}}
}

func (s *nilwriter) SaveNilWriter(ref string) error { s.log(ref); return nil }
