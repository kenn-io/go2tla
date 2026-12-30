package extract_test

import (
	"context"
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/extract"
	"go.kenn.io/go2tla/internal/scenarios/follow/testdata/rings"
	"go.kenn.io/go2tla/internal/scenariotest"
)

type box = rings.Box

func openRings(t *testing.T) {
	const ring = "go.kenn.io/go2tla/internal/scenarios/follow/testdata/ring"
	entries := []string{ring + ".New", ring + ".Ring.Put", ring + ".Ring.Get", ring + ".Ring.Spare", ring + ".Ring.Full"}
	for _, name := range []string{"Global", "Closure", "Local", "Dynamic", "Slices", "Seconds", "Later", "Launch", "Guarded", "Vague", "Reads", "Tries", "Sets", "Hooks", "Sized", "Flipped", "Promotes", "Width"} {
		entries = append(entries, ring+"."+name)
	}
	extract.Open(t, []string{ring, ring + "/link"}, entries)
}

func ringCheck(setup func() *box, run func(*box), rule func(*box) bool) modelcheck.Scenario[*box] {
	s := scenariotest.One(setup, run, "Rings", rule)
	s.FollowLibrarySource = true
	return s
}

// Each actor sets OK in Go. The model must set it too, and no run may leave
// it unset.
func TestOpenedHeap(t *testing.T) {
	openRings(t)
	for name, run := range map[string]func(*box){
		"evicts": rings.Evicts, "forth": rings.Forth, "many": rings.Many, "alias": rings.Alias, "spare": rings.Spare, "errors": rings.Errors, "hookless": rings.Hookless, "constant": rings.Constant, "width": rings.Width,
	} {
		t.Run(name, func(t *testing.T) {
			if !scenariotest.Run(t, rings.Fresh, run).OK {
				t.Fatal("Go does not set OK")
			}
			ringCheck(rings.Fresh, run, rings.Observed).Verify(t, "")
			ringCheck(rings.Fresh, run, rings.Opposite).ExpectViolation(t, "", "Rings")
		})
	}
	// A ring of two keeps the first key.
	if scenariotest.Run(t, rings.Fresh, rings.Wide).OK {
		t.Fatal("Go dropped a key of a ring of two")
	}
	ringCheck(rings.Fresh, rings.Wide, rings.Observed).ExpectViolation(t, "", "Rings")
}

func TestOpenedAllocationOrder(t *testing.T) {
	openRings(t)
	s := ringCheck(rings.Fresh, rings.Forth, rings.Both)
	s.Actors["b"] = rings.Back
	s.Verify(t, "")
	s.Rules["Rings"] = rings.Neither
	s.ExpectViolation(t, "", "Rings")
}

// A rule reads the field by the representation the actors use.
func TestOpenedInRule(t *testing.T) {
	openRings(t)
	ringCheck(rings.Shared, rings.Evicts, rings.Kept).Verify(t, "")
	ringCheck(rings.Shared, rings.Evicts, rings.Lost).ExpectViolation(t, "", "Rings")
	ringCheck(rings.Shared, rings.Alias, rings.Listed).Verify(t, "")
	ringCheck(rings.Shared, rings.Alias, rings.Unlisted).ExpectViolation(t, "", "Rings")
}

func TestOpenedEdges(t *testing.T) {
	openRings(t)
	s := ringCheck(rings.Fresh, rings.Counted, rings.Observed)
	scenariotest.Refused(t, checked{s}, `add a stub for it, "ring.Ring[int, string].Count"`)
	s.Stubs = map[string]any{"ring.Ring[int, string].Count": rings.NoneCounted}
	s.Verify(t, "")
	s.Rules["Rings"] = rings.Opposite
	s.ExpectViolation(t, "", "Rings")
	// A ring that is not opened stays sampled, so either answer is there.
	ringCheck(rings.Fresh, rings.Floats, rings.Observed).ExpectViolation(t, "", "Rings")
	ringCheck(rings.Fresh, rings.Floats, rings.Opposite).ExpectViolation(t, "", "Rings")
}

// What needs a fact about the library's package refuses the check.
func TestOpenedRefusals(t *testing.T) {
	openRings(t)
	for name, tc := range map[string]struct {
		run  func(*box)
		want string
	}{
		"global":  {rings.Global, "uses total, which is no local variable"},
		"closure": {rings.Closure, "calls (func() literal)"},
		"local":   {rings.Local, "variable p is a *int"},
		"dynamic": {rings.Dynamic, "variable s is a ring.reader"},
		"slices":  {rings.Slices, "calls len(append("},
		"seconds": {rings.Seconds, "converts with int("},
		"later":   {rings.Later, "evaluates (func() literal)"},
		"held":    {rings.Held, "takes its address"},
		"guarded": {rings.Guarded, "calls errors.New on the right of && or ||"},
		"vague":   {rings.Vague, "errors.New: body outside the admission list"},
		"reads":   {rings.Reads, "r.lock is a sync.RWMutex"},
		"tries":   {rings.Tries, "r.lock is a sync.RWMutex"},
		"sets":    {rings.Sets, "hook is a callback"},
		// Only a constant argument leaves the branch out, and only in the
		// call that passes it.
		"variable": {rings.Variable, "uses total"},
		"negative": {rings.Negative, "uses total"},
		"flipped":  {rings.Flipped, "uses total"},
		"promotes": {rings.Promotes, "no decision for p.in.Lock"},
		"hooks":    {rings.Hooks, "any package may set the function h.Hook"},
		"launch":   {rings.Launch, "*ast.GoStmt"},
	} {
		t.Run(name, func(t *testing.T) {
			scenariotest.Refused(t, checked{ringCheck(rings.Shared, tc.run, rings.Observed)}, tc.want)
		})
	}
}

// checked refuses through Check, since Generate does not follow libraries.
type checked struct{ modelcheck.Scenario[*box] }

func (c checked) Generate(string) (string, error) {
	return "", c.Check(context.Background(), "")
}
