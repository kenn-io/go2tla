package collectrows

import (
	"fmt"
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

// The calls pgx.CollectRows makes on a fake's rows are the calls Go makes,
// in Go's order: a fake may count or take a lock in any of its methods, so
// the same result reached by other calls is another program. Each case
// runs real pgx over the fake, which writes down every call, and holds the
// model to that trace. pgx.RowToStructByPos asks RawValues once for a row
// it scans, and twice for a row with more values than the struct has
// fields: once to compare and once more for its error's text.
func TestTheCallsMadeOnTheRowsAreGos(t *testing.T) {
	for name, test := range map[string]struct {
		setup func() *ledger
		run   func(*ledger)
		// trace is what real pgx does, written here so a pgx release
		// that changes it fails the test and not the model alone.
		trace string
	}{
		"two values into a struct of one field": {func() *ledger { return &ledger{rows: 2, columns: 2} }, (*ledger).intoOneField, "NRRC"},
		"one value into a struct of two fields": {func() *ledger { return &ledger{rows: 2, columns: 1} }, (*ledger).intoTwoFields, "NRSC"},
		"a row of a struct fails to scan":       {func() *ledger { return &ledger{rows: 2, columns: 1, failing: 2} }, (*ledger).intoOneField, "NRSNRSC"},
		"two values into one string":            {func() *ledger { return &ledger{rows: 2, columns: 2} }, (*ledger).intoOneValue, "NSC"},
		"no rows, into a struct":                {func() *ledger { return &ledger{columns: 1} }, (*ledger).intoOneField, "NEC"},
		"no rows, into a string":                {func() *ledger { return &ledger{columns: 1} }, (*ledger).intoOneValue, "NEC"},
		"the rows end with an error, a struct":  {func() *ledger { return &ledger{rows: 2, columns: 1, broken: true} }, (*ledger).intoOneField, "NRSNRSNEC"},
		"the rows end with an error, a string":  {func() *ledger { return &ledger{rows: 2, columns: 1, broken: true} }, (*ledger).intoOneValue, "NSNSNEC"},
		"two rows of a struct of one field":     {func() *ledger { return &ledger{rows: 2, columns: 1} }, (*ledger).intoOneField, "NRSNRSNEC"},
		"two rows of a struct of two fields":    {func() *ledger { return &ledger{rows: 2, columns: 2} }, (*ledger).intoTwoFields, "NRSNRSNEC"},
		"two rows of a string":                  {func() *ledger { return &ledger{rows: 2, columns: 1} }, (*ledger).intoOneValue, "NSNSNEC"},
	} {
		t.Run(name, func(t *testing.T) {
			l := test.setup()
			test.run(l)
			if l.trace != test.trace {
				t.Fatalf("pgx makes the calls %s on the rows, and the test is written for %s", l.trace, test.trace)
			}
			scenariotest.AsGo(t, test.setup, map[string]func(*ledger){"pgx": test.run}, func(l *ledger) string {
				return fmt.Sprintf(`Box["trace"] = %q /\ Box["count"] = %d /\ Box["failed"] = %s`, l.trace, l.count, scenariotest.Bool(l.failed))
			})
		})
	}
}

func twoRows() *ledger { return &ledger{rows: 2, columns: 1} }

// What the rows are decides how they are read, and not where the caller
// found them: rows of the package behind an interface of its own, or in a
// field of another package's struct, are run as any others are.
func TestRowsOfThePackageAreReadWhereverTheyAreHeld(t *testing.T) {
	scenariotest.AsGo(t, twoRows, map[string]func(*ledger){
		"an interface that embeds pgx.Rows": (*ledger).fromCursor,
		"a field":                           (*ledger).fromField,
	}, func(l *ledger) string {
		return fmt.Sprintf(`Box["trace"] = %q /\ Box["count"] = %d /\ Box["failed"] = %s`, l.trace, l.count, scenariotest.Bool(l.failed))
	})
}

// A type of the package that embeds rows of another package has the methods
// of those rows, which the check does not run. The check ends at the first
// of them, where Go scans two rows.
func TestRowsThatBorrowTheirMethods(t *testing.T) {
	l := twoRows()
	l.fromBorrowed()
	if l.scans != 2 {
		t.Fatalf("Go scans %d rows", l.scans)
	}
	noScan := modelcheck.Scenario[*ledger]{Setup: twoRows, Actors: map[string]func(*ledger){"A": (*ledger).fromBorrowed}, Rules: map[string]func(*ledger) bool{"NoScan": func(l *ledger) bool { return l.scans == 0 }}}
	scenariotest.UnfinishedBecause(t, noScan, "", "whose Next is outside the package the check reads")
}
