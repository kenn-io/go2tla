package samestates

import (
	"testing"

	"go.kenn.io/go2tla/internal/scenariotest"
)

// Either caller can be the last to store. So a rule that says it is always the
// same one is broken, whichever the search meets first.
func TestBothOrdersOfTwoStoresAreFound(t *testing.T) {
	check := scenariotest.TwoActors(fresh, (*table).small, (*table).large)
	contract := func(name, rule string) string {
		return scenariotest.Contract(t, name, "EXTENDS GoData, Integers\nLast == goHeap[goRoot][\"sizes\"][1]\n"+
			name+" == GoDone(\"First\") /\\ GoDone(\"Second\") => "+rule+"\n", "INVARIANT "+name)
	}
	scenariotest.WithContract(check, contract("SmallIsLast", "Last = 23")).ExpectViolation(t, "SmallIsLast")
	scenariotest.WithContract(check, contract("LargeIsLast", "Last = 40")).ExpectViolation(t, "LargeIsLast")
	scenariotest.WithContract(check, contract("OneOfThem", `Last \in {23, 40}`)).Verify(t)
}
