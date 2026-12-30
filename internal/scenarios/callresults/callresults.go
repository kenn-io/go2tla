// Package callresults holds the fixtures for a call whose arguments are the
// several results of another call, as f(g()).
package callresults

import (
	"context"
	"errors"
	"strconv"
	"strings"
)

// handOff says where a fence went: a named integer its function returns
// beside an error, as the code these fixtures are shaped after does.
type handOff uint8

const (
	notHandedOff handOff = iota
	handedToRecovery
)

func (h handOff) toRecovery() bool { return h == handedToRecovery }

var errLost = errors.New("lost")

// work is what a caller asks for, passed by value.
type work struct {
	again bool
	fails bool
}

type fence struct {
	state handOff
	lost  bool
	// failed is whether the error a call gave was not nil.
	failed bool
	// order has a digit for each call in the order they ran: 1 for the call
	// that gives the results, 2 for the call that takes them.
	order int
	n     int
	done  bool
}

func fresh() *fence { return &fence{} }

// recoveryHandOff takes the two results of the call that hands a fence
// over.
func recoveryHandOff(handed bool, err error) (handOff, error) {
	if handed {
		return handedToRecovery, err
	}
	return notHandedOff, err
}

// hand gives whether the fence went to recovery, and an error.
func hand(_ context.Context, f *fence, w work) (bool, error) {
	f.order = f.order*10 + 1
	if w.fails {
		return false, errLost
	}
	return true, nil
}

// release passes hand's results on whole, in an assignment and in a return.
func release(ctx context.Context, f *fence, w work) (handOff, error) {
	if w.again {
		h, err := recoveryHandOff(hand(ctx, f, w))
		if err != nil || h.toRecovery() {
			return h, err
		}
		return notHandedOff, nil
	}
	return recoveryHandOff(hand(ctx, f, w))
}

// returned passes the results on in a return statement: the fence is handed
// over.
func (f *fence) returned() {
	h, err := release(context.Background(), f, work{})
	f.state, f.lost, f.done = h, err == errLost, true
}

// assigned passes them on in an assignment, where the inner call fails.
func (f *fence) assigned() {
	h, err := release(context.Background(), f, work{again: true, fails: true})
	f.state, f.lost, f.done = h, err == errLost, true
}

// settle is a method that takes the two results.
func (f *fence) settle(handed bool, err error) (handOff, error) {
	f.order = f.order*10 + 2
	return recoveryHandOff(handed, err)
}

// inOrder calls a method on the results: Go runs hand first.
func (f *fence) inOrder() {
	h, err := f.settle(hand(context.Background(), f, work{}))
	f.state, f.lost, f.done = h, err == errLost, true
}

// outOfOrder runs the two calls the other way around.
func (f *fence) outOfOrder() {
	h, err := f.settle(true, nil)
	_, _ = hand(context.Background(), f, work{})
	f.state, f.lost, f.done = h, err == errLost, true
}

func halves() (int, int)                { return 7, 2 }
func minus(a, b int) int                { return a - b }
func double(n int) int                  { return n * 2 }
func triple(n int) int                  { return n * 3 }
func run(n int, step func(int) int) int { return step(n) }

// subtracted gives each result to the parameter in its place.
func (f *fence) subtracted() {
	f.n = minus(halves())
	f.done = true
}

// swapped gives them the other way around.
func (f *fence) swapped() {
	b, a := halves()
	f.n = minus(a, b)
	f.done = true
}

// denied is an error held through a pointer.
type denied struct{ reason string }

func (d *denied) Error() string { return d.reason }

// unlocked gives a nil pointer, which is not a nil error once Go puts it in
// one.
func unlocked() (bool, *denied) { return true, nil }

// typedNil passes a nil *denied where the parameter is an error.
func (f *fence) typedNil() {
	_, err := recoveryHandOff(unlocked())
	f.failed, f.done = err != nil, true
}

// plainNil passes nil itself.
func (f *fence) plainNil() {
	_, err := recoveryHandOff(true, nil)
	f.failed, f.done = err != nil, true
}

func twice() (int, func(int) int)  { return 3, double }
func thrice() (int, func(int) int) { return 3, triple }

// doubled passes a function among the results, which run then calls.
func (f *fence) doubled() {
	f.n = run(twice())
	f.done = true
}

// tripled passes another.
func (f *fence) tripled() {
	f.n = run(thrice())
	f.done = true
}

func textAndCount() (string, int) { return "ab", 2 }

// repeated passes the results to a function of another package, which a
// stub stands in for.
func (f *fence) repeated() {
	f.n = len(strings.Repeat(textAndCount()))
	f.done = true
}

func isError(_ int, err error) bool { return err != nil }

// parsed gives a function of the package the results of a call of another
// package, which the check makes up where no stub gives them.
func (f *fence) parsed() {
	f.failed = isError(strconv.Atoi("7"))
	f.done = true
}

// deferred defers a call that takes the results: Go runs hand at the defer
// statement and settle when the function returns.
func (f *fence) deferred() {
	defer f.settle(hand(context.Background(), f, work{}))
	f.done = true
}

func (f *fence) withSelf() (*fence, bool, error) { return f, true, nil }

// throughType gives the results to a method called through its type, the
// first as what the method is called on.
func (f *fence) throughType() {
	f.state, _ = (*fence).settle(f.withSelf())
}
