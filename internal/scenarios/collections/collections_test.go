package collections

import (
	"strings"
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

func isOK(s *store) bool   { return !s.done || s.ok }
func kept(s *store) bool   { return !s.done || (s.n == 1 && s.ok) }
func always(s *store) bool { return true }

// goGives runs a fixture in Go and requires the answer the model is held to.
func goGives(t *testing.T, run func(*store), ok bool, n int) {
	t.Helper()
	s := fresh()
	run(s)
	if s.ok != ok || (n >= 0 && s.n != n) {
		t.Fatalf("Go gives ok %v, n %d", s.ok, s.n)
	}
}

// slices.Clone gives a new array, so a change to the clone leaves the
// original; a second slice of the same array shares it. A nil slice
// clones to nil.
func TestSlicesClone(t *testing.T) {
	goGives(t, (*store).snapshot, true, -1)
	goGives(t, (*store).alias, false, -1)
	goGives(t, (*store).sized, false, -1)
	goGives(t, (*store).cloneNil, true, -1)
	scenariotest.Verify(t, fresh, (*store).snapshot, "OK", isOK)
	scenariotest.Breaks(t, fresh, (*store).alias, "OK", isOK)
	scenariotest.Breaks(t, fresh, (*store).sized, "OK", isOK)
	scenariotest.Verify(t, fresh, (*store).cloneNil, "OK", isOK)
}

// slices.Equal compares the lengths and then each element.
func TestSlicesEqual(t *testing.T) {
	goGives(t, (*store).same, true, -1)
	goGives(t, (*store).differ, false, -1)
	goGives(t, (*store).longer, false, -1)
	scenariotest.Verify(t, fresh, (*store).same, "OK", isOK)
	scenariotest.Breaks(t, fresh, (*store).differ, "OK", isOK)
	scenariotest.Breaks(t, fresh, (*store).longer, "OK", isOK)
}

// maps.Clone gives a new map; a second name for a map shares it.
func TestMapsClone(t *testing.T) {
	goGives(t, (*store).mapSnapshot, true, 1)
	goGives(t, (*store).mapAlias, true, 2)
	goGives(t, (*store).mapSized, false, 1)
	scenariotest.Verify(t, fresh, (*store).mapSnapshot, "Kept", kept)
	scenariotest.Breaks(t, fresh, (*store).mapAlias, "Kept", kept)
	scenariotest.Breaks(t, fresh, (*store).mapSized, "Kept", kept)
}

// maps.Copy puts every entry of one map in another, and stops the program
// where the other is nil.
func TestMapsCopy(t *testing.T) {
	goGives(t, (*store).copyInto, true, -1)
	goGives(t, (*store).copyEmpty, false, -1)
	scenariotest.Verify(t, fresh, (*store).copyInto, "OK", isOK)
	scenariotest.Breaks(t, fresh, (*store).copyEmpty, "OK", isOK)
	scenariotest.PanicWithPrefix(t, scenariotest.One(fresh, (*store).copyIntoNil, "Any", always), "",
		"panic: assignment to entry in nil map")
}

// maps.Copy writes the source's value over the destination's, and leaves
// the destination's other entries.
func TestMapsCopyOverwrites(t *testing.T) {
	goGives(t, (*store).overwrite, true, -1)
	goGives(t, (*store).overwriteFalse, false, -1)
	scenariotest.Verify(t, fresh, (*store).overwrite, "OK", isOK)
	scenariotest.Breaks(t, fresh, (*store).overwriteFalse, "OK", isOK)
}

func pruning(run func(*pruner)) modelcheck.Scenario[*pruner] {
	return scenariotest.One(newPruner, run, "OK", prunedOK)
}

func prunedOK(p *pruner) bool { return !p.done || p.ok }

// slices.DeleteFunc runs its function on each element, in order, keeps the
// ones it returns false for at the front of the same array and sets the
// rest to their zero value, as Go does. maps.DeleteFunc deletes the entries
// it returns true for.
func TestDeleteFunc(t *testing.T) {
	for _, test := range []struct {
		run func(*pruner)
		ok  bool
	}{
		{(*pruner).dropEven, true},
		{(*pruner).dropEvenControl, false},
		{(*pruner).dropAbove, true},
		{(*pruner).dropNil, true},
		{(*pruner).dropOld, true},
		{(*pruner).dropOldControl, false},
		{(*pruner).rewrite, true},
		{(*pruner).rewriteControl, false},
		{(*pruner).dropOldExplicit, true},
	} {
		p := newPruner()
		test.run(p)
		if p.ok != test.ok {
			t.Fatalf("Go gives ok %v", p.ok)
		}
		if test.ok {
			pruning(test.run).Verify(t, "")
		} else {
			pruning(test.run).ExpectViolation(t, "", "OK")
		}
	}
	scenariotest.Refused(t, pruning((*pruner).dropSpaces),
		"is given unicode.IsSpace, and the check runs a function given to slices.DeleteFunc only where it is a function literal or a function of the package with no stub")
}

func notFirstA(p *pruner) bool { return !p.done || p.first != "a" }
func notFirstB(p *pruner) bool { return !p.done || p.first != "b" }
func notFirstC(p *pruner) bool { return !p.done || p.first != "c" }

// maps.DeleteFunc gives the function the entries in any order: each key
// comes first in some run.
func TestMapsDeleteFuncTakesAnyOrder(t *testing.T) {
	for name, rule := range map[string]func(*pruner) bool{"NotA": notFirstA, "NotB": notFirstB, "NotC": notFirstC} {
		scenariotest.Breaks(t, newPruner, (*pruner).visitFirst, name, rule)
	}
}

// An entry created while maps.DeleteFunc ranges over the map, which Go may
// visit or skip, ends the check.
func TestMapsDeleteFuncThatGrowsTheMapEndsTheCheck(t *testing.T) {
	scenariotest.UnfinishedBecause(t, pruning((*pruner).grow), "",
		"an entry was created in the map while maps.DeleteFunc ranged over it")
}

func TestDeleteRange(t *testing.T) {
	for _, run := range []func(*pruner){(*pruner).deleteRange, (*pruner).copyRange, (*pruner).deleteEdges, (*pruner).deletePointers} {
		p := newPruner()
		run(p)
		if !p.ok {
			t.Fatal(p)
		}
		pruning(run).Verify(t, "")
	}
	p := newPruner()
	p.deleteControl()
	if p.ok {
		t.Fatal(p)
	}
	pruning((*pruner).deleteControl).ExpectViolation(t, "", "OK")
	failure := scenariotest.Panic(t, pruning((*pruner).deletePastLength), "")
	if got := failure.State["fatal error"]; !strings.HasPrefix(got, "panic: runtime error: slice bounds out of range [:3:2] at ") {
		t.Fatal(got)
	}
}
