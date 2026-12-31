package record

// The functions of the check in record_go2tla_test.go at the top of the
// module, which reads them by name. This package cannot import go2tla to
// hold the check itself: go2tla imports it.

import "time"

// recording is a session that two actors run in, and what came of it.
//
// Actor A probes at sites 1 and 3, and B at 2 and 4. Each stops at its
// first. The order gives A a turn, then B, then lets A finish, then B. So
// the probes come in the order of their numbers.
type recording struct {
	s       *session
	a, b    *runner
	runners map[string]*runner

	// What play gave, and the last site recorded by then.
	over    bool
	failure *Failure
	last    int
}

func newRecording() *recording {
	a := &runner{name: "A", resume: make(chan struct{})}
	b := &runner{name: "B", resume: make(chan struct{})}
	return &recording{
		a: a, b: b, runners: map[string]*runner{"A": a, "B": b},
		s: &session{
			plan:    &Plan{Actors: []Actor{{Name: "A"}, {Name: "B"}}, Sites: map[int]Site{}},
			tracker: &Tracker{at: map[string]int{}},
			settled: make(chan error),
		},
	}
}

func playOrder(r *recording) {
	r.end(r.s.play(Order{Turns: []string{"A", "B"}}, r.runners))
}

func (r *recording) end(failure *Failure) {
	r.s.mu.Lock()
	r.over, r.failure, r.last = true, failure, r.s.tracker.at["last"]
	r.s.mu.Unlock()
}

// probeElsewhere is a probe on a goroutine that is no actor's.
func probeElsewhere(r *recording) { r.s.probe(3, Event{Op: "after", Site: 9}) }

// The rules.

func onlyTheTurnRecords(r *recording) bool { return r.s.tracker.at["astray"] == 0 }

func nothingAfterTheEnd(r *recording) bool {
	return !r.over || r.last == r.s.tracker.at["last"]
}

func allOrAFailure(r *recording) bool {
	return !r.over || r.failure != nil || r.last == 4 && r.a.done && r.b.done
}

func neverFails(r *recording) bool { return r.failure == nil }

// The opposite of what the check must reach.

// Time runs out for A when it has stopped and is about to say so.
func noStopLosesToTheTimer(r *recording) bool {
	return !(r.over && r.failure != nil && r.failure.Actor == "A" && r.last == 1)
}

// An actor that ran out of time goes on to its end once the run is over.
func noActorOutlivesTheRun(r *recording) bool {
	return !(r.over && r.failure != nil && r.a.done && !r.b.started)
}

// The controls.

// playOnRegardless is play without its return after a failure.
func playOnRegardless(r *recording) {
	var failure *Failure
	for _, next := range []*runner{r.a, r.b, r.a, r.b} {
		failure = r.s.turn(next)
	}
	r.end(failure)
}

// playTurnsAlone is play without letting every actor run to its end.
func playTurnsAlone(r *recording) {
	failure := r.s.turn(r.a)
	if failure == nil {
		failure = r.s.turn(r.b)
	}
	r.end(failure)
}

// playUntaken is play over a turn that leaves the actor its turn when time
// runs out.
func playUntaken(r *recording) {
	failure := r.s.play(Order{Turns: []string{"A", "B"}}, r.runners)
	if failure != nil {
		r.s.mu.Lock()
		r.s.running = r.runners[failure.Actor]
		r.s.mu.Unlock()
	}
	r.end(failure)
}

// playPastTheEnd gives A a turn more than it has.
func playPastTheEnd(r *recording) {
	r.end(r.s.play(Order{Turns: []string{"A", "B"}}, r.runners))
	r.s.turn(r.a)
}

// probeAsTheActor is probeElsewhere with a probe that does not ask which
// goroutine it is on.
func probeAsTheActor(r *recording) {
	s := r.s
	s.mu.Lock()
	if s.running == nil {
		s.mu.Unlock()
		return
	}
	_, _ = s.tracker.Event(s.running.name, Event{Op: "after", Site: 9})
	s.mu.Unlock()
}

// The stubs.

// performStub makes the calls of the two actors in place of perform, which
// finds how a call ended from the frames of the Go runtime. A stub for
// goroutine cannot tell who asks, so this gives each actor its number.
func performStub(s *session, r *runner) {
	first, second := 1, 3
	r.id = 1
	if r.name == "B" {
		first, second = 2, 4
		r.id = 2
	}
	s.probe(r.id, Event{Op: "before", Site: first})
	s.probe(r.id, Event{Op: "after", Site: second})
	s.finish(r, nil)
}

func goroutineStub() uint64 { return 0 }

// eventStub keeps the last site recorded, and whether one came out of its
// order.
func eventStub(tr *Tracker, _ string, e Event) (stop bool, err error) {
	if e.Site != tr.at["last"]+1 {
		tr.at["astray"] = 1
	}
	tr.at["last"] = e.Site
	return e.Op == "before", nil
}

func returnedStub(*Tracker, string) error { return nil }

func finishStub(*Tracker) {}

// clipStub gives what slices.Clip gives. Its result would be a sample.
func clipStub(names []string) []string { return names }

// anyTimer may fire as soon as it is made, or at any time after.
func anyTimer(time.Duration) *time.Timer {
	fired := make(chan time.Time, 1)
	fired <- time.Time{}
	return &time.Timer{C: fired}
}

func neverTimer(time.Duration) *time.Timer {
	return &time.Timer{C: make(chan time.Time)}
}

func stopStub(*time.Timer) bool { return true }
