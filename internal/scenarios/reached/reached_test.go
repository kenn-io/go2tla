package reached

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

type states = map[string]func(*sale) bool

func one() *sale  { return &sale{shelf: &shelf{left: 1}} }
func five() *sale { return &sale{shelf: &shelf{left: 5}} }

func soldOnce(s *sale) bool   { return !(s.ann && s.bob) }
func inStock(s *sale) bool    { return s.shelf.left >= 0 }
func bobRefused(s *sale) bool { return go2tla.Done("Bob") && !s.bob }
func annRefused(s *sale) bool { return go2tla.Done("Ann") && !s.ann }
func bothServed(s *sale) bool { return s.ann && s.bob }

func buying(setup func() *sale, reached states) go2tla.Scenario[*sale] {
	return go2tla.Scenario[*sale]{
		Setup:   setup,
		Actors:  map[string]func(*sale){"Ann": (*sale).annBuys, "Bob": (*sale).bobBuys},
		Rules:   states{"InStock": inStock},
		Reached: reached,
	}
}

// alone is a check of one caller, whose rule always holds.
func alone(run func(*sale), reached states) go2tla.Scenario[*sale] {
	return go2tla.Scenario[*sale]{
		Setup:   one,
		Actors:  map[string]func(*sale){"Ann": run},
		Rules:   states{"Any": func(s *sale) bool { return true }},
		Reached: reached,
	}
}

// misses requires a check to pass its rules and to miss exactly the states
// of those names. The result is neither a violation nor a search that stopped.
func misses(t *testing.T, check go2tla.Scenario[*sale], names ...string) error {
	t.Helper()
	scenariotest.Checker(t)
	err := check.Check(t.Context())
	missed, ok := errors.AsType[*go2tla.Unreached](err)
	if !ok || !slices.Equal(missed.States, names) {
		t.Fatalf("want no order to reach %q, got %v", names, err)
	}
	if _, ok := errors.AsType[*go2tla.Violation](err); ok {
		t.Errorf("%v reads as a violation", err)
	}
	if _, ok := errors.AsType[*go2tla.Unfinished](err); ok {
		t.Errorf("%v reads as a search that stopped", err)
	}
	return err
}

// With one item each caller can be refused. With five no order refuses either,
// and the rule alone does not notice that the callers never compete.
func TestAPassHasToReachItsStates(t *testing.T) {
	refused := states{"BobRefused": bobRefused, "AnnRefused": annRefused}
	buying(one, refused).Verify(t)
	buying(five, nil).Verify(t)

	err := misses(t, buying(five, states{"BobRefused": bobRefused}), "BobRefused")
	if want := "go2tla: the rules hold, but no order of the callers reaches BobRefused. The pass says nothing about it"; err.Error() != want {
		t.Errorf("got\n%v\nwant\n%s", err, want)
	}
}

// Each state is judged on its own, and the message names all that were missed.
func TestEveryMissedStateIsNamed(t *testing.T) {
	err := misses(t, buying(five, states{"BobRefused": bobRefused, "BothServed": bothServed, "AnnRefused": annRefused, "SoldOut": func(s *sale) bool { return s.shelf.left == 0 }}),
		"AnnRefused", "BobRefused", "SoldOut")
	if want := "reaches AnnRefused, BobRefused or SoldOut. The pass says nothing about them"; !strings.HasSuffix(err.Error(), want) {
		t.Errorf("got\n%v\nwant it to end in\n%s", err, want)
	}
	misses(t, buying(one, states{"BobRefused": bobRefused, "BothServed": bothServed, "AnnRefused": annRefused}), "BothServed")
}

// The checker prints a set of forty numbers on forty lines, and a full run of
// them as 1..40, so many states show that its answer is read whatever its form.
func TestManyStatesAreRead(t *testing.T) {
	const count = 40
	for name, met := range map[string]func(i int) bool{
		"none":  func(int) bool { return false },
		"all":   func(int) bool { return true },
		"third": func(i int) bool { return i%3 == 0 },
	} {
		t.Run(name, func(t *testing.T) {
			reached, missed := states{}, []string(nil)
			for i := range count {
				state := fmt.Sprintf("State%02d", i)
				if reached[state] = bobRefused; !met(i) {
					reached[state] = bothServed
					missed = append(missed, state)
				}
			}
			if check := buying(one, reached); len(missed) == 0 {
				check.Verify(t)
			} else {
				misses(t, check, missed...)
			}
		})
	}
}

