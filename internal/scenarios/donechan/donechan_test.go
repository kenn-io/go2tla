package donechan

import (
	"testing"
	"time"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenarios/donechan/lib"
	"go.kenn.io/go2tla/internal/scenariotest"
)

// A caller that waits on a made-up Done channel goes on where the model
// closes it, and waits where it does not.
func TestAWaitGoesOnWhereTheChannelCloses(t *testing.T) {
	b := fresh()
	b.wait()
	if !b.seen {
		t.Fatal("Go does not go on")
	}
	scenariotest.Verify(t, fresh, (*box).wait, "SeenWhenDone", func(b *box) bool { return !modelcheck.Done("a") || b.seen })
	scenariotest.Breaks(t, fresh, (*box).wait, "NeverSeen", func(b *box) bool { return !b.seen })
}

// A select that does not wait meets both: the channel closed, and not yet.
func TestAPollMeetsBothOutcomes(t *testing.T) {
	scenariotest.Breaks(t, fresh, (*box).poll, "AlwaysSeen", func(b *box) bool { return !modelcheck.Done("a") || b.seen })
	scenariotest.Breaks(t, fresh, (*box).poll, "AlwaysMissed", func(b *box) bool { return !modelcheck.Done("a") || b.missed })
}

// Two calls on the same receiver give the same channel: once one call's
// channel has closed, another call's has too.
func TestTwoCallsGiveTheSameChannel(t *testing.T) {
	b := fresh()
	b.waitThenPoll()
	if !b.seen {
		t.Fatal("Go misses the closed channel")
	}
	scenariotest.Verify(t, fresh, (*box).waitThenPoll, "SeenAfterWait", func(b *box) bool { return !modelcheck.Done("a") || b.seen })
}

// A caller that only asks for the channel is not changed by its closing.
func TestAChannelNoOneWaitsOnChangesNothing(t *testing.T) {
	scenariotest.Verify(t, fresh, (*box).only, "Done", func(b *box) bool { return !modelcheck.Done("a") || b.done })
	scenariotest.Breaks(t, fresh, (*box).only, "NotDone", func(b *box) bool { return !modelcheck.Done("a") || !b.done })
}

// Done on a nil interface stops the program, as Go's does.
func TestDoneOnANilInterfaceStops(t *testing.T) {
	scenariotest.PanicContaining(t, scenariotest.One(freshNil, (*box).only, "Any", func(b *box) bool { return !modelcheck.Done("a") || b.done }), "",
		"nil pointer dereference")
}

// Only a method named Done that gives a channel to receive from, keyed by
// values the model holds as themselves, one argument each, is made up: a
// channel of events, one a caller could send on, a key that is a pointer
// or a time, and the results of another call passed on whole, are
// refused.
func TestOnlyAReceiveOnlyDoneIsMadeUp(t *testing.T) {
	scenariotest.Refusals(t, freshOther, "Any", func(*other) bool { return true }, []scenariotest.Refusal[*other]{
		{(*other).listen, "o.n.Events (notifier.Events) is a method of an interface, and no type of the package implements it"},
		{(*other).waitBoth, "o.d.Done (both.Done) is a method of an interface, and no type of the package implements it"},
		{(*other).waitPointer, "o.p.Done (byPointer.Done) is a method of an interface, and no type of the package implements it"},
		{(*other).waitTime, "o.t.Done (byTime.Done) is a method of an interface, and no type of the package implements it"},
		{(*other).waitPair, "o.w.Done (byPair.Done) is a method of an interface, and no type of the package implements it"},
	})
}

// A type of the package named done is an ordinary object, which no step
// closes.
func TestATypeNamedDoneIsNoChannel(t *testing.T) {
	scenariotest.Verify(t, fresh, (*box).count, "Counted", func(b *box) bool { return !modelcheck.Done("a") || b.seen })
	scenariotest.Breaks(t, fresh, (*box).count, "NotCounted", func(b *box) bool { return !modelcheck.Done("a") || !b.seen })
}

// Done(id) gives one channel for each journey: two journeys close apart,
// and asking for one again gives the channel already closed.
func TestEachKeyHasAChannelOfItsOwn(t *testing.T) {
	tr := freshTrip()
	tr.waitOne()
	if !tr.seen {
		t.Fatal("Go misses journey 2")
	}
	scenariotest.Breaks(t, freshTrip, (*trip).waitOne, "SecondClosedWithFirst", func(t *trip) bool { return !t.done || t.seen })
	for name, run := range map[string]func(*trip){"one interface": (*trip).waitSame, "two interfaces": (*trip).waitSameByKey} {
		t.Run(name, func(t *testing.T) {
			scenariotest.Verify(t, freshTrip, run, "SameClosed", func(t *trip) bool { return !t.done || t.seen })
		})
	}
}

// Two interfaces may write the type of a parameter in two ways. The method is
// one, so a key has one channel.
func TestATypeWrittenInTwoWaysIsOneKey(t *testing.T) {
	s := freshSpelling()
	s.compare()
	if !s.same {
		t.Fatal("Go gives two channels")
	}
	scenariotest.Verify(t, freshSpelling, (*spelling).compare, "Same", func(s *spelling) bool { return !s.done || s.same })
	scenariotest.Breaks(t, freshSpelling, (*spelling).compare, "Differ", func(s *spelling) bool { return !s.done || !s.same })
}

// With a bool, Done may not know the key: then it gives a nil channel, and
// never false with one that closes.
func TestAnUnknownKeyGivesANilChannel(t *testing.T) {
	scenariotest.Breaks(t, freshTrip, (*trip).ask, "AlwaysKnown", func(t *trip) bool { return !t.unknown })
	scenariotest.Verify(t, freshTrip, (*trip).ask, "UnknownIsNil", func(t *trip) bool { return !t.unknown || t.nilOK })
}

// A watcher of another package that reaches what the scenario shares, as
// one holding the scenario's own channel, may give that channel: the
// check ends there instead of making one up.
func TestAWatcherThatHoldsAChannelOfTheScenarioStops(t *testing.T) {
	s := freshShared()
	s.closeAndPoll()
	if !s.seen {
		t.Fatal("Go misses the closed channel")
	}
	check := scenariotest.One(freshShared, (*shared).closeAndPoll, "Seen", func(s *shared) bool { return !modelcheck.Done("a") || s.seen })
	scenariotest.UnfinishedBecause(t, check, "", "may give a channel of the scenario's")
}

// byDuration keys its channels by a duration.
type byDuration interface {
	Done(d time.Duration) <-chan struct{}
}

type waits struct {
	t    byDuration
	seen bool
}

// A Done given a duration has one channel for each. The time between two
// readings of the clock may be any of them, so the check ends there.
func TestADurationTheCheckDoesNotKnowIsNoKey(t *testing.T) {
	fresh := func() *waits { return &waits{t: lib.Timeouts{}} }
	seen := func(w *waits) bool { return !modelcheck.Done("a") || w.seen }
	elapsed := func(w *waits) {
		start := time.Now()
		<-w.t.Done(time.Since(start))
		w.seen = true
	}
	scenariotest.UnfinishedBecause(t, scenariotest.One(fresh, elapsed, "Seen", seen), "", "how much time passes between two readings of the clock")
	known := func(w *waits) {
		<-w.t.Done(time.Second)
		w.seen = true
	}
	scenariotest.Verify(t, fresh, known, "Seen", seen)
	scenariotest.Breaks(t, fresh, known, "NotSeen", func(w *waits) bool { return !w.seen })
}
