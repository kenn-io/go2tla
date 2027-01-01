package go2tla

import (
	"errors"
	"go/token"

	"go.kenn.io/go2tla/internal/engine"
	"go.kenn.io/go2tla/internal/everystate"
)

// ErrNoChecker reports that there is no Everystate checker to run, so nothing
// was checked: this machine has none and it could not be fetched. Verify and
// ExpectViolation skip the test for it, unless the CI or
// GO2TLA_REQUIRE_EVERYSTATE environment variable is set: a missing checker must
// not pass where the result gates a merge.
var ErrNoChecker = everystate.ErrNone

// ErrUnboundGo marks the error for a go statement that is not bound in
// Model.Go although its callee may run code of the package. go2tla init
// writes a starter that stops on it, so the author decides what it starts.
var ErrUnboundGo = engine.ErrUnboundGo

// Violation is a counterexample returned by [Check] or [Scenario.Check] when a
// rule breaks, callers deadlock, or code stops the program.
type Violation struct {
	// Status is the failure kind: "invariant", "invariant-init",
	// "action-property", "implied-init", "liveness", "deadlock", or "panic".
	// Name is the broken invariant or property, or empty for "deadlock" and
	// "panic".
	Status, Name string
	// Steps holds one entry per step starting from "Initial state". An entry
	// starts with the actor, Go position and step text. In a Model check the
	// contract variables the step changed follow on the same line. In a
	// Scenario check each change follows on an indented line of its own, in
	// the words of the Go code.
	//
	// In a Violation that ExpectViolation of a scenario returns, they only compare
	// the states around each step. They leave out the Go line of each change, reads
	// of false, 0 and "", and calls that a step entered again. Error has the checker
	// look for those the first time it is called, and its text has them. If the
	// checker could not, that text says so, and the next call of Error tries once
	// more.
	Steps []string
	// State holds the final variable values. For "panic" (and fatal sync
	// errors in a Model), it holds Go's message under "fatal error".
	State map[string]string
	// Final holds, for a Scenario check, one line for each object that a step
	// made or changed, as the final state has it, in the words of the Go code.
	// A field that has an object of its own has none while it is zero.
	// Its last lines count the other objects, and the values of the check's
	// own that Steps leaves out. It is nil for a Model check.
	Final []string
	// Waiting lists, for Status "deadlock", each unfinished caller and the
	// steps it is waiting to take. In a Scenario check it also says who has
	// the lock the caller waits for.
	Waiting []string
	// Broke holds, for Status "panic", the rule that the stopped state also
	// breaks when the checker reached that state through that rule.
	Broke string
	// printed has the text of Error where Steps and Final are less than that.
	printed *engine.Printed
}

func (v *Violation) Error() string {
	return (&engine.Violation{
		Status: v.Status, Name: v.Name, Steps: v.Steps, State: v.State, Final: v.Final,
		Waiting: v.Waiting, Broke: v.Broke, Printed: v.printed,
	}).Error()
}

func violation(v *engine.Violation) *Violation {
	if v == nil {
		return nil
	}
	return &Violation{
		Status: v.Status, Name: v.Name, Steps: v.Steps, State: v.State, Final: v.Final,
		Waiting: v.Waiting, Broke: v.Broke, printed: v.Printed,
	}
}

// Unfinished reports a search that stopped with states left to explore, so
// the check neither passed nor found a counterexample.
type Unfinished struct {
	// Contract is the path Check was given.
	Contract string
	// Limit is the MaxStates value in force. 0 means there was none.
	Limit int
	// States counts the distinct states found. Depth is how many steps the
	// search had gone from the initial state.
	States, Depth int
	// Loops lists the loops in the selected functions that the control flow
	// reaches, without evaluating the contract. A search that never ends goes
	// around one of them.
	Loops []LoopSite
	// Reason says why a scenario check stopped before any limit on states:
	// a step that ran too long or can be in too many states, a place that
	// made too many objects, or an integer that left the range of its type. Loops then holds the loop
	// the step was in, when it is known to have been in one, and is empty
	// otherwise.
	Reason string
	// scenario marks a check of a Scenario, whose loops have no key to bind.
	scenario bool
}

func (u *Unfinished) Error() string {
	inner := engine.Unfinished{
		Contract: u.Contract, Limit: u.Limit, States: u.States, Depth: u.Depth,
		Reason: u.Reason, Scenario: u.scenario,
	}
	for _, loop := range u.Loops {
		inner.Loops = append(inner.Loops, engine.LoopSite(loop))
	}
	return inner.Error()
}

func unfinished(u *engine.Unfinished) *Unfinished {
	outer := &Unfinished{
		Contract: u.Contract, Limit: u.Limit, States: u.States, Depth: u.Depth,
		Reason: u.Reason, scenario: u.Scenario,
	}
	for _, loop := range u.Loops {
		outer.Loops = append(outer.Loops, LoopSite(loop))
	}
	return outer
}

// Unreached reports that every order of the callers satisfies the rules, but
// none comes to some of the states in [Scenario.Reached]. The search finished,
// so it is neither a [Violation] nor an [Unfinished].
type Unreached struct {
	// States names, in sorted order, each state of Reached that no order
	// comes to.
	States []string
}

