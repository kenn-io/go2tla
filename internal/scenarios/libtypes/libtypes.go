// Package libtypes holds the fixtures for the types of values that the library
// makes.
package libtypes

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"time"
)

type key struct{}

type box struct {
	mu   sync.Mutex
	kept any
	text string
}

func fresh() *box { return &box{} }

func (b *box) keep(x any) {
	b.mu.Lock()
	b.kept = x
	b.mu.Unlock()
}

func (b *box) plain()    { b.keep(errors.New("x")) }
func (b *box) noVerb()   { b.keep(fmt.Errorf("x")) }
func (b *box) printed()  { b.keep(fmt.Errorf("a: %v", errors.New("x"))) }
func (b *box) number()   { b.keep(fmt.Errorf("a: %d", 3)) }
func (b *box) wrapped()  { b.keep(fmt.Errorf("a: %w", errors.New("x"))) }
func (b *box) wrapsNil() { var none error; b.keep(fmt.Errorf("a: %w", none)) }
func (b *box) wrapsTwo() { b.keep(fmt.Errorf("%w %w", errors.New("x"), errors.New("y"))) }
func (b *box) joined()   { b.keep(errors.Join(errors.New("x"), errors.New("y"))) }
func (b *box) eof()      { b.keep(io.EOF) }
func (b *box) canceled() { b.keep(context.Canceled) }
func (b *box) deadline() { b.keep(context.DeadlineExceeded) }
func (b *box) closed()   { b.keep(net.ErrClosed) }

func (b *box) background() { b.keep(context.Background()) }
func (b *box) todo()       { b.keep(context.TODO()) }
func (b *box) value()      { b.keep(context.WithValue(context.Background(), key{}, "x")) }
func (b *box) cancel() {
	ctx, stop := context.WithCancel(context.Background())
	b.keep(ctx)
	stop()
}
func (b *box) cause() {
	ctx, stop := context.WithCancelCause(context.Background())
	b.keep(ctx)
	stop(nil)
}
func (b *box) timeout() {
	ctx, stop := context.WithTimeout(context.Background(), time.Hour)
	b.keep(ctx)
	stop()
}

// soon has a parent whose deadline may be the sooner one, and then Go makes a
// context of another type.
func (b *box) soon() {
	ctx, stop := context.WithTimeout(context.Background(), time.Minute)
	later, stopLater := context.WithTimeout(ctx, time.Hour)
	b.keep(later)
	stopLater()
	stop()
}

func (b *box) without() { b.keep(context.WithoutCancel(context.Background())) }

// unwraps asks whether errors with a %w, and without, have an Unwrap method.
func (b *box) unwraps() {
	type unwrapper interface{ Unwrap() error }
	var none error
	_, plain := fmt.Errorf("a: %v", errors.New("x")).(unwrapper)
	_, wraps := fmt.Errorf("a: %w", none).(unwrapper)
	_, two := fmt.Errorf("%w %w", none, none).(unwrapper)
	b.mu.Lock()
	b.text = fmt.Sprintf("%t %t %t", plain, wraps, two)
	b.mu.Unlock()
}

func (b *box) says(text string) {
	b.mu.Lock()
	b.text = text
	b.mu.Unlock()
}

// The texts of the library's errors, and the names of types as %T prints them.
func (b *box) textOfEOF()  { b.says(io.EOF.Error()) }
func (b *box) typeOfEOF()  { b.says(fmt.Sprintf("%T", io.EOF)) }
func (b *box) typeOfTODO() { b.says(fmt.Sprintf("%T", context.TODO())) }
func (b *box) typeOfTwo()  { b.says(fmt.Sprintf("%T", fmt.Errorf("%w %w", io.EOF, io.EOF))) }
func (b *box) textOfWrap() { b.says(fmt.Errorf("read: %w", io.EOF).Error()) }

// found looks for a sentinel behind two errors.
func (b *box) found() {
	err := fmt.Errorf("%w, %w", errors.New("x"), fmt.Errorf("y: %w", io.EOF))
	b.says(fmt.Sprintf("%t %t %t", errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF), io.EOF == errors.New("EOF")))
}
