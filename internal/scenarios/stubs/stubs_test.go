package stubs

import (
	"testing"
	"time"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

func nine(b *box) bool  { return !modelcheck.Done("a") || b.out == 9 }
func five(b *box) bool  { return !modelcheck.Done("a") || b.out == 5 }
func okay(b *box) bool  { return !modelcheck.Done("a") || b.ok }
func notOk(b *box) bool { return !modelcheck.Done("a") || !b.ok }
func built(b *box) bool { return !modelcheck.Done("a") || b.text == "leader a/3 true 4%42" }
func other(b *box) bool { return !modelcheck.Done("a") || b.text == "leader a/3 true 4%43" }

func one(run func(*box), stubs map[string]any, name string, rule func(*box) bool) modelcheck.Scenario[*box] {
	return modelcheck.Scenario[*box]{Setup: fresh, Actors: map[string]func(*box){"a": run}, Rules: map[string]func(*box) bool{name: rule}, Stubs: stubs}
}

// highest stands in for rand.Intn: it gives the highest value there is.
func highest(n int) int { return n - 1 }

// A stub stands in for a function of another package, and for a method of
// an interface no type of the package implements. The check reads it as
// it reads the package's code.
func TestAStubStandsInForACall(t *testing.T) {
	one((*box).roll, map[string]any{"rand.Intn": highest}, "Nine", nine).Verify(t, "")
	one((*box).roll, map[string]any{"rand.Intn": func(n int) int { return 0 }}, "Nine", nine).ExpectViolation(t, "", "Nine")
	clock := map[string]any{"Clock.Now": func(c Clock) int { return 5 }}
	one((*box).tick, clock, "Five", five).Verify(t, "")
	one((*box).tick, map[string]any{"Clock.Now": func(c Clock) int { return 6 }}, "Five", five).ExpectViolation(t, "", "Five")
}

// With no stub, a call of another package follows the outside call policy:
// rand.Intn may give any integer, so the rule that held with the stub can
// fail. A method of an interface that holds nothing stops the program, as
// in Go.
func TestACallWithNoStubFollowsThePolicy(t *testing.T) {
	one((*box).roll, nil, "Nine", nine).ExpectViolation(t, "", "Nine")
	scenariotest.PanicWithPrefix(t, one((*box).tick, nil, "Five", five), "",
		"panic: runtime error: invalid memory address or nil pointer dereference")
}

// A stub of the wrong shape is refused with the shape it needs.
func TestAStubIsShapedAsItsCall(t *testing.T) {
	for _, test := range []struct {
		run   func(*box)
		stubs map[string]any
		want  string
	}{
		{(*box).roll, map[string]any{"rand.Intn": func() int { return 1 }}, "the stub for rand.Intn must take (int) and return what rand.Intn returns"},
		{(*box).tick, map[string]any{"Clock.Now": func() int { return 1 }}, "the stub for Clock.Now must take (Clock)"},
	} {
		scenariotest.Refused(t, one(test.run, test.stubs, "Any", func(b *box) bool { return true }), test.want)
	}
}

// errors.New, fmt.Sprintf and strconv.Itoa need no stub. Each error is an
// object of its own, and its Error gives back its text.
func TestTheStandardLibraryCallsTheCheckReads(t *testing.T) {
	b := fresh()
	b.failures()
	b.texts()
	if !b.ok || b.text != "leader a/3 true 4%42" {
		t.Fatalf("Go gives %v and %q, and the fixtures are written for true and leader a/3 true 4%%42", b.ok, b.text)
	}
	one((*box).failures, nil, "Okay", okay).Verify(t, "")
	one((*box).failures, nil, "NotOk", notOk).ExpectViolation(t, "", "NotOk")
	one((*box).texts, nil, "Built", built).Verify(t, "")
	one((*box).texts, nil, "Other", other).ExpectViolation(t, "", "Other")
	scenariotest.Refused(t, one((*box).hex, nil, "Any", func(b *box) bool { return true }),
		"%x on a value of type string is not read")
}

func calledX(b *box) bool     { return !modelcheck.Done("a") || b.text == "label x" }
func calledMarch(b *box) bool { return !modelcheck.Done("a") || b.text == "March" }

// A stub for an interface's method runs where the interface holds a type
// of another package. Where it holds a type of the package, that type's
// method runs, and the stub does not.
func TestAStubStandsInForATypeOfAnotherPackage(t *testing.T) {
	if (&box{namer: time.March}).namer.String() != "March" {
		t.Fatal("time.March is written as March in Go, and the fixture is written for it")
	}
	month := map[string]any{"Namer.String": func(n Namer) string { return "March" }}
	scenario := func(setup func() *box, stubs map[string]any, name string, rule func(*box) bool) modelcheck.Scenario[*box] {
		return modelcheck.Scenario[*box]{Setup: setup, Actors: map[string]func(*box){"a": (*box).named}, Rules: map[string]func(*box) bool{name: rule}, Stubs: stubs}
	}
	scenario(monthly, month, "March", calledMarch).Verify(t, "")
	scenario(labelled, month, "X", calledX).Verify(t, "")
	scenario(labelled, month, "March", calledMarch).ExpectViolation(t, "", "March")
	// With no stub, the check does not know the text of a month.
	scenariotest.UnfinishedBecause(t, scenario(monthly, nil, "March", calledMarch), "", "reads Namer.String at stubs.go")
}

// asGo stands in for describe and gives what Go gives; bare drops the
// group.
func asGo(group string, err error) string { return "campaign " + group + ": " + err.Error() }
func bare(group string, err error) string { return err.Error() }

func described(b *box) bool { return !modelcheck.Done("a") || b.text == "campaign jobs: taken" }

// A call of another package with a variable number of arguments has no
// stub. With none, the policy gives any text; wrapped in a function of the
// package, a stub stands in for it.
func TestAStubStandsInForAFunctionOfThePackage(t *testing.T) {
	b := fresh()
	b.wrapped()
	if b.text != "campaign jobs: taken" {
		t.Fatalf("Go gives %q, and the fixture is written for campaign jobs: taken", b.text)
	}
	one((*box).wrapped, nil, "Described", described).ExpectViolation(t, "", "Described")
	one((*box).wrapped, map[string]any{"describe": asGo}, "Described", described).Verify(t, "")
	one((*box).wrapped, map[string]any{"describe": bare}, "Described", described).ExpectViolation(t, "", "Described")
}

// fakeRand has a method that could stand in for rand.Intn, but a stub is
// a function.
type fakeRand struct{ n int }

func (f fakeRand) Intn(n int) int { return n - 1 }

func readOne(g gauge) int { return 1 }

// What a stub cannot stand in for is refused: a call Go formats with a
// method of the value, a call with a variable number of arguments, and a
// method given as a stub.
func TestWhatAStubCannotStandInForIsRefused(t *testing.T) {
	for _, test := range []struct {
		run   func(*box)
		stubs map[string]any
		want  string
	}{
		{(*box).leveled, nil, "level(2) is a level, whose Format method fmt calls and the check does not run: convert it first, as string(x) or int(x)"},
		{(*box).counted, map[string]any{"count": func(xs []any) int { return 1 }}, "count takes a variable number of arguments, which a stub cannot stand in for"},
		{(*box).roll, map[string]any{"rand.Intn": fakeRand.Intn}, "the stub for rand.Intn is a method, and a stub is a function"},
	} {
		scenariotest.Refused(t, one(test.run, test.stubs, "Any", func(b *box) bool { return true }), test.want)
	}
}

// A stub for a method gets what Go passes the method: a method with a
// value receiver called through a nil pointer stops the program before
// the stub runs, as Go stops before the method does.
func TestAStubGetsTheReceiverGoPasses(t *testing.T) {
	scenariotest.GoPanic(t, fresh(), (*box).nilRead)
	scenariotest.Panic(t, one((*box).nilRead, map[string]any{"gauge.read": readOne}, "Any", func(b *box) bool { return true }), "")
}

func isX3(b *box) bool { return !modelcheck.Done("a") || b.text == "x-3" }
func isX4(b *box) bool { return !modelcheck.Done("a") || b.text == "x-4" }

// A named type with no methods prints as what it is made of.
func TestSprintfReadsANamedTypeWithNoMethods(t *testing.T) {
	b := fresh()
	b.ids()
	if b.text != "x-3" {
		t.Fatalf("Go gives %q, and the fixture is written for x-3", b.text)
	}
	one((*box).ids, nil, "X3", isX3).Verify(t, "")
	one((*box).ids, nil, "X4", isX4).ExpectViolation(t, "", "X4")
}

// A type whose only method is one fmt does not call prints as what it is.
func TestATypeWithAMethodFmtDoesNotCallPrints(t *testing.T) {
	b := fresh()
	b.counters()
	if b.text != "1" {
		t.Fatalf("Go gives %q", b.text)
	}
	one((*box).counters, nil, "One", func(b *box) bool { return !modelcheck.Done("a") || b.text == "1" }).Verify(t, "")
	one((*box).counters, nil, "Two", func(b *box) bool { return !modelcheck.Done("a") || b.text == "2" }).ExpectViolation(t, "", "Two")
}
