package literalargs

import (
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

func one(run func(*worker)) modelcheck.Scenario[*worker] {
	return scenariotest.One(fresh, run, "Completed", completed)
}

// completed holds when the worker found the operation its arguments name,
// which it does only with both arrays as they were written.
func completed(w *worker) bool { return !modelcheck.Done("a") || w.store.completed == 1 }

// An array literal written as a call's argument reaches the callee whole
// and in its own place: the model loads, and the callee finds the
// operation the literals name. A control that writes other literals finds
// none.
func TestAnArrayLiteralAsAnArgument(t *testing.T) {
	for name, test := range map[string]struct{ run, control func(*worker) }{
		"two array literals":     {(*worker).twoLiterals, (*worker).twoLiteralsControl},
		"one array literal":      {(*worker).oneLiteral, (*worker).oneLiteralControl},
		"beside struct literals": {(*worker).besideStructs, (*worker).besideStructsControl},
	} {
		t.Run(name, func(t *testing.T) {
			w, c := fresh(), fresh()
			test.run(w)
			test.control(c)
			if w.store.completed != 1 || c.store.completed != 0 {
				t.Fatalf("Go completes %d and, in the control, %d, and the rule is written for 1 and 0", w.store.completed, c.store.completed)
			}
			one(test.run).Verify(t, "")
			one(test.control).ExpectViolation(t, "", "Completed")
		})
	}
}
