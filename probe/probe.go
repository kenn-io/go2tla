// Package probe holds the calls that modelcheck.Conform writes into a copy
// of the source it checks. They report what the code did to the recording
// in progress, and do nothing when there is none.
//
// Nothing here is meant to be called by hand. The package is public only
// because the rewritten copy of a package outside this module imports it.
package probe

import "go.kenn.io/go2tla/internal/record"

// Enter reports that a function the model reads has started.
func Enter(id int) { record.Probe(record.Event{Op: "enter", Site: id}) }

// Leave reports that the function is being left: by a return, by a panic,
// or because runtime.Goexit is ending the goroutine, as t.Fatal does. It is
// deferred, so it runs for each. After a panic or a Goexit the steps to the
// function's return did not run, and the recording ends.
//
// It asks what is running it and does nothing else: a panic goes on as it
// was, to whoever recovers it.
func Leave(id int) {
	how, above := record.Leaving()
	if how == "" {
		how = "leave"
	}
	record.Probe(record.Event{Op: how, Site: id, Above: above})
}

// Unwind reports a panic or a Goexit that has reached the deferred calls of
// a function the model reads. It is deferred after each defer statement
// written in the function, so it runs before the call that statement
// deferred, which may be one that recovers. A function whose deferred call
// recovered would be seen to return, with the steps the panic skipped taken
// for run. It runs before the probes of the deferred calls too.
func Unwind(id int) {
	how, above := record.Leaving()
	switch how {
	case "":
		return
	case "panic":
		how = "unwind"
	}
	record.Probe(record.Event{Op: how, Site: id, Above: above})
}

// Call reports that a call the model follows is about to be made.
func Call(id int) int {
	record.Probe(record.Event{Op: "call", Site: id})
	return id
}

// Before reports that a call is about to be made. At a call on a sync value
// the model has a step for, it returns only when the recording lets this
// caller go on.
func Before(id int) int {
	record.Probe(record.Event{Op: "before", Site: id})
	return id
}

// After reports that a call on a sync value has returned.
func After(id int) { record.Probe(record.Event{Op: "after", Site: id}) }

// Cond reports what a condition evaluated to, and returns it as a bool. It
// takes a condition of any type declared as a bool, and gives every operand
// of && and || the one type, so two operands of different types still fit
// together once each is wrapped.
func Cond[B ~bool](id int, v B) bool {
	record.Probe(record.Event{Op: "cond", Site: id, Value: bool(v)})
	return bool(v)
}

// Turn reports that the code has entered a body: a loop's, for another
// trip, or that of a case of a switch or a select.
func Turn(id int) { record.Probe(record.Event{Op: "turn", Site: id}) }

// Case reports that the code has entered the body of a case with several
// values, and which of them matched. The rewritten switch keeps the value
// it is on in a variable, and each of matches compares that with one value
// of the case, as in func() bool { return kept == "a" }. The comparison is
// written in the copy, so Go reads it by the rules it reads the case by.
// They are asked in turn and the first that holds is the match, as in the
// switch. With no match the code fell into the body.
func Case(id int, matches ...func() bool) {
	which := -1
	for i, match := range matches {
		if holds(match) {
			which = i + 1
			break
		}
	}
	record.Probe(record.Event{Op: "turn", Site: id, Which: which})
}

// holds asks one comparison. The code can fall into a case, with values
// the switch never compared, and Go cannot compare some values of an
// interface type. A comparison Go cannot make is one the switch did not
// make, so it is no match, and the program goes on as it would have.
func holds(match func() bool) (same bool) {
	defer func() {
		if recover() != nil {
			same = false
		}
	}()
	return match()
}

// Ran wraps the function given to Once.Do, as in once.Do(Ran(id, f)), and
// reports when Do runs it. A Do that finds the function already run
// reports nothing, which is how a recording tells the two apart.
func Ran(id int, f func()) func() {
	return func() {
		record.Probe(record.Event{Op: "ran", Site: id})
		f()
	}
}

// Value wraps a call on a sync value whose result is used, as in
// Value(Before(id), mu.TryLock()). Go evaluates the calls of an expression
// from left to right, so Before runs before the call it stands beside, and
// Value reports the return.
func Value[T any](id int, v T) T {
	// A call that says whether it got a lock says so with a bool.
	got, _ := any(v).(bool)
	record.Probe(record.Event{Op: "after", Site: id, Value: got})
	return v
}

// Pass wraps a followed call whose result is used, as in
// Pass(Call(id), r.reserve(st)), so that Call runs just before it.
func Pass[T any](_ int, v T) T { return v }
