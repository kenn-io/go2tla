package modelcheck_test

import (
	"errors"
	"maps"
	"strings"
	"testing"

	"go.kenn.io/go2tla"
)

const channels = "testdata/channels/channels.go"

// deadlock requires that some run of the model stops with an actor still
// waiting, and returns it.
func deadlock(t *testing.T, model modelcheck.Model, contract string) *modelcheck.Violation {
	t.Helper()
	var failure *modelcheck.Violation
	err := modelcheck.Check(t.Context(), model, contract)
	if errors.Is(err, modelcheck.ErrNoChecker) {
		modelcheck.Verify(t, model, contract) // skips, or fails where a check is required
	}
	if !errors.As(err, &failure) || failure.Status != "deadlock" || failure.Name != "" {
		t.Fatalf("want a caller left waiting, got %v", err)
	}
	return failure
}

// rejected requires Generate to refuse the model with a message that has
// every part of want.
func rejected(t *testing.T, model modelcheck.Model, want ...string) {
	t.Helper()
	rejectedBy(t, model, "Contract", want...)
}

func rejectedBy(t *testing.T, model modelcheck.Model, module string, want ...string) {
	t.Helper()
	_, err := modelcheck.Generate(model, module)
	if err == nil {
		t.Fatalf("accepted a model that should be refused for %q", want)
	}
	for _, part := range want {
		if !strings.Contains(err.Error(), part) {
			t.Errorf("%s: error does not say %q:\n%v", model.Function, part, err)
		}
	}
}

// The default of a select runs only when no case can. A bound send says when
// its case can; left unbound, the case and the default can both be taken.
func TestSelectDefaultRunsOnlyWhenNoBoundCaseCan(t *testing.T) {
	const wake = `VARIABLES pending, lost
vars == <<pending, lost>>
Init == pending = FALSE /\ lost = FALSE
\* q.wake holds one wake. A send waits while it is full.
Wake(self) == ~pending /\ pending' = TRUE /\ UNCHANGED lost
\* A kick dropped with no wake pending is lost.
Drop(self) == lost' = (lost \/ ~pending) /\ UNCHANGED pending
NoLostWake == ~lost
`
	path := contract(t, "Wake", wake, "NoLostWake")
	model := modelcheck.Model{
		File: channels, Function: "queue.kick", Actors: []string{"First", "Second"},
		Calls: map[string][]string{"q.dropped": {"Drop"}},
		Sends: map[string][]string{"q.wake": {"Wake"}},
	}
	modelcheck.Verify(t, model, path)

	// Control: with the send unbound the model no longer knows when the
	// channel has room, so a caller may take the default while it does.
	delete(model.Sends, "q.wake")
	failure := modelcheck.ExpectViolation(t, model, path, "NoLostWake")
	wantLastStep(t, failure, "the dropped kick", "q.dropped / Drop")
}

// A select with no default waits until one of its cases can be taken, and a
// receive from a channel takes its case only once the bound action allows it.
func TestSelectCaseWaitsUntilItsReceiveCanHappen(t *testing.T) {
	const gate = `VARIABLES prepared, open, early
vars == <<prepared, open, early>>
Init == prepared = FALSE /\ open = FALSE /\ early = FALSE
Prepare(self) == prepared' = TRUE /\ UNCHANGED <<open, early>>
\* close(g.opened)
Open(self) == open' = TRUE /\ UNCHANGED <<prepared, early>>
\* <-g.opened waits until the channel is closed.
Pass(self) == open /\ UNCHANGED vars
Enter(self) == early' = (early \/ ~prepared) /\ UNCHANGED <<prepared, open>>
\* The context of this scenario is never cancelled.
Never(self) == FALSE /\ UNCHANGED vars
NobodyEntersEarly == ~early
`
	path := contract(t, "Gate", gate, "NobodyEntersEarly")
	model := modelcheck.Model{
		Actors: []string{"Waiter", "Opener"},
		Processes: map[string]modelcheck.Process{
			"Waiter": {File: channels, Function: "gate.wait"},
			"Opener": {File: channels, Function: "gate.open"},
		},
		Calls:    map[string][]string{"g.prepare": {"Prepare"}, "g.enter": {"Enter"}},
		Closes:   map[string][]string{"g.opened": {"Open"}},
		Receives: map[string][]string{"g.opened": {"Pass"}},
	}
	modelcheck.Verify(t, model, path)

	// Control: an unbound case can always be taken, so the waiter may go in
	// before the gate is prepared.
	delete(model.Receives, "g.opened")
	failure := modelcheck.ExpectViolation(t, model, path, "NobodyEntersEarly")
	if !strings.Contains(failure.Error(), "case <-g.opened") {
		t.Fatalf("want the counterexample to name the case taken, got %v", failure)
	}

	// Nobody opens the gate. The waiter may still give up, because the case
	// on ctx.Done() is unbound.
	// The name is not an identifier, which changes how the checker prints
	// where each caller is.
	alone := modelcheck.Model{
		File: channels, Function: "gate.wait", Actors: []string{"the waiter"},
		Calls:    map[string][]string{"g.enter": {"Enter"}},
		Receives: map[string][]string{"g.opened": {"Pass"}},
	}
	modelcheck.Verify(t, alone, path)

	// With a context that is never cancelled no case can be taken, and the
	// select has no default: the waiter waits for ever.
	alone.Receives["ctx.Done()"] = []string{"Never"}
	stuck := deadlock(t, alone, path)
	if len(stuck.Steps) != 1 || len(stuck.Waiting) != 2 ||
		!strings.Contains(stuck.Waiting[0], "the waiter waits at testdata/channels/channels.go:36:2  case <-g.opened / Pass") ||
		!strings.Contains(stuck.Waiting[1], "channels.go:39:2  case <-ctx.Done() / Never") {
		t.Fatalf("want the waiter stuck at its select, with both cases named, got %v", stuck)
	}

	// A limit: the checker reports a wait only when no caller at all can take
	// a step. Beside a server that never stops, the same stuck waiter passes.
	busy := modelcheck.Model{
		Actors: []string{"the waiter", "Server"},
		Processes: map[string]modelcheck.Process{
			"the waiter": {File: channels, Function: "gate.wait"},
			"Server":     {File: channels, Function: "server.loop"},
		},
		Receives: map[string][]string{"g.opened": {"Pass"}, "ctx.Done()": {"Never"}, "s.quit": {"Never"}},
	}
	modelcheck.Verify(t, busy, path)
}

// A send and a receive outside a select wait the way a lock does: the step
// exists only where the bound action is enabled.
func TestSendAndReceiveWaitForTheirActions(t *testing.T) {
	const slots = `VARIABLES tokens, working
vars == <<tokens, working>>
Init == tokens = 0 /\ working = {}
\* l.slots holds one token: a send waits while it is full.
Put(self) == tokens = 0 /\ tokens' = 1 /\ UNCHANGED working
Take(self) == tokens = 1 /\ tokens' = 0 /\ UNCHANGED working
Begin(self) == working' = working \cup {self} /\ UNCHANGED tokens
End(self) == working' = working \ {self} /\ UNCHANGED tokens
OneAtATime == \A a, b \in working : a = b
`
	path := contract(t, "Slots", slots, "OneAtATime")
	model := modelcheck.Model{
		File: channels, Function: "limiter.run", Actors: []string{"First", "Second"},
		Calls:    map[string][]string{"l.work": {"Begin", "End"}},
		Sends:    map[string][]string{"l.slots": {"Put"}},
		Receives: map[string][]string{"l.slots": {"Take"}},
	}
	modelcheck.Verify(t, model, path)

	// Control: unbound, neither operation waits.
	delete(model.Sends, "l.slots")
	delete(model.Receives, "l.slots")
	modelcheck.ExpectViolation(t, model, path, "OneAtATime")
}

