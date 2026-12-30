package channels

import (
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

type actors = map[string]func(*pipe)
type rules = map[string]func(*pipe) bool

func check(setup func() *pipe, a actors, r rules) modelcheck.Scenario[*pipe] {
	return modelcheck.Scenario[*pipe]{Setup: setup, Actors: a, Rules: r}
}

func gotSeven(p *pipe) bool { return !modelcheck.Done("b") || p.got == 7 }
func gotEight(p *pipe) bool { return !modelcheck.Done("b") || p.got == 8 }

// A send on an unbuffered channel meets a receive, whichever comes first.
func TestASendMeetsAReceive(t *testing.T) {
	for name, setup := range map[string]func() *pipe{"unbuffered": unbuffered, "buffered": buffered} {
		t.Run(name, func(t *testing.T) {
			a := actors{"a": (*pipe).sendSeven, "b": (*pipe).receive}
			check(setup, a, rules{"Seven": gotSeven}).Verify(t, "")
			check(setup, a, rules{"Eight": gotEight}).ExpectViolation(t, "", "Eight")
		})
	}
}

func sumSix(p *pipe) bool  { return !modelcheck.Done("b") || p.sum == 6 }
func sumFive(p *pipe) bool { return !modelcheck.Done("b") || p.sum == 5 }

// A range over a channel receives until the channel is closed, through a
// buffer or not, and from a channel Setup filled and closed.
func TestARangeReceivesUntilClose(t *testing.T) {
	for name, setup := range map[string]func() *pipe{"unbuffered": unbuffered, "buffered": buffered} {
		t.Run(name, func(t *testing.T) {
			a := actors{"a": (*pipe).produce, "b": (*pipe).consume}
			check(setup, a, rules{"Six": sumSix}).Verify(t, "")
			check(setup, a, rules{"Five": sumFive}).ExpectViolation(t, "", "Five")
		})
	}
	t.Run("filled in Setup", func(t *testing.T) {
		a := actors{"b": (*pipe).consume}
		check(filled, a, rules{"Six": sumSix}).Verify(t, "")
		check(filled, a, rules{"Five": sumFive}).ExpectViolation(t, "", "Five")
	})
}

func zeroAndClosed(p *pipe) bool { return !modelcheck.Done("b") || p.got == 0 && !p.ok }
func stillOpen(p *pipe) bool     { return !modelcheck.Done("b") || p.ok }

// A receive from a closed, empty channel gives the zero value and false.
func TestAClosedChannelGivesZero(t *testing.T) {
	a := actors{"b": (*pipe).drained}
	check(filled, a, rules{"Zero": zeroAndClosed}).Verify(t, "")
	check(filled, a, rules{"Open": stillOpen}).ExpectViolation(t, "", "Open")
}

func sawIt(p *pipe) bool { return !modelcheck.Done("b") || p.seen }

// What a sender wrote before an unbuffered send is there for the receiver.
// What it writes after may not be.
func TestAnUnbufferedSendHandsOver(t *testing.T) {
	check(unbuffered, actors{"a": (*pipe).handOff, "b": (*pipe).look}, rules{"Saw": sawIt}).Verify(t, "")
	check(unbuffered, actors{"a": (*pipe).handOffLate, "b": (*pipe).look}, rules{"Saw": sawIt}).ExpectViolation(t, "", "Saw")
}

func sentOne(p *pipe) bool { return !modelcheck.Done("a") || p.ok }
func gaveUp(p *pipe) bool  { return !modelcheck.Done("a") || !p.ok }

// A select with a default does not wait: a send with no room and no
// receiver takes the default.
func TestASelectWithADefaultDoesNotWait(t *testing.T) {
	check(unbuffered, actors{"a": (*pipe).trySend}, rules{"GaveUp": gaveUp}).Verify(t, "")
	check(unbuffered, actors{"a": (*pipe).trySend}, rules{"Sent": sentOne}).ExpectViolation(t, "", "Sent")
	check(buffered, actors{"a": (*pipe).trySend}, rules{"Sent": sentOne}).Verify(t, "")
}

func pickedSeven(p *pipe) bool { return !modelcheck.Done("b") || p.picked == 7 }
func pickedDone(p *pipe) bool  { return !modelcheck.Done("b") || p.picked == -1 }
func pickedOne(p *pipe) bool   { return !modelcheck.Done("b") || p.picked == 7 || p.picked == -1 }

// A select takes whichever case can go ahead, and each can.
func TestASelectTakesEitherCase(t *testing.T) {
	a := actors{"a": (*pipe).sendSeven, "b": (*pipe).either, "c": (*pipe).finish}
	check(both, a, rules{"One": pickedOne}).Verify(t, "")
	check(both, a, rules{"Seven": pickedSeven}).ExpectViolation(t, "", "Seven")
	check(both, a, rules{"Done": pickedDone}).ExpectViolation(t, "", "Done")
}

// A receive nobody sends to waits for good, and that is a deadlock, as is
// a receive from a nil channel.
func TestAReceiveWithNoSenderIsADeadlock(t *testing.T) {
	check(unbuffered, actors{"b": (*pipe).receive}, rules{"Any": func(p *pipe) bool { return true }}).ExpectViolation(t, "", "")
	check(unbuffered, actors{"b": (*pipe).nilReceive}, rules{"Any": func(p *pipe) bool { return true }}).ExpectViolation(t, "", "")
}

// Setup runs alone, so a receive there that nothing can satisfy ends the
// check.
func TestSetupThatWouldWaitEndsTheCheck(t *testing.T) {
	scenariotest.UnfinishedBecause(t, check(stuck, actors{"b": (*pipe).receive}, rules{"Any": func(p *pipe) bool { return true }}), "",
		"Setup runs alone, and it would wait here for good")
}

// Go stops a program that closes a channel twice, sends on a closed one or
// closes a nil one.
func TestWhatStopsAProgram(t *testing.T) {
	for _, test := range []struct {
		run  func(*pipe)
		want string
	}{
		{(*pipe).closeTwice, "panic: close of closed channel"},
		{(*pipe).sendClosed, "panic: send on closed channel"},
		{(*pipe).closeNil, "panic: close of nil channel"},
	} {
		run, want := test.run, test.want
		scenariotest.PanicContaining(t, check(unbuffered, actors{"a": run}, rules{"Any": func(p *pipe) bool { return true }}), "", want)
	}
}

func workSeen(s *signal) bool   { return !modelcheck.Done("b") || s.closed }
func workUnseen(s *signal) bool { return !modelcheck.Done("b") || !s.closed }

// A done channel of empty structs, closed by a deferred call, wakes the
// caller that waits on it, and what the worker wrote before is there.
func TestADoneChannel(t *testing.T) {
	sig := func(a map[string]func(*signal), name string, rule func(*signal) bool) modelcheck.Scenario[*signal] {
		return modelcheck.Scenario[*signal]{Setup: signalled, Actors: a, Rules: map[string]func(*signal) bool{name: rule}}
	}
	sig(map[string]func(*signal){"a": (*signal).work, "b": (*signal).wait}, "Seen", workSeen).Verify(t, "")
	sig(map[string]func(*signal){"a": (*signal).work, "b": (*signal).wait}, "Unseen", workUnseen).ExpectViolation(t, "", "Unseen")
	sig(map[string]func(*signal){"a": (*signal).tell, "b": (*signal).wait}, "Unseen", workUnseen).Verify(t, "")
	scenariotest.Refused(t, sig(map[string]func(*signal){"a": (*signal).length}, "Any", func(s *signal) bool { return true }),
		"does not read the built-in len of a chan struct{} yet")
}

func twelve(p *pipe) bool { return !modelcheck.Done("b") || p.got == 12 }
func eleven(p *pipe) bool { return !modelcheck.Done("b") || p.got == 11 }

// A helper that receives receives each time it is called.
func TestAHelperReceivesEachTime(t *testing.T) {
	check(filled, actors{"b": (*pipe).nextTwice}, rules{"Twelve": twelve}).Verify(t, "")
	check(filled, actors{"b": (*pipe).nextTwice}, rules{"Eleven": eleven}).ExpectViolation(t, "", "Eleven")
}

func askedOnce(p *pipe) bool  { return !modelcheck.Done("b") || p.picked == 1 && p.got == 1 }
func askedTwice(p *pipe) bool { return !modelcheck.Done("b") || p.picked == 2 }

// A select reads its channel once, through a call, and close reads one
// through a call.
func TestAChannelThroughACall(t *testing.T) {
	check(filled, actors{"b": (*pipe).selectCounted}, rules{"Once": askedOnce}).Verify(t, "")
	check(filled, actors{"b": (*pipe).selectCounted}, rules{"Twice": askedTwice}).ExpectViolation(t, "", "Twice")
	check(unbuffered, actors{"b": (*pipe).closeThrough}, rules{"Twice": askedTwice}).ExpectViolation(t, "", "Twice")
	scenariotest.Refused(t, check(filled, actors{"b": (*pipe).throughCall}, rules{"Any": func(p *pipe) bool { return true }}),
		"p.self() is a call on the left of an assignment from a receive")
}

func inOrder(p *pipe) bool    { return !modelcheck.Done("b") || p.got == 123 }
func outOfOrder(p *pipe) bool { return !modelcheck.Done("b") || p.got == 132 }

// A channel gives its values in the order they were sent, also where a
// sender waited for room.
func TestAChannelKeepsOrder(t *testing.T) {
	a := actors{"a": (*pipe).sendThree, "b": (*pipe).ordered}
	check(buffered, a, rules{"InOrder": inOrder}).Verify(t, "")
	check(unbuffered, a, rules{"InOrder": inOrder}).Verify(t, "")
	check(buffered, a, rules{"OutOfOrder": outOfOrder}).ExpectViolation(t, "", "OutOfOrder")
}

// Where both cases can go ahead when the select starts, either may.
func TestASelectWithBothReadyTakesEither(t *testing.T) {
	a := actors{"b": (*pipe).either}
	check(bothReady, a, rules{"One": pickedOne}).Verify(t, "")
	check(bothReady, a, rules{"Seven": pickedSeven}).ExpectViolation(t, "", "Seven")
	check(bothReady, a, rules{"Done": pickedDone}).ExpectViolation(t, "", "Done")
}

// A channel operation that stops the program in Setup says where.
func TestAStopInSetupSaysWhere(t *testing.T) {
	scenariotest.PanicContaining(t, check(closedTwice, actors{"b": (*pipe).receive}, rules{"Any": func(p *pipe) bool { return true }}), "",
		"panic: close of closed channel at channels.go:")
}

func woken(h *hub) bool { return !h.done || h.ok }

// A channel keys a map by its identity: writing it twice makes one entry,
// and delete removes that channel's entry alone.
func TestAChannelKeysAMap(t *testing.T) {
	h, c := newHub(), newHub()
	h.wakeAll()
	c.wakeAllControl()
	if !h.ok || c.ok {
		t.Fatalf("Go gives %v and %v", h.ok, c.ok)
	}
	scenariotest.Verify(t, newHub, (*hub).wakeAll, "Woken", woken)
	scenariotest.Breaks(t, newHub, (*hub).wakeAllControl, "Woken", woken)
}
