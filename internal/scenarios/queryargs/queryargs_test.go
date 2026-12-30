package queryargs

import (
	"strings"
	"testing"
	"uuid"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

func ends(s *store) bool     { return !modelcheck.Done("a") || s.done }
func succeeds(s *store) bool { return !s.failed }

// A query reads where each any it is given holds an identifier, a string,
// a number or nil: as a function of the package gives one, as a parameter
// the callers fill holds them, and as a method of the package returns
// them, with one more appended or not, and as a literal or an index written
// in the call gives them. The query may fail, which only a call the check
// reads can.
func TestAQueryGivenValuesInAnAnyReads(t *testing.T) {
	for name, run := range map[string]func(*store){
		"enqueue":    (*store).enqueue,
		"writeLabel": (*store).writeLabel,
		"remains":    (*store).remains,
		"clean":      (*store).clean,
		"literal":    (*store).cleanLiteral,
		"index":      (*store).cleanIndexed,
	} {
		t.Run(name, func(t *testing.T) {
			s := scenariotest.One(fresh, run, "Ends", ends)
			if name == "enqueue" {
				s.Verify(t, "")
				s.FollowLibrarySource = true
				// The same query takes a sampled new ID and identifiers
				// derived from Nil. Bind Nil to retain the query control.
				if err := s.Check(t.Context(), ""); err == nil || !strings.Contains(err.Error(), "cannot combine") {
					t.Fatalf("want mixed query refusal, got %v", err)
				}
				s.Stubs = map[string]any{"uuid.Nil": func() uuid.UUID { return uuid.UUID{} }}
			}
			s.Verify(t, "")
			s.Rules = map[string]func(*store) bool{"Succeeds": succeeds}
			s.ExpectViolation(t, "", "Succeeds")
		})
	}
}

// A method of an interface a library declares runs the method of the type
// of the package that stands behind it, on what the query is given, spread
// or one by one.
func TestAQueryThroughALibrarysInterfaceReads(t *testing.T) {
	s := fresh()
	s.record()
	if s.given != 5 {
		t.Fatalf("Go gives the queries %d arguments", s.given)
	}
	scenariotest.Verify(t, fresh, (*store).record, "Five", func(s *store) bool { return !s.done || s.given == 5 })
	scenariotest.Breaks(t, fresh, (*store).record, "Two", func(s *store) bool { return !s.done || s.given == 2 })
}

// A query given a type of the package whose methods do not only read ends
// the check where the call runs, whichever way the value came.
func TestAQueryGivenATypeThatWritesStops(t *testing.T) {
	for _, test := range []struct {
		run  func(*store)
		want string
	}{
		{(*store).writeCounted, "parts[1] holds a value of type counted. sql.DB.ExecContext may run counted.String, which stores into printed at queryargs.go:"},
		{(*store).enqueueError, "s.heldValue() holds a value of type *soldOutError. sql.DB.ExecContext may run soldOutError.Error, which calls Error on an interface, which may hold anything at queryargs.go:"},
	} {
		scenariotest.UnfinishedBecause(t, scenariotest.One(fresh, test.run, "Ends", ends), "", test.want)
	}
}
