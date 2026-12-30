// Package rows is a package of the module that runs the callbacks the
// callsany fixture gives it: during a call, after it, or on a goroutine.
package rows

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go.kenn.io/go2tla/internal/scenarios/callsany/rows/async"
)

// Store holds names, as a store holds rows.
type Store struct {
	names  []string
	kept   func(name string)
	later  func()
	other  *Async
	runner Runner
}

// Open makes a Store with two names.
func Open() *Store {
	return &Store{names: []string{"a", "b"}, other: &Async{}, runner: async.Runner{}}
}

// Each runs onRow on each name while it runs, through a helper, and gives
// how many there were.
func (s *Store) Each(onRow func(name string)) int {
	if onRow == nil {
		onRow = func(string) {}
	}
	return s.each(onRow)
}

func (s *Store) each(onRow func(name string)) int {
	for _, n := range s.names {
		onRow(n)
	}
	return len(s.names)
}

// Report runs onRow on each name with the error it is given.
func (s *Store) Report(err error, onRow func(name string, err error)) {
	for _, n := range s.names {
		onRow(n, err)
	}
}

// Outcome holds an error, as a result a caller passes on.
type Outcome struct{ Err error }

// ReportOutcome runs onRow on each name with the error the outcome holds.
func (s *Store) ReportOutcome(o Outcome, onRow func(name string, err error)) {
	for _, n := range s.names {
		onRow(n, o.Err)
	}
}

// ReportAll runs onRow on each name with the first error it is given.
func (s *Store) ReportAll(onRow func(name string, err error), errs ...error) {
	for _, n := range s.names {
		if len(errs) > 0 {
			onRow(n, errs[0])
		}
	}
}

// Keep keeps onRow, to run later.
func (s *Store) Keep(onRow func(name string)) { s.kept = onRow }

// Later runs onRow on a goroutine of its own.
func (s *Store) Later(onRow func(name string)) { go onRow("x") }

// Wrap keeps a literal that runs onRow later.
func (s *Store) Wrap(onRow func(name string)) { s.later = func() { onRow("x") } }

// Pass passes onRow to another object's method of the same name as one
// that runs it while it runs.
func (s *Store) Pass(onRow func(name string)) { s.other.each(onRow) }

// Async runs what it is given on a goroutine.
type Async struct{}

func (a *Async) each(onRow func(name string)) { go onRow("x") }

// Counter counts the runs of what it is given, in itself.
type Counter int

// Visit runs cb once for each count the counter holds.
func (n Counter) Visit(cb func()) {
	for range n {
		cb()
	}
}

// Each adds one to the counter and runs f.
func (c *Counter) Each(f func()) {
	*c++
	f()
}

// Runner runs what it is given, as its implementation decides.
type Runner interface{ Run(onRow func(name string)) }

// Sync runs what it is given while it runs.
type Sync struct{}

// Sweep runs onRow through an interface, whose method Run shares its name
// with Sync's, which runs it while it runs, while what the Store holds is
// async.Runner, which does not.
func (s *Store) Sweep(onRow func(name string)) { s.runner.Run(onRow) }

// Run runs onRow while it runs.
func (Sync) Run(onRow func(name string)) { onRow("x") }

// Manager keeps a clock, which it reads when it likes.
type Manager struct{ now func() time.Time }

// NewManager makes a Manager that keeps now.
func NewManager(now func() time.Time) *Manager {
	if now == nil {
		now = time.Now
	}
	return &Manager{now: now}
}

// Keeper keeps a clock, with no default where it is given nil.
type Keeper struct{ now func() time.Time }

// NewKeeper makes a Keeper that keeps now as it is.
func NewKeeper(now func() time.Time) *Keeper { return &Keeper{now: now} }

// fallback is a clock no code sets.
var fallback func() time.Time

// Loose keeps a clock, with a default that may itself be nil.
type Loose struct{ now func() time.Time }

// NewLoose makes a Loose that keeps now, or fallback where now is nil.
func NewLoose(now func() time.Time) *Loose {
	if now == nil {
		now = fallback
	}
	return &Loose{now: now}
}

// Holder keeps whatever it is given.
type Holder struct{ now any }

// NewHolder keeps now, or time.Now where now is nil, which a nil func
// given as an any is not.
func NewHolder(now any) *Holder {
	if now == nil {
		now = time.Now
	}
	return &Holder{now: now}
}

// Clocked uses a clock it is given, or time.Now where it is nil.
type Clocked struct{ at time.Time }

// Use reads the time from now.
func (c Clocked) Use(now func() time.Time) time.Time {
	if now == nil {
		now = time.Now
	}
	return c.at
}

// Map runs f on each name while it runs, and gives what f gave for each,
// or the first error, as pgx.CollectRows does for rows.
func (s *Store) Map(f func(name string) (int, error)) ([]int, error) {
	var out []int
	for _, n := range s.names {
		v, err := f(n)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

// Missing is an error that names a row the store did not find.
type Missing struct{ Name string }

func (m *Missing) Error() string { return "missing " + m.Name }

// Failed gives an error of two branches, each a *Missing.
func Failed() error { return errors.Join(&Missing{Name: "a"}, &Missing{Name: "b"}) }

// AllMatch reports whether match holds for every branch of err. It
// walks the tree of errors by passing match on to itself.
func AllMatch(err error, match func(error) bool) bool {
	group, joined := err.(interface{ Unwrap() []error })
	if !joined {
		return match(err)
	}
	for _, child := range group.Unwrap() {
		if !AllMatch(child, match) {
			return false
		}
	}
	return true
}

// keptMatch is what EveryKept keeps.
var keptMatch func(error) bool

// EveryKept walks err as AllMatch does, and keeps match to run later.
func EveryKept(err error, match func(error) bool) bool {
	keptMatch = match
	group, joined := err.(interface{ Unwrap() []error })
	if !joined {
		return match(err)
	}
	for _, child := range group.Unwrap() {
		if !EveryKept(child, match) {
			return false
		}
	}
	return true
}

// Visit runs f with ctx while it runs.
func Visit(ctx context.Context, f func(context.Context)) { f(ctx) }

// ReportReturned runs f on err while it runs, and formats what f gives
// back.
func ReportReturned(err error, f func(error) error) string { return fmt.Sprint(f(err)) }
