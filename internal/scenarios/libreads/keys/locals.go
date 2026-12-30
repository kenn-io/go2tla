package keys

import (
	"slices"
	"time"
)

// Wiper clears the first name it is given.
type Wiper struct{ Count int }

func (Wiper) add(names []string) int {
	names[0] = ""
	return 0
}

// Wiped passes the outcome on to a function whose parameter policy, a
// Wiper, a block of it hides with a Policy of its own.
func Wiped(o Outcome) int { return wiped(o, Wiper{}) }

func wiped(o Outcome, policy Wiper) int {
	if len(o.Names) == 0 {
		policy := Policy{}
		return policy.add(nil)
	}
	return policy.add(o.Names)
}

// Moment holds a pointer to a time.
type Moment struct{ At *time.Time }

// When gives back the pointer to the time the moment holds.
func (m *Moment) When() *time.Time { return m.At }

// Rewind passes the moment on to a function that writes the time through
// what When gives back.
func Rewind(m *Moment) { rewind(m) }

func rewind(m *Moment) { *m.When() = time.Time{} }

// Fault is an error of the module that records whether it was handled.
type Fault struct{ Handled bool }

func (f *Fault) Error() string { return "fault" }

// HandleAll passes the errors on to a function that marks the first
// handled through a clone of them, which holds the same errors.
func HandleAll(errs []error) { handleAll(errs) }

func handleAll(errs []error) {
	c := slices.Clone(errs)
	c[0].(*Fault).Handled = true
}

// Entry holds an error by value.
type Entry struct{ Err error }

// HandleEntries passes the entries on to a function that marks the first
// handled through a clone of them, whose elements hold the same errors.
func HandleEntries(es []Entry) { handleEntries(es) }

func handleEntries(es []Entry) {
	c := slices.Clone(es)
	c[0].Err.(*Fault).Handled = true
}

// guard is a Wiper the package holds and keeps to itself. Neither guarded
// nor Guarded is inlined, so the type checker's view of the package may
// not have it.
var guard = Wiper{}

// Guarded passes the outcome on to a function that hides guard with a
// Policy in one block, and calls the package's guard outside it.
//
//go:noinline
func Guarded(o Outcome) int { return guarded(o) }

//go:noinline
func guarded(o Outcome) int {
	if len(o.Names) > 5 {
		guard := Policy{}
		return guard.add(nil)
	}
	return guard.add(o.Names)
}