// A state counts where a rule is tested. That is after Setup and between
// steps, and not what Setup passes through on its way.
func TestWhereAStateCounts(t *testing.T) {
	// Every caller changes it, so only the state Setup returns has it.
	buying(one, states{"Unsold": func(s *sale) bool { return s.shelf.left == 1 }}).Verify(t)

	restocked := func() *sale {
		s := one()
		s.shelf.left = 9
		s.shelf.left = 1
		return s
	}
	misses(t, buying(restocked, states{"Nine": func(s *sale) bool { return s.shelf.left == 9 }}), "Nine")

	// The write of asked in the middle of one step is not a state either.
	passing := func(s *sale) { s.asked = 1; s.asked = 2 }
	misses(t, alone(passing, states{"One": func(s *sale) bool { return s.asked == 1 }}), "One")
	alone(passing, states{"Two": func(s *sale) bool { return s.asked == 2 }}).Verify(t)
}

// Whatever keeps a search from passing is the result, though it also missed a
// state. never is that state, and the last line shows that it is missed.
func TestAnyOtherResultComesFirst(t *testing.T) {
	never := states{"Never": func(s *sale) bool { return s.shelf.left == 100 }}

	broken := buying(one, never)
	broken.Rules = states{"BobNeverServed": func(s *sale) bool { return !s.bob }}
	broken.ExpectViolation(t, "BobNeverServed")
	scenariotest.Panic(t, alone((*sale).crash, never), "nil pointer dereference")
	scenariotest.Deadlock(t, alone((*sale).stuck, never))
	scenariotest.UnfinishedBecause(t, alone((*sale).long, never), "1,000 instructions in one step")
	crashes := alone((*sale).annBuys, never)
	crashes.Setup = func() *sale { s := one(); s.crash(); return s }
	scenariotest.Panic(t, crashes, "nil pointer dereference")

	misses(t, buying(one, never), "Never")
}

// A search the limit stopped has not come to every state, so it does not say
// that one cannot be reached. With enough states the same check passes.
func TestAStoppedSearchClaimsNothing(t *testing.T) {
	check := buying(one, states{"BobRefused": bobRefused})
	for limit := 1; ; limit++ {
		if err := check.Check(t.Context(), go2tla.MaxStates(limit)); err == nil && limit > 3 {
			break
		}
		if stopped := scenariotest.Unfinished(t, check, go2tla.MaxStates(limit)); strings.Contains(stopped.Error(), "BobRefused") {
			t.Fatalf("a search of %d states says what it did not reach: %v", limit, stopped)
		}
	}
	check.Verify(t, go2tla.MaxStates(0))
}

// failing is a test that keeps the first message it fails with and goes on.
type failing struct {
	testing.TB
	message string
}

func (f *failing) Helper() {}
func (f *failing) Fatalf(format string, args ...any) {
	if f.message == "" {
		f.message = fmt.Sprintf(format, args...)
	}
}

// A broken rule is all a control waits for. One that keeps its rule fails, and
// says when it did not get to the state either.
func TestAControlNeedsOnlyItsRuleToBreak(t *testing.T) {
	control := buying(one, states{"Never": func(s *sale) bool { return s.shelf.left == 100 }})
	control.Rules = states{"SoldOnce": soldOnce}
	control.Actors = map[string]func(*sale){"Ann": (*sale).annRelocked, "Bob": (*sale).bobRelocked}
	control.ExpectViolation(t, "SoldOnce")

	for name, test := range map[string]struct {
		setup   func() *sale
		message string
	}{
		"room for both": {five, "go2tla: expected InStock to fail, got: go2tla: the rules hold, but no order of the callers reaches BobRefused. The pass says nothing about it"},
		"one item":      {one, "go2tla: expected InStock to fail, but every interleaving satisfies the scenario's rules"},
	} {
		told := &failing{TB: t}
		buying(test.setup, states{"BobRefused": bobRefused}).ExpectViolation(told, "InStock")
		if told.message != test.message {
			t.Errorf("%s: got\n%s\nwant\n%s", name, told.message, test.message)
		}
	}
}