// A range loop over a bound channel receives once per turn, so a turn waits
// for a value. Its condition says when the loop is over.
func TestRangeOverAChannelReceivesEachTurn(t *testing.T) {
	// The count stops at 2 so a loop that does not wait still has finitely
	// many states.
	const jobs = `EXTENDS Naturals
VARIABLES queued, sent, closed, handled, early
vars == <<queued, sent, closed, handled, early>>
Init == queued = 0 /\ sent = 0 /\ closed = FALSE /\ handled = 0 /\ early = FALSE
Put(self) == queued = 0 /\ queued' = 1 /\ sent' = 1 /\ UNCHANGED <<closed, handled, early>>
Close(self) == closed' = TRUE /\ UNCHANGED <<queued, sent, handled, early>>
Take(self) == queued = 1 /\ queued' = 0 /\ UNCHANGED <<sent, closed, handled, early>>
Handle(self) == handled' = (IF handled < 2 THEN handled + 1 ELSE handled) /\ UNCHANGED <<queued, sent, closed, early>>
Finish(self) == early' = (handled # 1) /\ UNCHANGED <<queued, sent, closed, handled>>
FinishesAfterTheOneJob == ~early
HandlesOnlyWhatWasSent == handled <= sent
`
	path := contract(t, "Jobs", jobs, "FinishesAfterTheOneJob", "HandlesOnlyWhatWasSent")
	model := func() modelcheck.Model {
		return modelcheck.Model{
			Actors: []string{"Consumer", "Producer"},
			Processes: map[string]modelcheck.Process{
				"Consumer": {File: channels, Function: "consumer.drain"},
				"Producer": {File: channels, Function: "consumer.produce"},
			},
			Calls:    map[string][]string{"c.handle": {"Handle"}, "c.finish": {"Finish"}},
			Sends:    map[string][]string{"c.jobs": {"Put"}},
			Closes:   map[string][]string{"c.jobs": {"Close"}},
			Receives: map[string][]string{"range c.jobs": {"Take"}},
			// The loop goes on until the channel is closed and empty.
			Conditions: map[string]string{"range c.jobs": `queued = 1 \/ ~closed`},
		}
	}
	modelcheck.Verify(t, model(), path)

	// Control: with the receive unbound a turn does not wait for a value.
	turns := model()
	delete(turns.Receives, "range c.jobs")
	failure := modelcheck.ExpectViolation(t, turns, path, "HandlesOnlyWhatWasSent")
	wantLastStep(t, failure, "a job handled before any was sent", "c.handle / Handle")

	// A consumer with no producer waits for a job for ever. Left unbound,
	// the loop's condition is its way out.
	lone := model()
	lone.Actors = []string{"Consumer"}
	delete(lone.Processes, "Producer")
	lone.Sends, lone.Closes = nil, nil
	stuck := deadlock(t, lone, path)
	if len(stuck.Waiting) != 2 || !strings.Contains(stuck.Waiting[0], "Consumer waits at testdata/channels/channels.go:72:2  range c.jobs / Take") {
		t.Fatalf("want the consumer waiting for a job, got %v", stuck)
	}
	delete(lone.Conditions, "range c.jobs")
	modelcheck.Verify(t, lone, contract(t, "Jobs", jobs, "HandlesOnlyWhatWasSent"))

	// Control: with the condition unbound the loop may end at any time.
	ends := model()
	delete(ends.Conditions, "range c.jobs")
	modelcheck.ExpectViolation(t, ends, path, "FinishesAfterTheOneJob")
}

// A go statement starts an actor that was idle until then. Each run starts
// the next one, and running out of them fails the check.
func TestGoStatementStartsAnIdleActor(t *testing.T) {
	const refresh = `EXTENDS Naturals
VARIABLES lock, refreshing, reading
vars == <<lock, refreshing, reading>>
Init == lock = "" /\ refreshing = FALSE /\ reading = 0
Acquire(self) == lock = "" /\ lock' = self /\ UNCHANGED <<refreshing, reading>>
Release(self) == lock = self /\ lock' = "" /\ UNCHANGED <<refreshing, reading>>
Mark(self) == refreshing' = TRUE /\ UNCHANGED <<lock, reading>>
Begin(self) == reading' = reading + 1 /\ UNCHANGED <<lock, refreshing>>
End(self) == reading' = reading - 1 /\ UNCHANGED <<lock, refreshing>>
Finish(self) == refreshing' = FALSE /\ UNCHANGED <<lock, reading>>
OneReadAtATime == reading <= 1
ReadsOnlyWhileMarked == reading > 0 => refreshing
`
	path := contract(t, "Refresh", refresh, "OneReadAtATime", "ReadsOnlyWhileMarked")
	model := func() modelcheck.Model {
		return modelcheck.Model{
			File: channels, Function: "reader.current",
			Actors: []string{"First", "Second", "Refresh1", "Refresh2"},
			Processes: map[string]modelcheck.Process{
				"Refresh1": {File: channels, Function: "reader.refresh"},
				"Refresh2": {File: channels, Function: "reader.refresh"},
			},
			Go: map[string][]string{"r.refresh": {"Refresh1", "Refresh2"}},
			Calls: map[string][]string{
				"r.mu.Lock": {"Acquire"}, "r.mu.Unlock": {"Release"},
				"r.read": {"Begin", "End"}, "r.finish": {"Finish"},
			},
			Assigns:    map[string][]string{"r.refreshing": {"Mark"}},
			Conditions: map[string]string{"r.refreshing": "refreshing"},
		}
	}
	modelcheck.Verify(t, model(), path)

	// Control: without the lock both callers see no refresh and start one.
	unlocked := model()
	delete(unlocked.Calls, "r.mu.Lock")
	delete(unlocked.Calls, "r.mu.Unlock")
	failure := modelcheck.ExpectViolation(t, unlocked, path, "OneReadAtATime")
	if text := failure.Error(); !strings.Contains(text, "go r.refresh (starts Refresh1, then Refresh2)") || !strings.Contains(text, "Refresh2  ") {
		t.Fatalf("want both refreshes started and running in the counterexample, got %v", failure)
	}

	// Control: the second caller starts another refresh once the first has
	// finished. With one actor to start, that go statement has none left.
	short := model()
	short.Actors = []string{"First", "Second", "Refresh1"}
	short.Go["r.refresh"] = []string{"Refresh1"}
	delete(short.Processes, "Refresh2")
	failure = modelcheck.ExpectViolation(t, short, path, "EveryGoStatementStartsANamedActor")
	wantLastStep(t, failure, "the second go statement", "Second", "go r.refresh")

	// Without Go the go statement would start nothing, and the refresh it
	// starts makes a bound call, so the model is refused. Actors that run
	// refresh from the beginning do not stand in for it: the statement may
	// start any number of refreshes, at any time.
	eager := model()
	eager.Go = nil
	if err := modelcheck.Check(t.Context(), eager, path); !errors.Is(err, modelcheck.ErrUnboundGo) || !strings.Contains(err.Error(), `it may start r.refresh, which may run code of this package`) {
		t.Fatalf("want the unbound go statement refused, got %v", err)
	}

	for name, change := range map[string]func(*modelcheck.Model){
		`starts unknown actor "Refresh3"`: func(m *modelcheck.Model) { m.Go["r.refresh"] = []string{"Refresh3"} },
		`actor "Refresh1" is started twice`: func(m *modelcheck.Model) {
			m.Go["r.refresh"] = []string{"Refresh1", "Refresh2", "Refresh1"}
		},
		// A mistyped key leaves the go statement unbound, and the refresh it
		// starts makes a bound call, so the error names the key to use.
		`it may start r.refresh, which may run code of this package; name the actors it starts in Model.Go["r.refresh"]`: func(m *modelcheck.Model) {
			m.Go = map[string][]string{"r.reload": {"Refresh1", "Refresh2"}}
		},
		`go statement "r.reload" (Model.Go) not found`: func(m *modelcheck.Model) {
			m.Actors = append(m.Actors, "Reload")
			m.Go["r.reload"] = []string{"Reload"}
			m.Processes["Reload"] = modelcheck.Process{File: channels, Function: "reader.refresh"}
		},
		`actor "Second" is started by go r.refresh; give it the function it runs in Processes`: func(m *modelcheck.Model) {
			m.Go["r.refresh"] = []string{"Refresh1", "Refresh2", "Second"}
		},
		// The call is not one of the caller's steps: it runs in the goroutine.
		`bound call r.refresh is started by a go statement`: func(m *modelcheck.Model) {
			m.Go, m.Calls["r.refresh"] = nil, []string{"Begin"}
		},
		// Bound in both, the binding in Calls has no call of its own to match.
		`modeled call "r.refresh" is only the callee of a go statement`: func(m *modelcheck.Model) {
			m.Calls["r.refresh"] = []string{"Begin"}
		},
	} {
		wrong := model()
		change(&wrong)
		rejected(t, wrong, name)
	}
}

