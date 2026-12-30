// Package arguments must have no implementation of io.Writer or error.
// The callback can reach module code only through the arguments it receives.
package arguments

import (
	"io"

	"go.kenn.io/go2tla/internal/scenarios/funcfields/stores/arguments/other"
)

type Writer interface{ SaveWriter(ref string) error }

func SaveWriter(st Writer) error { return st.SaveWriter("1") }

type ifacearg struct{ emit func(io.Writer) }

func NewWriter() Writer {
	return &ifacearg{emit: func(w io.Writer) { _, _ = w.Write([]byte("x")) }}
}

func (s *ifacearg) SaveWriter(string) error { s.emit(other.Sink{}); return nil }

type Tuple interface{ SaveTuple(ref string) error }

func SaveTuple(st Tuple) error { return st.SaveTuple("1") }

type tuplearg struct{ emit func(io.Writer, string) }

func NewTuple() Tuple {
	return &tuplearg{emit: func(w io.Writer, ref string) { _, _ = io.WriteString(w, ref) }}
}

func sinkFor(ref string) (io.Writer, string) { return other.Sink{}, ref }

func (s *tuplearg) SaveTuple(ref string) error { s.emit(sinkFor(ref)); return nil }

type Error interface{ SaveError(ref string) error }

func SaveError(st Error) error { return st.SaveError("1") }

type errarg struct{ show func(error) string }

func NewError() Error {
	return &errarg{show: func(err error) string { return err.Error() }}
}

func (s *errarg) SaveError(string) error { _ = s.show(other.Failed()); return nil }

type Library interface{ SaveLibrary(ref string) error }

func SaveLibrary(st Library) error { return st.SaveLibrary("1") }

type libarg struct {
	write func(io.Writer, string) (int, error)
}

func NewLibrary() Library { return &libarg{write: io.WriteString} }

func (s *libarg) SaveLibrary(ref string) error {
	_, err := s.write(other.Sink{}, ref)
	return err
}
