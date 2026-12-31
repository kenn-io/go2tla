package fieldcells

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

// A contract reads a field that lives in a cell with GoField, and a field
// of a struct field's cell through GoCell, as Go leaves them; the same
// field read from its object's record stops the checker.
func TestAContractReadsACellWithGoField(t *testing.T) {
	scenariotest.AsGo(t, NewKeeper, map[string]func(*Keeper){"kept in a field": (*Keeper).Field}, func(k *Keeper) string {
		return fmt.Sprintf(`GoField(goRoot, "Box.N") = %d`, k.Box.N)
	})
	scenariotest.AsGo(t, NewKeeper, map[string]func(*Keeper){"in a table of pointers": (*Keeper).Table}, func(k *Keeper) string {
		return fmt.Sprintf(`GoField(goRoot, "Box.N") = %d /\ GoField(goRoot, "Box.A.B") = %d`, k.Box.N, k.Box.A.B)
	})
	scenariotest.AsGo(t, NewKeeper, map[string]func(*Keeper){"of a struct field": (*Keeper).Struct}, func(k *Keeper) string {
		return fmt.Sprintf(`goHeap[GoCell(goRoot, "Box.Org")]["ID"] = %d /\ goHeap[GoCell(goRoot, "Box.Org")]["Done"] = %s`, k.Box.Org.ID, scenariotest.Bool(k.Box.Org.Done))
	})

	scenariotest.AsGo(t, NewKeeper, map[string]func(*Keeper){"of an array": (*Keeper).Arrayed}, func(k *Keeper) string {
		return fmt.Sprintf(`GoField(goRoot, "Arr") = <<%d, %d>>`, k.Arr[0], k.Arr[1])
	})

	// The record does not hold what GoField reads.
	check := go2tla.Scenario[*Keeper]{Setup: NewKeeper, Actors: map[string]func(*Keeper){"a": (*Keeper).Field}}
	direct := scenariotest.Contract(t, "Direct", "EXTENDS GoData, Integers\nDirect == GoDone(\"a\") => goHeap[goRoot][\"Box\"][\"N\"] = GoField(goRoot, \"Box.N\")\n", "INVARIANT Direct")
	err := scenariotest.WithContract(check, direct).Check(t.Context())
	if errors.Is(err, go2tla.ErrNoChecker) {
		scenariotest.WithContract(check, direct).Verify(t)
	}
	if want := `to argument "N", which is not in the domain of the function`; err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("want %q, got: %v", want, err)
	}
}