// A goroutine started from a function literal runs the literal's body,
// deferred calls included.
func TestGoroutineFromAFunctionLiteralRunsItsBody(t *testing.T) {
	const attempt = `VARIABLES ended, signalled, early
vars == <<ended, signalled, early>>
Init == ended = FALSE /\ signalled = FALSE /\ early = FALSE
Run(self) == ended' = TRUE /\ UNCHANGED <<signalled, early>>
\* defer close(m.done)
Signal(self) == signalled' = TRUE /\ UNCHANGED <<ended, early>>
\* <-m.done
Await(self) == signalled /\ UNCHANGED vars
Report(self) == early' = (early \/ ~ended) /\ UNCHANGED <<ended, signalled>>
ReportsAfterTheAttemptEnded == ~early
SignalsOnceTheAttemptEnded == signalled => ended
`
	path := contract(t, "Attempt", attempt, "ReportsAfterTheAttemptEnded", "SignalsOnceTheAttemptEnded")
	model := func() modelcheck.Model {
		return modelcheck.Model{
			Actors: []string{"Starter", "Canceller", "Attempt"},
			Processes: map[string]modelcheck.Process{
				"Starter":   {File: channels, Function: "manager.begin"},
				"Canceller": {File: channels, Function: "manager.cancel"},
			},
			Go:       map[string][]string{"func": {"Attempt"}},
			Calls:    map[string][]string{"m.run": {"Run"}, "m.report": {"Report"}},
			Closes:   map[string][]string{"m.done": {"Signal"}},
			Receives: map[string][]string{"m.done": {"Await"}},
		}
	}
	modelcheck.Verify(t, model(), path)

	// Control: with the receive unbound the canceller does not wait for the
	// attempt to end.
	hasty := model()
	delete(hasty.Receives, "m.done")
	modelcheck.ExpectViolation(t, hasty, path, "ReportsAfterTheAttemptEnded")

	// Nothing waits for an attempt that never signals.
	silent := model()
	delete(silent.Closes, "m.done")
	stuck := deadlock(t, silent, path)
	if !strings.Contains(stuck.Error(), "Attempt  ") || !strings.Contains(stuck.Error(), "m.run / Run") ||
		len(stuck.Waiting) != 1 || !strings.Contains(stuck.Waiting[0], "Canceller waits at testdata/channels/channels.go:127:2  <-m.done / Await") {
		t.Fatalf("want the attempt to run as its own actor and the canceller left waiting for it, got %v", stuck)
	}

	// The literal's body is code the model was told matters. Leaving its
	// goroutine out would drop those bindings without a word.
	unstarted := model()
	unstarted.Actors, unstarted.Go = []string{"Starter", "Canceller"}, nil
	rejected(t, unstarted, "channels.go:118:2", "function literal that contains the bound call m.run", `Model.Go["func"]`)

	misplaced := model()
	misplaced.Processes["Attempt"] = modelcheck.Process{File: channels, Function: "manager.cancel"}
	rejected(t, misplaced, `actor "Attempt" runs the function literal`)
}

const sides = `VARIABLES left, right
vars == <<left, right>>
Init == left = {} /\ right = {}
WorkLeft(self) == left' = left \cup {self} /\ UNCHANGED right
WorkRight(self) == right' = right \cup {self} /\ UNCHANGED left
EachWorkerDoesItsOwnSide == left \subseteq {"LeftWorker"} /\ right \subseteq {"RightWorker"}
`

// Two functions that each start a function literal need a key that says
// which literal an actor runs.
func TestGoroutineLiteralsOfTwoFunctionsAreNamedByFunction(t *testing.T) {
	path := contract(t, "Sides", sides, "EachWorkerDoesItsOwnSide")
	model := func(left, right string) modelcheck.Model {
		return modelcheck.Model{
			Actors: []string{"Left", "Right", "LeftWorker", "RightWorker"},
			Processes: map[string]modelcheck.Process{
				"Left":  {File: channels, Function: "pair.startLeft"},
				"Right": {File: channels, Function: "pair.startRight"},
			},
			Go:    map[string][]string{left: {"LeftWorker"}, right: {"RightWorker"}},
			Calls: map[string][]string{"p.workLeft": {"WorkLeft"}, "p.workRight": {"WorkRight"}},
		}
	}
	modelcheck.Verify(t, model("pair.startLeft func", "pair.startRight func"), path)

	// Control: with the keys crossed, each worker runs the other literal.
	failure := modelcheck.ExpectViolation(t, model("pair.startRight func", "pair.startLeft func"), path, "EachWorkerDoesItsOwnSide")
	wantLastStep(t, failure, "a worker doing the other side's work", "Worker  ", "p.work")

	// The short key names the literal of whichever function has no key of
	// its own.
	modelcheck.Verify(t, model("func", "pair.startRight func"), path)

	// Alone it names both literals, and one actor cannot run two bodies.
	short := model("func", "pair.startRight func")
	short.Actors = []string{"Left", "Right", "LeftWorker"}
	delete(short.Go, "pair.startRight func")
	rejected(t, short, `Model.Go["func"] matches go statements in two selected functions, pair.startLeft and pair.startRight`, `as in Model.Go["pair.startRight func"]`)
}

