package cborfill

import (
	"strings"
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

func counted(s *store) bool {
	return !modelcheck.Done("a") || !modelcheck.Done("b") || s.n == 2
}

// A mode's Unmarshal fills an any declared nil just before the call, as
// json.Unmarshal does: the any is nil or holds a value of another package,
// so the code around it is read. The Marshal of what it holds reads it.
func TestADecModeFillsANilAny(t *testing.T) {
	scenariotest.Pair(fresh, (*store).check, "Counted", counted).Verify(t, "")
	scenariotest.Pair(fresh, (*store).checkRelocked, "Counted", counted).ExpectViolation(t, "", "Counted")
	// Marshal gives any bytes, so the check may pass or fail.
	passed := func(s *store) bool { return !s.done || s.ok }
	scenariotest.Pair(fresh, (*store).check, "Passed", passed).ExpectViolation(t, "", "Passed")
	// The any stays nil or holds a value of another package.
	empty := func(s *store) bool { return !s.done || !s.held }
	scenariotest.Pair(fresh, (*store).decode, "Empty", empty).ExpectViolation(t, "", "Empty")
	held := func(s *store) bool { return !s.done || s.held }
	scenariotest.Pair(fresh, (*store).decode, "Held", held).ExpectViolation(t, "", "Held")
}

// An any that already holds a pointer is refused: the decoder writes
// through it.
func TestADecModeIntoAHeldAnyIsRefused(t *testing.T) {
	scenariotest.Refused(t, scenariotest.Pair(fresh, (*store).decodeShared, "Any", func(s *store) bool { return s.n >= 0 }),
		"which cbor.DecMode.Unmarshal writes into, and the check cannot follow what it writes into a any")
}

// A mode's Unmarshal fills a map declared nil just before the call, given
// by address or through an any a helper of the package is given, as in
// readColumns. The map stays nil or holds one made-up entry, so the code
// around it is read.
func TestADecModeFillsANilMap(t *testing.T) {
	scenariotest.Pair(fresh, (*store).peek, "Counted", counted).Verify(t, "")
	scenariotest.Pair(fresh, (*store).peekRelocked, "Counted", counted).ExpectViolation(t, "", "Counted")
	empty := func(s *store) bool { return !s.done || s.keys == 0 }
	filled := func(s *store) bool { return !s.done || s.keys == 1 }
	for _, run := range []func(*store){(*store).peek, (*store).direct} {
		scenariotest.Pair(fresh, run, "Empty", empty).ExpectViolation(t, "", "Empty")
		scenariotest.Pair(fresh, run, "Filled", filled).ExpectViolation(t, "", "Filled")
	}
	// The entry of a map[uint64]any holds a value of another package,
	// never nil.
	valued := func(s *store) bool { return !s.done || s.keys == 0 || s.held }
	scenariotest.Pair(fresh, (*store).entries, "Valued", valued).Verify(t, "")
	unheld := func(s *store) bool { return !s.done || !s.held }
	scenariotest.Pair(fresh, (*store).entries, "Unheld", unheld).ExpectViolation(t, "", "Unheld")
}

// A map that holds an entry already ends the check where the decoder runs:
// Go adds the entries it decodes to the map, which other code may hold.
func TestADecModeIntoAMapThatHoldsEntriesEnds(t *testing.T) {
	stopped := scenariotest.Unfinished(t, scenariotest.Pair(fresh, (*store).merge, "Any", func(s *store) bool { return s.keys >= 0 }), "")
	want := "adds entries to the map[uint64]any that dst points to, which is not nil"
	if !strings.Contains(stopped.Error(), want) {
		t.Errorf("want %q, got: %v", want, stopped)
	}
}

// A map that is not nil, given by address, is refused: the decoder adds to
// it, and other code may hold it.
func TestADecModeIntoAMapThatIsNotNilIsRefused(t *testing.T) {
	scenariotest.Refused(t, scenariotest.Pair(fresh, (*store).existing, "Any", func(s *store) bool { return s.keys >= 0 }),
		"the check cannot follow what it writes into a map[string][]byte")
}
