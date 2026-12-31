package maps

import (
	"testing"

	"go.kenn.io/go2tla/internal/scenariotest"
)

func fresh() *box { return &box{} }

func TestTheModelOfAMapStoresWhatGoStores(t *testing.T) {
	scenariotest.Stores42(t, fresh, func(b *box) int { return b.out }, []scenariotest.StoreCase[*box]{
		{"a key the map does not hold", (*box).missingKey, (*box).missingKeyControl},
		{"the second value of a read", (*box).commaOk, (*box).commaOkControl},
		{"write, write again and delete", (*box).writeAndDelete, (*box).writeAndDeleteControl},
		{"a map held in two variables", (*box).shared, (*box).sharedControl},
		{"a nil map", (*box).nilMap, (*box).nilMapControl},
		{"a map that is cleared", (*box).cleared, (*box).clearedControl},
		{"a map in a field, and pointers in a map", (*box).inAField, (*box).inAFieldControl},
	})
}

// What stops a Go program on a map stops the model, with Go's message.
func TestWhatStopsAGoProgramOnAMapStopsTheModel(t *testing.T) {
	for name, run := range map[string]func(*box){
		"a write to a nil map":                    (*box).writeToNil,
		"a read through a nil pointer a map gave": (*box).nilInAMap,
	} {
		t.Run(name, func(t *testing.T) {
			want := scenariotest.GoPanic(t, fresh(), run)
			failure := scenariotest.Panic(t, scenariotest.WithContract(scenariotest.Actor(fresh, run), scenariotest.Stored(t, 42)))
			if got := failure.State["fatal error"]; len(got) < len(want) || got[:len(want)] != want {
				t.Errorf("fatal error %q, want Go's %q", got, want)
			}
		})
	}
}