// A goroutine started inside another goroutine's function literal gets its
// own actor and its own key.
func TestGoroutineLiteralInsideAnotherGetsItsOwnActor(t *testing.T) {
	const order = `VARIABLES outer, inner, early
vars == <<outer, inner, early>>
Init == outer = {} /\ inner = {} /\ early = FALSE
Outer(self) == outer' = outer \cup {self} /\ UNCHANGED <<inner, early>>
Inner(self) == inner' = inner \cup {self} /\ early' = (early \/ outer = {}) /\ UNCHANGED outer
EachRunsItsOwnBody == outer \subseteq {"Outer"} /\ inner \subseteq {"Inner"}
InnerStartsAfterOuterRan == ~early
`
	path := contract(t, "Order", order, "EachRunsItsOwnBody", "InnerStartsAfterOuterRan")
	model := modelcheck.Model{
		File: channels, Function: "nest.spawn", Actors: []string{"Spawner", "Outer", "Inner"},
		Go:    map[string][]string{"func": {"Outer"}, "func#2": {"Inner"}},
		Calls: map[string][]string{"n.outer": {"Outer"}, "n.inner": {"Inner"}},
	}
	modelcheck.Verify(t, model, path)

	// The inner goroutine holds bound code, so it cannot be left out.
	model.Go = map[string][]string{"func": {"Outer"}}
	model.Actors = []string{"Spawner", "Outer"}
	rejected(t, model, "channels.go:216:3", "function literal that contains the bound call n.inner", `Model.Go["func#2"]`)

	// Nor can the outer one when the inner one is started under the key
	// that names its function.
	model.Go = map[string][]string{"nest.spawn func#2": {"Inner"}}
	model.Actors, model.Calls = []string{"Spawner", "Inner"}, nil
	rejected(t, model, "function literal that contains the bound go statement nest.spawn func#2", `Model.Go["func"]`)
	model.Calls = map[string][]string{"n.outer": {"Outer"}, "n.inner": {"Inner"}}

	// Nor can the outer one: with it the inner one would go too.
	model.Go = nil
	model.Actors, model.Calls = []string{"Spawner"}, map[string][]string{"n.inner": {"Inner"}}
	rejected(t, model, "channels.go:214:2", "function literal that contains the bound call n.inner", `Model.Go["func"]`)
}

// A wait on a sync.WaitGroup needs no binding of its own kind. Wait is a
// call, and a bound call waits until its action can happen.
func TestWaitGroupWaitIsABoundCallThatWaits(t *testing.T) {
	const group = `EXTENDS Naturals
VARIABLES pending, worked, early
vars == <<pending, worked, early>>
Init == pending = 0 /\ worked = FALSE /\ early = FALSE
Add(self) == pending' = pending + 1 /\ UNCHANGED <<worked, early>>
Done(self) == pending' = pending - 1 /\ UNCHANGED <<worked, early>>
Wait(self) == pending = 0 /\ UNCHANGED vars
Work(self) == worked' = TRUE /\ UNCHANGED <<pending, early>>
Collect(self) == early' = ~worked /\ UNCHANGED <<pending, worked>>
CollectsAfterTheWork == ~early
`
	path := contract(t, "Group", group, "CollectsAfterTheWork")
	model := func() modelcheck.Model {
		return modelcheck.Model{
			File: channels, Function: "group.fanOut", Actors: []string{"Caller", "Worker"},
			Go: map[string][]string{"func": {"Worker"}},
			Calls: map[string][]string{
				"g.wg.Add": {"Add"}, "g.wg.Done": {"Done"}, "g.wg.Wait": {"Wait"},
				"g.work": {"Work"}, "g.collect": {"Collect"},
			},
		}
	}
	modelcheck.Verify(t, model(), path)

	// Control: with Wait unbound the caller collects before the work is done.
	hasty := model()
	delete(hasty.Calls, "g.wg.Wait")
	modelcheck.ExpectViolation(t, hasty, path, "CollectsAfterTheWork")

	// A worker that never calls Done leaves the caller waiting.
	silent := model()
	delete(silent.Calls, "g.wg.Done")
	stuck := deadlock(t, silent, path)
	if len(stuck.Waiting) != 1 || !strings.Contains(stuck.Waiting[0], "Caller waits at testdata/channels/channels.go:269:2  g.wg.Wait / Wait") {
		t.Fatalf("want the caller waiting on the group, got %v", stuck)
	}
}

// Inspect lists what the generator reads. Code after a return is not read,
// so its channel operations and go statements are not offered, and a binding
// for one says where it is.
func TestOperationsThatNeverRunAreNotOfferedAndSaySo(t *testing.T) {
	outline := mustInspect(t, channels, "server.stopped")
	if len(outline.Channels) != 0 || len(outline.Goroutines) != 0 || len(outline.Calls) != 1 || outline.Calls[0].Key != "s.shutdown" {
		t.Fatalf("want only the call before the return listed, got %+v", outline)
	}
	for want, wrong := range map[string]modelcheck.Model{
		`send on "out" (Model.Sends) is only in code that never runs`:                {Sends: map[string][]string{"out": {"Put"}}},
		`receive from "s.requests" (Model.Receives) is only in code that never runs`: {Receives: map[string][]string{"s.requests": {"Take"}}},
		`close of "s.quit" (Model.Closes) is only in code that never runs`:           {Closes: map[string][]string{"s.quit": {"Quit"}}},
		`go statement "s.loop" (Model.Go) is only in code that never runs`: {
			Actors:    []string{"First", "Looper"},
			Processes: map[string]modelcheck.Process{"Looper": {File: channels, Function: "gate.open"}},
			Go:        map[string][]string{"s.loop": {"Looper"}},
		},
	} {
		wrong.File, wrong.Function = channels, "server.stopped"
		if wrong.Actors == nil {
			wrong.Actors = []string{"First"}
		}
		rejected(t, wrong, want)
	}
}

// One Go key is one list of actors. Two functions whose go statements are
// spelled alike may start different code, so the key must say which.
func TestGoKeyIsNotSharedByTwoFunctions(t *testing.T) {
	const order = `VARIABLES prepared, early
vars == <<prepared, early>>
Init == prepared = FALSE /\ early = FALSE
Pre(self) == prepared' = TRUE /\ UNCHANGED early
Tick(self) == early' = (early \/ ~prepared) /\ UNCHANGED prepared
`
	path := contract(t, "Order", order+"TicksOnlyOncePrepared == ~early\n", "TicksOnlyOncePrepared")
	model := func(keys map[string][]string) modelcheck.Model {
		return modelcheck.Model{
			Actors: []string{"Front", "Sched", "FrontLoop", "SchedLoop"},
			Processes: map[string]modelcheck.Process{
				"Front":     {File: channels, Function: "front.start"},
				"Sched":     {File: channels, Function: "sched.start"},
				"FrontLoop": {File: channels, Function: "front.run"},
				"SchedLoop": {File: channels, Function: "sched.run"},
			},
			Go:    keys,
			Calls: map[string][]string{"s.pre": {"Pre"}, "s.tick": {"Tick"}},
		}
	}
	// Shared, the key would give the scheduler's loop to whichever function
	// ran its go statement second, and the check below would pass.
	rejected(t, model(map[string][]string{"s.run": {"FrontLoop", "SchedLoop"}}),
		`Model.Go["s.run"] matches go statements in two selected functions`, `as in Model.Go["`)

	// The scheduler does not wait for the front, so it can tick first.
	named := model(map[string][]string{"front.start s.run": {"FrontLoop"}, "sched.start s.run": {"SchedLoop"}})
	failure := modelcheck.ExpectViolation(t, named, path, "TicksOnlyOncePrepared")
	wantLastStep(t, failure, "the scheduler's own loop ticking early", "SchedLoop", "s.tick / Tick")

	// Two functions of one name in two files cannot be told apart by a key.
	twins := modelcheck.Model{
		Actors: []string{"A", "B", "WorkerA", "WorkerB"},
		Processes: map[string]modelcheck.Process{
			"A": {File: "testdata/twins/a/worker.go", Function: "worker.start"},
			"B": {File: "testdata/twins/b/worker.go", Function: "worker.start"},
		},
	}
	for _, keys := range []map[string][]string{
		{"func": {"WorkerA", "WorkerB"}},
		{"worker.start func": {"WorkerA", "WorkerB"}},
	} {
		twins.Go = keys
		rejected(t, twins, "matches go statements in two functions named worker.start", "a key cannot tell them apart")
	}
}

