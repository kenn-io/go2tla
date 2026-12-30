package oncecalls

import (
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

func neverBegun(s *store) bool       { return s.begun == 0 }
func functionNeverRan(s *store) bool { return s.ran == 0 }
func storeNotDone(s *store) bool     { return !modelcheck.Done("a") || !s.done }

var begins = map[string]struct {
	method string
	run    func(*store)
}{
	"BeginFunc":   {"Begin", (*store).begin},
	"BeginTxFunc": {"BeginTx", (*store).beginTx},
}

// Go runs the Begin of the database before the function. The model does not.
func TestADatabaseWhoseBeginWritesStops(t *testing.T) {
	for name, form := range begins {
		t.Run(name, func(t *testing.T) {
			if s := scenariotest.Run(t, countingStore, form.run); s.begun != 1 {
				t.Fatalf("Go begins %d transactions", s.begun)
			}
			scenariotest.UnfinishedBecause(t, scenariotest.One(countingStore, form.run, "NeverBegun", neverBegun), "",
				"s.db holds a value of type countingDB. pgx."+name+" may run countingDB."+form.method+", which ")
		})
	}
}

// A database whose methods, and those of its transactions, only read is read.
func TestADatabaseWhoseMethodsOnlyReadReads(t *testing.T) {
	for name, form := range begins {
		for state, setup := range map[string]func() *store{"closed": closedStore, "open": openStore} {
			t.Run(name+"/"+state, func(t *testing.T) {
				scenariotest.Verify(t, setup, form.run, "NeverBegun", neverBegun)
				scenariotest.Breaks(t, setup, form.run, "NeverRan", functionNeverRan)
				scenariotest.Breaks(t, setup, form.run, "NotDone", storeNotDone)
			})
		}
	}
}
