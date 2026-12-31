package engine_test

import (
	"strings"
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

// A contract that defines a name of the generated module is refused. Were one
// of the two used in place of the other, the check would not be of this model.
func TestAModelsContractCannotDefineAGeneratedName(t *testing.T) {
	scenariotest.Checker(t)
	const body = `EXTENDS Integers
VARIABLES loaded, loads
vars == <<loaded, loads>>
Init == loaded = FALSE /\ loads = 0
Load(self) == loads' = loads + 1 /\ UNCHANGED loaded
MarkLoaded(self) == loaded' = TRUE /\ UNCHANGED loads
AtMostOneLoad == loads <= 1
`
	model := loadModel("First")
	go2tla.Verify(t, model, contract(t, "Plain", body, "AtMostOneLoad"))
	for _, name := range []string{"GoInit", "GoNext", "GoActors", "Actor1Step1"} {
		err := go2tla.Check(t.Context(), model, contract(t, "Taken", body+name+" == TRUE\n", "AtMostOneLoad"))
		if err == nil || !strings.Contains(err.Error(), "Operator "+name+" already defined or declared") {
			t.Errorf("want the contract's %s refused, got %v", name, err)
		}
	}
}
