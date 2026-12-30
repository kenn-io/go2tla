package pointers

import (
	"fmt"
	"testing"

	"go.kenn.io/go2tla/internal/scenariotest"
)

func TestNewAgreesWithGo(t *testing.T) {
	scenariotest.AsGo(t, newReporter, map[string]func(*reporter){
		"new of a value holds a copy": func(r *reporter) {
			r.kept = new(r.snapshot())
			r.current.failures = 5
			r.zero = new(outcome)
		},
		"new of a type holds the zero value": func(r *reporter) {
			r.kept = new(outcome)
			r.kept.failures = 3
			r.zero = new(outcome)
		},
		"two news make two objects": func(r *reporter) {
			r.kept = new(r.snapshot())
			r.zero = new(r.snapshot())
			r.zero.failures = 9
			r.ok = r.kept != r.zero
		},
		"new of a dereference copies the current value": func(r *reporter) {
			r.kept = new(r.current)
			r.kept.failures++
			r.zero = new(*r.kept)
			r.kept.note = "changed"
			r.ok = r.zero.note == r.current.note
		},
		"each turn allocates at the same call site": func(r *reporter) {
			for i := range 2 {
				r.zero = new(outcome{failures: i, note: "retry"})
				if i == 0 {
					r.kept = r.zero
				}
			}
			r.zero.failures++
			r.ok = r.kept != r.zero
		},
	}, func(r *reporter) string {
		return fmt.Sprintf(`Box["current"]["failures"] = %d /\ goHeap[Box["kept"]]["failures"] = %d /\ goHeap[Box["kept"]]["note"] = %q /\ goHeap[Box["zero"]]["failures"] = %d /\ Box["ok"] = %s`,
			r.current.failures, r.kept.failures, r.kept.note, r.zero.failures, scenariotest.Bool(r.ok))
	})
}
