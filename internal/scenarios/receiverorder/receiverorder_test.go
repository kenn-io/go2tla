package receiverorder

import (
	"testing"

	"go.kenn.io/go2tla"
)

func on(run func(*state), stubs map[string]any, name string, rule func(*state) bool) modelcheck.Scenario[*state] {
	return modelcheck.Scenario[*state]{Setup: fresh, Actors: map[string]func(*state){"a": run}, Rules: map[string]func(*state) bool{name: rule}, Stubs: stubs}
}

// stubbed is what a stub adds to the id it gives, so a rule tells a stub
// that ran from the method it stands in for.
const stubbed = 10

func onBefore(s *state) bool   { return !modelcheck.Done("a") || s.got == before }
func onAfter(s *state) bool    { return !modelcheck.Done("a") || s.got == after }
func stubBefore(s *state) bool { return !modelcheck.Done("a") || s.got == before+stubbed }
func stubAfter(s *state) bool  { return !modelcheck.Done("a") || s.got == after+stubbed }

func stubValue1(t target, _ int) int       { return t.id + stubbed }
func stubValue2(t target, _, _ int) int    { return t.id + stubbed }
func stubPointer1(t *target, _ int) int    { return t.id + stubbed }
func stubPointer2(t *target, _, _ int) int { return t.id + stubbed }

// ran names the object a method ran on, with the rule that says so for the
// method and the one that says so for its stub.
type ran struct {
	name         string
	method, stub func(*state) bool
}

// The Go specification leaves open whether a field a method is called on is
// read before or after a call among the arguments. gc reads it after, and
// the model must too. Each fixture runs in Go first, so a compiler that
// changes the order fails here. The controls keep the object in a variable.
func TestAMethodRunsOnWhatACallAmongItsArgumentsLeft(t *testing.T) {
	stubs := map[string]any{
		"target.byValue1":   stubValue1,
		"target.byValue2":   stubValue2,
		"target.byPointer1": stubPointer1,
		"target.byPointer2": stubPointer2,
	}
	left, kept := ran{"After", onAfter, stubAfter}, ran{"Before", onBefore, stubBefore}
	for _, test := range []struct {
		name string
		run  func(*state)
		want int
		// stub is whether the method is one of target's, which a stub
		// stands in for.
		stub bool
	}{
		{"a value receiver on a value, one result", (*state).valueOne, after, true},
		{"a value receiver on a value, several results", (*state).valuePair, after, true},
		{"a value receiver through a pointer, one result", (*state).derefOne, after, true},
		{"a value receiver through a pointer, several results", (*state).derefPair, after, true},
		{"a pointer receiver, one result", (*state).pointerOne, after, true},
		{"a pointer receiver, several results", (*state).pointerPair, after, true},
		{"an interface that holds the same type, one result", (*state).heldOne, after, false},
		{"an interface that holds the same type, several results", (*state).heldPair, after, false},
		{"an interface that holds another type, one result", (*state).kindOne, after, false},
		{"an interface that holds another type, several results", (*state).kindPair, after, false},
		{"a value kept in a variable", (*state).keptValue, before, true},
		{"a pointer kept in a variable", (*state).keptPointer, before, true},
		{"an interface kept in a variable, the same type", (*state).keptHeld, before, false},
		{"an interface kept in a variable, another type", (*state).keptKind, before, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			s := fresh()
			test.run(s)
			if s.got != test.want {
				t.Fatalf("Go ran the method on object %d, want %d (%d is from before the call among the arguments, %d is the one it put there): if this compiler reads a method's receiver in another order, the model must follow it", s.got, test.want, before, after)
			}
			holds, broken := left, kept
			if test.want == before {
				holds, broken = kept, left
			}
			on(test.run, nil, holds.name, holds.method).Verify(t, "")
			on(test.run, nil, broken.name, broken.method).ExpectViolation(t, "", broken.name)
			if test.stub {
				on(test.run, stubs, holds.name, holds.stub).Verify(t, "")
				on(test.run, stubs, broken.name, broken.stub).ExpectViolation(t, "", broken.name)
			}
		})
	}
}
