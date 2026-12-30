// Package library holds the fixtures for the standard library a scenario
// check reads with no stub.
package library

import (
	"context"
	"errors"
	"fmt"
	"log"
	"log/slog"
	"sync"
	"time"
)

var (
	errTaken = errors.New("taken")
	errGone  = errors.New("gone")
)

// phase is a string type with a method fmt does not call.
type phase string

func (p phase) ready() bool { return p == "ready" }

type notFound struct{ name string }

func (e *notFound) Error() string { return e.name + " not found" }

type key struct{}

// wrapped has an Unwrap method of its own, which the check does not run.
type wrapped struct{ err error }

func (w *wrapped) Error() string { return "wrapped" }
func (w *wrapped) Unwrap() error { return w.err }

func (b *box) isOwn() { b.ok = errors.Is(&wrapped{err: errTaken}, errTaken) }

// isBeforeOwn matches the target before it reaches the error with its own
// Unwrap, so Go calls no method of it.
func (b *box) isBeforeOwn() {
	b.ok = errors.Is(errors.Join(errTaken, &wrapped{err: errTaken}), errTaken) && errors.Unwrap(&notFound{}) == nil
}
func (b *box) asOwn() {
	var nf *notFound
	b.ok = errors.As(fmt.Errorf("x: %w", &wrapped{err: &notFound{}}), &nf)
}
func (b *box) unwrapOwn() { b.ok = errors.Unwrap(&wrapped{err: errTaken}) == errTaken }

type box struct {
	stop   context.CancelFunc
	mu     sync.Mutex
	logger *slog.Logger
	text   string
	ok     bool
	n      int
	when   time.Time
}

func fresh() *box { return &box{} }

// wrap wraps the sentinel, and finds it again.
func (b *box) wrap() {
	err := fmt.Errorf("claim %s: %w", "a", errTaken)
	b.text = err.Error()
	b.ok = errors.Is(err, errTaken) && errors.Unwrap(err) == errTaken && !errors.Is(err, context.Canceled)
}

// wrapConcrete wraps an error held in its own pointer type.
func (b *box) wrapConcrete() {
	err := fmt.Errorf("x: %w", &notFound{name: "y"})
	var nf *notFound
	b.ok = errors.As(err, &nf) && nf.name == "y"
}

// join joins two errors and a nil one.
func (b *box) join() {
	err := errors.Join(errTaken, nil, &notFound{name: "x"})
	var nf *notFound
	b.ok = errors.Is(err, errTaken) && errors.As(err, &nf) && nf.name == "x" && errors.Join(nil, nil) == nil
	b.text = errors.Join(errTaken, fmt.Errorf("again: %w", errTaken)).Error()
}

// unknownText reads the text of an error made from one whose Error the
// model does not run.
func (b *box) unknownText() {
	b.text = errors.Join(errTaken, &notFound{name: "x"}).Error()
}

// contexts reads a value a context holds, and is never done.
func (b *box) contexts() {
	ctx := context.WithValue(context.Background(), key{}, "v")
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	b.ok = ctx.Err() == nil && ctx.Value(key{}) == "v" && ctx.Value("other") == nil
	select {
	case <-ctx.Done():
		b.ok = false
	default:
	}
}

// logs logs, which changes nothing.
func (b *box) logs() {
	logger := slog.Default()
	logger.Warn("careful", "n", 1)
	with := logger.With("k", "v")
	with.Info("with")
	slog.Info("hello", slog.String("k", "v"))
	log.Printf("n is %d", 2)
	b.n = 1
}

// nilLogger logs to a nil logger, which stops the program.
func (b *box) nilLogger() { b.logger.Warn("careful") }

// cancelled reads a context's error, which a stub may give.
func (b *box) cancelled() {
	ctx := context.Background()
	b.ok = ctx.Err() == context.Canceled
}

// times reads time: the zero time, and a time after the present one.
func (b *box) times() {
	var zero time.Time
	now := time.Now()
	b.ok = zero.IsZero() && !now.IsZero() && zero.UTC().IsZero() && !now.UTC().IsZero() && !now.Add(time.Second).IsZero()
	if now.Before(now.Add(time.Second)) {
		b.n = 1
	} else {
		b.n = 2
	}
}

// nilParent makes a context with a nil parent.
func (b *box) nilParent() {
	var parent context.Context
	ctx := context.WithValue(parent, key{}, 1)
	b.ok = ctx != nil
}

// bump is a function of the package with an effect, called inside a log
// call's arguments.
func (b *box) bump() string {
	b.n++
	return "x"
}

// logsACall logs what a function of the package gives, inside an
// attribute: Go runs it, and so does the check.
func (b *box) logsACall() {
	logger := slog.Default()
	logger.Info("n", "d", b.bump(), slog.String("e", b.bump()))
}

// sameTime compares times with ==, which also compares their location
// and monotonic clock reading.
func (b *box) sameTime() { b.ok = time.Now() == b.when }

// byTime keys a map by time.Time.
func (b *box) byTime() {
	seen := map[time.Time]int{}
	b.n = len(seen)
}

// cancelOther calls a cancel func no context.With function of this
// function gave.
func (b *box) cancelOther() {
	cancel := b.stop
	cancel()
}

// joinNothing joins nil errors in a loop, which makes no error in Go.
func (b *box) joinNothing() {
	var err error
	for range 20 {
		err = errors.Join(err, nil)
	}
	b.ok = err == nil
}

// joinMany joins a slice literal of errors nine times: each literal is
// made once.
func (b *box) joinMany() {
	var err error
	for range 9 {
		err = errors.Join([]error{errTaken}...)
	}
	b.ok = err != nil
}

// wrapTwo wraps two errors with two %w: both are found, and Unwrap, which
// gives one error, gives none.
func (b *box) wrapTwo() {
	err := fmt.Errorf("%w: %w", errTaken, errGone)
	b.text = err.Error()
	b.ok = errors.Is(err, errTaken) && errors.Is(err, errGone) && errors.Unwrap(err) == nil
}

// wrapTwoNil wraps a nil error and another: the other is found, and the
// error is not nil.
func (b *box) wrapTwoNil() {
	var none error
	err := fmt.Errorf("a %w b %w", none, errTaken)
	b.ok = err != nil && errors.Is(err, errTaken) && !errors.Is(err, errGone)
}

// phaseText prints a string type whose method fmt does not call.
func (b *box) phaseText() {
	p := phase("ok")
	b.text = fmt.Sprintf("state: %s", p)
	b.ok = !p.ready()
}