func (u *Unreached) Error() string { return (*engine.Unreached)(u).Error() }

// LoopSite describes a loop reported in [Unfinished.Loops].
type LoopSite struct {
	// Function names the function that holds it, as Model.Function would.
	Function string
	// Pos is the loop's position in the Go source.
	Pos token.Position
	// Key is the Model.Conditions key that binds the loop. It is empty for a
	// for statement with no condition or with the condition true, which only
	// a branch inside it leaves.
	Key string
	// Bound is what the model reads to decide on another trip. For a
	// condition bound as a whole it is that expression. For one whose
	// operands are read one at a time, it lists each bound operand as
	// "key: expression" in the order Go reads them, joined by ", then ";
	// another actor can run between two reads. Bound covers only the loop's
	// own condition and is empty when no binding of it can end the loop. A
	// branch inside the loop may still end it.
	Bound string
}

// Mismatch is a recorded run of the code that the model does not allow.
type Mismatch struct {
	// Run names the order the actors ran in.
	Run string
	// Actor, Pos and Step say what the code did that the model cannot do:
	// who, where in the Go source, and which step. Actor and Pos are empty
	// when it is the end of the run that the model cannot reach: every
	// caller returned, and the model has no way to end there.
	Actor, Pos, Step string
	// Message is the checker's reason, or the recorder's.
	Message string
	// Steps lists what was recorded before it, one line for each step.
	Steps []string
}

func (m *Mismatch) Error() string { return (*engine.Mismatch)(m).Error() }

// SyncChoiceError is returned by [Generate] and [Check] for a [Model.Sync]
// entry of any [Kind] whose key the Go types place at more than one fixed
// place, such as s.mu on two types. The model cannot tell whether the callers
// share it, and either guess can hide a race, so the entry needs Name for one
// shared value or ByActor for one value per caller. A value not at a fixed
// place, such as a local mutex, is refused with a [*SyncPlaceError] instead; a
// local holding a function made by sync.OnceFunc is each caller's own without
// a choice.
type SyncChoiceError struct {
	// Key is the Model.Sync key. Kind is its Kind. Places describes where
	// the types put the value.
	Key    string
	Kind   Kind
	Places []string
	// Actors are the callers that use it.
	Actors []string
}

func (e *SyncChoiceError) Error() string {
	return (&engine.SyncChoiceError{Key: e.Key, Kind: engine.Kind(e.Kind), Places: e.Places, Actors: e.Actors}).Error()
}

// SyncPlaceError is returned by [Generate] and [Check] for a [Model.Sync]
// entry whose value is not at a fixed place the check can follow, or whose
// call cannot be modeled in place (for example, a deferred call that takes
// multiple steps). Leaving Key out of Sync and binding its calls in Calls
// avoids it.
type SyncPlaceError struct {
	// Key is the Model.Sync key that was refused.
	Key     string
	message string
}

func (e *SyncPlaceError) Error() string { return e.message }

// SyncWriteError is returned by [Generate] and [Check] when code a [Model]
// walks can overwrite a declared sync value (such as a mutex or Once) with a
// new one, or writes a target whose type the check needs and cannot read.
// Leaving those values out of Sync and binding their calls in Calls avoids it.
type SyncWriteError struct {
	// Type is the Go type the target holds, such as "sync.Mutex", when the
	// write holds one, or "" when its type cannot be read.
	Type    string
	message string
}

func (e *SyncWriteError) Error() string { return e.message }

// public gives err with the types this package declares in place of those of
// package engine, so that errors.As finds the ones a user can name. An error
// around one of them keeps its text and all that it wraps.
func public(err error) error {
	inner, outer := declared(err)
	switch {
	case inner == nil:
		return err
	case inner == err:
		return outer
	}
	return &surrounded{err, outer}
}

// declared finds the error of package engine in err's chain, and gives it as
// the type of this package.
func declared(err error) (inner, outer error) {
	if e, ok := errors.AsType[*engine.Violation](err); ok {
		return e, violation(e)
	}
	if e, ok := errors.AsType[*engine.Unfinished](err); ok {
		return e, unfinished(e)
	}
	if e, ok := errors.AsType[*engine.Unreached](err); ok {
		return e, (*Unreached)(e)
	}
	if e, ok := errors.AsType[*engine.Mismatch](err); ok {
		return e, (*Mismatch)(e)
	}
	if e, ok := errors.AsType[*engine.SyncChoiceError](err); ok {
		return e, &SyncChoiceError{Key: e.Key, Kind: Kind(e.Kind), Places: e.Places, Actors: e.Actors}
	}
	if e, ok := errors.AsType[*engine.SyncPlaceError](err); ok {
		return e, &SyncPlaceError{Key: e.Key, message: e.Message}
	}
	if e, ok := errors.AsType[*engine.SyncWriteError](err); ok {
		return e, &SyncWriteError{Type: e.Type, message: e.Message}
	}
	return nil, nil
}

// surrounded is an error of package engine that wraps outer's twin.
type surrounded struct {
	error
	outer error
}

func (s *surrounded) Unwrap() []error { return []error{s.outer, s.error} }
