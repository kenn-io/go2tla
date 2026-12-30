package encoding

import (
	"strings"
	"testing"

	"go.kenn.io/go2tla"
)

func fresh() *state {
	return &state{
		a:     1,
		b:     2,
		items: map[string]entry{},
		ch:    make(chan int, 2),
	}
}

func swapPreserved(s *state) bool {
	return (s.a == 1 && s.b == 2) || (s.a == 2 && s.b == 1)
}

func TestDirectSwapPreservesSum(t *testing.T) {
	rules := map[string]func(*state) bool{"SwapPreserved": swapPreserved}
	modelcheck.Scenario[*state]{
		Setup:  fresh,
		Actors: map[string]func(*state){"First": (*state).swap, "Second": (*state).swap},
		Rules:  rules,
	}.Verify(t, "")

	// Control: brokenSwap overwrites both fields with a, breaking SwapPreserved.
	modelcheck.Scenario[*state]{
		Setup:  fresh,
		Actors: map[string]func(*state){"First": (*state).brokenSwap, "Second": (*state).swap},
		Rules:  rules,
	}.ExpectViolation(t, "", "SwapPreserved")
}

func deepRules(s *state) bool {
	// Exercise empty-type All[*unused]() folding.
	for _, u := range modelcheck.All[*unused]() {
		if u.x != 0 {
			return false
		}
	}
	// Exercise nested All[*node]() with outer-only conjunct hoisting.
	for _, a := range modelcheck.All[*node]() {
		for _, b := range modelcheck.All[*node]() {
			if a.active && a != b && a.tag < 0 && b.tag < 0 {
				return false
			}
		}
	}
	// Exercise map struct field selector pushing (missing key -> zero value 0).
	if s.items["missing"].val != 0 {
		return false
	}
	if s.items["ok"].val < 0 {
		return false
	}
	return s.sum >= 0
}

// deepTotals pins what deepWork computes once it returns: siblingWork(k)
// gives k+21 and k+27, so the four calls total 212, and the two loops add 4.
func deepTotals(s *state) bool {
	if !modelcheck.Done("Worker") {
		return true
	}
	return s.acc == 212 && s.sum == 4 && s.items["ok"].val == 4
}

// The control changes only the named actor and must break the same rule.
func checkActor(t *testing.T, actor string, run, control func(*state), name string, rule func(*state) bool) *modelcheck.Violation {
	t.Helper()
	check := modelcheck.Scenario[*state]{
		Setup:  fresh,
		Actors: map[string]func(*state){actor: run},
		Rules:  map[string]func(*state) bool{name: rule},
	}
	check.Verify(t, "")
	check.Actors[actor] = control
	return check.ExpectViolation(t, "", name)
}

func TestNestedLocalsComputeExactTotals(t *testing.T) {
	// Control: a helper that drops its second result changes the total.
	checkActor(t, "Worker", (*state).deepWork, (*state).deepWorkCorrupt, "DeepTotals", deepTotals)
}

func TestNestedLocalsAndBinarySearchDispatch(t *testing.T) {
	// Control: deepWorkBroken writes a negative entry value into the map.
	failure := checkActor(t, "Worker", (*state).deepWork, (*state).deepWorkBroken, "DeepRules", deepRules)
	if len(failure.Steps) == 0 || !strings.Contains(failure.Steps[len(failure.Steps)-1], "encoding.go:") {
		t.Errorf("expected violation trace step naming encoding.go, got %q", failure.Steps)
	}
}

func nonNegativeSum(s *state) bool {
	return s.sum >= 0
}

// everyIncrement holds once Main returns: both workers sent, after two
// increments each.
func everyIncrement(s *state) bool {
	return !modelcheck.Done("Main") || s.sum == 4
}

func TestMultiInstanceGoroutinesCountEveryIncrement(t *testing.T) {
	// Control: one worker skips its increments.
	checkActor(t, "Main", (*state).spawnGood, (*state).spawnLossy, "EveryIncrement", everyIncrement)
}

func TestMultiInstanceGoroutineParameterizedDispatch(t *testing.T) {
	// Control: spawned goroutine sets s.sum = -100, breaking NonNegativeSum.
	failure := checkActor(t, "Main", (*state).spawnGood, (*state).spawnBad, "NonNegativeSum", nonNegativeSum)
	if len(failure.Steps) == 0 || !strings.Contains(failure.Steps[len(failure.Steps)-1], "encoding.go:") {
		t.Errorf("expected violation trace step naming encoding.go, got %q", failure.Steps)
	}
}

// parentOutranksChild relies on short-circuit order: b == a.parent guarantees
// a.parent != nil before a.parent.tag is dereferenced. Parentless nodes have
// a.parent == nil and must not dereference a.parent.tag.
func parentOutranksChild(s *state) bool {
	for _, a := range modelcheck.All[*node]() {
		for _, b := range modelcheck.All[*node]() {
			if a.active && b == a.parent && a.parent.tag < a.tag {
				return false
			}
		}
	}
	return true
}

func TestNestedAllPreservesShortCircuitPointerGuards(t *testing.T) {
	// Control: child has a higher tag than its parent, breaking the rule.
	checkActor(t, "Linker", (*state).linkNodesGood, (*state).linkNodesBad, "ParentOutranksChild", parentOutranksChild)
}
