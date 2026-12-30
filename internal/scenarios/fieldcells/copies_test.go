package fieldcells

import (
	"fmt"
	"testing"

	"go.kenn.io/go2tla/internal/scenariotest"
)

// A copy of a struct whose field's address is kept has fields of its own,
// as Go copies them: before and after a write through the address, by
// value into a call, out through a result, into another object, a slice
// and a map, as the whole struct that holds it, of a struct field's cell,
// and as each turn's range variable; == compares the copies' values.
func TestCopiesOfAStructWithAKeptFieldAgreeWithGo(t *testing.T) {
	scenariotest.AsGo(t, NewKeeper, map[string]func(*Keeper){
		"copied after a write":          (*Keeper).CopyAfter,
		"passed by value, then written": (*Keeper).ByValue,
		"compared with ==":              (*Keeper).Equal,
		"copied out through a result":   (*Keeper).ReturnedCopy,
		"copied into another object":    (*Keeper).IntoObject,
		"copied into a slice and a map": (*Keeper).IntoValues,
		"in a whole copy of its holder": (*Keeper).WholeHolder,
		"of a struct field's cell":      (*Keeper).StructCopy,
		"each turn's range variable":    (*Keeper).RangedTurns,
		"in an interface and a channel": (*Keeper).Boxed,
		"given to a deferred call":      (*Keeper).Deferred,
	}, func(k *Keeper) string {
		return fmt.Sprintf(`Box["Others"] = %d /\ Box["OK"] = %s`, k.Others, scenariotest.Bool(k.OK))
	})
}