// An actor that only a never-started actor could start never runs. A model
// made only of such actors would check nothing and pass.
func TestActorThatNothingCanStartIsRejected(t *testing.T) {
	model := modelcheck.Model{
		Actors: []string{"R1", "R2"},
		Processes: map[string]modelcheck.Process{
			"R1": {File: channels, Function: "reader.current"},
			"R2": {File: channels, Function: "reader.refresh"},
		},
		Go: map[string][]string{"r.refresh": {"R1", "R2"}},
	}
	rejected(t, model, `actor "R1" is never started`)
}

// The body of a goroutine's function literal is part of the function. Syntax
// the generator cannot read there keeps the whole function out.
func TestGoroutineLiteralIsHeldToTheSupportedSyntax(t *testing.T) {
	const file = "testdata/channels/forever.go"
	outline := mustInspect(t, file, "spawn")
	if len(outline.Unsupported) != 1 || outline.Unsupported[0].Kind != "type switch" {
		t.Fatalf("want the type switch in the goroutine reported, got %+v", outline.Unsupported)
	}
	rejected(t, modelcheck.Model{File: file, Function: "spawn", Actors: []string{"First"}}, "forever.go:12:3: type switch is not supported")

	// A literal started through the variable that holds it has a body no
	// key can give to an actor. Left alone it would be dropped.
	held := mustInspect(t, file, "held")
	if len(held.Unsupported) != 1 || held.Unsupported[0].Kind != "go" {
		t.Fatalf("want the go statement through a variable reported, got %+v", held.Unsupported)
	}
	// Check the declaration, a later assignment, a field, a variable from
	// another file, and a declaration at package scope.
	for _, test := range []struct{ function, key, action, holder, position string }{
		{"held", "done", "Done", "g", ""},
		{"assigned", "done", "Done", "g", "forever.go:40:2: "},
		{"callbacks.stored", "stop", "Stop", "c.run", ""},
		{"otherFile", "stop", "Stop", "elsewhere", ""},
		{"packaged", "stop", "Stop", "global", ""},
	} {
		rejected(t, modelcheck.Model{
			File: file, Function: test.function, Actors: []string{"First"},
			Calls: map[string][]string{test.key: {test.action}},
		}, test.position+"go statement that starts the function literal held in "+test.holder+" is not supported")
	}

	// A variable is told apart by its declaration: a local of the same name
	// that holds a literal does not make a package function's goroutine one.
	if shadowed, err := modelcheck.Inspect(file, "shadowed"); err != nil || len(shadowed.Unsupported) != 0 {
		t.Fatalf("want go stop() on the package function accepted, got %+v, %v", shadowed.Unsupported, err)
	}
}

// A goroutine's function literal cannot be left out of Model.Go while any
// kind of binding matches code inside it.
func TestEveryKindOfBindingInsideAGoroutineLiteralIsSeen(t *testing.T) {
	for want, model := range map[string]modelcheck.Model{
		"contains the bound send on r.out":         {Sends: map[string][]string{"r.out": {"Put"}}},
		"contains the bound receive from r.in":     {Receives: map[string][]string{"r.in": {"Take"}}},
		"contains the bound receive range r.in":    {Receives: map[string][]string{"range r.in": {"Take"}}},
		"contains the bound assignment to r.last":  {Assigns: map[string][]string{"r.last": {"Store"}}},
		"contains the bound assignment r.last = v": {Assigns: map[string][]string{"r.last = v": {"Store"}}},
		"contains the bound go statement r.pump": {
			Actors:    []string{"First", "Again"},
			Processes: map[string]modelcheck.Process{"Again": {File: channels, Function: "relay.pump"}},
			Go:        map[string][]string{"r.pump": {"Again"}},
		},
	} {
		model.File, model.Function = channels, "relay.pump"
		if model.Actors == nil {
			model.Actors = []string{"First"}
		}
		rejected(t, model, want, `Model.Go["func"]`)
	}
}

// Code that control cannot reach in a goroutine's function literal is not
// read, so a binding that matches only there does not force an actor.
func TestDeadCodeInAGoroutineLiteralDoesNotForceAnActor(t *testing.T) {
	for _, function := range []string{"quiet", "quietNested"} {
		// In quietNested the dead code is in a goroutine the literal starts.
		model := modelcheck.Model{
			File: "testdata/channels/forever.go", Function: function, Actors: []string{"First"},
			Calls: map[string][]string{"done": {"Done"}},
		}
		if generated := mustGenerate(t, model, "Contract"); strings.Count(generated, "Done(self)") != 1 {
			t.Fatalf("%s: want the function's own call bound and the literals left out", function)
		}
	}

	// The same for a range loop the literal cannot reach.
	ranged := modelcheck.Model{
		File: "testdata/channels/forever.go", Function: "quietRange", Actors: []string{"First"},
		Receives: map[string][]string{"range ch": {"Take"}},
	}
	if generated := mustGenerate(t, ranged, "Contract"); strings.Count(generated, "Take(self)") != 1 {
		t.Fatal("want the function's own loop bound and the literal left out")
	}
}

// A search that stops at its limit lists the loops of a goroutine's function
// literal that the model starts, not only those of the selected functions.
func TestStoppedSearchListsALoopInAStartedGoroutine(t *testing.T) {
	path := contract(t, "Counting", counting, "NeverNegative")
	model := modelcheck.Model{
		File: channels, Function: "ticker.spin", Actors: []string{"Starter", "Worker"},
		Go:    map[string][]string{"func": {"Worker"}},
		Calls: map[string][]string{"t.tick": {"Count"}},
	}
	err := check(t, t.Context(), model, path, modelcheck.MaxStates(20))
	stopped := mustBeUnfinished(t, err)
	if len(stopped.Loops) != 1 || stopped.Loops[0].Function != "ticker.spin" || strings.Contains(err.Error(), "have no loop") {
		t.Fatalf("want the worker's loop listed, got %v", err)
	}

	// Left out of Model.Go, the literal runs nothing and the model is finite.
	model.Actors, model.Go, model.Calls = []string{"Starter"}, nil, nil
	modelcheck.Verify(t, model, path, modelcheck.MaxStates(20))
}

// One Go key matched from one file spelled two ways is one function.
func TestGoKeyMatchesOneFunctionHoweverItsFileIsSpelled(t *testing.T) {
	model := modelcheck.Model{
		Actors: []string{"First", "Second", "Attempt1", "Attempt2"},
		Processes: map[string]modelcheck.Process{
			"First":  {File: channels, Function: "manager.begin"},
			"Second": {File: "./" + channels, Function: "manager.begin"},
		},
		Go: map[string][]string{"func": {"Attempt1", "Attempt2"}},
	}
	mustGenerate(t, model, "Contract")
}

