// Package other declares the errors the sentinels fixture compares.
package other

import (
	"errors"
	"fmt"
	"io"
)

var (
	ErrGone  = errors.New("gone")
	ErrTaken = errors.New("taken")
	// ErrAccented has text outside ASCII.
	ErrAccented = errors.New("déjà pris")
	// ErrAlias is ErrGone under another name.
	ErrAlias = ErrGone
	// ErrWrapped wraps ErrGone.
	ErrWrapped = fmt.Errorf("wrapped: %w", ErrGone)
	// ErrMade is made by a function, whose value the check does not read.
	ErrMade = made("made")
)

func made(text string) error { return errors.New(text) }

// ErrNil is nil until something sets it.
var ErrNil error = nil

// Failure is an interface of errors with a code.
type Failure interface {
	error
	Code() int
}

type failure struct{}

func (failure) Error() string { return "failed" }
func (failure) Code() int     { return 1 }

// CodeError is an error type a caller may assert.
type CodeError struct{ Code int }

func (*CodeError) Error() string { return "code" }

// ErrEOF is io.EOF under another name.
var ErrEOF = io.EOF

// Unset is a Failure no one has set.
var Unset Failure

// ErrFailed is a Failure.
var ErrFailed Failure = failure{}

// LastError is nil until something sets it.
var LastError error

// Names is a variable of another type, which a scenario does not read.
var Names = []string{"a"}

// ErrFailedCode matches any failure with its code.
var ErrFailedCode error = coded{}

type coded struct{ failure }

func (coded) Is(target error) bool {
	e, ok := target.(Failure)
	return ok && e.Code() == 1
}
