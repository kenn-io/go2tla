package callresults

import (
	"context"
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

func on(run func(*fence), stubs map[string]any, name string, rule func(*fence) bool) modelcheck.Scenario[*fence] {
	return modelcheck.Scenario[*fence]{Setup: fresh, Actors: map[string]func(*fence){"a": run}, Rules: map[string]func(*fence) bool{name: rule}, Stubs: stubs}
}

func handed(f *fence) bool  { return !f.done || f.state == handedToRecovery && !f.lost }
func lost(f *fence) bool    { return !f.done || f.state == notHandedOff && f.lost }
func ordered(f *fence) bool { return !f.done || f.order == 12 }
func five(f *fence) bool    { return !f.done || f.n == 5 }
func six(f *fence) bool     { return !f.done || f.n == 6 }
func four(f *fence) bool    { return !f.done || f.n == 4 }
func failed(f *fence) bool  { return !f.done || f.failed }
func parsed(f *fence) bool  { return !f.done || !f.failed }
func anyEnd(*fence) bool    { return true }

// goLeaves runs a fixture in Go and gives what it left, which the model is
// held to.
func goLeaves(run func(*fence)) fence {
	f := fresh()
	run(f)
	return *f
}

// A call given the several results of another call gets each result as the
// parameter in its place, in a return and in an assignment.
func TestACallTakesAnotherCallsResults(t *testing.T) {
	if got := goLeaves((*fence).returned); got.state != handedToRecovery || got.lost {
		t.Fatalf("Go leaves %+v", got)
	}
	if got := goLeaves((*fence).assigned); got.state != notHandedOff || !got.lost {
		t.Fatalf("Go leaves %+v", got)
	}
	on((*fence).returned, nil, "Handed", handed).Verify(t, "")
	on((*fence).assigned, nil, "Handed", handed).ExpectViolation(t, "", "Handed")
	on((*fence).assigned, nil, "Lost", lost).Verify(t, "")
	on((*fence).returned, nil, "Lost", lost).ExpectViolation(t, "", "Lost")
}

// The call that gives the results runs before the one that takes them, a
// method here, and two results of one type keep their places.
func TestTheResultsAreReadInOrder(t *testing.T) {
	if a, b := goLeaves((*fence).inOrder), goLeaves((*fence).outOfOrder); a.order != 12 || b.order != 21 {
		t.Fatalf("Go leaves the orders %d and %d", a.order, b.order)
	}
	if a, b := goLeaves((*fence).subtracted), goLeaves((*fence).swapped); a.n != 5 || b.n != -5 {
		t.Fatalf("Go leaves %d and %d", a.n, b.n)
	}
	on((*fence).inOrder, nil, "Ordered", ordered).Verify(t, "")
	on((*fence).outOfOrder, nil, "Ordered", ordered).ExpectViolation(t, "", "Ordered")
	on((*fence).subtracted, nil, "Five", five).Verify(t, "")
	on((*fence).swapped, nil, "Five", five).ExpectViolation(t, "", "Five")
}

// A result goes into its parameter's type as an argument does: a nil
// pointer given to an error parameter is an error that is not nil.
func TestAResultIsPutInItsParametersInterface(t *testing.T) {
	if a, b := goLeaves((*fence).typedNil), goLeaves((*fence).plainNil); !a.failed || b.failed {
		t.Fatalf("Go leaves failed %v and %v", a.failed, b.failed)
	}
	on((*fence).typedNil, nil, "Failed", failed).Verify(t, "")
	on((*fence).plainNil, nil, "Failed", failed).ExpectViolation(t, "", "Failed")
}

// A function among the results is one the parameter that takes it can hold.
func TestAFunctionAmongTheResultsIsFollowed(t *testing.T) {
	if a, b := goLeaves((*fence).doubled), goLeaves((*fence).tripled); a.n != 6 || b.n != 9 {
		t.Fatalf("Go leaves %d and %d", a.n, b.n)
	}
	on((*fence).doubled, nil, "Six", six).Verify(t, "")
	on((*fence).tripled, nil, "Six", six).ExpectViolation(t, "", "Six")
}

// swappedHandOff stands in for recoveryHandOff, and reads both of the
// results it is given: a fence handed over with no error comes back as
// not handed over and lost, and any other as handed over.
func swappedHandOff(handed bool, err error) (handOff, error) {
	if handed && err == nil {
		return notHandedOff, errLost
	}
	return handedToRecovery, nil
}

// A stub takes the results as the call it stands in for does, a function
// of the package or of another one, and a stub gives the results another
// call takes.
func TestAStubTakesAndGivesTheResults(t *testing.T) {
	if got := goLeaves((*fence).repeated); got.n != 4 {
		t.Fatalf("Go leaves %d", got.n)
	}
	outer := map[string]any{"recoveryHandOff": swappedHandOff}
	on((*fence).returned, outer, "Lost", lost).Verify(t, "")
	on((*fence).assigned, outer, "Lost", lost).ExpectViolation(t, "", "Lost")
	fails := map[string]any{"hand": func(context.Context, *fence, work) (bool, error) { return false, errLost }}
	hands := map[string]any{"hand": func(context.Context, *fence, work) (bool, error) { return true, nil }}
	on((*fence).returned, fails, "Lost", lost).Verify(t, "")
	on((*fence).returned, hands, "Lost", lost).ExpectViolation(t, "", "Lost")
	on((*fence).repeated, map[string]any{"strings.Repeat": repeat}, "Four", four).Verify(t, "")
	on((*fence).repeated, map[string]any{"strings.Repeat": func(s string, _ int) string { return s }}, "Four", four).ExpectViolation(t, "", "Four")
}

// A call of another package gives the results the check makes up for it:
// here an error that is nil in one run and not in another. With a stub it
// gives the stub's.
func TestAnotherPackagesCallGivesTheResults(t *testing.T) {
	if got := goLeaves((*fence).parsed); got.failed {
		t.Fatal("Go leaves failed")
	}
	on((*fence).parsed, nil, "Parsed", parsed).ExpectViolation(t, "", "Parsed")
	on((*fence).parsed, nil, "Failed", failed).ExpectViolation(t, "", "Failed")
	on((*fence).parsed, map[string]any{"strconv.Atoi": func(string) (int, error) { return 7, nil }}, "Parsed", parsed).Verify(t, "")
}

// repeat stands in for strings.Repeat for the counts the fixture gives it.
func repeat(s string, n int) string {
	if n == 2 {
		return s + s
	}
	return s
}

// What is given the results and not read yet is refused: a stub where a
// function is among them, a function of another package with no stub, a
// deferred call, and a method called through its type. The fixtures of
// package refused hold a call through a value and a go statement.
func TestWhatIsNotReadYetIsRefused(t *testing.T) {
	for _, test := range []struct {
		run   func(*fence)
		stubs map[string]any
		want  string
	}{
		{(*fence).doubled, map[string]any{"run": func(n int, step func(int) int) int { return step(n) }}, "the stub for run is given a function among the results of twice, which a scenario check does not follow into a stub yet: give the results names first, and pass those"},
		{(*fence).repeated, nil, `strings.Repeat is outside the package the check reads, and is given textAndCount(), which the check cannot read`},
		{(*fence).repeated, nil, `add a stub for it, "strings.Repeat", to the scenario's Stubs`},
		{(*fence).deferred, nil, "a scenario check does not read a deferred call given the results of another call yet: give the results names before the defer statement, and pass those"},
		{(*fence).throughType, nil, "(*fence).settle calls a method through its type on the results of another call, which a scenario check does not read yet: give them names first"},
	} {
		scenariotest.Refused(t, on(test.run, test.stubs, "Any", anyEnd), test.want)
	}
}
