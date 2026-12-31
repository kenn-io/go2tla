package rules

import (
	"slices"
	"strings"
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

// counted: n is never above the number of callers.
func counted(b *box) bool {
	n := b.n
	return n >= 0 && n <= 2
}

// positive: every cell's value is above zero.
func positive(b *box) bool {
	for _, c := range go2tla.All[*cell]() {
		if c.v <= 0 {
			return false
		}
	}
	return true
}

// paired: once both callers are done, some cell has the value 2, and no
// two cells share an owner.
func paired(b *box) bool {
	for _, c := range go2tla.All[*cell]() {
		for _, d := range go2tla.All[*cell]() {
			if c != d && c.owner == d.owner {
				return false
			}
		}
	}
	if !go2tla.Done("First") || !go2tla.Done("Second") {
		return true
	}
	for _, c := range go2tla.All[*cell]() {
		if c.v == 2 {
			return true
		}
	}
	return false
}

var all = map[string]func(*box) bool{"Counted": counted, "Positive": positive, "Paired": paired}

func scenario(first, second func(*box)) go2tla.Scenario[*box] {
	return go2tla.Scenario[*box]{Setup: fresh, Actors: map[string]func(*box){"First": first, "Second": second}, Rules: all}
}

// Rules written in Go hold where the program keeps them, and each fails on
// a variant that breaks it.
func TestARuleInGoIsCheckedOnEveryState(t *testing.T) {
	scenario((*box).addOne, (*box).addTwo).Verify(t)
	scenario((*box).addOne, (*box).addNegative).ExpectViolation(t, "Positive")
	// Two cells with one owner, each of 2, and no cell of 2 once both
	// are done: each control breaks one half of the rule.
	scenario((*box).addTwo, (*box).addTwo).ExpectViolation(t, "Paired")
	scenario((*box).addOne, (*box).addThree).ExpectViolation(t, "Paired")
	three := go2tla.Scenario[*box]{Setup: fresh, Actors: map[string]func(*box){"First": (*box).addOne, "Second": (*box).addTwo, "Third": (*box).addTwo}, Rules: map[string]func(*box) bool{"Counted": counted}}
	three.ExpectViolation(t, "Counted")
}

// What a rule holds that the tool does not read is refused, with where.
func TestWhatARuleDoesNotReadIsRefused(t *testing.T) {
	for _, test := range []struct {
		rule func(*box) bool
		want string
	}{
		{func(b *box) bool { b.n = 1; return true }, "a rule declares one variable at a time with :=, and assigns nothing"},
		{func(b *box) bool { return len(b.cells) > 0 }, "a rule does not read len(b.cells)"},
		{func(b *box) bool {
			for _, c := range b.cells {
				_ = c
			}
			return true
		}, "a rule ranges only over go2tla.All[*T]()"},
		{func(b *box) bool {
			for _, c := range go2tla.All[*cell]() {
				if c.v > 0 {
					return true
				}
				if c.v < 0 {
					return false
				}
			}
			return true
		}, "the returns inside a range of a rule give one value"},
		{func(b *box) bool {
			for _, c := range go2tla.All[*cell]() {
				_ = c
			}
			return true
		}, "a range in a rule returns from its body"},
		{func(b *box) bool {
			for i := 0; i < 2; i++ {
				return true
			}
			return true
		}, "a rule does not read this statement"},
		{func(b *box) bool { return b.n+1 > b.n }, "Arithmetic is not read"},
		{named, "a rule returns one value: write return true or return false"},
		{bare, "a rule returns one value: write return true or return false"},
		{func(b *box) bool { return b.cells == nil }, "a rule compares booleans, integers, strings and pointers to structs"},
		{func(b *box) bool { return b.ratio < 1 }, "a rule orders integers, strings and durations only, and b.ratio is of type float64"},
		{func(b *box) bool {
			r := b.ratio
			return r == r
		}, "a rule reads fields of booleans, integers, strings"},
		{func(b *box) bool { return !go2tla.Done("Second") || b.n == 1 }, `go2tla.Done("Second") names no caller of the scenario: its callers are First`},
	} {
		t.Run(test.want, func(t *testing.T) {
			check := go2tla.Scenario[*box]{Setup: fresh, Actors: map[string]func(*box){"First": (*box).addOne}, Rules: map[string]func(*box) bool{"Rule": test.rule}}
			err := check.Check(t.Context())
			if err == nil || !strings.Contains(err.Error(), test.want) || !strings.Contains(err.Error(), "rules_test.go:") {
				t.Errorf("want %q with its place, got: %v", test.want, err)
			}
		})
	}
}

// A rule's name is one the checker reads, and not one of the generated
// modules'.
func TestARuleNeedsAName(t *testing.T) {
	for name, want := range map[string]string{
		"No Spaces": "needs a name the checker reads",
		"GoRule":    "starts with Go or go",
	} {
		check := go2tla.Scenario[*box]{Setup: fresh, Actors: map[string]func(*box){"First": (*box).addOne}, Rules: map[string]func(*box) bool{name: counted}}
		if err := check.Check(t.Context()); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("rule %q: want %q, got: %v", name, want, err)
		}
	}
}

