// Package record runs a model's callers for real and writes what they did
// as a trace the checker can compare with the model.
//
// A Plan lists each actor's steps and the probes that show them. Source
// rewritten to call package probe reports each probe as it runs. A session
// lets one actor run at a time, and a Tracker follows each actor through
// its steps as its probes arrive.
package record

import "fmt"

// Kind says what kind of Go node a mark is on.
type Kind string

const (
	// Call is a call the model follows into a function.
	Call Kind = "call"
	// Sync is a call on a sync value, where another actor may run.
	Sync Kind = "sync"
	// Run is a deferred call the model runs at the return.
	Run Kind = "run"
	// Cond is a condition. Its steps are the true step, then the false step.
	Cond Kind = "cond"
	// Turn is a body the code enters: a loop's, or that of a case of a
	// switch or a select. Its steps are the ways in.
	Turn Kind = "turn"
	// Ran is the function given to Once.Do. Its step starts running it.
	Ran Kind = "ran"
)

// Plan is what a recording needs to know about a model.
type Plan struct {
	Actors []Actor
	// Sites says where each probe is, for messages.
	Sites map[int]Site
	// Results names the model variable that holds, for each actor, the
	// results it keeps of its Try calls, by the name a Mark gives.
	Results string
	// Observe holds values of model variables that are true at every line
	// of any run, such as that the program has not stopped. Each line
	// states them beside the callers' counters.
	Observe map[string]any
}

// Site is a probe in the source.
type Site struct{ Pos, Text string }

// Actor is one caller: its steps, and the marks that tie them to probes.
type Actor struct {
	Name string
	// Start is its program counter before its first step.
	Start int
	// Root is the probe at the start of the function it runs.
	Root  int
	Steps []Step
	Marks []Mark
}

// Step is one generated action.
type Step struct {
	Action   string
	From, To int
	// Pos and Text say what the step is in Go, for messages.
	Pos, Text string
}

// Mark ties steps to a probe.
type Mark struct {
	Site int
	Kind Kind
	// Frame is the walk of a declared function the mark belongs to. An
	// actor's own function is frame 1.
	Frame int
	// Steps index Actor.Steps.
	Steps []int
	// Starts are the counters the actor can be at before a Sync call runs.
	Starts []int
	// Optional steps also happen when their probe does not run.
	Optional bool
	// Result names where the model keeps what the call of a Sync mark
	// returned, when it keeps it. The line of its step then states what
	// the call really returned.
	Result string
	// Flag names a model variable that says, for each actor, whether this
	// mark's probe is to fire at one of its steps: the flag a model keeps
	// for a deferred call it has registered. The line of such a step
	// states it for the actor, true when the probe fired and false when
	// the step was taken without it. Both are what the run showed.
	Flag string
	// Values is how many values the case a Turn is on has, when it has
	// several. The first Values steps are theirs, in order, and the probe
	// says which value matched.
	Values int
	// Enter, Callee and Done are for a Call: the probe at the start of the
	// function it enters, that function's frame, and the counter its
	// returns go to.
	Enter, Callee, Done int
}

// Event is one probe that ran.
type Event struct {
	// Op is "enter", "leave", "panic", "unwind", "exit", "call", "before",
	// "after", "cond", "turn" or "ran". A "panic" is a leave by a panic, an
	// "unwind" is a panic that has reached a function's deferred calls, and
	// an "exit" is runtime.Goexit running them. A "lost" is a deferred probe
	// that could not tell which of these ran it.
	Op   string
	Site int
	// Value is what a condition evaluated to, or what a call that says
	// whether it got a lock returned.
	Value bool
	// Above is the frame a "lost" probe was run from.
	Above string
	// Which says, at a case with several values, which of them matched,
	// counted from 1, or -1 when none did and the code got there another
	// way. It is 0 for any other probe.
	Which int
}

// Line is one observation of a trace, with the Go step it stands for.
type Line struct {
	JSON             string
	Actor, Pos, Text string
}

// Failure says why a run got no verdict from the checker.
type Failure struct {
	// Kind is "mismatch" when the code did what the model has no step for,
	// "blocked" when a turn did not end, "unused" when a caller never ran
	// the function the model reads and "twice" when it ran it again,
	// "panicked" when a panic left a function the model reads or reached
	// its deferred calls, "exited" when runtime.Goexit ended a caller, "lost" when a probe could
	// not tell how a function ended, "ambiguous" when the probes do not show which way
	// the code went, and "script" for a run that names an actor it cannot
	// let run.
	Kind                      string
	Actor, Pos, Text, Message string
}

func (f *Failure) Error() string {
	where := f.Actor
	if f.Pos != "" {
		where += " at " + f.Pos
	}
	if f.Text != "" {
		where += " (" + f.Text + ")"
	}
	return fmt.Sprintf("%s: %s", where, f.Message)
}
