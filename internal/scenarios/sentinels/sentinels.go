// Package sentinels holds the fixtures for errors another package
// declares, as store.ErrNotFound.
package sentinels

import (
	"compress/gzip"
	"errors"
	"fmt"
	"io"

	"go.kenn.io/go2tla/internal/scenarios/sentinels/other"
)

type box struct {
	err  error
	ok   bool
	text string
}

func fresh() *box { return &box{} }

// compare compares another package's errors with == and errors.Is.
func (b *box) compare() {
	err := fmt.Errorf("find: %w", other.ErrGone)
	b.ok = errors.Is(err, other.ErrGone) && !errors.Is(err, other.ErrTaken) && other.ErrGone != other.ErrTaken
	b.err = other.ErrGone
	b.text = other.ErrGone.Error()
}

// accented reads the text of an error whose text is outside ASCII.
func (b *box) accented() { b.text = other.ErrAccented.Error() }

// names reads a variable of another package that is no error.
func (b *box) names() { b.text = other.Names[0] }

// declared compares errors another package declares from its other
// errors: one under another name, and one that wraps another.
func (b *box) declared() {
	b.ok = other.ErrAlias == other.ErrGone && errors.Is(other.ErrWrapped, other.ErrGone) && other.ErrWrapped != other.ErrGone && !errors.Is(other.ErrWrapped, other.ErrTaken)
	b.text = other.ErrWrapped.Error()
}

// made asks errors.Is for an error whose value the check does not read,
// in itself and in what wraps it.
func (b *box) made() {
	b.ok = errors.Is(other.ErrMade, other.ErrMade) && errors.Is(fmt.Errorf("x: %w", other.ErrMade), other.ErrMade)
}

// madeAssert asserts the type of such an error.
func (b *box) madeAssert() { _, b.ok = other.ErrMade.(*other.CodeError) }

// madeEqual compares such an error with ==.
func (b *box) madeEqual() { b.ok = other.ErrMade == other.ErrMade }

// failed asks errors.Is for an interface of errors of another package.
func (b *box) failed() { b.ok = errors.Is(other.ErrFailed, other.ErrGone) }

func (b *box) setLater() { b.err = other.ErrNil }

// reexported compares io.EOF under another package's name for it.
func (b *box) reexported() {
	b.ok = errors.Is(io.EOF, other.ErrEOF) && other.ErrEOF == io.EOF && !errors.Is(other.ErrEOF, other.ErrGone)
}

// library reads the text of an error the standard library declares as
// errors.New of a constant.
func (b *box) library() { b.text = gzip.ErrHeader.Error() }

// unset reads a Failure no one has set.
func (b *box) unset() { b.ok = other.Unset == nil }

// mayWrap asks whether an error whose value the check does not read wraps
// another, which Go answers false for.
func (b *box) mayWrap() { b.ok = errors.Is(other.ErrMade, other.ErrGone) }

// keeps holds on to an error that wraps another.
func (b *box) keeps() { b.err = other.ErrWrapped }

func (b *box) last() { b.err = other.LastError }

var (
	errBase    = errors.New("base")
	errWrapped = fmt.Errorf("wrapped: %w", errBase)
	errAlias   = errWrapped
)

// own compares the package's own errors declared from one another.
func (b *box) own() {
	b.ok = errors.Is(errAlias, errBase) && errAlias == errWrapped && errWrapped != errBase
	b.text = errAlias.Error()
}