// All and Done are read in a rule and never called.
func TestTheRuleHelpersAreNeverCalled(t *testing.T) {
	for name, call := range map[string]func(){
		"All":  func() { go2tla.All[*cell]() },
		"Done": func() { go2tla.Done("First") },
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s returned, and it is never to be called", name)
				}
			}()
			call()
		}()
	}
}

// named returns false through its named result on a bare return.
func named(b *box) (ok bool) {
	for _, c := range go2tla.All[*cell]() {
		if c.v < 0 {
			return
		}
		if c.v > 0 {
			return true
		}
	}
	return true
}

// bare returns false through its named result, outside a range.
func bare(b *box) (ok bool) {
	if b.n > 2 {
		return
	}
	return true
}

// tallied reads a map's entry, and the zero value of a key it does not
// hold, or of a nil map.
func tallied(b *box) bool {
	return b.tally["y"] == 0 && b.tally["x"] <= 2
}

// A rule reads a map's entry. Two counters keep the tally at 2; a third
// breaks the rule.
func TestARuleReadsAMapsEntry(t *testing.T) {
	two := go2tla.Scenario[*box]{Setup: fresh, Actors: map[string]func(*box){"First": (*box).count, "Second": (*box).count}, Rules: map[string]func(*box) bool{"Tallied": tallied}}
	two.Verify(t)
	two.Actors["Third"] = (*box).count
	two.ExpectViolation(t, "Tallied")
}

// unmarked reads a key no map holds: false, "" and nil, in nil maps and in
// maps that hold other keys.
func unmarked(b *box) bool {
	return !b.flags["y"] && b.names["y"] == "" && b.owner["y"] == nil
}

// Each kind of entry reads as its zero value where the map does not hold
// the key. A caller that sets the key breaks the rule, once for each kind.
func TestAMissingEntryOfEachKindIsItsZeroValue(t *testing.T) {
	check := func(run func(*box)) go2tla.Scenario[*box] {
		return go2tla.Scenario[*box]{Setup: fresh, Actors: map[string]func(*box){"First": run}, Rules: map[string]func(*box) bool{"Unmarked": unmarked}}
	}
	check((*box).count).Verify(t)
	check((*box).mark).ExpectViolation(t, "Unmarked")
	for name, rule := range map[string]func(*box) bool{
		"Flag":  func(b *box) bool { return !b.flags["y"] },
		"Name":  func(b *box) bool { return b.names["y"] == "" },
		"Owner": func(b *box) bool { return b.owner["y"] == nil },
	} {
		go2tla.Scenario[*box]{Setup: fresh, Actors: map[string]func(*box){"First": (*box).mark}, Rules: map[string]func(*box) bool{name: rule}}.ExpectViolation(t, name)
	}
}

// neverFailed reads fields of a struct a map holds, and of a key the map
// does not hold, which is the zero struct.
func neverFailed(b *box) bool {
	return b.rows["a"].state != "failed" && b.rows["z"].state == "" && b.rows["z"].n == 0 && b.rows["a"].n <= 2
}

// A rule reads a field of a struct a map holds. A caller that ends the row
// failed breaks it.
func TestARuleReadsAFieldOfAMapsStruct(t *testing.T) {
	b := fresh()
	b.run()
	if !neverFailed(b) || b.rows["a"].state != "succeeded" {
		t.Fatalf("Go gives %+v", b.rows)
	}
	check := func(run func(*box)) go2tla.Scenario[*box] {
		return go2tla.Scenario[*box]{Setup: fresh, Actors: map[string]func(*box){"First": run}, Rules: map[string]func(*box) bool{"NeverFailed": neverFailed}}
	}
	check((*box).run).Verify(t)
	check((*box).runFailing).ExpectViolation(t, "NeverFailed")
	running := go2tla.Scenario[*box]{Setup: fresh, Actors: map[string]func(*box){"First": (*box).run}, Rules: map[string]func(*box) bool{"NeverRunning": func(b *box) bool { return b.rows["a"].state != "running" }}}
	running.ExpectViolation(t, "NeverRunning")
}

// ownersInOrder: every cell's owner orders, by its bytes, between "one"
// and "u": "one" and "two" do.
func ownersInOrder(b *box) bool {
	for _, c := range go2tla.All[*cell]() {
		if c.owner < "one" || c.owner >= "u" {
			return false
		}
	}
	return true
}

// ownersBefore: every cell's owner orders before "p", which "two" does not.
func ownersBefore(b *box) bool {
	for _, c := range go2tla.All[*cell]() {
		if c.owner > "p" {
			return false
		}
	}
	return true
}

