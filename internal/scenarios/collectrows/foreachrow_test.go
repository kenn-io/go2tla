package collectrows

import (
	"fmt"
	"strings"
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

func reads(setup func() *ledger, run func(*ledger), name string, rule func(*ledger) bool, stubs map[string]any) modelcheck.Scenario[*ledger] {
	return modelcheck.Scenario[*ledger]{Setup: setup, Actors: map[string]func(*ledger){"A": run}, Stubs: stubs, Rules: map[string]func(*ledger) bool{name: rule}}
}

func anyLedger(*ledger) bool { return true }

func left(l *ledger) string {
	return fmt.Sprintf(`Box["trace"] = %q /\ Box["count"] = %d /\ Box["failed"] = %s /\ Box["last"] = %q /\ Box["scanned"] = %q`,
		l.trace, l.count, scenariotest.Bool(l.failed), l.last, l.scanned)
}

// pgx.ForEachRow makes the calls on a fake's rows that Go makes, in Go's
// order, and runs its function between them: the caller finds what the
// function wrote and the variables as the last Scan left them. Each case
// runs real pgx over the fake and holds the model to that end.
func TestForEachRowAgreesWithGo(t *testing.T) {
	for name, test := range map[string]struct {
		setup func() *ledger
		// trace is what real pgx does, written here so a pgx release
		// that changes it fails the test and not the model alone.
		trace string
	}{
		"no rows":               {func() *ledger { return &ledger{columns: 1} }, "NETC"},
		"two rows":              {twoRows, "NSfNSfNETC"},
		"the second scan fails": {func() *ledger { return &ledger{rows: 2, columns: 1, failing: 2} }, "NSfNSC"},
		"the function fails on the second row": {func() *ledger {
			return &ledger{rows: 2, columns: 1, refusing: 2}
		}, "NSfNSfC"},
		"the rows end with an error": {func() *ledger {
			return &ledger{rows: 2, columns: 1, broken: true}
		}, "NSfNSfNEC"},
	} {
		t.Run(name, func(t *testing.T) {
			l := test.setup()
			l.each()
			if l.trace != test.trace {
				t.Fatalf("pgx makes the calls %s, and the test is written for %s", l.trace, test.trace)
			}
			scenariotest.AsGo(t, test.setup, map[string]func(*ledger){
				"a function literal":           (*ledger).each,
				"a function literal, twice":    (*ledger).eachTwice,
				"a method, and a field's cell": (*ledger).eachNoted,
			}, left)
		})
	}
}

// A call that succeeds gives the rows' tag, and a later one that fails gives
// an empty one, also where one call in a loop gives both. The control is the
// rule that the later one keeps the tag of the first.
func TestTheTagForEachRowGives(t *testing.T) {
	l := tagged()
	l.eachTagged()
	if l.tags != "T0" || l.trace != "NSfNSfNETCNSC" {
		t.Fatalf("Go gives the tags %s after the calls %s", l.tags, l.trace)
	}
	reads(tagged, (*ledger).eachTagged, "ThenEmpty", func(l *ledger) bool {
		return !modelcheck.Done("A") || l.untagged || l.tags == "T0"
	}, nil).Verify(t, "")
	reads(tagged, (*ledger).eachTagged, "ThenKept", func(l *ledger) bool {
		return !modelcheck.Done("A") || l.untagged || l.tags == "TT"
	}, nil).ExpectViolation(t, "", "ThenKept")
}

// What the function writes in the caller is shared as any write is: two
// refreshes that each hold one lock for the whole listing leave the plans
// of one, and two that take it for each row can leave more. The function
// takes that lock itself.
func TestAForEachRowFunctionWritesWhatTheCallerShares(t *testing.T) {
	refreshes := func(run func(*board)) modelcheck.Scenario[*board] {
		return modelcheck.Scenario[*board]{
			Setup:  emptyBoard,
			Actors: map[string]func(*board){"First": run, "Second": run},
			Rules: map[string]func(*board) bool{"TwoPlans": func(b *board) bool {
				return !modelcheck.Done("First") || !modelcheck.Done("Second") || b.plans == 2
			}},
		}
	}
	refreshes((*board).refresh).Verify(t, "")
	refreshes((*board).refreshByRow).ExpectViolation(t, "", "TwoPlans")
}

// Rows that are nil stop the program where pgx defers their Close, and
// under a deferred recover the caller goes on.
// TestForEachRowAgreesWithGo is the control, on rows that are not nil.
func TestForEachRowOfNilRows(t *testing.T) {
	scenariotest.GoPanic(t, twoRows(), (*ledger).eachNil)
	scenariotest.PanicContaining(t, reads(twoRows, (*ledger).eachNil, "Any", anyLedger, nil), "",
		"nil pointer dereference")
	scenariotest.AsGo(t, twoRows, map[string]func(*ledger){"under a deferred recover": (*ledger).eachNilGuarded}, func(l *ledger) string {
		return fmt.Sprintf(`Box["recovered"] = %s /\ Box["count"] = %d`, scenariotest.Bool(l.recovered), l.count)
	})
}

// A panic in the function stops the program, as in Go. Where a deferred
// recover could stop it, Go closes the rows on the way out, which the model
// does not follow: the check ends.
func TestAPanicInAForEachRowFunction(t *testing.T) {
	scenariotest.GoPanic(t, twoRows(), (*ledger).eachTorn)
	scenariotest.PanicContaining(t, reads(twoRows, (*ledger).eachTorn, "Any", anyLedger, nil), "",
		"index out of range [0] with length 0")
	l := twoRows()
	l.eachTornGuarded()
	if !l.recovered || l.trace != "NSC" {
		t.Fatalf("Go recovers %v after the calls %s", l.recovered, l.trace)
	}
	scenariotest.UnfinishedBecause(t, reads(twoRows, (*ledger).eachTornGuarded, "Any", anyLedger, nil), "",
		"a panic here leaves pgx.ForEachRow, which closes its rows as it returns")
}

func refuses(*ledger) error { return errScan }

func silent(*ledger) {}

// A function the check cannot run is refused: one of another package, and
// one of the package that has a stub. The check runs an actor itself, so a
// stub for an actor that makes the call changes nothing. What the refusal
// says to do is read: a stub for a function the actor calls runs, and the
// rule fails on the error it gives.
func TestAForEachRowFunctionTheCheckDoesNotRun(t *testing.T) {
	notFailed := func(l *ledger) bool { return !l.failed }
	for _, test := range []struct {
		run   func(*ledger)
		stubs map[string]any
		given string
	}{
		{(*ledger).eachElsewhere, nil, "elsewhere.Note"},
		{(*ledger).eachElsewhereItself, map[string]any{"ledger.eachElsewhereItself": silent}, "elsewhere.Note"},
		{(*ledger).eachNoted, map[string]any{"ledger.note": refuses}, "l.note"},
	} {
		check := reads(twoRows, test.run, "NoError", notFailed, test.stubs)
		want := "a scenario check runs a function literal or a function of the package with no stub on each row, and this is " + test.given + ": make this call in a function of the package that an actor or Setup calls, and give that function a stub"
		if _, err := check.Generate("X"); err == nil || !strings.HasSuffix(err.Error(), want) {
			t.Errorf("want %q, got: %v", want, err)
		}
	}
	reads(twoRows, (*ledger).eachElsewhere, "NoError", notFailed, map[string]any{"ledger.readElsewhere": refuses}).ExpectViolation(t, "", "NoError")
}
