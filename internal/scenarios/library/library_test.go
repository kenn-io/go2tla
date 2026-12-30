package library

import (
	"context"
	"strings"
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

func isOK(b *box) bool  { return !modelcheck.Done("a") || b.ok }
func notOK(b *box) bool { return !modelcheck.Done("a") || !b.ok }

// Each fixture gives in the model what it gives in Go.
func TestTheLibraryReadsAsGo(t *testing.T) {
	for name, test := range map[string]struct {
		run  func(*box)
		text string
		n    int
	}{
		"wrap":         {(*box).wrap, "claim a: taken", 0},
		"join":         {(*box).join, "taken\nagain: taken", 0},
		"contexts":     {(*box).contexts, "", 0},
		"isBeforeOwn":  {(*box).isBeforeOwn, "", 0},
		"joinNothing":  {(*box).joinNothing, "", 0},
		"joinMany":     {(*box).joinMany, "", 0},
		"wrapConcrete": {(*box).wrapConcrete, "", 0},
		"wrapTwo":      {(*box).wrapTwo, "taken: gone", 0},
		"wrapTwoNil":   {(*box).wrapTwoNil, "", 0},
		"phaseText":    {(*box).phaseText, "state: ok", 0},
	} {
		t.Run(name, func(t *testing.T) {
			b := fresh()
			test.run(b)
			if !b.ok || b.text != test.text {
				t.Fatalf("Go gives %v and %q, and the fixture is written for true and %q", b.ok, b.text, test.text)
			}
			scenariotest.Verify(t, fresh, test.run, "OK", isOK)
			scenariotest.Breaks(t, fresh, test.run, "NotOK", notOK)
		})
	}
}

func wrapText(b *box) bool  { return !modelcheck.Done("a") || b.text == "claim a: taken" }
func joinText(b *box) bool  { return !modelcheck.Done("a") || b.text == "taken\nagain: taken" }
func logged(b *box) bool    { return !modelcheck.Done("a") || b.n == 1 }
func firstWay(b *box) bool  { return !modelcheck.Done("a") || b.n == 1 }
func secondWay(b *box) bool { return !modelcheck.Done("a") || b.n == 2 }

// The texts of errors are Go's, and a log call changes nothing.
func TestTextsAndLogs(t *testing.T) {
	scenariotest.Verify(t, fresh, (*box).wrap, "Text", wrapText)
	scenariotest.Verify(t, fresh, (*box).join, "Text", joinText)
	scenariotest.Breaks(t, fresh, (*box).join, "Wrap", wrapText)
	scenariotest.Verify(t, fresh, (*box).wrapTwo, "Text", func(b *box) bool { return !modelcheck.Done("a") || b.text == "taken: gone" })
	scenariotest.Breaks(t, fresh, (*box).wrapTwo, "Other", func(b *box) bool { return !modelcheck.Done("a") || b.text == "gone: taken" })
	scenariotest.Verify(t, fresh, (*box).phaseText, "Text", func(b *box) bool { return !modelcheck.Done("a") || b.text == "state: ok" })
	scenariotest.Breaks(t, fresh, (*box).phaseText, "Other", func(b *box) bool { return !modelcheck.Done("a") || b.text == "state: " })
	b := fresh()
	b.logs()
	if b.n != 1 {
		t.Fatalf("Go logs and gives n = %d", b.n)
	}
	scenariotest.Verify(t, fresh, (*box).logs, "Logged", logged)
	scenariotest.Breaks(t, fresh, (*box).logs, "Other", func(b *box) bool { return !modelcheck.Done("a") || b.n == 2 })
}

// A call in a log call's arguments runs, in Go and in the check.
func TestALogCallsArgumentsRun(t *testing.T) {
	b := fresh()
	b.logsACall()
	if b.n != 2 {
		t.Fatalf("Go gives n = %d, and the fixture is written for 2", b.n)
	}
	twice := func(b *box) bool { return !modelcheck.Done("a") || b.n == 2 }
	scenariotest.Verify(t, fresh, (*box).logsACall, "Twice", twice)
	scenariotest.Breaks(t, fresh, (*box).logsACall, "Once", logged)
}

// A log call on a nil logger stops the program, as in Go.
func TestANilLoggerStops(t *testing.T) {
	scenariotest.GoPanic(t, fresh(), (*box).nilLogger)
	scenariotest.PanicContaining(t, scenariotest.One(fresh, (*box).nilLogger, "Any", func(b *box) bool { return true }), "",
		"nil pointer dereference")
}

// A stub for a method of context.Context is the context's, where the
// scenario gives one.
func TestAContextStubStandsIn(t *testing.T) {
	stubbed := scenariotest.One(fresh, (*box).cancelled, "OK", isOK)
	stubbed.Stubs = map[string]any{"context.Context.Err": func(ctx context.Context) error { return context.Canceled }}
	stubbed.Verify(t, "")
	scenariotest.Breaks(t, fresh, (*box).cancelled, "OK", isOK)
}

// A time is before one a second after it, and the zero time is zero.
func TestTimesCompareAsGoDoes(t *testing.T) {
	b := fresh()
	b.times()
	if !b.ok {
		t.Fatal("Go gives false, and the fixture is written for true")
	}
	scenariotest.Verify(t, fresh, (*box).times, "OK", isOK)
	scenariotest.Breaks(t, fresh, (*box).times, "NotOK", notOK)
	scenariotest.Verify(t, fresh, (*box).times, "First", firstWay)
	scenariotest.Breaks(t, fresh, (*box).times, "Second", secondWay)
}

// The text of an error made from one whose Error the model does not run
// ends the check, where it would be a guess.
func TestAnUnknownTextEndsTheCheck(t *testing.T) {
	scenariotest.UnfinishedBecause(t, scenariotest.One(fresh, (*box).unknownText, "Any", func(b *box) bool { return true }), "",
		"the text of this error comes from an error whose Error the check does not run")
}

// A nil parent context stops the program, as in Go.
func TestANilParentContextStops(t *testing.T) {
	scenariotest.PanicContaining(t, scenariotest.One(fresh, (*box).nilParent, "Any", func(b *box) bool { return true }), "",
		"cannot create context from nil parent")
}

// A cancel func no code of the package sets is nil, and calling it stops
// the program, as in Go.
func TestANilCancelFuncStops(t *testing.T) {
	scenariotest.PanicContaining(t, scenariotest.One(fresh, (*box).cancelOther, "Any", func(b *box) bool { return true }), "",
		"invalid memory address or nil pointer dereference")
}

// What the library surface does not read is refused.
func TestWhatTheLibraryRefuses(t *testing.T) {
	scenariotest.Refusals(t, fresh, "Any", func(b *box) bool { return true }, []scenariotest.Refusal[*box]{
		{(*box).sameTime, "a scenario check does not compare times with == or !=, which also compares their location and monotonic clock reading: compare them with Equal"},
		{(*box).byTime, "a scenario check does not read a map keyed by time.Time"},
	})
}

// errors.Is, As and Unwrap end the check where Go would call an error's
// own Is, As or Unwrap, which the check does not run. The package has such
// a type, and isBeforeOwn, which matches before it reaches one, goes on.
func TestAnErrorsOwnUnwrapEndsTheCheck(t *testing.T) {
	for name, run := range map[string]func(*box){"is": (*box).isOwn, "as": (*box).asOwn, "unwrap": (*box).unwrapOwn} {
		b := fresh()
		run(b)
		if !b.ok {
			t.Fatalf("%s: Go gives false, and the fixture is written for true", name)
		}
		stopped := scenariotest.Unfinished(t, scenariotest.One(fresh, run, "Any", func(b *box) bool { return true }), "")
		if want := "method of its own, which the check does not run"; !strings.Contains(stopped.Reason, want) {
			t.Errorf("%s: want %q, got: %s", name, want, stopped.Reason)
		}
	}
}