// A binding with nothing to run, or with no name, is an error. A Go key with
// no actors is not: it says the go statement starts nothing modeled.
func TestEmptyChannelAndGoBindingsAreRejected(t *testing.T) {
	for want, wrong := range map[string]modelcheck.Model{
		"bound send on l.slots needs at least one action":      {Function: "limiter.run", Sends: map[string][]string{"l.slots": {}}},
		"bound receive from l.slots needs at least one action": {Function: "limiter.run", Receives: map[string][]string{"l.slots": {}}},
		"bound receive range c.jobs needs at least one action": {Function: "consumer.drain", Receives: map[string][]string{"range c.jobs": {}}},
		`invalid TLA+ operator "Take it"`:                      {Function: "consumer.drain", Receives: map[string][]string{"range c.jobs": {"Take it"}}},
		"empty key in Sends":                                   {Function: "limiter.run", Sends: map[string][]string{"": {"Put"}}},
		"empty key in Receives":                                {Function: "limiter.run", Receives: map[string][]string{"": {"Take"}}},
		"empty key in Closes":                                  {Function: "limiter.run", Closes: map[string][]string{"": {"Close"}}},
		"empty key in Go":                                      {Function: "limiter.run", Go: map[string][]string{"": {"First"}}},
	} {
		wrong.File, wrong.Actors = channels, []string{"First"}
		rejected(t, wrong, want)
	}
}

// One name can be two channels, such as a done declared again in an inner
// block. One binding would let a wait on one through when the other is ready.
func TestChannelKeyThatNamesTwoVariablesIsRejected(t *testing.T) {
	outline := mustInspect(t, channels, "gate.twice")
	if len(outline.Channels) != 1 || outline.Channels[0].Key != "done" || outline.Channels[0].Variables != 2 {
		t.Fatalf("want done listed as naming 2 variables, got %+v", outline.Channels)
	}
	model := modelcheck.Model{
		File: channels, Function: "gate.twice", Actors: []string{"First"},
		Receives: map[string][]string{"done": {"Pass"}},
	}
	rejected(t, model, `channel key "done" names 2 variables in this function`, "channels.go:")
}

// One spelling can be two things in one function: declared again in a block,
// or in the function literal of a goroutine. A key that matches both would
// treat them as one, so it is refused wherever a key is bound.
func TestKeyThatNamesTwoVariablesIsRefusedEverywhere(t *testing.T) {
	for want, wrong := range map[string]modelcheck.Model{
		`channel key "jobs" names 2 variables`: {Function: "shadows.ranges", Receives: map[string][]string{"range jobs": {"Take"}}},
		`channel key "done" names 2 variables`: {
			Function: "shadows.literal", Actors: []string{"First", "Closer"}, Go: map[string][]string{"func": {"Closer"}},
			Closes: map[string][]string{"done": {"Close"}}, Receives: map[string][]string{"done": {"Await"}},
		},
		`Assigns key "ok" names 2 variables`: {
			Function: "shadows.lookups", Actors: []string{"First", "Reader"}, Go: map[string][]string{"func": {"Reader"}},
			Assigns: map[string][]string{"ok": {"Set"}},
		},
		`channel key "ctx.Done()" names 2 variables`:            {Function: "shadows.contexts", Receives: map[string][]string{"ctx.Done()": {"Pass"}}},
		`channel key "done" names 2 variables in this function`: {Function: "shadows.chosen", Receives: map[string][]string{"done": {"Pass"}}},
		// Both receives are select cases, so only the check on a case sees them.
		`channel key "done" names 2 variables in this function, used here`: {Function: "shadows.selects", Receives: map[string][]string{"done": {"Pass"}}},
		`go key "w.Run" names 2 variables`: {
			Function: "shadows.callees", Actors: []string{"First", "Runner"}, Go: map[string][]string{"w.Run": {"Runner"}},
			Processes: map[string]modelcheck.Process{"Runner": {File: channels, Function: "runner.Run"}},
		},
	} {
		wrong.File = channels
		if wrong.Actors == nil {
			wrong.Actors = []string{"First"}
		}
		rejected(t, wrong, want)
	}

	// Inspect counts the same way, so it does not offer such a key.
	for function, key := range map[string]string{
		"shadows.ranges": "range jobs", "shadows.contexts": "ctx.Done()", "shadows.chosen": "done",
	} {
		outline := mustInspect(t, channels, function)
		if len(outline.Channels) != 1 || outline.Channels[0].Key != key || outline.Channels[0].Variables != 2 {
			t.Errorf("%s: want %q listed as naming 2 variables, got %+v", function, key, outline.Channels)
		}
	}
	callees := mustInspect(t, channels, "shadows.callees")
	if len(callees.Goroutines) != 1 || callees.Goroutines[0].Variables != 2 {
		t.Errorf("want w.Run listed as naming 2 variables, got %+v", callees.Goroutines)
	}
	literal := mustInspect(t, channels, "shadows.literal")
	// The receive and the close are on different channels, and each can be
	// bound alone. Bound together they are refused, as above.
	if got := literal.Channels[0]; got.Op != "receive" || got.Variables != 1 {
		t.Errorf("want the one receive from done offered, got %+v", literal.Channels)
	}
	alone := modelcheck.Model{File: channels, Function: "shadows.literal", Actors: []string{"First"}, Receives: map[string][]string{"done": {"Await"}}}
	mustGenerate(t, alone, "Contract")
}

// A variable that a goroutine's function literal captures is one variable.
// The function and the literal are read in separate passes, and a key that
// matches the same variable in both must not be taken for two.
func TestCapturedVariableIsOneVariableAcrossAGoroutineLiteral(t *testing.T) {
	const wait = `VARIABLES pending, ok
vars == <<pending, ok>>
Init == pending = FALSE /\ ok = FALSE
Close(self) == pending' = TRUE /\ UNCHANGED ok
Await(self) == pending /\ pending' = FALSE /\ UNCHANGED ok
Set(self) == ok' = (self = "Closer") /\ UNCHANGED pending
ClosedOnlyOnceSet == pending => ok
`
	path := contract(t, "Wait", wait, "ClosedOnlyOnceSet")
	model := modelcheck.Model{
		File: channels, Function: "shadows.captured", Actors: []string{"First", "Closer"},
		Go:       map[string][]string{"func": {"Closer"}},
		Closes:   map[string][]string{"done": {"Close"}},
		Receives: map[string][]string{"done": {"Await"}},
		Assigns:  map[string][]string{"ok": {"Set"}},
	}
	modelcheck.Verify(t, model, path)

	// Without the goroutine's assignment, the close exposes the old value.
	withoutWrite := model
	withoutWrite.Assigns = nil
	modelcheck.ExpectViolation(t, withoutWrite, path, "ClosedOnlyOnceSet")

	// Control: with the close left out the caller waits for ever, so the
	// receive in the function does wait on the literal's close.
	delete(model.Closes, "done")
	stuck := deadlock(t, model, path)
	if len(stuck.Waiting) != 1 || !strings.Contains(stuck.Waiting[0], "<-done / Await") {
		t.Fatalf("want the caller waiting on the captured channel, got %v", stuck)
	}
}

// Assignment keys are told apart as the base tells them: by the variable the
// left side starts with, and a left side that starts with a call names none.
// The channel work must not change that for a model that generated before.
func TestAssignmentKeyThatStartsWithACallStillGenerates(t *testing.T) {
	model := modelcheck.Model{
		File: "testdata/unlocked/unlocked.go", Function: "twice", Actors: []string{"First"},
		Assigns: map[string][]string{"get().v": {"Set"}},
	}
	generated, err := modelcheck.Generate(model, "Contract")
	if err != nil || strings.Count(generated, "Set(self)") != 2 {
		t.Fatalf("want both assignments bound, got %v", err)
	}
}

