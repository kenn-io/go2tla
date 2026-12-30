package callbacks

import (
	"testing"

	"go.kenn.io/go2tla/internal/scenariotest"
)

// A sort of a slice that starts past its array's first element sorts only
// that slice, and leaves the element before it where it was.
func TestASortOfATailLeavesThePrefix(t *testing.T) {
	sorted := func(x *tail) bool { return !x.done || x.ok }
	if x := fresher(); func() bool { x.sortTail(); return !x.ok }() {
		t.Fatal("Go does not sort the tail alone")
	}
	scenariotest.Verify(t, fresher, (*tail).sortTail, "TailSorted", sorted)
	scenariotest.Breaks(t, fresher, (*tail).sortAll, "TailSorted", sorted)
}

// A search of a slice that starts past its array's first element reads
// only that slice.
func TestASearchOfATailReadsOnlyTheTail(t *testing.T) {
	missing := func(x *tail) bool { return !x.done || !x.ok }
	scenariotest.Verify(t, fresher, (*tail).searchTail, "Missing", missing)
	scenariotest.Breaks(t, fresher, (*tail).searchAll, "Missing", missing)
}
