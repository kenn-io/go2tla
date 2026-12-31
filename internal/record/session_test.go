package record

import (
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// box is the code the plan in guarded describes, with the probes a rewrite
// would add written by hand.
type box struct {
	mu sync.Mutex
	n  int
}

func (b *box) add() { b.addAfter(func() {}) }

// addAfter is add with something else done first, inside the function.
func (b *box) addAfter(first func()) {
	Probe(Event{Op: "enter", Site: root})
	defer Probe(Event{Op: "leave", Site: root})
	first()
	Probe(Event{Op: "before", Site: lock})
	b.mu.Lock()
	Probe(Event{Op: "after", Site: lock})
	b.n++
	Probe(Event{Op: "before", Site: unlock})
	b.mu.Unlock()
	Probe(Event{Op: "after", Site: unlock})
}

func twoAdders() map[string]func() {
	b := &box{}
	return map[string]func(){"A": b.add, "B": b.add}
}

// who lists the actor of each line after the first.
func who(rec Recording) string {
	var actors []string
	for _, line := range rec.Lines[1:] {
		actors = append(actors, line.Actor)
	}
	return strings.Join(actors, "")
}

func quickly(t *testing.T) {
	saved := Timeout
	Timeout = 100 * time.Millisecond
	t.Cleanup(func() { Timeout = saved })
}

func TestOneActorRunsAtATime(t *testing.T) {
	recs := Runs(guarded(), []Order{{Name: "A first", Then: []string{"A", "B"}}, {Name: "B first", Then: []string{"B", "A"}}}, twoAdders)
	if len(recs) != 2 || recs[0].Failure != nil || recs[1].Failure != nil {
		t.Fatalf("want two runs with no failure, got %+v", recs)
	}
	if got := who(recs[0]); got != "AAAABBBB" {
		t.Errorf("A first: want every step of A before any of B, got %s", got)
	}
	// A run that finished says so on a last line of its own.
	if end := recs[0].Lines[len(recs[0].Lines)-1]; end.Text != "the run ends" || end.Actor != "" {
		t.Errorf("want the run's end as its last line, got %+v", end)
	}
	if got := who(recs[1]); got != "BBBBAAAA" {
		t.Errorf("B first: want every step of B before any of A, got %s", got)
	}
	if recs[0].Run != "A first" {
		t.Errorf("want a run named as its order, got %+v", recs[0])
	}
}

// A turn ends where the actor is about to make a sync call. So each actor's
// first turn takes it into the function and no further, and B is inside it
// before A has taken a step. One at a time, B would start after A returned.
func TestTurnsSwitchAtSyncCalls(t *testing.T) {
	var events []string
	var mu sync.Mutex
	note := func(what string) {
		mu.Lock()
		defer mu.Unlock()
		events = append(events, what)
	}
	callers := func() map[string]func() {
		b := &box{}
		call := func(name string) func() {
			return func() {
				b.addAfter(func() { note(name + " in") })
				note(name + " out")
			}
		}
		return map[string]func(){"A": call("A"), "B": call("B")}
	}
	recs := Runs(guarded(), []Order{{Name: "interleaved", Turns: []string{"A", "B", "A", "A", "B", "B"}}}, callers)
	if recs[0].Failure != nil {
		t.Fatal(recs[0].Failure)
	}
	if got := strings.Join(events, ", "); got != "A in, B in, A out, B out" {
		t.Errorf("want B inside the function before A leaves it, got %s", got)
	}
	// B waited before its Lock through all of A's steps, so the trace has
	// A's four steps and then B's, with B at its start until then.
	if got := who(recs[0]); got != "AAAABBBB" {
		t.Errorf("want A's four steps then B's, got %s", got)
	}
	if locked := observe(t, recs[0].Lines[1]).State.GoPC; locked["A"] != 2 || locked["B"] != 1 {
		t.Errorf("want A past the Lock and B before it, got %v", locked)
	}

	// The same callers one at a time: the turns above are what differed.
	events = nil
	if recs := Runs(guarded(), []Order{{Then: []string{"A", "B"}}}, callers); recs[0].Failure != nil {
		t.Fatal(recs[0].Failure)
	}
	if got := strings.Join(events, ", "); got != "A in, A out, B in, B out" {
		t.Errorf("want A to finish before B starts, got %s", got)
	}
}

func TestTurnThatBlocksNamesTheActor(t *testing.T) {
	quickly(t)
	// A holds the mutex when B is told to take it.
	recs := Runs(guarded(), []Order{{Name: "stuck", Turns: []string{"A", "B", "A", "B"}}, {Name: "after"}}, twoAdders)
	failure := recs[0].Failure
	if failure == nil || failure.Kind != "blocked" || failure.Actor != "B" || failure.Pos != "box.go:2" || failure.Text != "b.mu.Lock()" {
		t.Fatalf("want B blocked at its Lock, got %+v", failure)
	}
	// What was recorded before it is kept, for the message.
	if got := who(recs[0]); got != "AA" {
		t.Errorf("want A's Lock and write recorded, got %s", got)
	}
	// B may still be running, so nothing after it is recorded.
	if later := recs[1].Failure; later == nil || later.Kind != "blocked" || !strings.Contains(later.Message, `"stuck"`) || len(recs[1].Lines) != 0 {
		t.Errorf("want the next run left out, naming the stuck one, got %+v", recs[1])
	}
}

// A caller comes back after its time ran out and the run was given up. Its
// probe had found the session before that, and still records nothing.
func TestALateCallerRecordsNothing(t *testing.T) {
	quickly(t)
	release := make(chan struct{})
	plan := guarded()
	s := &session{plan: plan, tracker: NewTracker(plan), settled: make(chan error)}
	failure := s.run(Order{}, map[string]func(){"B": func() {}, "A": func() {
		<-release
		s.probe(goroutine(), Event{Op: "enter", Site: root})
	}})
	if failure == nil || failure.Kind != "blocked" || failure.Actor != "A" {
		t.Fatalf("want A blocked, got %+v", failure)
	}
	close(release)
	// A gives back its turn at its end, with no one there to take it.
	<-s.settled
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.tracker.actors["A"].started || len(s.tracker.Lines()) != 1 {
		t.Errorf("want nothing of A recorded, got %v", s.tracker.Lines())
	}
}

// A run needs no name to keep later runs from starting beside its actors.
func TestNoLaterRunAfterABlockedOneWithNoName(t *testing.T) {
	quickly(t)
	built := 0
	callers := func() map[string]func() {
		built++
		return twoAdders()
	}
	recs := Runs(guarded(), []Order{{Turns: []string{"A", "B", "A", "B"}}, {}}, callers)
	if first := recs[0].Failure; first == nil || first.Kind != "blocked" {
		t.Fatalf("want the first run blocked, got %+v", first)
	}
	if later := recs[1].Failure; later == nil || later.Kind != "blocked" || len(recs[1].Lines) != 0 || built != 1 {
		t.Errorf("want the next run left out and its objects never built, got %+v after %d builds", recs[1], built)
	}
}

// A caller can wait in a loop that tries a lock the run never frees. Each
// try ends a turn in time, so no turn is ever late. The run still has to
// end, and say that the caller never did.
func TestCallerThatTriesForEverIsStopped(t *testing.T) {
	saved := MaxTurns
	MaxTurns = 50
	t.Cleanup(func() { MaxTurns = saved })
	plan := &Plan{
		Actors: []Actor{{
			Name: "A", Start: 1, Root: root,
			Steps: []Step{{Action: "try", From: 1, To: 1}},
			Marks: []Mark{{Site: lock, Kind: Sync, Frame: 1, Steps: []int{0}, Starts: []int{1}}},
		}},
		Sites: map[int]Site{lock: {"box.go:2", "b.mu.TryLock()"}},
	}
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	callers := func() map[string]func() {
		return map[string]func(){"A": func() {
			Probe(Event{Op: "enter", Site: root})
			for {
				Probe(Event{Op: "before", Site: lock})
				Probe(Event{Op: "after", Site: lock})
				select {
				case <-release:
					return
				default:
				}
			}
		}}
	}
	rec := Runs(plan, []Order{{}}, callers)[0]
	if rec.Failure == nil || rec.Failure.Kind != "blocked" || rec.Failure.Actor != "A" || !strings.Contains(rec.Failure.Message, "50 turns") {
		t.Fatalf("want the run stopped as one whose caller never returns, got %+v", rec.Failure)
	}
}

func TestTurnForAnUnknownOrFinishedActor(t *testing.T) {
	for name, order := range map[string]Order{
		"unknown":  {Turns: []string{"C"}},
		"finished": {Turns: []string{"A", "A", "A", "A"}},
	} {
		recs := Runs(guarded(), []Order{order}, twoAdders)
		if failure := recs[0].Failure; failure == nil || failure.Kind != "script" {
			t.Errorf("%s: want the run refused, got %+v", name, failure)
		}
	}
	missing := func() map[string]func() { return map[string]func(){"A": func() {}} }
	if failure := Runs(guarded(), []Order{{}}, missing)[0].Failure; failure == nil || failure.Kind != "script" || failure.Actor != "B" {
		t.Errorf("want the actor with no call named, got %+v", failure)
	}
}

func TestProbesOutsideARunRecordNothing(t *testing.T) {
	built := 0
	callers := func() map[string]func() {
		// Code that builds the objects may run the function under check.
		b := &box{}
		b.add()
		built++
		return map[string]func(){"A": b.add, "B": b.add}
	}
	recs := Runs(guarded(), []Order{{}, {}}, callers)
	if got := who(recs[0]); recs[0].Failure != nil || got != "AAAABBBB" {
		t.Errorf("want only the actors' own steps, got %s (%v)", got, recs[0].Failure)
	}
	// Each run starts from objects of its own.
	if built != 2 {
		t.Errorf("want the objects built once for each run, got %d times", built)
	}
}

// A goroutine the code starts is not the actor, even while the actor waits
// for it.
func TestProbeOnAnotherGoroutineRecordsNothing(t *testing.T) {
	quickly(t)
	callers := func() map[string]func() {
		b := &box{}
		spawning := func() {
			b.addAfter(func() {
				done := make(chan struct{})
				go func() {
					defer close(done)
					// Taken for the actor's, the first would be an Unlock
					// the model has no step for yet, and the second would
					// stop the run before a Lock the actor is not making.
					Probe(Event{Op: "after", Site: unlock})
					Probe(Event{Op: "before", Site: lock})
				}()
				<-done
			})
		}
		return map[string]func(){"A": spawning, "B": b.add}
	}
	recs := Runs(guarded(), []Order{{}}, callers)
	if got := who(recs[0]); recs[0].Failure != nil || got != "AAAABBBB" {
		t.Errorf("want only the actors' own steps, got %s (%v)", got, recs[0].Failure)
	}
}

func TestActorThatRunsSomethingElseFailsTheRun(t *testing.T) {
	callers := func() map[string]func() {
		b := &box{}
		return map[string]func(){"A": func() {}, "B": b.add}
	}
	recs := Runs(guarded(), []Order{{}}, callers)
	if failure := recs[0].Failure; failure == nil || failure.Kind != "unused" || failure.Actor != "A" {
		t.Errorf("want A reported as running nothing, got %+v", failure)
	}
}

// A caller whose goroutine ends without its call returning, as t.Fatal ends
// it, is done: no turn of it will end. The run fails at once, and not after
// the time a turn may take.
func TestCallerEndedByGoexitFailsTheRunAtOnce(t *testing.T) {
	callers := func() map[string]func() {
		b := &box{}
		return map[string]func(){"A": func() {
			b.add()
			runtime.Goexit()
		}, "B": b.add}
	}
	started := time.Now()
	recs := Runs(guarded(), []Order{{}}, callers)
	if failure := recs[0].Failure; failure == nil || failure.Kind != "exited" || failure.Actor != "A" || !strings.Contains(failure.Message, "runtime.Goexit") {
		t.Errorf("want A reported as ended by Goexit, got %+v", failure)
	}
	if took := time.Since(started); took > Timeout/2 {
		t.Errorf("want the run failed at once, and it took %s", took)
	}
}

func TestMismatchEndsTheRun(t *testing.T) {
	quickly(t)
	callers := func() map[string]func() {
		b := &box{}
		wrong := func() {
			Probe(Event{Op: "enter", Site: root})
			defer Probe(Event{Op: "leave", Site: root})
			// The model has the Lock first.
			Probe(Event{Op: "after", Site: unlock})
		}
		return map[string]func(){"A": wrong, "B": b.add}
	}
	recs := Runs(guarded(), []Order{{Name: "wrong"}, {Name: "next"}}, func() map[string]func() { return callers() })
	if failure := recs[0].Failure; failure == nil || failure.Kind != "mismatch" || failure.Actor != "A" {
		t.Fatalf("want A's mismatch, got %+v", failure)
	}
	// An actor that failed goes no further, so the next run is recorded.
	if recs[1].Failure == nil || recs[1].Failure.Kind != "mismatch" || len(recs[1].Lines) != 1 {
		t.Errorf("want the next run recorded on its own, got %+v", recs[1])
	}
}
