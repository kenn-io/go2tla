package app

import (
	"strings"
	"testing"

	"go.kenn.io/go2tla"
)

func check(run func(*box), rule func(*box) bool) modelcheck.Scenario[*box] {
	return modelcheck.Scenario[*box]{Setup: fresh, Actors: map[string]func(*box){"a": run}, Rules: map[string]func(*box) bool{"Rule": rule}}
}

func one(s *box) bool  { return !s.done || s.n == 1 }
func zero(s *box) bool { return !s.done || s.n == 0 }

// The library receives from the channel the struct holds, given it by a
// helper or by the scenario itself: Go leaves the
// channel empty, so a model that read the call would keep the value
// there and prove one.
func TestAStructOfAChannelIsRefused(t *testing.T) {
	for name, test := range map[string]struct {
		run  func(*box)
		want string
	}{
		"drain":        {(*box).drain, "helper.Drain is outside the package the check reads"},
		"drainGeneric": {(*box).drainGeneric, "helper.DrainGeneric is outside the package the check reads"},
		"direct":       {(*box).direct, "dep.Consume is outside the package the check reads"},
	} {
		b := fresh()
		test.run(b)
		if b.n != 0 {
			t.Fatalf("%s: Go gives %d", name, b.n)
		}
		_, err := check(test.run, one).Generate("X")
		if err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("%s: want %q, got: %v", name, test.want, err)
		}
	}
}

// A struct of a number is read as it was: the channel keeps its value.
func TestAStructOfANumberIsRead(t *testing.T) {
	b := fresh()
	(*box).counted(b)
	if b.n != 1 {
		t.Fatalf("Go gives %d", b.n)
	}
	check((*box).counted, one).Verify(t, "")
	check((*box).counted, zero).ExpectViolation(t, "", "Rule")
}