// A key used inside a larger expression in a goroutine's function literal
// cannot be bound in the function either, and Inspect says so for both.
func TestNestedUseInAGoroutineLiteralMarksTheKeyEverywhere(t *testing.T) {
	outline := mustInspect(t, channels, "server.reuse")
	if len(outline.Channels) != 1 || !outline.Channels[0].Nested || !outline.Goroutines[0].Body.Channels[0].Nested {
		t.Fatalf("want s.requests marked nested in the function and in its goroutine, got %+v", outline)
	}
	rejected(t, modelcheck.Model{
		File: channels, Function: "server.reuse", Actors: []string{"First", "Child"},
		Go:       map[string][]string{"func": {"Child"}},
		Receives: map[string][]string{"s.requests": {"Take"}},
	}, "bound receive from s.requests must be a whole statement")
}

// A callee that is both called and started can have its go statement named
// by function while the call is bound.
func TestQualifiedGoKeyBesideABoundCallOfTheSameName(t *testing.T) {
	for _, key := range []string{"hit", "both hit"} {
		model := modelcheck.Model{
			Actors:    []string{"First", "Child"},
			Processes: map[string]modelcheck.Process{"First": {File: channels, Function: "both"}, "Child": {File: channels, Function: "hit"}},
			Go:        map[string][]string{key: {"Child"}},
			Calls:     map[string][]string{"hit": {"Hit"}},
		}
		generated, err := modelcheck.Generate(model, "Contract")
		if err != nil || strings.Count(generated, "Hit(self)") != 1 || !strings.Contains(generated, "go hit (starts Child)") {
			t.Errorf("Go[%q]: want the call bound once and the goroutine started, got %v", key, err)
		}
	}
}

// An error for a key that matched nothing says what the author most likely
// meant, also when the code is in a goroutine's function literal.
func TestUnmatchedKeysPointToTheRightOne(t *testing.T) {
	drain := modelcheck.Model{
		File: channels, Function: "consumer.drain", Actors: []string{"First"},
		Receives: map[string][]string{"c.jobs": {"Take"}},
	}
	rejected(t, drain, `receive from "c.jobs" (Model.Receives) matches no receive`, `a range loop is bound by its own key, "range c.jobs"`)

	begin := modelcheck.Model{
		File: channels, Function: "manager.begin", Actors: []string{"First", "Attempt"},
		Go:    map[string][]string{"func": {"Attempt"}},
		Calls: map[string][]string{"manager.run": {"Run"}},
	}
	rejected(t, begin, `modeled call "manager.run" not found`, "the code calls m.run")
}

// Inspect lists a receive wherever one can be bound. The generator test only
// checks keys that are listed, so the listing is pinned here.
func TestInspectListsEveryPlaceAReceiveCanBeBound(t *testing.T) {
	outline := mustInspect(t, channels, "forms.each")
	got := map[string]int{}
	for _, site := range outline.Channels {
		if site.Nested {
			t.Errorf("%s %s is listed as nested", site.Op, site.Key)
		}
		got[site.Op+" "+site.Key] = site.Uses
	}
	want := map[string]int{"receive f.in": 6, "receive f.flag": 1, "send out": 2}
	if !maps.Equal(got, want) {
		t.Fatalf("want %v, got %v", want, got)
	}
}

// A select in a loop: each case does its own receive, the value a case
// stores is a step after it, and the loop waits between requests.
func TestSelectInALoopTakesOneCaseAtATime(t *testing.T) {
	const serve = `EXTENDS Naturals
VARIABLES queued, quit, held, handled, unheld, eager
vars == <<queued, quit, held, handled, unheld, eager>>
Init == queued = 0 /\ quit = FALSE /\ held = FALSE /\ handled = 0 /\ unheld = FALSE /\ eager = FALSE
Put(self) == queued = 0 /\ queued' = 1 /\ UNCHANGED <<quit, held, handled, unheld, eager>>
Take(self) == queued = 1 /\ queued' = 0 /\ UNCHANGED <<quit, held, handled, unheld, eager>>
\* request := <-s.requests
Hold(self) == held' = TRUE /\ UNCHANGED <<queued, quit, handled, unheld, eager>>
Handle(self) == /\ handled' = (IF handled < 2 THEN handled + 1 ELSE handled)
                /\ unheld' = (unheld \/ ~held)
                /\ UNCHANGED <<queued, quit, held, eager>>
Quit(self) == quit' = TRUE /\ UNCHANGED <<queued, held, handled, unheld, eager>>
SeeQuit(self) == quit /\ UNCHANGED vars
Shutdown(self) == eager' = (eager \/ ~quit) /\ UNCHANGED <<queued, quit, held, handled, unheld>>
HandlesWhatItReceived == ~unheld
HandlesEachRequestOnce == handled <= 1
ShutsDownOnlyWhenToldTo == ~eager
`
	path := contract(t, "Serve", serve, "HandlesWhatItReceived", "HandlesEachRequestOnce", "ShutsDownOnlyWhenToldTo")
	model := func() modelcheck.Model {
		return modelcheck.Model{
			Actors: []string{"Server", "Client"},
			Processes: map[string]modelcheck.Process{
				"Server": {File: channels, Function: "server.loop"},
				"Client": {File: channels, Function: "server.submit"},
			},
			Calls:    map[string][]string{"s.handle": {"Handle"}, "s.shutdown": {"Shutdown"}},
			Sends:    map[string][]string{"s.requests": {"Put"}},
			Receives: map[string][]string{"s.requests": {"Take"}, "s.quit": {"SeeQuit"}},
			Closes:   map[string][]string{"s.quit": {"Quit"}},
			Assigns:  map[string][]string{"request": {"Hold"}},
		}
	}
	modelcheck.Verify(t, model(), path)

	// Control: an unbound case can be taken on every turn of the loop.
	spins := model()
	delete(spins.Receives, "s.requests")
	modelcheck.ExpectViolation(t, spins, path, "HandlesEachRequestOnce")

	hasty := model()
	delete(hasty.Receives, "s.quit")
	failure := modelcheck.ExpectViolation(t, hasty, path, "ShutsDownOnlyWhenToldTo")
	if !strings.Contains(failure.Error(), "case <-s.quit") {
		t.Fatalf("want the counterexample to take the quit case, got %v", failure)
	}
}