// A rule orders strings by their bytes, as Go does, also where the code
// under check orders none, so the operators come from the rule alone.
func TestARuleOrdersStrings(t *testing.T) {
	check := func(name string, rule func(*box) bool) go2tla.Scenario[*box] {
		return go2tla.Scenario[*box]{Setup: fresh, Actors: map[string]func(*box){"First": (*box).addOne, "Second": (*box).addTwo}, Rules: map[string]func(*box) bool{name: rule}}
	}
	check("InOrder", ownersInOrder).Verify(t)
	check("Before", ownersBefore).ExpectViolation(t, "Before")
	// A bound of a character the code under check never holds: the model's
	// table of characters takes it from the rule.
	check("BeforeWide", ownersBeforeWide).Verify(t)
	check("AfterWide", ownersAfterWide).ExpectViolation(t, "AfterWide")
}

// ownersBeforeWide: every owner orders before "é", as every ASCII text does.
func ownersBeforeWide(b *box) bool {
	for _, c := range go2tla.All[*cell]() {
		if c.owner >= "é" {
			return false
		}
	}
	return true
}

// ownersAfterWide: every owner orders after "é", which none does.
func ownersAfterWide(b *box) bool {
	for _, c := range go2tla.All[*cell]() {
		if c.owner <= "é" {
			return false
		}
	}
	return true
}

// A rule's constant the model cannot hold as text is refused, rather than
// changed into one that orders elsewhere.
func TestARuleConstantTheModelCannotHoldIsRefused(t *testing.T) {
	rule := func(b *box) bool {
		for _, c := range go2tla.All[*cell]() {
			if c.owner < "\x80" {
				return false
			}
		}
		return true
	}
	s := go2tla.Scenario[*box]{Setup: fresh, Actors: map[string]func(*box){"First": (*box).addOne}, Rules: map[string]func(*box) bool{"Bad": rule}}
	err := s.Check(t.Context())
	if want := `"\x80" holds bytes that are not UTF-8, which the model does not keep`; err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("want %q, got: %v", want, err)
	}
}

// countedContract states the rule counted in TLA+.
func countedContract(t *testing.T) string {
	return scenariotest.Contract(t, "Bounds", "EXTENDS GoData, Integers\nCounted == goHeap[goRoot][\"n\"] \\in 0..2\n", "INVARIANT Counted")
}

// addOneTo is a caller a SourceScenario can name.
func addOneTo(b *box) { b.addOne() }

// A check takes its rules from Rules or from Contract. With both, or with
// neither, it says which field to change, and runs no search.
func TestACheckTakesItsRulesFromOnePlace(t *testing.T) {
	check := scenario((*box).addOne, (*box).addTwo)
	check.Contract = countedContract(t)
	if err := check.Check(t.Context()); err == nil || !strings.Contains(err.Error(), "has both Rules and Contract") || !strings.Contains(err.Error(), "remove Rules or Contract") {
		t.Errorf("want a check with both refused, got: %v", err)
	}
	// Control: the check runs without either one of the two.
	inGo, inTLA := check, check
	inGo.Contract, inTLA.Rules = "", nil
	inGo.Verify(t)
	inTLA.Verify(t)

	none := check
	none.Rules, none.Contract = nil, ""
	named := go2tla.SourceScenario{File: "rules_test.go", Setup: "fresh", Actors: map[string]string{"First": "addOneTo"}}
	for name, err := range map[string]error{"Scenario": none.Check(t.Context()), "SourceScenario": named.Check(t.Context())} {
		if err == nil || !strings.Contains(err.Error(), "needs rules") || !strings.Contains(err.Error(), "in Rules") || !strings.Contains(err.Error(), "in Contract") {
			t.Errorf("want a %s without rules refused, got: %v", name, err)
		}
	}
	named.Contract = countedContract(t)
	named.Verify(t)
}

// One rule stated in Go and in a contract passes the same callers, and
// fails the same ones in the same steps.
func TestRulesAndAContractAgree(t *testing.T) {
	actors := map[string]func(*box){"First": (*box).addOne, "Second": (*box).addTwo}
	inGo := go2tla.Scenario[*box]{Setup: fresh, Actors: actors, Rules: map[string]func(*box) bool{"Counted": counted}}
	inTLA := go2tla.Scenario[*box]{Setup: fresh, Actors: actors, Contract: countedContract(t)}
	inGo.Verify(t)
	inTLA.Verify(t)

	actors["Third"] = (*box).addThree
	a, b := inGo.ExpectViolation(t, "Counted"), inTLA.ExpectViolation(t, "Counted")
	if a.Status != b.Status || a.State["goHeap"] != b.State["goHeap"] || !slices.Equal(a.Steps, b.Steps) {
		t.Errorf("the two routes end apart:\n%v\n%v", a, b)
	}
}
