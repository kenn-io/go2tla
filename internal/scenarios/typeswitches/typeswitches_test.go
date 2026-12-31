package typeswitches

import (
	"testing"

	"go.kenn.io/go2tla/internal/scenariotest"
)

// A type switch takes the case of the type the interface holds, and its
// variable holds the value as that type, as in Go. Each control holds
// another type and stores another number, in Go and in the model.
func TestATypeSwitchTakesTheCaseGoTakes(t *testing.T) {
	scenariotest.Stores42(t, fresh, func(b *box) int { return b.out }, []scenariotest.StoreCase[*box]{
		{"pointer types", (*box).pointer, (*box).pointerControl},
		{"nil and default", (*box).none, (*box).noneControl},
		{"struct types held by value", (*box).byValue, (*box).byValueControl},
		{"basic types", (*box).anInt, (*box).anIntControl},
		{"a case of two types", (*box).severalMatch, (*box).severalControl},
		{"no variable, with an init statement", (*box).noVariable, (*box).noVariableControl},
		{"a break in a case", (*box).breaks, (*box).breaksControl},
		{"a generic function", (*box).generic, (*box).genericControl},
	})
}

// A case of an interface type is taken where the value has its methods.
// The fixtures of internal/scenarios/ifaceasserts hold the controls.
func TestATypeSwitchCaseOfAnInterfaceIsRead(t *testing.T) {
	scenariotest.WithContract(scenariotest.Actor(fresh, (*box).anInterface), scenariotest.Stored(t, 42)).Verify(t)
	scenariotest.WithContract(scenariotest.Actor(fresh, (*box).anInterface), scenariotest.Stored(t, 0)).ExpectViolation(t, "Stored")
}

// A type switch on an error a call outside the package returned ends the
// check without a verdict, since the error may hold any of the types.
func TestATypeSwitchOnAnOutsideErrorIsNotGuessed(t *testing.T) {
	// The nil error Atoi may return stores -1, a branch the check reads.
	scenariotest.UnfinishedBecause(t, scenariotest.WithContract(scenariotest.Actor(fresh, (*box).outside), scenariotest.Stored(t, -1)),
		"this type switch asks what a call outside the package returned")
}

// Setup may start with a type switch on a call.
func TestSetupStartsWithATypeSwitchOnACall(t *testing.T) {
	check := scenariotest.Actor(switchedSetup, func(*box) {})
	scenariotest.WithContract(check, scenariotest.Stored(t, 42)).Verify(t)
	scenariotest.WithContract(check, scenariotest.Stored(t, 41)).ExpectViolation(t, "Stored")
}
