package commits

import (
	"testing"

	"go.kenn.io/go2tla/internal/scenariotest"
)

func neverCommitted(s *store) bool { return s.committed == 0 }
func neverRan(s *store) bool       { return s.ran == 0 }

func TestATransactionWhoseCommitWritesStops(t *testing.T) {
	for name, run := range map[string]func(*store){"held": (*store).held, "named": (*store).named} {
		if s := scenariotest.Run(t, fresh, run); s.committed != 1 {
			t.Fatalf("%s: Go commits %d transactions", name, s.committed)
		}
	}
	const gives = "; its Begin gives a pgx.Tx, which may hold a countingTx, and countingTx.Commit stores into *t.committed"
	scenariotest.UnfinishedBecause(t, scenariotest.One(fresh, (*store).held, "NeverCommitted", neverCommitted), "",
		"s.db holds a value of type fakeDB"+gives)
	scenariotest.Refused(t, scenariotest.One(fresh, (*store).named, "NeverCommitted", neverCommitted),
		"is given totalDB{}, a totalDB"+gives)
}

// A connection of pgx begins a transaction of pgx, whatever types the package
// declares.
func TestATransactionOfPgxReads(t *testing.T) {
	scenariotest.Verify(t, fresh, (*store).library, "NeverCommitted", neverCommitted)
	scenariotest.Breaks(t, fresh, (*store).library, "NeverRan", neverRan)
}
