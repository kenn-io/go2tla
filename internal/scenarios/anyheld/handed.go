package anyheld

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"time"

	"go.kenn.io/go2tla/internal/scenarios/anyheld/far"
)

// The calls below give away a value that the program gets back where the
// model does not follow it: the cause of a context, and what a panic holds.

// broken is an error that counts, in the int it points at, each time it is
// asked for its text.
type broken struct{ at *int }

func (b broken) Error() string {
	*b.at++
	return "broken"
}

// flat is an error that only reads.
type flat string

func (f flat) Error() string { return string(f) }

type failing struct {
	n    int
	err  error
	done bool
}

func breaks() *failing {
	f := &failing{}
	f.err = broken{&f.n}
	return f
}

func reads() *failing { return &failing{err: flat("failed")} }

func (f *failing) ask(ctx context.Context) {
	if err := context.Cause(ctx); err != nil {
		_ = err.Error()
	}
	f.done = true
}

func (f *failing) cancel() {
	ctx, cancel := context.WithCancelCause(context.Background())
	cancel(f.err)
	f.ask(ctx)
}

func (f *failing) cancelDeferred() {
	ctx, cancel := context.WithCancelCause(context.Background())
	f.leave(cancel)
	f.ask(ctx)
}

func (f *failing) leave(cancel context.CancelCauseFunc) { defer cancel(f.err) }

var errStopped = errors.New("stopped")

// compared counts where the cause is the one it gave.
func (f *failing) compared() {
	ctx, cancel := context.WithCancelCause(context.Background())
	cancel(errStopped)
	if errors.Is(context.Cause(ctx), errStopped) {
		f.n++
	}
	f.done = true
}

// unread gives a cause and asks for none.
func (f *failing) unread() {
	_, cancel := context.WithCancelCause(context.Background())
	cancel(f.err)
	f.done = true
}

// uncaused gives no cause and asks for one.
func (f *failing) uncaused() {
	ctx, cancel := context.WithCancelCause(context.Background())
	f.ask(ctx)
	cancel(nil)
}

func (f *failing) timeout() {
	ctx, cancel := context.WithTimeoutCause(context.Background(), 0, f.err)
	defer cancel()
	f.ask(ctx)
}

func (f *failing) deadline() {
	ctx, cancel := context.WithDeadlineCause(context.Background(), time.Unix(1, 0), f.err)
	defer cancel()
	f.ask(ctx)
}

func (f *failing) recoveredInside() {
	defer f.print()
	panic(&fs.PathError{Op: "open", Path: "a", Err: f.err})
}

func (f *failing) print() {
	_ = fmt.Sprint(recover())
	f.done = true
}

func (f *failing) recovered() {
	defer f.print()
	panic(f.err)
}

func (f *failing) recoveredFromCall() {
	defer f.print()
	f.crash()
}

func (f *failing) recoveredJoined() {
	defer f.print()
	panic(errors.Join(f.err))
}

// crash panics where nothing recovers.
func (f *failing) crash() { panic(f.err) }

// word is a text whose String counts.
type word string

var words int

func (w word) String() string {
	words++
	return string(w)
}

// loud is an error whose Error counts, and that leads to no memory.
type loud string

func (l loud) Error() string {
	words++
	return string(l)
}

func (f *failing) report() {
	words = 0
	report := far.Reporter()
	report(loud("text"))
	f.n = words
	f.done = true
}

func (f *failing) reportFlat() {
	report := far.Reporter()
	report(flat("text"))
	f.done = true
}

// noText reads a text through a nil pointer to make a cause.
func (f *failing) noText() {
	var text *string
	ctx, cancel := context.WithTimeoutCause(context.Background(), 0, noted{*text})
	defer cancel()
	f.done = ctx != nil
}

type noted struct{ text string }

func (n noted) Error() string { return n.text }

func (f *failing) recoveredText() {
	words = 0
	defer func() {
		_ = fmt.Sprint(recover())
		f.n = words
		f.done = true
	}()
	panic(word("text"))
}

// plain is a text whose String only reads.
type plain string

func (p plain) String() string { return string(p) }

// recoveredEither panics with one of two texts that read the same.
func (f *failing) recoveredEither() {
	words = 0
	defer func() {
		_ = fmt.Sprint(recover())
		f.n = words
		f.done = true
	}()
	if f.err != nil {
		panic(word("text"))
	}
	panic(plain("text"))
}
