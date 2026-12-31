package values

import (
	"errors"
	"strings"
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

// A step that stopped itself outside any loop names no loop, though the
// function has one that had already ended. Only a search the limit on
// states stopped lists every loop, because it may be going around any.
func TestAStepThatStoppedOutsideALoopNamesNoLoop(t *testing.T) {
	stopped := scenariotest.Unfinished(t, scenariotest.WithContract(scenariotest.Actor(fresh, (*box).overflowAfterALoop), scenariotest.Stored(t, 42)))
	if !strings.Contains(stopped.Reason, "objects.go:14:2") || len(stopped.Loops) != 0 {
		t.Errorf("want the stop at objects.go:14:2 and no loop, got loops %v and: %s", stopped.Loops, stopped.Reason)
	}
}

// GoObjects gives the objects of a type by the type's name. An alias is
// another name of the type, so an object made through it is one of them. A
// rule over the objects of a type would pass on any object it left out.
func TestGoObjectsHoldsEveryObjectOfTheType(t *testing.T) {
	// No node holds a value but 0, which both functions break.
	allZero := func(name string) string {
		return scenariotest.Contract(t, "Zero",
			"EXTENDS GoData\nAllZero == \\A n \\in GoObjects(\""+name+"\") : goHeap[n][\"value\"] = 0\n", "INVARIANT AllZero")
	}
	for name, run := range map[string]func(*box){"made as a node": (*box).makesANode, "made through an alias": (*box).makesThroughAnAlias} {
		t.Run(name, func(t *testing.T) {
			scenariotest.WithContract(scenariotest.Actor(fresh, run), allZero("node")).ExpectViolation(t, "AllZero")
			scenariotest.WithContract(scenariotest.Actor(fresh, run), allZero("nodeAlias")).ExpectViolation(t, "AllZero")
		})
	}
	// An alias of a type of another package, which also goes by its own
	// name.
	for _, name := range []string{"pointAlias", "image.Point"} {
		scenariotest.WithContract(scenariotest.Actor(fresh, (*box).makesAPointOfAnotherPackage), scenariotest.Contract(t, "Zero",
			"EXTENDS GoData\nAllZero == \\A n \\in GoObjects(\""+name+"\") : goHeap[n][\"X\"] = 0\n", "INVARIANT AllZero")).ExpectViolation(t, "AllZero")
	}
	// Control: a function that makes no node breaks nothing, and a type
	// with no objects has the empty set.
	scenariotest.WithContract(scenariotest.Actor(fresh, (*box).ifElse), allZero("node")).Verify(t)
	scenariotest.WithContract(scenariotest.Actor(fresh, (*box).makesANode), scenariotest.Contract(t, "None",
		"EXTENDS GoData\nNone == GoObjects(\"box\") = {goRoot}\n", "INVARIANT None")).Verify(t)
}

// A name no type has is an error. As the empty set it would let a rule over
// the objects of a misspelled type pass with nothing to test.
func TestGoObjectsOfANameNoTypeHasIsAnError(t *testing.T) {
	typo := scenariotest.Contract(t, "Typo",
		"EXTENDS GoData\nNever == \\A n \\in GoObjects(\"nod\") : FALSE\n", "INVARIANT Never")
	err := scenariotest.WithContract(scenariotest.Actor(fresh, (*box).makesANode), typo).Check(t.Context())
	if errors.Is(err, go2tla.ErrNoChecker) {
		scenariotest.WithContract(scenariotest.Actor(fresh, (*box).makesANode), typo).Verify(t)
	}
	for _, want := range []string{"asks for the objects of a type that is not there", `"nod"`, "box, node, nodeAlias, "} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want an error that says %q, got: %v", want, err)
		}
	}
	// Control: with the type's name the rule is tested, and fails.
	scenariotest.WithContract(scenariotest.Actor(fresh, (*box).makesANode), scenariotest.Contract(t, "Typo",
		"EXTENDS GoData\nNever == \\A n \\in GoObjects(\"node\") : FALSE\n", "INVARIANT Never")).ExpectViolation(t, "Never")
}

