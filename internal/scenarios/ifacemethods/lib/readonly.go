package lib

import (
	"errors"
	"fmt"
	"io"
	"strings"
)

// Label keeps its bytes when a library formats or encodes it.
type Label []byte

func (v Label) String() string               { return string(v) }
func (v Label) GoString() string             { return "Label(" + string(v) + ")" }
func (v Label) MarshalText() ([]byte, error) { return v, nil }

// Number holds a decimal number already written as JSON.
type Number []byte

func (n Number) MarshalJSON() ([]byte, error) { return n, nil }

// Hidden leaves a secret out of formatted output.
type Hidden []byte

func (Hidden) Format(fmt.State, rune) {}

// Closed fails every transfer without changing its buffer.
type Closed []byte

func (Closed) Read([]byte) (int, error)          { return 0, io.ErrClosedPipe }
func (Closed) Write([]byte) (int, error)         { return 0, io.ErrClosedPipe }
func (Closed) WriteString(string) (int, error)   { return 0, io.ErrClosedPipe }
func (Closed) WriteTo(io.Writer) (int64, error)  { return 0, io.ErrClosedPipe }
func (Closed) ReadFrom(io.Reader) (int64, error) { return 0, io.ErrClosedPipe }

// A Failure can wrap a missing entry.
type Failure []byte

func (e Failure) Error() string        { return string(e) }
func (e Failure) Is(target error) bool { return false }
func (e Failure) As(target any) bool   { return false }
func (e Failure) Unwrap() error        { return missing{} }

type missing struct{}

func (missing) Error() string { return "missing" }

// Report reads a failure through the library and forwards its arguments.
type Report struct{ Problem Failure }

func (r Report) message(p []byte) (Closed, string) {
	args := []string{"missing", r.Problem.Error()}
	return nil, strings.NewReplacer(args...).Replace(string(p))
}

func (r Report) Write(p []byte) (int, error) {
	var m missing
	if errors.Is(r.Problem, missing{}) && errors.As(r.Problem, &m) {
		return io.WriteString(r.message(p))
	}
	return len(p), nil
}
