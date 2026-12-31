package values

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

// A contract and the generated model each keep their own names. TLA+ refuses
// two definitions of one name where one module extends another. So the
// generated module does not extend the contract: it reads it under a name. Each
// contract below shares a name with the generated model.
//
// Every row is held both ways. The model still stores what Go stores, which
// the rule Stored reads from the model's state, and the control still fails
// that rule. And where the contract defines a shared name, the rule Mine
// reads the contract's own definition.
func TestAContractAndTheModelKeepTheirOwnNames(t *testing.T) {
	const stored = "Stored == goPC[\"A\"] = 0 => goHeap[goRoot][\"out\"] = 42\n"
	for _, test := range []struct {
		name         string
		body         string
		beside       string
		rules        []string
		run, control func(*box)
	}{
		{
			name: "a generated name in a comment and as a LET name",
			body: "EXTENDS GoData, Integers\n" +
				"\\* GoFollows == FALSE\n(* GoInit == FALSE *)\n" +
				"Stored == LET GoNext == 42\n" +
				"              live == goHeap[goRoot][\"out\"]\n" +
				"          IN goPC[\"A\"] = 0 => live = GoNext\n",
			rules: []string{"INVARIANT Stored"},
			run:   (*box).ifElse, control: (*box).ifElseControl,
		},
		{
			name:   "a module beside the contract that it does not import",
			body:   "EXTENDS GoData, Integers\n" + stored,
			beside: "GoFollows == FALSE\nGoInit == FALSE\nGoNext == FALSE\ngoHeap == 0\n",
			rules:  []string{"INVARIANT Stored"},
			run:    (*box).ifElse, control: (*box).ifElseControl,
		},
		{
			name:   "a module beside the contract that it imports",
			body:   "EXTENDS GoData, Integers, Beside\n" + stored + "Mine == GoInit = 7 /\\ GoNext = 8\n",
			beside: "GoInit == 7\nGoNext == 8\n",
			rules:  []string{"INVARIANT Stored", "INVARIANT Mine"},
			run:    (*box).ifElse, control: (*box).ifElseControl,
		},
		{
			// The model divides with GoQuo and GoRem, and runs a step for
			// GoDepth instructions.
			name: "a helper of the generated model",
			body: "EXTENDS GoData, Integers\n" +
				"GoQuo(a, b) == 0\nGoRem(a, b) == 0\nGoDepth == 1\n" + stored +
				"Mine == GoQuo(7, 2) = 0 /\\ GoRem(7, 2) = 0 /\\ GoDepth = 1\n",
			rules: []string{"INVARIANT Stored", "INVARIANT Mine"},
			run:   (*box).division, control: (*box).divisionControl,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got, other := scenariotest.Run(t, fresh, test.run).out, scenariotest.Run(t, fresh, test.control).out; got != 42 || other == 42 {
				t.Fatalf("Go stores %d and the control %d; the fixture is written to store 42, and the control another number", got, other)
			}
			contract := scenariotest.Contract(t, "Shares", test.body, test.rules...)
			if test.beside != "" {
				beside := "---- MODULE Beside ----\n" + test.beside + "====\n"
				if err := os.WriteFile(filepath.Join(filepath.Dir(contract), "Beside.tla"), []byte(beside), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			scenariotest.WithContract(scenariotest.Actor(fresh, test.run), contract).Verify(t)
			scenariotest.WithContract(scenariotest.Actor(fresh, test.control), contract).ExpectViolation(t, "Stored")
		})
	}
}

// A contract may name its own rule as the generated model names the rule it
// adds to every check, and may write the == on the next line. The contract's
// rule is the one that is checked under that name, and it does not take the
// place of the model's.
func TestAContractsRuleWithTheNameOfTheModelsRule(t *testing.T) {
	// The contract's rule is false, and the check says so, by its name.
	never := scenariotest.Contract(t, "Never", "EXTENDS GoData\nGoFollows\n  == FALSE\n", "INVARIANT GoFollows")
	failure := scenariotest.WithContract(scenariotest.Actor(fresh, (*box).ifElse), never).ExpectViolation(t, "GoFollows")
	if failure.Status != "invariant-init" {
		t.Errorf("want the contract's rule to fail in the first state, got %v", failure)
	}
	// A config that names the model's rule where the contract defines none
	// is an error. It is not a check of the model's rule alone.
	none := scenariotest.Contract(t, "None", "EXTENDS GoData\nOther == FALSE\n", "INVARIANT GoFollows")
	err := scenariotest.WithContract(scenariotest.Actor(fresh, (*box).ifElse), none).Check(t.Context())
	if err == nil || !strings.Contains(err.Error(), "GoContract!GoFollows") {
		if !errors.Is(err, go2tla.ErrNoChecker) {
			t.Errorf("want an error for a rule the contract does not define, got: %v", err)
		}
	} else if _, kept, ok := strings.Cut(err.Error(), "the generated model is kept in "); ok {
		// The check keeps a model the checker could not load, to be read.
		os.RemoveAll(strings.TrimSpace(kept))
	}
	// The contract's rule is true. The model's rule of that name still
	// stops a check that the model could not follow to its end.
	always := scenariotest.Contract(t, "Always", "EXTENDS GoData\nGoFollows\n  == TRUE\n", "INVARIANT GoFollows")
	scenariotest.WithContract(scenariotest.Actor(fresh, (*box).ifElse), always).Verify(t)
	scenariotest.UnfinishedBecause(t, scenariotest.WithContract(scenariotest.Actor(fresh, (*box).seventeen), always), "this place made 16 objects")
}

// The checker is given a name of the generated module for each rule. What a
// check reports names the rule as the contract does.
func TestACheckNamesARuleAsTheContractDoes(t *testing.T) {
	const body = "EXTENDS GoData, Integers\nStored == goPC[\"A\"] = 0 => goHeap[goRoot][\"out\"] = 42\nOther == TRUE\n"
	// The second rule of the config is the one that fails.
	failure := scenariotest.WithContract(scenariotest.Actor(fresh, (*box).ifElseControl), scenariotest.Contract(t, "Named", body, "INVARIANT Other", "INVARIANT Stored")).ExpectViolation(t, "Stored")
	if !strings.Contains(failure.Error(), "invariant Stored violated") {
		t.Errorf("the counterexample does not name the rule Stored: %v", failure)
	}
	// The checker names a broken rule about time another way than a broken
	// invariant. Each kind is named as the contract names it.
	const timed = "EXTENDS GoData, Integers\n" +
		"NeverUp == [][goHeap'[goRoot][\"out\"] <= goHeap[goRoot][\"out\"]]_goData\n" +
		"Reaches == <>(goHeap[goRoot][\"out\"] = 7)\n" +
		"Starts == goHeap[goRoot][\"out\"] = 1 /\\ [][TRUE]_goData\n" +
		"Always == [](goHeap[goRoot][\"out\"] = 0)\n"
	for rule, status := range map[string]string{"NeverUp": "action-property", "Reaches": "liveness", "Starts": "implied-init", "Always": "invariant"} {
		failure := scenariotest.WithContract(scenariotest.Actor(fresh, (*box).ifElse), scenariotest.Contract(t, "Timed", timed, "PROPERTY "+rule)).ExpectViolation(t, rule)
		if failure.Status != status {
			t.Errorf("%s: want the rule broken as %s, got %s", rule, status, failure.Status)
		}
	}
	// A rule that is FALSE in every state is broken in the first one. The
	// checker finds it before it looks at any.
	for kind, status := range map[string]string{"INVARIANT": "invariant-init", "PROPERTY": "implied-init"} {
		failure := scenariotest.WithContract(scenariotest.Actor(fresh, (*box).ifElse), scenariotest.Contract(t, "Fixed", "EXTENDS GoData\nNever == FALSE\nOther == TRUE\n", "INVARIANT Other", kind+" Never")).ExpectViolation(t, "Never")
		if failure.Status != status {
			t.Errorf("want %s Never broken as %s, got %s", kind, status, failure.Status)
		}
	}
	// A rule about one state says nothing about time, and is refused under
	// PROPERTY by its name.
	err := scenariotest.WithContract(scenariotest.Actor(fresh, (*box).ifElse), scenariotest.Contract(t, "Named", body, "INVARIANT Other", "PROPERTY Stored")).Check(t.Context())
	if errors.Is(err, go2tla.ErrNoChecker) {
		scenariotest.WithContract(scenariotest.Actor(fresh, (*box).ifElse), scenariotest.Contract(t, "Named", body, "INVARIANT Other")).Verify(t)
	}
	if err == nil || !strings.Contains(err.Error(), "PROPERTY Stored is a state predicate") {
		t.Errorf("want the rule Stored refused under PROPERTY, got: %v", err)
	}
}
