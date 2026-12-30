package anyheld

import (
	"testing"

	"go.kenn.io/go2tla/internal/scenariotest"
)

// A function of another package of the module may give back a value that
// keeps a pointer it was given. The check makes the value up, so it stops
// where a library may call its methods, however the value gets there.
func TestAResultThatKeepsWhatItsFunctionWasGivenStops(t *testing.T) {
	for _, form := range []struct {
		name, given string
		setup       func() *state
		run         func(*state)
	}{
		{"result", "far.Wrap(&s.n)", reading, (*state).keepResult},
		{"variable", "v", reading, (*state).keepVariable},
		{"result in a spread literal", "[]any{…}[1]", reading, (*state).keepLiteral},
		{"spread result", "far.WrapAll(&s.n)[0]", reading, (*state).keepSpread},
		{"spread variable", "values[0]", reading, (*state).keepSpreadVariable},
		{"deferred", "far.Wrap(&s.n)", reading, (*state).keepDeferred},
		{"named result", "far.WrapNamed(&s.n)", reading, (*state).keepNamed},
		{"error", "far.Fail(&s.n)", reading, (*state).keepError},
		{"field", "far.Box(&s.n).V", reading, (*state).keepField},
		{"function value", "wrap(&s.n)", reading, (*state).keepFuncValue},
		{"value passed through", "far.Pick(s.v, nil)", another, (*state).keepPicked},
		{"result passed through", "far.Pick(far.Wrap(&s.n), nil)", reading, (*state).keepPickedTwice},
		{"method", "h.Held()", reading, (*state).keepHeld},
		{"method of an interface", "h.Held()", reading, (*state).keepHeldBehind},
		{"method that gives its receiver", "c.Self()", reading, (*state).keepSelf},
	} {
		t.Run(form.name, func(t *testing.T) {
			if n := count(form.setup, form.run); n != 1 {
				t.Fatalf("Go runs the method %d times", n)
			}
			scenariotest.UnfinishedBecause(t, scenariotest.One(form.setup, form.run, "Never", never), "",
				", "+form.given+" holds a value another package of the module made, which may keep a pointer it was given. fmt.Sprint may run a method that writes through it",
				"Give the function that made it a stub, or call fmt.Sprint from a function of the package with fixed parameters and give that function a stub")
		})
	}
}

// The check makes up one entry of a map, and no slice or pointer behind a
// field or an element. It stops at a call that may keep the pointer there.
func TestAResultThatKeepsItWhereTheCheckMakesNothingUpStops(t *testing.T) {
	for _, form := range []struct {
		name, callee, where string
		run                 func(*state)
	}{
		{"entry of a map", "far.Table", "an entry of what it gives back", (*state).keepEntry},
		{"entry of a map in a variable", "far.Table", "an entry of what it gives back", (*state).keepEntryVariable},
		{"range over a map", "far.Table", "an entry of what it gives back", (*state).keepRange},
		{"map of slices", "far.Lists", "an entry of what it gives back", (*state).keepLists},
		{"slice of slices", "far.Rows", "an element of what it gives back", (*state).keepRows},
		{"slice of pointers", "far.Boxes", "an element of what it gives back", (*state).keepBoxes},
		{"slice in a field", "far.Fill", "the Values of what it gives back", (*state).keepPage},
	} {
		t.Run(form.name, func(t *testing.T) {
			if n := count(reading, form.run); n != 1 {
				t.Fatalf("Go runs the method %d times", n)
			}
			want := form.callee + " may keep a pointer it was given in " + form.where + ", which the check does not make up, and a library may run a method that writes through it. Give " + form.callee + " a stub, at keep.go:"
			scenariotest.UnfinishedBecause(t, scenariotest.One(reading, form.run, "Never", never), "", want)
		})
	}
	// Where no library is given an interface, none runs a method.
	scenariotest.Verify(t, reading, (*state).keepUngiven, "Never", never)
}

// A value built through a function that stores the pointer in it is refused
// where the pointer is given.
func TestAResultBuiltThroughAStoreIsRefused(t *testing.T) {
	if n := count(reading, (*state).keepBuilt); n != 1 {
		t.Fatalf("Go runs the method %d times", n)
	}
	scenariotest.Refused(t, scenariotest.One(reading, (*state).keepBuilt, "Never", never),
		"far.WrapBuilt is outside the package the check reads, and is given &s.n, a *int, which far.WrapBuilt writes into")
}

// A result that keeps nothing reads, though its function was given the same
// pointer, and so does one that gives back a value that holds no pointer.
func TestAResultThatKeepsNothingReads(t *testing.T) {
	for name, run := range map[string]func(*state){
		"read through the pointer": (*state).keepNothing,
		"value passed through":     (*state).keepNothingPicked,
		"method":                   (*state).keepNothingHeld,
		"entry of a map":           (*state).keepNothingEntry,
	} {
		t.Run(name, func(t *testing.T) {
			if n := count(reading, run); n != 0 {
				t.Fatalf("Go runs the method %d times", n)
			}
			scenariotest.Verify(t, reading, run, "Never", never)
			scenariotest.Breaks(t, reading, run, "NotEnds", notEnds)
		})
	}
}
