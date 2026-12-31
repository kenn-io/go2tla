package maps

import (
	"strconv"
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

func TestTheModelOfAMapStoresWhatGoStoresInMoreForms(t *testing.T) {
	scenariotest.Stores42(t, fresh, func(b *box) int { return b.out }, []scenariotest.StoreCase[*box]{
		{"a map of maps of its own type", (*box).mapOfItself, (*box).mapOfItselfControl},
		{"a store whose map the statement replaces", (*box).storeBeforeItsMap, (*box).storeBeforeItsMapControl},
		{"a store whose key the statement replaces", (*box).storeBeforeItsKey, (*box).storeBeforeItsKeyControl},
	})
}

// Go's specification gives this example: m := map[int]int{a: 1, a: 2} may
// keep either value, because "evaluation order between the two map
// assignments is not specified". The model does not pick one. The check
// ends without a verdict and says why.
func TestTwoEntriesOfALiteralWithOneKeyEndTheCheckUnfinished(t *testing.T) {
	scenariotest.UnfinishedBecause(t, scenariotest.WithContract(scenariotest.Actor(fresh, (*box).twoEntriesOneKey), scenariotest.Stored(t, 20)),
		"two entries of this map literal have one key", "more.go:63:7")
	// Control: with two keys the literal is read.
	scenariotest.WithContract(scenariotest.Actor(fresh, (*box).twoEntriesTwoKeys), scenariotest.Stored(t, 42)).Verify(t)
}

func freshShelf() *shelf {
	return &shelf{byKey: map[string]int{"a": 5}, kept: &slot{}}
}

// A map's entry is read after a call beside it, and its length where it is
// written among the calls, as gc reads them. Each function runs for real, and the model must store what
// Go stored, and only that. The value of an entry and whether the map holds
// the key are one read.
func TestAMapBesideACallIsReadAsGoReadsIt(t *testing.T) {
	for _, test := range []struct {
		name string
		run  func(*shelf)
	}{
		{"an entry beside a call that deletes it", (*shelf).readBesideADrop},
		{"the map, where the call in its index replaces it", (*shelf).indexThatReplacesTheMap},
		{"both values of a read, beside a delete", (*shelf).readBothBesideADrop},
		{"both values of a read, beside a store", (*shelf).readBothBesideAFill},
		{"the length, before a call that deletes", (*shelf).lenBesideADrop},
		{"the length, after a call that deletes", (*shelf).lenAfterADrop},
		{"the length, between a store and a delete", (*shelf).lenAmongCalls},
		{"the length, among the arguments", (*shelf).lenInArguments},
		{"the length, in a statement of its own", (*shelf).lenApart},
	} {
		t.Run(test.name, func(t *testing.T) {
			s := freshShelf()
			test.run(s)
			check := scenariotest.Actor(freshShelf, test.run)
			rule := func(name, op string) string {
				return scenariotest.Contract(t, name, "EXTENDS GoData, Integers\n"+name+" == GoDone(\"A\") => goHeap[goRoot][\"out\"] "+op+" "+strconv.Itoa(s.out)+"\n", "INVARIANT "+name)
			}
			scenariotest.WithContract(check, rule("AsGo", "=")).Verify(t)
			scenariotest.WithContract(check, rule("NotGo", "#")).ExpectViolation(t, "NotGo")
		})
	}
}

// A caller that puts a key into a map and takes it out again is back in
// the state it began in, so a loop of that has a few states and the search
// ends. A count of the entries a map ever had, kept in the state, made every
// turn a new state.
func TestAMapThatIsFilledAndEmptiedComesBackToItsState(t *testing.T) {
	contract := scenariotest.Contract(t, "Small",
		"EXTENDS GoData, Integers, FiniteSets\nSmall == Cardinality(DOMAIN goHeap[goHeap[goRoot][\"m\"]]) <= 1\n", "INVARIANT Small")
	check := func(run func(*ledger)) go2tla.Scenario[*ledger] {
		return go2tla.Scenario[*ledger]{
			Setup:  func() *ledger { return &ledger{m: map[string]int{}} },
			Actors: map[string]func(*ledger){"A": run, "B": run},
		}
	}
	scenariotest.WithContract(check((*ledger).churn), contract).Verify(t, go2tla.MaxStates(1000))
	// Control: a caller that counts its turns never comes back, and the
	// same limit stops the search.
	scenariotest.Unfinished(t, scenariotest.WithContract(check((*ledger).churnAndCount), contract), go2tla.MaxStates(1000))
}
