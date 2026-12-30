package maps

import (
	"fmt"
	"testing"

	"go.kenn.io/go2tla/internal/scenariotest"
)

func TestRangeDeletesAgreeWithGo(t *testing.T) {
	scenariotest.AsGo(t, twoKeys, map[string]func(*roster){
		"deleting the current entry keeps its value": func(r *roster) {
			for k, v := range r.byKey {
				delete(r.byKey, k)
				r.n += v
			}
		},
		"deleting both keys through an alias ends the range": func(r *roster) {
			alias := r.byKey
			for range r.byKey {
				delete(alias, "a")
				delete(alias, "b")
				r.n++
			}
		},
		"deleting both keys from a replacement leaves the range alone": func(r *roster) {
			for _, v := range r.byKey {
				r.byKey = map[string]int{"a": 1, "b": 2}
				delete(r.byKey, "a")
				delete(r.byKey, "b")
				r.n += v
			}
		},
	}, func(r *roster) string {
		return fmt.Sprintf(`Box["n"] = %d /\ (goHeap[Box["byKey"]] = <<>>) = %s`,
			r.n, scenariotest.Bool(len(r.byKey) == 0))
	})
}
