package scenariotest

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"go.kenn.io/go2tla"
)

// One builds a scenario for actor "a" and a rule written in Go.
func One[T any](setup func() T, run func(T), name string, rule func(T) bool) go2tla.Scenario[T] {
	return go2tla.Scenario[T]{
		Setup:  setup,
		Actors: map[string]func(T){"a": run},
		Rules:  map[string]func(T) bool{name: rule},
	}
}

// Pair builds a scenario with the same actor as "a" and "b".
func Pair[T any](setup func() T, run func(T), name string, rule func(T) bool) go2tla.Scenario[T] {
	check := One(setup, run, name, rule)
	check.Actors["b"] = run
	return check
}

// Verify requires the actor to keep the named rule.
func Verify[T any](t *testing.T, setup func() T, run func(T), name string, rule func(T) bool) {
	t.Helper()
	One(setup, run, name, rule).Verify(t)
}

// Breaks requires a counterexample to the named rule, each of whose steps can
// name the lines that made its changes.
func Breaks[T any](t *testing.T, setup func() T, run func(T), name string, rule func(T) bool) {
	t.Helper()
	Followed(t, One(setup, run, name, rule).ExpectViolation(t, name))
}

// Followed requires that each step of a counterexample names who took it and
// where, and that the checker could take it again. One it cannot names no line
// for what it changed.
func Followed(t testing.TB, v *go2tla.Violation) {
	t.Helper()
	for _, step := range v.Steps {
		// A name of the model stands alone. Who took a step is followed by where.
		name, _, _ := strings.Cut(step, "\n")
		if !strings.Contains(name, " ") {
			t.Errorf("a step has the name it has in the model: %s", step)
		}
	}
	if text := v.Error(); strings.Contains(text, "\n      (the check could not follow ") {
		t.Error(text)
	}
}

// Printed requires a counterexample as ExpectViolation does, and gives it with
// the Go lines of its steps, as somebody who prints it reads them.
func Printed(t testing.TB, check interface {
	Check(context.Context, ...go2tla.Option) error
}, name string) *go2tla.Violation {
	t.Helper()
	err := check.Check(t.Context())
	if errors.Is(err, go2tla.ErrNoChecker) && os.Getenv("CI") == "" && os.Getenv("GO2TLA_REQUIRE_EVERYSTATE") == "" {
		t.Skip(err)
	}
	v, ok := errors.AsType[*go2tla.Violation](err)
	if !ok || v.Name != name || v.Status == "panic" {
		t.Fatalf("want a violation of %q, got: %v", name, err)
	}
	return v
}

type RuleCase[T any] = struct {
	Run, Control func(T)
	Rule, InGo   func(T) bool
}

// RulesAsGo checks the rule against both actors separately. InGo checks
// their actual results without calling go2tla.Done outside a model.
func RulesAsGo[T any](t *testing.T, setup func() T, rule string, rows map[string]RuleCase[T]) {
	t.Helper()
	for name, test := range rows {
		t.Run(name, func(t *testing.T) {
			b, c := setup(), setup()
			test.Run(b)
			test.Control(c)
			if !test.InGo(b) || test.InGo(c) {
				t.Fatalf("Go ends the fixture with %+v and the control with %+v, and the rule is written otherwise", b, c)
			}
			Verify(t, setup, test.Run, rule, test.Rule)
			Breaks(t, setup, test.Control, rule, test.Rule)
		})
	}
}

type Refusal[T any] = struct {
	Run  func(T)
	Want string
}

// Refused requires generation itself to reject the scenario for the given reason.
func Refused(t *testing.T, check interface{ Generate(string) (string, error) }, want string) {
	t.Helper()
	if _, err := check.Generate("X"); err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("want %q, got: %v", want, err)
	}
}

// Refusals checks a table of actors with the same setup and rule.
func Refusals[T any](t *testing.T, setup func() T, name string, rule func(T) bool, rows []Refusal[T]) {
	t.Helper()
	for _, test := range rows {
		Refused(t, One(setup, test.Run, name, rule), test.Want)
	}
}

type ResultCase[T any, V comparable] = struct {
	Name         string
	Run          func(T)
	Want         V
	Holds, Fails func(T) bool
}

// Results checks the actor's real output, then asks the checker to prove
// the corresponding Go rule and disprove a competing rule for that actor.
func Results[T any, V comparable](t *testing.T, setup func() T, result func(T) V, holds, fails string, cases []ResultCase[T, V]) {
	t.Helper()
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			if got := result(Run(t, setup, c.Run)); got != c.Want {
				t.Fatalf("Go gives %#v, want %#v", got, c.Want)
			}
			Verify(t, setup, c.Run, holds, c.Holds)
			Breaks(t, setup, c.Run, fails, c.Fails)
		})
	}
}
