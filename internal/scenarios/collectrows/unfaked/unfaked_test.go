package unfaked

import (
	"fmt"
	"strings"
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenarios/collectrows/elsewhere"
	"go.kenn.io/go2tla/internal/scenariotest"
)

func shelved(setup func() *shelf, run func(*shelf), name string, rule func(*shelf) bool) modelcheck.Scenario[*shelf] {
	return modelcheck.Scenario[*shelf]{Setup: setup, Actors: map[string]func(*shelf){"A": run}, Rules: map[string]func(*shelf) bool{name: rule}}
}

func always(*shelf) bool { return true }

// collectors are the ways the shelf reads its rows.
var collectors = map[string]func(*shelf){"pgx.RowTo": (*shelf).list, "a function literal": (*shelf).listScanned, "pgx.ForEachRow": (*shelf).listEach}

// Rows that are nil stop the program where pgx defers their Close, also
// where no type of the package is the rows. Under a deferred recover the
// caller goes on, in Go and in the check. TestRowsOfAnotherPackage is the
// control: rows that are not nil stop no program.
func TestNilRowsOfAnotherPackage(t *testing.T) {
	for name, run := range collectors {
		scenariotest.GoPanic(t, empty(), run)
		stopped := scenariotest.Panic(t, shelved(empty, run, "Any", always), "")
		if !strings.Contains(stopped.Error(), "nil pointer dereference") {
			t.Errorf("%s: want Go's message, got: %v", name, stopped)
		}
	}
	scenariotest.AsGo(t, empty, map[string]func(*shelf){
		"pgx.CollectRows under a deferred recover": (*shelf).listGuarded,
		"pgx.ForEachRow under a deferred recover":  (*shelf).listEachGuarded,
	}, func(s *shelf) string {
		return fmt.Sprintf(`Box["recovered"] = %s /\ Box["count"] = %d`, scenariotest.Bool(s.recovered), s.count)
	})
}

// outside is what the check says of rows that are not nil where the package
// declares no rows type. The place of the call follows it.
const outside = " is given rows of a type outside the package, whose Next, Scan, Err and Close a scenario check does not run, so it cannot know what they give or change: declare the rows' type in the package the check reads, or make this call in a function of the package that an actor or Setup calls, and give that function a stub, at unfaked.go:"

// Rows that are not nil end the check in a package that declares no rows
// type: those a library gave, those of a pool's query, and those of a
// fake another package declares, whose methods count in a counter the shelf
// holds.
func TestRowsOfAnotherPackage(t *testing.T) {
	for _, check := range []modelcheck.Scenario[*shelf]{
		shelved(stocked, (*shelf).list, "Any", always),
		shelved(stocked, (*shelf).listScanned, "Any", always),
		shelved(stocked, (*shelf).listEach, "Any", always),
		shelved(counted, (*shelf).list, "Any", always),
		shelved(counted, (*shelf).listScanned, "Any", always),
		shelved(connected, (*shelf).query, "Any", always),
	} {
		scenariotest.UnfinishedBecause(t, check, "", outside)
	}
}

// The factory returns an interface, but the rows still write to our counter:
// Go makes two scans and one close, and the check ends. Independent rows
// count where no caller can look. The check does not run the code that makes
// them, so it cannot tell the two apart and ends there as well.
func TestRowsFromFactory(t *testing.T) {
	for _, run := range []func(*shelf){(*shelf).list, (*shelf).listScanned} {
		s := fromFactory()
		run(s)
		if s.counter.Scans != 2 || s.counter.Closed != 1 {
			t.Fatalf("Go made %d scans and %d closes", s.counter.Scans, s.counter.Closed)
		}
		for _, check := range []modelcheck.Scenario[*shelf]{
			shelved(fromFactory, run, "ZeroScans", func(s *shelf) bool { return s.counter.Scans == 0 }),
			shelved(independent, run, "Any", always),
		} {
			scenariotest.UnfinishedBecause(t, check, "", outside)
		}
	}
}

// Rows a function of another package makes may change what the caller can
// read, whatever the function is given: here each listing scans two rows,
// which count in a counter the shelf or the other package holds. The check
// does not see those counts, so it ends. A check that went on would hold
// for a rule that no row was scanned.
//
// The stop reads the rows and not the function given with them, so each way
// to make rows has one case, with pgx.RowTo. The other two forms of the
// function have one each, and so has pgx.ForEachRow.
func TestRowsAFunctionOfAnotherPackageMakes(t *testing.T) {
	for name, run := range map[string]func(*shelf){
		"given the counter, pgx.RowTo":            (*shelf).listMade,
		"given the counter, pgx.RowToStructByPos": (*shelf).listMadeStructs,
		"given the counter, a function literal":   (*shelf).listMadeScanned,
		"in a struct, pgx.RowTo":                  (*shelf).listField,
		"another interface, pgx.RowTo":            (*shelf).listCursor,
		"given the counter, pgx.ForEachRow":       (*shelf).listMadeEach,
		"a method, pgx.RowTo":                     (*shelf).listSource,
		"given an interface, pgx.RowTo":           (*shelf).listBoxed,
		"given nothing, pgx.RowTo":                (*shelf).listShared,
	} {
		t.Run(name, func(t *testing.T) {
			s, before := sourced(), elsewhere.Kept.Scans
			run(s)
			if scans := s.counter.Scans + elsewhere.Kept.Scans - before; scans != 2 || s.count != 2 {
				t.Fatalf("Go scans %d rows and collects %d", scans, s.count)
			}
			scenariotest.UnfinishedBecause(t, shelved(sourced, run, "NoScan", func(s *shelf) bool { return s.counter.Scans == 0 }), "", outside)
		})
	}
}
