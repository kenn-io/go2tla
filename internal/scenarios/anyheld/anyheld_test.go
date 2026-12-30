package anyheld

import (
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

func never(s *state) bool   { return s.n == 0 }
func ends(s *state) bool    { return !modelcheck.Done("a") || s.done }
func notEnds(s *state) bool { return !modelcheck.Done("a") || !s.done }

// count runs the function for real and gives how often a library ran a
// method that writes.
func count(setup func() *state, run func(*state)) int {
	s := setup()
	run(s)
	return s.n
}

// forms are the ways a call gives a library what an interface holds, with
// the name the check gives the value.
var forms = []struct {
	name, given string
	run         func(*state)
}{
	{"variable", "v", (*state).printVariable},
	{"result", "s.held()", (*state).printResult},
	{"index", "s.values[1]", (*state).printIndex},
	{"conversion", "any(s.v)", (*state).printConversion},
	{"spread variable", "args[1]", (*state).printSpread},
	{"spread result", "s.all()[1]", (*state).printSpreadResult},
	{"spread literal", "[]any{…}[1]", (*state).printSpreadLiteral},
	{"spread append", "append([]any{…}, s.v)[1]", (*state).printSpreadAppend},
	{"spread slicing", "s.values[1:][0]", (*state).printSpreadSlicing},
	{"deferred result", "s.held()", (*state).deferThenClear},
	{"deferred spread result", "s.all()[1]", (*state).deferSpreadResult},
	{"deferred spread literal", "[]any{…}[1]", (*state).deferSpreadLiteral},
}

// Go runs the String that writes in each form, whichever package of the
// module declares its type. The check does not, so it stops, and names the
// value, its type, the method and what to do.
func TestAValueThatWritesStopsTheCheckInEveryForm(t *testing.T) {
	for _, value := range []struct {
		name, want string
		setup      func() *state
	}{
		{"this package", " holds a value of type tally. fmt.Sprint may run tally.String, which stores into *t.at at anyheld.go:", near},
		{"another package", " holds a value of type far.Counting. fmt.Sprint may run far.Counting.String, which stores into *c.At at far.go:", another},
	} {
		for _, form := range forms {
			t.Run(value.name+"/"+form.name, func(t *testing.T) {
				if n := count(value.setup, form.run); n != 1 {
					t.Fatalf("Go runs the method %d times", n)
				}
				scenariotest.UnfinishedBecause(t, scenariotest.One(value.setup, form.run, "Never", never), "",
					", "+form.given+value.want, "Pass a value whose methods only read, or call fmt.Sprint from a function of the package with fixed parameters and give that function a stub")
			})
		}
	}
}

// The same calls read where the value is of a type of another package
// whose String only reads.
func TestAValueThatOnlyReadsReadsInEveryForm(t *testing.T) {
	for _, form := range forms {
		t.Run(form.name, func(t *testing.T) {
			scenariotest.Verify(t, reading, form.run, "Ends", ends)
			scenariotest.Breaks(t, reading, form.run, "NotEnds", notEnds)
		})
	}
}

// A deferred call is given the value held at the defer statement, so one
// given a number reads, though the same call would print a value that
// writes where the function returns.
func TestADeferredCallIsGivenWhatTheDeferStatementRead(t *testing.T) {
	if n := count(another, (*state).deferThenHold); n != 0 {
		t.Fatalf("Go runs the method %d times", n)
	}
	scenariotest.Verify(t, another, (*state).deferThenHold, "Never", never)
	scenariotest.Breaks(t, another, (*state).deferThenHold, "NotEnds", notEnds)
}

// A type declared in a function, and a slice whose elements a library
// prints, are judged as any type an interface holds is.
func TestATypeNoPackageScopeNamesIsJudged(t *testing.T) {
	for _, test := range []struct {
		run  func(*state)
		want string
	}{
		{(*state).printLocal, "v holds a value of type here. fmt.Sprint may run far.Counting.String"},
		{(*state).printNested, "v holds a value of type []far.Counting. fmt.Sprint may run far.Counting.String"},
	} {
		if n := count(reading, test.run); n != 1 {
			t.Fatalf("Go runs the method %d times", n)
		}
		scenariotest.UnfinishedBecause(t, scenariotest.One(reading, test.run, "Never", never), "", test.want)
	}
}

// A value a library keeps may pass a call on to a handler of another
// package of the module, which must only read too.
func TestAKeptValueThatMayPassACallOnToAnotherPackageIsRefused(t *testing.T) {
	if n := count(reading, (*state).serveKept); n != 1 {
		t.Fatalf("Go runs the handler %d times", n)
	}
	scenariotest.Refused(t, scenariotest.One(reading, (*state).serveKept, "Never", never),
		"wrapping.ServeHTTP calls ServeHTTP on an interface, which may hold a far.Serving, and far.Serving.ServeHTTP stores into *s.At at far.go:")
}
