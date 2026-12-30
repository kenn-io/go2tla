package collect

import (
	"testing"

	"go.kenn.io/go2tla/internal/scenariotest"
)

func isOK(r *registry) bool    { return !r.done || r.ok }
func notOK(r *registry) bool   { return !r.done || !r.ok }
func notDone(r *registry) bool { return !r.done }
func two(r *registry) bool     { return !r.done || r.n == 2 }

// goGives runs a fixture in Go and requires the answer the model is held to.
func goGives(t *testing.T, run func(*registry), ok bool) {
	t.Helper()
	r := fresh()
	run(r)
	if r.ok != ok {
		t.Fatalf("Go gives ok %v", r.ok)
	}
}

// slices.Sorted of the keys or the values of a map gives them sorted,
// where the check orders them. Each check has a control that fails: the
// actor finishes, and finishes with the answer Go gives.
func TestSortedGivesTheEntriesInOrder(t *testing.T) {
	for _, run := range []func(*registry){(*registry).sortedPorts, (*registry).values, (*registry).byFunc, (*registry).empty, (*registry).many} {
		goGives(t, run, true)
		scenariotest.Verify(t, fresh, run, "OK", isOK)
		scenariotest.Breaks(t, fresh, run, "NotOK", notOK)
		scenariotest.Breaks(t, fresh, run, "NotDone", notDone)
	}
}

// The slice has room Go does not fix, so two appends to it may share one
// array, as Go's may.
func TestASortedSliceHasOpenCapacity(t *testing.T) {
	scenariotest.Breaks(t, fresh, (*registry).appendTwice, "OK", isOK)
	scenariotest.Breaks(t, fresh, (*registry).appendTwice, "NotOK", notOK)
}

// slices.Collect gives the entries in any order, as Go does. So does
// Sorted of strings, which the check does not order. Each order is
// reached.
func TestCollectGivesAnyOrder(t *testing.T) {
	scenariotest.Verify(t, fresh, (*registry).collected, "Two", two)
	scenariotest.Breaks(t, fresh, (*registry).collected, "NotDone", notDone)
	// Each rule fails only where its key comes first, so each violation
	// shows that key reached first.
	notTLSFirst := func(r *registry) bool { return !r.done || r.n != 443 }
	notWebFirst := func(r *registry) bool { return !r.done || r.n != 8080 }
	scenariotest.Breaks(t, fresh, (*registry).firstPort, "NotTLSFirst", notTLSFirst)
	scenariotest.Breaks(t, fresh, (*registry).firstPort, "NotWebFirst", notWebFirst)
	notTLS := func(r *registry) bool { return !r.done || r.n != 1 }
	notWeb := func(r *registry) bool { return !r.done || r.n != 2 }
	// Sorted orders strings as Go does, so "tls" comes first.
	scenariotest.Breaks(t, fresh, (*registry).firstName, "NotTLS", notTLS)
	scenariotest.Verify(t, fresh, (*registry).firstName, "NotWeb", notWeb)
	scenariotest.Verify(t, fresh, (*registry).sortedNames, "Two", two)
}

// An iterator kept in a variable is refused.
func TestAnIteratorInAVariableIsRefused(t *testing.T) {
	scenariotest.Refused(t, scenariotest.One(fresh, (*registry).twoSteps, "OK", isOK),
		"slices.Collect is outside the package the check reads, and is given keys, which the check cannot read (a scenario check does not read generic types)")
}

// Sorted and SortedFunc refuse what the check cannot order, as a sort
// does, rather than give the entries in any order.
func TestASortedTheCheckCannotOrderIsRefused(t *testing.T) {
	scenariotest.Refusals(t, fresh, "OK", isOK, []scenariotest.Refusal[*registry]{
		{(*registry).sortedScores, "slices.Sorted sorts a value of map[string]float64{…}, and the model holds a float only to tell it equal to another or not"},
		{(*registry).sortedByIndex, "slices.SortedFunc sorts a key of r.names, with strings.Index, a comparison of another package the check does not follow"},
	})
}
