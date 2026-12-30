package app

import (
	"context"
	"fmt"
	"testing"

	"example.com/dep"
	"go.kenn.io/go2tla"
)

// asked holds two errors of a library. Asking one for its text changes it.
type asked struct {
	same    bool
	counted *dep.Counted
	failure *dep.Failure
	dated   *dep.Dated
}

// curt has a text of its own, and does not ask the error it holds.
type curt struct{ err *dep.Counted }

func (c curt) Error() string { return "curt" }

func curtOf(a *asked) error { return curt{a.counted} }

func asking() *asked {
	return &asked{counted: &dep.Counted{}, failure: &dep.Failure{}, dated: &dep.Dated{}}
}

func countedOf(a *asked) error { return a.counted }
func failedOf(a *asked) error  { return a.failure }

func sameAsked(a *asked) bool    { return !modelcheck.Done("a") || a.same }
func changedAsked(a *asked) bool { return !modelcheck.Done("a") || !a.same }

// A library may ask an error for its text. Where the error is of a library
// too, the source of its method says whether that changes it.
func TestAnErrorOfALibraryThatIsAskedForItsText(t *testing.T) {
	for name, tc := range map[string]struct{ writes, reads func(*asked) }{
		"helper": {
			func(a *asked) { dep.Ask(countedOf(a)); a.same = a.counted.N == 0 },
			func(a *asked) { dep.Ask(failedOf(a)); a.same = a.failure.N == 0 },
		},
		"helper of any": {
			func(a *asked) { dep.AskAny(countedOf(a)); a.same = a.counted.N == 0 },
			func(a *asked) { dep.AskAny(failedOf(a)); a.same = a.failure.N == 0 },
		},
		"helper of a list": {
			func(a *asked) { dep.TextOf(countedOf(a)); a.same = a.counted.N == 0 },
			func(a *asked) { dep.TextOf(failedOf(a)); a.same = a.failure.N == 0 },
		},
		"concrete": {
			func(a *asked) { dep.Ask(a.counted); a.same = a.counted.N == 0 },
			func(a *asked) { dep.Ask(a.failure); a.same = a.failure.N == 0 },
		},
		"context": {
			func(a *asked) {
				dep.AskIn(context.WithValue(context.Background(), "failure", countedOf(a)))
				a.same = a.counted.N == 0
			},
			func(a *asked) {
				dep.AskIn(context.WithValue(context.Background(), "failure", failedOf(a)))
				a.same = a.failure.N == 0
			},
		},
		"Errorf": {
			func(a *asked) { _ = fmt.Errorf("ask: %v", countedOf(a)); a.same = a.counted.N == 0 },
			func(a *asked) { _ = fmt.Errorf("ask: %v", failedOf(a)); a.same = a.failure.N == 0 },
		},
		"Errorf that wraps": {
			func(a *asked) { _ = fmt.Errorf("ask: %w", countedOf(a)); a.same = a.counted.N == 0 },
			func(a *asked) { _ = fmt.Errorf("ask: %w", failedOf(a)); a.same = a.failure.N == 0 },
		},
		"Errorf of a concrete type": {
			func(a *asked) { _ = fmt.Errorf("ask: %w", a.counted); a.same = a.counted.N == 0 },
			func(a *asked) { _ = fmt.Errorf("ask: %w", a.failure); a.same = a.failure.N == 0 },
		},
		"Sprint": {
			func(a *asked) { _ = fmt.Sprint(countedOf(a)); a.same = a.counted.N == 0 },
			func(a *asked) { _ = fmt.Sprint(failedOf(a)); a.same = a.failure.N == 0 },
		},
	} {
		t.Run(name, func(t *testing.T) {
			a := asking()
			if tc.writes(a); a.same {
				t.Fatal("Go did not change the error")
			}
			if tc.reads(a); !a.same {
				t.Fatal("Go changed the error")
			}
			for _, follow := range modes {
				if err := scenario(follow, asking, tc.writes, sameAsked).Check(t.Context(), ""); err == nil {
					t.Errorf("following %v: the check proved what Go does not do", follow)
				} else {
					t.Logf("following %v: %.400s", follow, err)
				}
			}
			reads(t, asking, tc.reads, sameAsked, changedAsked)
		})
	}
}

// fmt asks a value with a text of its own for that alone, and knows a method by
// what it takes.
func TestAValueWhoseTextChangesNothing(t *testing.T) {
	for name, run := range map[string]func(*asked){
		"held by an error":   func(a *asked) { _ = fmt.Errorf("ask: %w", curtOf(a)); a.same = a.counted.N == 0 },
		"held by a value":    func(a *asked) { _ = fmt.Errorf("ask: %v", curt{a.counted}); a.same = a.counted.N == 0 },
		"held and formatted": func(a *asked) { _ = fmt.Sprintf("ask: %v", curt{a.counted}); a.same = a.counted.N == 0 },
		"another Format":     func(a *asked) { _ = fmt.Sprint(a.dated); a.same = a.dated.N == 0 },
	} {
		t.Run(name, func(t *testing.T) {
			a := asking()
			if run(a); !a.same {
				t.Fatal("Go changed the value")
			}
			reads(t, asking, run, sameAsked, changedAsked)
		})
	}
}
