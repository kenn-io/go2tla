package modelcheck

import (
	"fmt"
	"testing"
)

// The checker prints identifiers as a record and other names as quoted
// strings. A suffix must never match inside a longer name, in either order.
func checkCounters(t testing.TB, id, name string, pc, other int) {
	t.Helper()
	check := func(pcs, actor string, want int) {
		t.Helper()
		if got, ok := counter(pcs, actor); ok != (want >= 0) || ok && got != want {
			t.Errorf("counter(%q, %q) = %d, %t, want %d (-1 means absent)", pcs, actor, got, ok, want)
		}
	}
	record := fmt.Sprintf("[%s |-> %d, Opener |-> %d]", id, pc, other)
	check(record, id, pc)
	check(record, "Opener", other)
	check(record, id[1:], -1)

	long := `A"` + name
	quoted := fmt.Sprintf("(%q :> %d @@ %q :> %d)", long, pc, name, other)
	check(quoted, long, pc)
	check(quoted, name, other)
	check(fmt.Sprintf("(%q :> %d @@ %q :> %d)", name, other, long, pc), name, other)
	check(fmt.Sprintf("%q :> %d", long, pc), name, -1)
}

func TestCounterReadsACallersNameAsTheCheckerWritesIt(t *testing.T) {
	checkCounters(t, "Waiter", `B"C`, 2, 7)
	checkCounters(t, "Waiter", `A"B\C`, 3, 0)
	checkCounters(t, "Waiter", "the waiter", 3, 0)
}