// A state is written as a rule is, with All and Done, and is read with every
// form a rule may have, though no rule here has them.
func TestAStateIsWrittenAsARuleIs(t *testing.T) {
	sold := func(s *sale) bool {
		for _, r := range go2tla.All[*receipt]() {
			if r.buyer == "Ann" {
				return true
			}
		}
		return false
	}
	buying(one, states{"AnnHasAReceipt": sold}).Verify(t)
	empty := func() *sale { return &sale{shelf: &shelf{}} }
	misses(t, buying(empty, states{"AnnHasAReceipt": sold}), "AnnHasAReceipt")

	first := states{"BobFirst": func(s *sale) bool { return go2tla.Done("Bob") && !go2tla.Done("Ann") }}
	buying(one, first).Verify(t)
	misses(t, buying(one, states{"Impossible": func(s *sale) bool { return go2tla.Done("Bob") && !s.bob && !go2tla.Done("Ann") && s.shelf.left == 1 }}), "Impossible")

	noted := func(s *sale) { s.note = "b" }
	alone(noted, states{"After": func(s *sale) bool { return s.note > "a" }}).Verify(t)
	misses(t, alone(noted, states{"After": func(s *sale) bool { return s.note > "c" }}), "After")

	alone((*sale).raise, states{"High": func(s *sale) bool { return s.price > 4_999_999_999 }}).Verify(t)
	misses(t, alone((*sale).raise, states{"High": func(s *sale) bool { return s.price > 5_000_000_000 }}), "High")

	// The model counts past 32 bits only where the code, a rule or a state
	// names such a number.
	scenariotest.UnfinishedBecause(t, alone((*sale).tally, nil), "32 bits")
	alone((*sale).tally, states{"Past": func(s *sale) bool { return s.asked == 2_147_483_648 }}).Verify(t)
	misses(t, alone((*sale).tally, states{"Past": func(s *sale) bool { return s.asked == 2_147_483_649 }}), "Past")
}

// The check does not know the text, so it cannot say whether a state is met:
// that is no pass and no miss. A state met before then needs no other.
func TestAnUnknownValueIsNoAnswer(t *testing.T) {
	scenariotest.UnfinishedBecause(t, alone((*sale).describe, states{"Noted": func(s *sale) bool { return s.note == "10m" }}), "the state Noted in Reached reads fmt.Sprint at")
	alone((*sale).describe, states{"Unnoted": func(s *sale) bool { return s.note == "" }}).Verify(t)
	// Control: a rule that reads it stops the check too, and is named as one.
	check := alone((*sale).describe, nil)
	check.Rules = states{"Noted": func(s *sale) bool { return s.note == "" }}
	scenariotest.UnfinishedBecause(t, check, "the code or a rule reads fmt.Sprint at")
}

// A condition that reads through nil has no value, as a rule that does. The
// check fails, and says what it was checking. A condition that asks first is
// read in every state.
func TestAStateThatReadsThroughNil(t *testing.T) {
	scenariotest.Checker(t)
	// A checker error keeps the model for the user, here in the test's directory.
	t.Setenv("TMPDIR", t.TempDir())
	err := buying(one, states{"AnnBought": func(s *sale) bool { return s.receipt.buyer == "Ann" }}).Check(t.Context())
	if err == nil || !strings.Contains(err.Error(), "everystate could not verify the scenario (error)") {
		t.Errorf("want an error of the check, got %v", err)
	}
	buying(one, states{"AnnBought": func(s *sale) bool { return s.receipt != nil && s.receipt.buyer == "Ann" }}).Verify(t)
}

// The sampled result of Atoi is never 10 or more, so the rule holds and is
// wrong. Naming the state finds that out.
func TestASampleMissesTheBranch(t *testing.T) {
	check := alone(func(s *sale) { s.order("12") }, nil)
	check.Rules = states{"NeverAsked": func(s *sale) bool { return s.asked == 0 }}
	check.Verify(t)
	check.Reached = states{"Asked": func(s *sale) bool { return s.asked > 0 }}
	misses(t, check, "Asked")
}

// Reached goes with rules in Go. What it cannot be used with is refused.
func TestWhatReachedIsRefusedWith(t *testing.T) {
	asked := states{"Asked": func(s *sale) bool { return s.asked > 0 }}
	contract := buying(one, asked)
	contract.Rules, contract.Contract = nil, scenariotest.Contract(t, "Free", "EXTENDS GoData\nAnything == TRUE\n", "INVARIANT Anything")
	noRules := buying(one, asked)
	noRules.Rules = nil
	for want, check := range map[string]go2tla.Scenario[*sale]{
		"the scenario has both Reached and Contract": contract,
		"a scenario check needs rules":               noRules,
		`"InStock" is in both Rules and Reached`:     buying(one, states{"InStock": inStock}),
		`reached "Asked"`:                            buying(one, states{"Asked": nil}),
		"a rule does not read s.asked + 1":           buying(one, states{"Asked": func(s *sale) bool { return s.asked+1 > 1 }}),
		`go2tla.Done("Eve") names no caller`:         buying(one, states{"Eve": func(s *sale) bool { return go2tla.Done("Eve") }}),
	} {
		if err := check.Check(t.Context()); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want %q, got %v", want, err)
		}
	}
	// Controls: each check passes without what it was refused for.
	contract.Reached = nil
	contract.Verify(t)
	buying(one, nil).Verify(t)
}