// A receive can be bound wherever it is the whole of what a statement
// evaluates. Its action runs after the calls of the statement and before the
// assignment that stores the value.
func TestReceiveIsBoundWhereverItIsTheWholeValue(t *testing.T) {
	model := modelcheck.Model{
		File: channels, Function: "forms.each", Actors: []string{"First"},
		Receives: map[string][]string{"f.in": {"Take"}, "f.flag": {"Flag"}},
		Sends:    map[string][]string{"out": {"Put"}},
		Calls:    map[string][]string{"f.value": {"Value"}},
		Assigns:  map[string][]string{"v": {"Hold"}},
	}
	generated := mustGenerate(t, model, "Contract")
	// A statement, :=, a pair of results, var, the value sent, and return.
	if got := strings.Count(generated, "Take(self)"); got != 6 {
		t.Errorf("want the 6 receives from f.in bound, got %d:\n%s", got, generated)
	}
	order := func(steps ...string) {
		t.Helper()
		at := 0
		for _, step := range steps {
			next := strings.Index(generated[at:], step)
			if next < 0 {
				t.Fatalf("want %q in order, missing %q:\n%s", steps, step, generated)
			}
			at += next + len(step)
		}
	}
	order("channels.go:234:2 <-f.in / Take", "channels.go:234:2 v = ... / Hold")
	order("channels.go:237:2 <-f.in / Take", "channels.go:237:2 out <- ... / Put")
	order("channels.go:238:5 <-f.flag / Flag", "channels.go:239:3 f.value / Value", "channels.go:239:3 out <- ... / Put")

	// Several actions: the first decides when the operation can happen, in
	// a select too, and the rest follow as steps of their own.
	kick := modelcheck.Model{
		File: channels, Function: "queue.kick", Actors: []string{"First"},
		Sends: map[string][]string{"q.wake": {"Wake", "Settle"}},
	}
	generated = mustGenerate(t, kick, "Contract")
	order("case q.wake <- struct{}{} / Wake\n", "case q.wake <- struct{}{} / Settle\n", "(~ENABLED Wake(self))")
	if strings.Contains(generated, "ENABLED Settle") {
		t.Errorf("want the default held back by the first action alone:\n%s", generated)
	}

	// A range loop with two variables is not over a channel.
	slice := modelcheck.Model{
		File: "testdata/loops/loops.go", Function: "pool.closeAll", Actors: []string{"First"},
		Receives: map[string][]string{"range conns": {"Take"}},
	}
	rejected(t, slice, `Model.Receives["range conns"] matches only a loop with two variables`)

	// Beside a loop with one variable under the same key, it is left alone.
	both := modelcheck.Model{
		File: channels, Function: "batch.twice", Actors: []string{"First"},
		Receives: map[string][]string{"range jobs": {"Take"}},
	}
	generated, err := modelcheck.Generate(both, "Contract")
	if err != nil || strings.Count(generated, "Take(self)") != 1 {
		t.Fatalf("want the loop with one variable bound and the other left alone, got %v:\n%s", err, generated)
	}

	// A range loop receives only under its own key. A channel bound by its
	// name leaves a loop over a slice of that name alone.
	spelled := modelcheck.Model{
		Actors: []string{"Taker", "Runner"},
		Processes: map[string]modelcheck.Process{
			"Taker":  {File: channels, Function: "take"},
			"Runner": {File: channels, Function: "batch.run"},
		},
		Receives: map[string][]string{"jobs": {"Take"}},
	}
	generated, err = modelcheck.Generate(spelled, "Contract")
	if err != nil || strings.Count(generated, "Take(self)") != 1 || !strings.Contains(generated, "<-jobs / Take") {
		t.Fatalf("want the receive bound and the slice loop left alone, got %v:\n%s", err, generated)
	}
}

// Each function literal a function starts has a key of its own.
func TestSecondGoroutineLiteralHasItsOwnKey(t *testing.T) {
	path := contract(t, "Sides", sides, "EachWorkerDoesItsOwnSide")
	model := modelcheck.Model{
		File: channels, Function: "pair.both", Actors: []string{"Starter", "LeftWorker", "RightWorker"},
		Go:    map[string][]string{"func": {"LeftWorker"}, "func#2": {"RightWorker"}},
		Calls: map[string][]string{"p.workLeft": {"WorkLeft"}, "p.workRight": {"WorkRight"}},
	}
	modelcheck.Verify(t, model, path)

	model.Go = map[string][]string{"func": {"RightWorker"}, "func#2": {"LeftWorker"}}
	modelcheck.ExpectViolation(t, model, path, "EachWorkerDoesItsOwnSide")
}

// A binding the generator cannot place in the order of steps is an error,
// as is one that matches no code.
func TestChannelBindingsThatCannotBePlacedAreRejected(t *testing.T) {
	relay := modelcheck.Model{
		File: channels, Function: "server.relay", Actors: []string{"First"},
		Receives: map[string][]string{"s.requests": {"Take"}},
	}
	rejected(t, relay, "channels.go:160:2", "bound receive from s.requests must be a whole statement")
	// Unbound, the nested receive changes nothing and the send can be bound.
	relay.Receives, relay.Sends = nil, map[string][]string{"out": {"Put"}}
	if generated, err := modelcheck.Generate(relay, "Contract"); err != nil || !strings.Contains(generated, "Put(self)") {
		t.Fatalf("want the send bound with the receive left out, got %v", err)
	}

	// A call in a case is evaluated to choose a case. Bound, it would be
	// dropped without a word.
	offer := modelcheck.Model{
		File: channels, Function: "server.offer", Actors: []string{"First"},
		Calls: map[string][]string{"s.next": {"Take"}},
	}
	rejected(t, offer, "channels.go:191:7", "bound call s.next is part of a select case")

	// So is a receive that is the value a case sends. The case's own receive
	// is bound where the case is taken.
	forward := modelcheck.Model{
		File: channels, Function: "server.forward", Actors: []string{"First"},
		Receives: map[string][]string{"s.requests": {"Take"}, "s.quit": {"SeeQuit"}},
	}
	rejected(t, forward, "channels.go:200:7", "bound receive from s.requests must be a whole statement")
	delete(forward.Receives, "s.requests")
	if generated, err := modelcheck.Generate(forward, "Contract"); err != nil || !strings.Contains(generated, "SeeQuit(self)") {
		t.Fatalf("want the quit case bound with the nested receive left out, got %v", err)
	}

	for want, wrong := range map[string]modelcheck.Model{
		"bound call ctx.Done must be a whole statement":         {Calls: map[string][]string{"ctx.Done": {"Cancel"}}},
		`send on "g.opened" (Model.Sends) not found`:            {Sends: map[string][]string{"g.opened": {"Put"}}},
		`close of "g.opened" (Model.Closes) not found`:          {Closes: map[string][]string{"g.opened": {"Open"}}},
		`receive from "g.closed" (Model.Receives) not found`:    {Receives: map[string][]string{"g.closed": {"Pass"}}},
		"bound receive from g.opened needs at least one action": {Receives: map[string][]string{"g.opened": {}}},
		`invalid TLA+ operator "Pass it"`:                       {Receives: map[string][]string{"g.opened": {"Pass it"}}},
	} {
		wrong.File, wrong.Function = channels, "gate.wait"
		wrong.Actors = []string{"First"}
		rejected(t, wrong, want)
	}

	open := modelcheck.Model{
		File: channels, Function: "gate.open", Actors: []string{"First"},
		Calls:  map[string][]string{"close": {"Open"}},
		Closes: map[string][]string{"g.opened": {"Open"}},
	}
	rejected(t, open, `close(g.opened) is bound by both Model.Calls["close"] and Model.Closes["g.opened"]`)
	// Either binding alone closes the channel.
	for _, m := range []modelcheck.Model{
		{File: channels, Function: "gate.open", Actors: []string{"First"}, Calls: open.Calls},
		{File: channels, Function: "gate.open", Actors: []string{"First"}, Closes: open.Closes},
	} {
		if generated, err := modelcheck.Generate(m, "Contract"); err != nil || !strings.Contains(generated, "Open(self)") {
			t.Fatalf("want close bound, got %v", err)
		}
	}

	empty := modelcheck.Model{File: "testdata/channels/forever.go", Function: "park", Actors: []string{"First"}}
	rejected(t, empty, "forever.go:6:2: select with no cases is not supported: it never returns")
}
