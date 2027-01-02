package ownnames

import (
	"strings"
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

type state struct {
	sum int
	ok  bool
}

func result(b *box) state { return state{b.sum, b.ok} }

func isFields(b *box) bool  { return !go2tla.Done("a") || b.sum == 1123416 && b.ok }
func notFields(b *box) bool { return !go2tla.Done("a") || b.sum != 1123416 }
func isKept(b *box) bool    { return !go2tla.Done("a") || b.sum == 123456 && b.ok }
func notKept(b *box) bool   { return !go2tla.Done("a") || !b.ok }
func isBoth(b *box) bool    { return !go2tla.Done("a") || b.sum == 339 && b.ok }
func notBoth(b *box) bool   { return !go2tla.Done("a") || b.sum != 339 }
func isLocked(b *box) bool  { return !go2tla.Done("a") || b.sum == 1 }
func notLocked(b *box) bool { return !go2tla.Done("a") || b.sum != 1 }

// A struct may have fields called as those of the model's own objects are or
// were. The check gives each what Go gives it: plain, with its address kept, in a
// struct whose own address is kept, and as a lock.
func TestFieldsCalledAsTheModelsOwn(t *testing.T) {
	scenariotest.Results(t, fresh, result, "Holds", "Fails", []scenariotest.ResultCase[*box, state]{
		{Name: "fields", Run: (*box).fields, Want: state{1123416, true}, Holds: isFields, Fails: notFields},
		{Name: "kept", Run: (*box).kept, Want: state{123456, true}, Holds: isKept, Fails: notKept},
		{Name: "both", Run: (*box).both, Want: state{339, true}, Holds: isBoth, Fails: notBoth},
		{Name: "locked", Run: (*box).locked, Want: state{1, false}, Holds: isLocked, Fails: notLocked},
	})
}

// GoField reads a field that lives in a cell. It never takes a struct for one,
// also where the struct has a field v or e.
func TestAContractReadsAFieldInACell(t *testing.T) {
	scenariotest.Checker(t)
	for name, test := range map[string]struct{ rule, why string }{
		"value":                 {`GoField(goRoot, "p.v") = 1 /\ GoField(goRoot, "p.e") = 2`, ""},
		"array":                 {`GoField(goRoot, "list") = <<0, 9>>`, ""},
		"struct":                {`goHeap[GoCell(goRoot, "in")]["v"] = 7`, ""},
		"GoField of the struct": {`GoField(goRoot, "in") = 7`, "GoRule1 failed"},
	} {
		t.Run(name, func(t *testing.T) {
			check := go2tla.Scenario[*box]{
				Setup: fresh, Actors: map[string]func(*box){"a": (*box).kept},
				Contract: scenariotest.Contract(t, "Own", "EXTENDS GoData, Integers, Sequences\nOwn == GoDone(\"a\") => "+test.rule+"\n", "INVARIANT Own"),
			}
			if test.why == "" {
				check.Verify(t)
			} else if err := check.Check(t.Context()); err == nil || !strings.Contains(err.Error(), test.why) {
				t.Errorf("want the checker to stop at the struct, got %v", err)
			}
		})
	}
}

// The text of a step names a lock by its field, whatever that is called.
func TestALockKeepsTheNameOfItsField(t *testing.T) {
	v := scenariotest.Printed(t, go2tla.Scenario[*box]{
		Setup: fresh, Actors: map[string]func(*box){"a": (*box).locked}, Rules: map[string]func(*box) bool{"Rule": notLocked},
	}, "Rule")
	text := strings.Join(v.Steps, "\n")
	for _, field := range []string{"v", "e", "c", "a", "o", "n"} {
		if !strings.Contains(text, "box.l."+field+": unlocked -> locked by a") {
			t.Errorf("the text does not name the lock %s:\n%s", field, text)
		}
	}
}