// Setup is read like a caller, and what stops it stops the check before
// any caller runs. A check must not go on from a Setup it did not follow
// to its end.
func TestASetupThatStopsEndsTheCheck(t *testing.T) {
	check := func(setup func() *box) go2tla.Scenario[*box] {
		return scenariotest.Actor(setup, (*box).ifElse)
	}
	failure := scenariotest.Panic(t, scenariotest.WithContract(check(setupThatPanics), scenariotest.Stored(t, 42)))
	// The stop names its statement, not the read in it.
	if got := failure.State["fatal error"]; !strings.HasSuffix(got, "nil pointer dereference at objects.go:32:2") || len(failure.Steps) != 1 {
		t.Errorf("want Setup stopped at objects.go:32:2 in the first state, got %v", failure)
	}
	for name, test := range map[string]struct {
		setup func() *box
		want  string
	}{
		"a Setup that never ends":             {setupThatNeverEnds, "Setup ran 1,000 instructions in one step without reaching a synchronization point inside the loop at objects.go:39:2"},
		"a Setup that makes too many objects": {setupThatMakesTooMany, "this place made 16 objects, the most one caller may make at one place, at objects.go:49:10"},
	} {
		t.Run(name, func(t *testing.T) {
			scenariotest.UnfinishedBecause(t, scenariotest.WithContract(check(test.setup), scenariotest.Stored(t, 42)), test.want)
		})
	}
	// Control: the same caller after a Setup that ends.
	scenariotest.WithContract(check(fresh), scenariotest.Stored(t, 42)).Verify(t)

	// A Setup that did not end left no object for a rule to read, so no
	// rule is tested in that state and the result is the stop. A rule that
	// reads the object with nothing in front of it could not be evaluated
	// there, and the check ended with the checker's error about that.
	bare := scenariotest.Contract(t, "Bare", "EXTENDS GoData\nUnset == goHeap[goRoot][\"out\"] = 0\n", "INVARIANT Unset")
	if failure := scenariotest.Panic(t, scenariotest.WithContract(check(setupThatPanics), bare)); failure.Broke != "" {
		t.Errorf("want no rule tested where Setup stopped, got %v", failure)
	}
	scenariotest.Unfinished(t, scenariotest.WithContract(check(setupThatNeverEnds), bare))
	// A rule over steps or over time that reads the object is not reached
	// there either: the result is the stop.
	for name, rule := range map[string]string{
		"over steps": "[][goHeap'[goRoot][\"out\"] >= goHeap[goRoot][\"out\"]]_goData",
		"eventually": "<>(goHeap[goRoot][\"out\"] = 42)",
		"always":     "[](goHeap[goRoot][\"out\"] >= 0)",
	} {
		timed := scenariotest.Contract(t, "Timed", "EXTENDS GoData, Integers\nTimed == "+rule+"\n", "PROPERTY Timed")
		if failure := scenariotest.Panic(t, scenariotest.WithContract(check(setupThatPanics), timed)); failure.Broke != "" {
			t.Errorf("a rule %s: want no rule tested where Setup stopped, got %v", name, failure)
		}
	}
	// Control: after a Setup that ends the rule is tested, and the caller
	// breaks it.
	scenariotest.WithContract(check(fresh), bare).ExpectViolation(t, "Unset")
}

// A value read only to be dropped is read, and a nil pointer stops the
// program there.
func TestAValueThatIsDroppedIsStillRead(t *testing.T) {
	want := scenariotest.GoPanic(t, fresh(), (*box).discardedNilRead) + " at objects.go:58:2"
	failure := scenariotest.Panic(t, scenariotest.WithContract(scenariotest.Actor(fresh, (*box).discardedNilRead), scenariotest.Stored(t, 42)))
	if got := failure.State["fatal error"]; got != want {
		t.Errorf("fatal error %q, want %q", got, want)
	}
}

// An object is named by its type, and GoObjects finds objects by that name.
// A struct type with no name has only a spelling: two types can share one,
// and one type can be spelled two ways. So the check makes a value of such
// a type, under an alias or written out, at a place no type is named by,
// and an alias of one is not a name GoObjects takes. A rule over its
// objects cannot pass on none.
func TestAStructTypeWithNoNameIsNotATypeName(t *testing.T) {
	for name, run := range map[string]func(*box){"through an alias": (*box).makesThroughAnAliasOfNoName, "written out": (*box).spelledOut} {
		t.Run(name, func(t *testing.T) {
			if got := scenariotest.Run(t, fresh, run).out; got != 42 {
				t.Fatalf("Go stores %d, and the fixture is written to store 42", got)
			}
			scenariotest.WithContract(scenariotest.Actor(fresh, run), scenariotest.Stored(t, 42)).Verify(t)
			scenariotest.WithContract(scenariotest.Actor(fresh, run), scenariotest.Stored(t, 41)).ExpectViolation(t, "Stored")
		})
	}
	asked := scenariotest.Contract(t, "Asked",
		"EXTENDS GoData\nNone == \\A p \\in GoObjects(\"pairAlias\") : FALSE\n", "INVARIANT None")
	err := scenariotest.WithContract(scenariotest.Actor(fresh, (*box).makesANode), asked).Check(t.Context())
	if errors.Is(err, go2tla.ErrNoChecker) {
		scenariotest.WithContract(scenariotest.Actor(fresh, (*box).makesANode), asked).Verify(t)
	}
	if err == nil || !strings.Contains(err.Error(), "asks for the objects of a type that is not there") {
		t.Errorf("want the alias refused as a name, got: %v", err)
	}
}

// Two allocations a line directive gives one position are refused. Two on
// one line are told apart by their columns, as the slices fixtures show.
func TestTwoAllocationsAtOnePositionAreRefused(t *testing.T) {
	_, err := scenariotest.Actor(fresh, (*box).onePositionForTwo).Generate("Rule")
	if err == nil || !strings.Contains(err.Error(), "remove the line directive at") {
		t.Errorf("want the function with line directives refused, got: %v", err)
	}
	// Reach the allocation check through a caller with an ordinary position.
	_, err = scenariotest.Actor(fresh, func(b *box) { b.onePositionForTwo() }).Generate("Rule")
	if err == nil || !strings.Contains(err.Error(), "gives this allocation the position of another") {
		t.Errorf("want the second allocation refused, got: %v", err)
	}
	// Control: the same function without the directives is read.
	if _, err := scenariotest.Actor(fresh, (*box).twoObjectsControl).Generate("Rule"); err != nil {
		t.Errorf("want a check read, got: %v", err)
	}
}
