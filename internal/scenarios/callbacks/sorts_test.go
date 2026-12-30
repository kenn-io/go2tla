package callbacks

import (
	"strings"
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

func sorting(run func(*queue)) modelcheck.Scenario[*queue] {
	return scenariotest.One(unsorted, run, "Sorted", func(q *queue) bool { return !q.done || q.ok })
}

// A sort runs its comparison, and leaves the slice in the order it gives.
func TestASortRunsItsComparison(t *testing.T) {
	for _, run := range []func(*queue){(*queue).byPriority, (*queue).byIndex, (*queue).plain} {
		q := unsorted()
		run(q)
		if !q.ok {
			t.Fatalf("Go does not sort")
		}
		sorting(run).Verify(t, "")
	}
	q := unsorted()
	q.reversed()
	if q.ok {
		t.Fatalf("Go sorts ascending")
	}
	sorting((*queue).reversed).ExpectViolation(t, "", "Sorted")
}

// A sort of strings keeps every element.
func TestASortOfStringsKeepsTheElements(t *testing.T) {
	q := unsorted()
	q.byName()
	if !q.ok {
		t.Fatalf("Go loses an element")
	}
	sorting((*queue).byName).Verify(t, "")
}

// Elements that compare equal keep their order.
func TestASortKeepsEqualElementsInOrder(t *testing.T) {
	q := unsorted()
	q.stable()
	if !q.ok {
		t.Fatalf("Go reorders equal elements")
	}
	sorting((*queue).stable).Verify(t, "")
}

// Strings sort by their bytes, as Go sorts them, so code that branches on
// the first takes the branch Go takes.
func TestASortOfStringsOrdersAsGo(t *testing.T) {
	for _, test := range []struct {
		name         string
		run, control func(*queue)
	}{
		{"slices.Sort and sort.Strings", (*queue).namesSorted, (*queue).namesSortedControl},
		{"by bytes", (*queue).wordsSorted, (*queue).wordsSortedControl},
		{"a comparison of strings", (*queue).tasksByName, (*queue).tasksByNameControl},
		{"strings.Compare as the comparison", (*queue).byLibrary, (*queue).namesSortedControl},
	} {
		t.Run(test.name, func(t *testing.T) {
			q, c := unsorted(), unsorted()
			test.run(q)
			test.control(c)
			if !q.ok || c.ok {
				t.Fatalf("Go gives %v and %v", q.ok, c.ok)
			}
			sorting(test.run).Verify(t, "")
			sorting(test.control).ExpectViolation(t, "", "Sorted")
		})
	}
}

// A sort the check cannot order is refused, rather than leave the order
// the elements had: floats, and a comparison of another package it does
// not follow.
func TestASortTheCheckCannotOrderIsRefused(t *testing.T) {
	for _, test := range []scenariotest.Refusal[*queue]{
		{(*queue).floatsSorted, "slices.Sort sorts scores, and the model holds a float only to tell it equal to another or not"},
		{(*queue).byIndexOf, "slices.SortFunc sorts q.names, with strings.Index, a comparison of another package the check does not follow"},
	} {
		scenariotest.Refused(t, sorting(test.Run), test.Want)
	}
	// A stub for strings.Compare runs in its place, so the sort no longer
	// orders by value; a comparison given as a stub is not followed.
	stubbed := sorting((*queue).byLibrary)
	stubbed.Stubs = map[string]any{"strings.Compare": func(a, b string) int { return strings.Compare(b, a) }}
	scenariotest.Refused(t, stubbed, "with strings.Compare, a comparison of another package the check does not follow")
}

func TestNamedComparisons(t *testing.T) {
	sorting((*queue).namedComparisons).Verify(t, "")
	sorting((*queue).namedComparisonsControl).ExpectViolation(t, "", "Sorted")
	sorting((*queue).writingComparison).ExpectViolation(t, "", "Sorted")
}
