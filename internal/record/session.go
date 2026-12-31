package record

import (
	"bytes"
	"fmt"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Order is one run: which actor goes when.
type Order struct {
	// Name is how a failure names the run.
	Name string
	// Turns each let one actor run from where it waits to its next stop, or
	// to its end. Then lists the order in which actors left unfinished run
	// to their ends, one at a time.
	Turns, Then []string
}

// Recording is one run as the checker will read it, or why it has none.
type Recording struct {
	Run string
	// Lines is the trace. Each line after the first names its step.
	Lines   []Line
	Failure *Failure
}

// Timeout is how long a turn may take. An actor that has not stopped or
// returned by then is waiting for something the run will never give it: a
// lock another actor holds, or a channel with no partner.
var Timeout = 30 * time.Second

// MaxTurns is how many turns an actor may take to finish once the turns a
// run scripts are used up.
var MaxTurns = 1_000_000

// active is the session the probes report to, or nil outside a run.
var active atomic.Pointer[session]

// session is one run in progress.
type session struct {
	mu      sync.Mutex
	plan    *Plan
	tracker *Tracker
	// running is the actor whose turn it is, or nil between turns.
	running *runner
	// settled gets one value for each turn: how it ended.
	settled chan error
}

// runner is one actor's goroutine.
type runner struct {
	name string
	call func()
	// id is its goroutine. A probe on any other goroutine is not this
	// actor's, whoever started it.
	id            uint64
	resume        chan struct{}
	started, done bool
	// last is the last probe it passed, for a blocked turn's message.
	last int
}

// Probe is what package probe calls from rewritten source. Outside a run,
// between turns, and on a goroutine that is not the running actor's, it
// does nothing.
func Probe(e Event) {
	if s := active.Load(); s != nil {
		s.probe(goroutine(), e)
	}
}

// probe records what the goroutine id did, if that is the running actor's.
// Where the actor's turn ends there, probe returns once its next one comes.
func (s *session) probe(id uint64, e Event) {
	s.mu.Lock()
	r := s.running
	if r == nil || r.id != id {
		s.mu.Unlock()
		return
	}
	r.last = e.Site
	stop, err := s.tracker.Event(r.name, e)
	if err == nil && !stop {
		s.mu.Unlock()
		return
	}
	s.running = nil
	s.mu.Unlock()
	s.settled <- err
	// After a failure the run is over and no turn comes, so the actor goes
	// no further.
	<-r.resume
}

// exited says what a caller can do about a goroutine Goexit ended.
const exited = "t.Fatal, t.FailNow and t.Skip call runtime.Goexit, and a recording cannot follow a caller they end. A caller runs on a goroutine of its own, where a test must not call them: report with t.Error there"

// Leaving says what is running the deferred function that calls it: "" for
// a return, "panic" for a panic, and "exit" for runtime.Goexit, which ends
// a goroutine and runs its deferred calls. The frame above the deferred
// function says: the runtime calls it from gopanic or from Goexit, where a
// return has the function that deferred it. For any other frame of the
// runtime it says "lost", with the frame: it does not guess a return.
//
// recover would say less. It returns nothing for Goexit, and it stops the
// panic it is asked about. A probe that only looks changes nothing.
//
//go:noinline
func Leaving() (how, above string) {
	var pcs [8]uintptr
	// The first frame is the deferred function.
	frames := runtime.CallersFrames(pcs[:runtime.Callers(2, pcs[:])])
	frames.Next()
	frame, _ := frames.Next()
	return ended(frame.Function), frame.Function
}

// ended reads the frame above a deferred function.
func ended(above string) string {
	switch {
	case above == "runtime.gopanic":
		return "panic"
	case above == "runtime.Goexit":
		return "exit"
	case above == "runtime.deferreturn":
		// What the runtime runs a return's deferred calls from, where a
		// stack shows it. Go 1.27 shows the function that deferred them.
		return ""
	case above == "" || strings.HasPrefix(above, "runtime"):
		return "lost"
	}
	return ""
}

// lost says that a probe could not tell how a function ended.
func lost(above string) string {
	return fmt.Sprintf("cannot tell how the function ended: its deferred probe was run from %q, which is no function of the program, and neither runtime.gopanic nor runtime.Goexit. The probes read the frames of the Go runtime, and are tested on the Go this module pins", above)
}

// goroutine is the id of the calling goroutine, read from the first line of
// its stack, "goroutine 18 [running]:".
func goroutine() uint64 {
	var buf [64]byte
	line := buf[:runtime.Stack(buf[:], false)]
	line = bytes.TrimPrefix(line, []byte("goroutine "))
	if i := bytes.IndexByte(line, ' '); i >= 0 {
		line = line[:i]
	}
	id, err := strconv.ParseUint(string(line), 10, 64)
	if err != nil {
		panic(fmt.Sprintf("record: cannot read the goroutine id from %q", buf[:]))
	}
	return id
}

// perform runs the actor's call on this goroutine and finishes the actor,
// also where runtime.Goexit cuts the call short. A panic goes on, and ends
// the program as it would have.
func (s *session) perform(r *runner) {
	returned := false
	defer func() {
		how, above := Leaving()
		switch {
		case returned || how == "panic":
		case how == "exit":
			s.finish(r, &Failure{Kind: "exited", Actor: r.name, Message: "its goroutine was ended by runtime.Goexit before its call returned. " + exited})
		default:
			s.finish(r, &Failure{Kind: "lost", Actor: r.name, Message: lost(above)})
		}
	}()
	r.call()
	returned = true
	s.finish(r, nil)
}

// finish gives back the last turn of an actor whose call is over. cut says
// what ended it, or is nil where it returned.
func (s *session) finish(r *runner, cut *Failure) {
	s.mu.Lock()
	var err error = cut
	if cut == nil {
		err = s.tracker.Returned(r.name)
	}
	r.done, s.running = true, nil
	s.mu.Unlock()
	s.settled <- err
}

// turn lets one actor run until it stops, returns or fails.
func (s *session) turn(r *runner) *Failure {
	s.mu.Lock()
	s.running = r
	s.mu.Unlock()
	if r.started {
		r.resume <- struct{}{}
	} else {
		r.started = true
		go func() {
			s.mu.Lock()
			r.id = goroutine()
			s.mu.Unlock()
			s.perform(r)
		}()
	}
	wait := time.NewTimer(Timeout)
	defer wait.Stop()
	select {
	case err := <-s.settled:
		if err == nil {
			return nil
		}
		if failure, ok := err.(*Failure); ok {
			return failure
		}
		return &Failure{Kind: "mismatch", Actor: r.name, Message: err.Error()}
	case <-wait.C:
		s.mu.Lock()
		at := s.plan.Sites[r.last]
		s.running = nil
		s.mu.Unlock()
		return &Failure{
			Kind: "blocked", Actor: r.name, Pos: at.Pos, Text: at.Text,
			Message: fmt.Sprintf("did not reach its next synchronization point or return within %s of passing this. It waits for something the run does not give it, such as a lock another actor holds, so the program cannot take the turns this run asks for", Timeout),
		}
	}
}

// Runs records each order. callers builds the objects of one run and
// returns each actor's call, so every run starts from the same state.
func Runs(p *Plan, orders []Order, callers func() map[string]func()) []Recording {
	var recordings []Recording
	abandoned, stuck := false, ""
	for _, order := range orders {
		rec := Recording{Run: order.Name}
		if abandoned {
			// That run's actors may still be running, on state a later run
			// could share.
			rec.Failure = &Failure{Kind: "blocked", Message: fmt.Sprintf("not recorded: the run %q before it was left with an actor still waiting", stuck)}
			recordings = append(recordings, rec)
			continue
		}
		// The objects are built before the session listens, so a probe in
		// the code that builds them records nothing.
		calls := callers()
		s := &session{plan: p, tracker: NewTracker(p), settled: make(chan error)}
		rec.Failure = s.run(order, calls)
		rec.Lines = s.tracker.Lines()
		if rec.Failure != nil && rec.Failure.Kind == "blocked" {
			abandoned, stuck = true, order.Name
		}
		recordings = append(recordings, rec)
	}
	return recordings
}

// run gives each actor of the plan its call and plays the order.
func (s *session) run(order Order, calls map[string]func()) *Failure {
	runners := map[string]*runner{}
	for _, a := range s.plan.Actors {
		call := calls[a.Name]
		if call == nil {
			return &Failure{Kind: "script", Actor: a.Name, Message: "the test gives no call for this actor"}
		}
		runners[a.Name] = &runner{name: a.Name, call: call, resume: make(chan struct{})}
	}
	for name := range calls {
		if runners[name] == nil {
			return &Failure{Kind: "script", Actor: name, Message: "the test gives a call for an actor the model does not have"}
		}
	}
	active.Store(s)
	defer active.Store(nil)
	return s.play(order, runners)
}

// play gives out the turns of the order, then lets every actor run to its
// end. It ends at the first turn that fails: no turn comes after one an
// actor did not give back.
func (s *session) play(order Order, runners map[string]*runner) *Failure {
	for i, name := range order.Turns {
		r := runners[name]
		if r == nil {
			return &Failure{Kind: "script", Actor: name, Message: fmt.Sprintf("turn %d names an actor the model does not have", i+1)}
		}
		if r.done {
			return &Failure{Kind: "script", Actor: name, Message: fmt.Sprintf("turn %d names an actor that has already returned", i+1)}
		}
		if failure := s.turn(r); failure != nil {
			return failure
		}
	}
	// Every actor runs to its end: the ones the order names, in its order,
	// then any it left out.
	rest := slices.Clip(order.Then)
	for _, a := range s.plan.Actors {
		rest = append(rest, a.Name)
	}
	for _, name := range rest {
		r := runners[name]
		if r == nil {
			return &Failure{Kind: "script", Actor: name, Message: "the run names an actor the model does not have"}
		}
		for turns := 0; !r.done; turns++ {
			// Each try of a lock ends a turn in time, so a caller that
			// tries one for ever is never late. It still never returns.
			if turns == MaxTurns {
				at := s.plan.Sites[r.last]
				return &Failure{
					Kind: "blocked", Actor: name, Pos: at.Pos, Text: at.Text,
					Message: fmt.Sprintf("has not returned after %d turns. It may be waiting in a loop for something the run does not give it, such as a lock it keeps trying", MaxTurns),
				}
			}
			if failure := s.turn(r); failure != nil {
				return failure
			}
		}
	}
	s.mu.Lock()
	s.tracker.Finish()
	s.mu.Unlock()
	return nil
}
