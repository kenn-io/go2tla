package keptvalues

import (
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

// A value whose Value only reads, which database/sql asks for what to
// store, reads as any value given to a call outside the package.
func TestAValueWhoseValueReadsReads(t *testing.T) {
	b := fresh()
	b.convertFixed()
	if !b.done {
		t.Fatal("Go does not convert")
	}
	scenariotest.Verify(t, fresh, (*box).convertFixed, "Done", func(b *box) bool { return !modelcheck.Done("a") || b.done })
	scenariotest.Breaks(t, fresh, (*box).convertFixed, "NotDone", func(b *box) bool { return !modelcheck.Done("a") || !b.done })
}

// A handler log/slog keeps is not judged: slog runs it only from log
// calls, which the model takes to do nothing more.
func TestAHandlerSlogKeepsIsNotJudged(t *testing.T) {
	if _, err := scenariotest.One(fresh, (*box).logCounting, "Any", func(*box) bool { return true }).Generate("X"); err != nil {
		t.Fatalf("want the counting handler slog keeps read, got: %v", err)
	}
}

// A handler a library keeps is judged by the methods it calls on it
// later: one that counts is refused, and so is one that passes each
// request on to a handler it holds while a handler of the package counts,
// since the handler it holds may be that one. A value whose Value counts
// is refused too.
func TestAKeptValueThatMayWriteIsRefused(t *testing.T) {
	before := asked
	t.Cleanup(func() { asked = before })
	fresh().convertTallied()
	if asked != before+1 {
		t.Fatalf("Go called Value %d times, want 1", asked-before)
	}
	scenariotest.Refusals(t, fresh, "Any", func(*box) bool { return true }, []scenariotest.Refusal[*box]{
		{(*box).serveCounting, "and countingHTTP.ServeHTTP stores into served at keptvalues.go:"},
		{(*box).serveWrapping, "which may hold a *countingHTTP"},
		{(*box).convertTallied, "and tallied.Value stores into asked"},
		{(*box).serveReading, "readingHTTP.ServeHTTP gives h.buf to io.Reader.Read, which fills it"},
		{(*box).serveLocking, "lockingHTTP.ServeHTTP calls sync.Locker.Lock"},
		{(*box).serveEmbedding, "which may hold a *countingHTTP"},
	})
}

// An interface a library keeps ends the check where it holds a type of the
// package whose methods the library may call later do not only read.
func TestAKeptInterfaceThatMayHoldAWritingTypeStops(t *testing.T) {
	scenariotest.UnfinishedBecause(t, scenariotest.One(fresh, (*box).serveHeld, "Done", func(b *box) bool { return !modelcheck.Done("a") || b.done }), "",
		"b.h holds a value of type *countingHTTP. http.TimeoutHandler may run countingHTTP.ServeHTTP, which stores into served at keptvalues.go:")
}
