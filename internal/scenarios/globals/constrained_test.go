package globals

import (
	"testing"

	"go.kenn.io/go2tla/internal/scenariotest"
)

func TestConstrainedSearch(t *testing.T) {
	if !searchElements(isFour) {
		t.Fatal("generic search missed four")
	}
	for name, run := range map[string]func(*box){
		"slice":   (*box).constrainedSlice,
		"element": (*box).constrainedElement,
		"union":   (*box).constrainedUnion,
	} {
		t.Run(name, func(t *testing.T) {
			b := fresh()
			run(b)
			if !b.done || b.n != 4 {
				t.Fatal(b)
			}
			scenariotest.Verify(t, fresh, run, "Four", four)
			scenariotest.Breaks(t, fresh, run, "Three", three)
		})
	}
}
