package callbacks

import (
	"testing"

	"go.kenn.io/go2tla/internal/scenariotest"
)

func isOK(g *group) bool    { return !g.done || g.ok }
func atOne(g *group) bool   { return !g.done || g.n == 1 }
func atTwo(g *group) bool   { return !g.done || g.n == 2 }
func three(g *group) bool   { return !g.done || g.n == 3 }
func missing(g *group) bool { return !g.done || g.n == -1 && !g.ok }

// goGives runs a fixture in Go and requires the answer the model is held to.
func goGives(t *testing.T, run func(*group), ok bool, n int) {
	t.Helper()
	g := fresh()
	run(g)
	if g.ok != ok || g.n != n {
		t.Fatalf("Go gives ok %v, n %d", g.ok, g.n)
	}
}

// slices.ContainsFunc runs the function on the elements until it returns
// true. A function that finds none makes it false.
func TestContainsFuncRunsTheFunction(t *testing.T) {
	goGives(t, (*group).hasAdmin, true, 0)
	goGives(t, (*group).hasNamed, false, 0)
	goGives(t, (*group).byName, true, 0)
	scenariotest.Verify(t, fresh, (*group).hasAdmin, "Found", isOK)
	scenariotest.Breaks(t, fresh, (*group).hasNamed, "Found", isOK)
	scenariotest.Verify(t, fresh, (*group).byName, "Found", isOK)
	// On the right of &&, it runs only where the left is true.
	goGives(t, (*group).guarded, true, 3)
	goGives(t, (*group).skipped, false, 0)
	ranThree := func(g *group) bool { return !g.done || g.ok && g.n == 3 }
	ranNone := func(g *group) bool { return !g.done || !g.ok && g.n == 0 }
	scenariotest.Verify(t, fresh, (*group).guarded, "RanThree", ranThree)
	scenariotest.Breaks(t, fresh, (*group).guarded, "RanNone", ranNone)
	scenariotest.Verify(t, fresh, (*group).skipped, "RanNone", ranNone)
	scenariotest.Breaks(t, fresh, (*group).skipped, "RanThree", ranThree)
}

// slices.IndexFunc gives the index of the first element the function
// returns true for, or -1, and runs it on no element after that one.
func TestIndexFuncRunsTheFunction(t *testing.T) {
	goGives(t, (*group).firstOver, false, 1)
	goGives(t, (*group).noneOver, false, -1)
	goGives(t, (*group).countRuns, false, 2)
	goGives(t, (*group).byMethod, false, 1)
	goGives(t, (*group).emptySearch, false, -1)
	scenariotest.Verify(t, fresh, (*group).firstOver, "AtOne", atOne)
	scenariotest.Breaks(t, fresh, (*group).firstOver, "AtTwo", atTwo)
	scenariotest.Verify(t, fresh, (*group).noneOver, "Missing", missing)
	scenariotest.Breaks(t, fresh, (*group).noneOver, "AtOne", atOne)
	scenariotest.Verify(t, fresh, (*group).countRuns, "TwoRuns", atTwo)
	scenariotest.Breaks(t, fresh, (*group).countRuns, "ThreeRuns", three)
	scenariotest.Verify(t, fresh, (*group).byMethod, "AtOne", atOne)
	scenariotest.Verify(t, fresh, (*group).emptySearch, "Missing", missing)
	// The search reads the slice once, and each element when its turn
	// comes.
	goGives(t, (*group).changeAhead, false, 2)
	goGives(t, (*group).replaced, false, 2)
	scenariotest.Verify(t, fresh, (*group).changeAhead, "AtTwo", atTwo)
	scenariotest.Breaks(t, fresh, (*group).changeAhead, "Missing", missing)
	scenariotest.Verify(t, fresh, (*group).replaced, "AtTwo", atTwo)
	scenariotest.Breaks(t, fresh, (*group).replaced, "Missing", missing)
}

// A function of another package given to the search is refused, with the
// fix.
func TestAFunctionOfAnotherPackageIsRefused(t *testing.T) {
	scenariotest.Refused(t, scenariotest.One(fresh, (*group).byLibrary, "Found", isOK),
		"slices.ContainsFunc is given unicode.IsUpper, and the check runs a function given to slices.ContainsFunc only where it is a function literal or a function of the package with no stub: wrap it in a function literal, or add a stub for it")
}
