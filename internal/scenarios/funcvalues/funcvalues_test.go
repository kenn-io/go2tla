package funcvalues

import (
	"strings"
	"testing"
	"time"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

func two(s *store) bool     { return !go2tla.Done("a") || !go2tla.Done("b") || s.n == 2 }
func one1(s *store) bool    { return !go2tla.Done("a") || s.n == 1 }
func twice(s *store) bool   { return !go2tla.Done("a") || s.n == 2 }
func none(s *store) bool    { return !go2tla.Done("a") || s.n == 0 }
func five(s *store) bool    { return !go2tla.Done("a") || s.at == 5 }
func six(s *store) bool     { return !go2tla.Done("a") || s.at == 6 }
func isOK(s *store) bool    { return !go2tla.Done("a") || s.ok }
func always(s *store) bool  { return true }
func neither(s *store) bool { return !go2tla.Done("a") || !go2tla.Done("b") || s.n == 1 }

// A value the package's code sets to no function is nil: code that checks
// it first takes the other branch, and a call through it stops the program,
// as Go's does.
func TestAValueSetToNoFunctionIsNil(t *testing.T) {
	s := fresh()
	s.guarded()
	if s.at != 5 {
		t.Fatalf("Go gives %d", s.at)
	}
	scenariotest.Verify(t, fresh, (*store).guarded, "Five", five)
	scenariotest.Breaks(t, fresh, (*store).guarded, "Six", six)
	stopped := scenariotest.Panic(t, scenariotest.One(fresh, (*store).unguarded, "Any", always), "")
	if want := "invalid memory address or nil pointer dereference"; !strings.Contains(stopped.Error(), want) {
		t.Errorf("want %q, got: %v", want, stopped)
	}
	stopped = scenariotest.Panic(t, scenariotest.One(fresh, (*store).takeFirst, "Any", always), "")
	if want := "index out of range"; !strings.Contains(stopped.Error(), want) {
		t.Errorf("want the argument's panic first, %q, got: %v", want, stopped)
	}
}

// The function lock gives back releases the lock, so two callers each
// count one. Where it forgets to, the second caller waits for good.
func TestAClosureAFunctionGaveRuns(t *testing.T) {
	scenariotest.Pair(fresh, (*store).add, "Two", two).Verify(t, "")
	scenariotest.Pair(fresh, (*store).add, "One", neither).ExpectViolation(t, "", "One")
	scenariotest.Pair(fresh, (*store).addLeaky, "Two", two).ExpectViolation(t, "", "")
}

// A callback given to a function of the package runs where it calls it,
// under its lock.
func TestACallbackRuns(t *testing.T) {
	scenariotest.Pair(fresh, (*store).addWith, "Two", two).Verify(t, "")
	scenariotest.Pair(fresh, (*store).addWith, "One", neither).ExpectViolation(t, "", "One")
}

// A closure changes the variable it captures, as in Go.
func TestAClosureSharesWhatItCaptures(t *testing.T) {
	s := fresh()
	s.counted()
	if s.n != 2 {
		t.Fatalf("Go counts %d", s.n)
	}
	scenariotest.Verify(t, fresh, (*store).counted, "Twice", twice)
	scenariotest.Breaks(t, fresh, (*store).counted, "None", none)
}

// A func field the constructor set runs, as do a method value and a
// function of another package it stored.
func TestAFieldTheConstructorSetRuns(t *testing.T) {
	scenariotest.Verify(t, withClock, (*store).stamp, "Five", five)
	scenariotest.Breaks(t, withClock, (*store).stamp, "Six", six)
	scenariotest.Verify(t, withClock, (*store).step, "One", one1)
	scenariotest.Breaks(t, withClock, (*store).step, "None", none)
	scenariotest.Verify(t, withClock, (*store).read, "OK", isOK)
	scenariotest.Breaks(t, zeroClock, (*store).read, "OK", isOK)
}

// A stub stands in for a function of the package held in a value, as it
// does for a direct call.
func TestAStubStandsInThroughAValue(t *testing.T) {
	stubbed := scenariotest.One(withClock, (*store).step, "Seven", func(s *store) bool { return !go2tla.Done("a") || s.n == 7 })
	stubbed.Stubs = map[string]any{"store.bump": func(s *store) { s.n = 7 }}
	stubbed.Verify(t, "")
	scenariotest.Breaks(t, withClock, (*store).step, "Seven", func(s *store) bool { return !go2tla.Done("a") || s.n == 7 })
}

// A method value on a nil pointer runs a method that reads none; a literal
// called from another of its type runs; a function a call gives is called
// where it is made; a literal in a method value's receiver runs.
func TestMoreShapesOfFuncValues(t *testing.T) {
	scenariotest.Verify(t, fresh, (*store).nilMethod, "OK", isOK)
	scenariotest.Verify(t, fresh, (*store).nested, "One", one1)
	scenariotest.Breaks(t, fresh, (*store).nested, "None", none)
	scenariotest.Pair(fresh, (*store).addImmediate, "Two", two).Verify(t, "")
	scenariotest.Pair(fresh, (*store).addImmediate, "One", neither).ExpectViolation(t, "", "One")
	scenariotest.Verify(t, fresh, (*store).throughRunner, "One", one1)
	scenariotest.Breaks(t, fresh, (*store).throughRunner, "None", none)
	scenariotest.Refused(t, scenariotest.One(fresh, (*store).interfaceMethod, "Any", always),
		"w.work is a method value of an interface, which a scenario check does not read yet")
}

// A nil function value stops the program, as in Go, and a closure that
// calls itself ends the check where it does.
func TestWhatAFuncValueStopsOrRefuses(t *testing.T) {
	scenariotest.PanicWithPrefix(t, scenariotest.One(fresh, (*store).callNil, "Any", always), "",
		"panic: runtime error: invalid memory address or nil pointer dereference")
	scenariotest.UnfinishedBecause(t, scenariotest.One(fresh, (*store).recurse, "Any", always), "",
		"is already running, and a scenario check does not read a function that reaches itself")
}

// A chain of func fields, each calling the next, reads in time: each call
// runs the one function its field is set to.
func TestAChainOfFuncFieldsReadsInTime(t *testing.T) {
	run := func(name string, rule func(*chain) bool) go2tla.Scenario[*chain] {
		return scenariotest.One(newChain, (*chain).run, name, rule)
	}
	start := time.Now()
	if _, err := run("One", func(c *chain) bool { return true }).Generate("X"); err != nil {
		t.Fatal(err)
	}
	if took := time.Since(start); took > 10*time.Second {
		t.Errorf("reading the chain took %s", took)
	}
	run("One", func(c *chain) bool { return !go2tla.Done("a") || c.n == 1 }).Verify(t, "")
	run("Zero", func(c *chain) bool { return !go2tla.Done("a") || c.n == 0 }).ExpectViolation(t, "", "Zero")
}

// A func value the check cannot follow to where it was set is refused,
// naming the call.
func TestAnUnfollowedFuncValueIsRefused(t *testing.T) {
	scenariotest.Refused(t, scenariotest.One(fresh, (*store).unknownSource, "Any", always),
		"f is a call through a value that holds a function, and the check cannot tell which function it runs: hooks[\"a\"] gives it, which the check does not follow")
}

// A callback set by a struct literal in order, a method value converted to
// a named func type, a callback passed through an interface's method, and
// a release a function returns beside an error all run.
func TestFuncValuesFollowedToWhereTheyWereSet(t *testing.T) {
	for name, run := range map[string]func(*store){"positional": (*store).throughPositional, "converted": (*store).converted, "interface": (*store).throughInterface} {
		t.Run(name, func(t *testing.T) {
			scenariotest.Verify(t, fresh, run, "One", one1)
			scenariotest.Breaks(t, fresh, run, "None", none)
		})
	}
	scenariotest.Pair(fresh, (*store).addAcquired, "Two", two).Verify(t, "")
	scenariotest.Pair(fresh, (*store).addAcquired, "One", neither).ExpectViolation(t, "", "One")
}

// Both results of one function reach a helper, and a wrapper that returns
// what another call gives passes its release on.
func TestEveryResultOfAFactoryIsFollowed(t *testing.T) {
	for _, run := range []func(*store){(*store).pair, (*store).declaredPair, (*store).addForwarded} {
		scenariotest.Pair(fresh, run, "Two", two).Verify(t, "")
		scenariotest.Pair(fresh, run, "One", neither).ExpectViolation(t, "", "One")
	}
}

// A release an interface's method gives back is followed into the types
// of the package that implement it: guard's releases the lock, so two
// callers each count one; leakyGuard's forgets, so the second waits for
// good.
func TestAReleaseAnInterfaceGivesRuns(t *testing.T) {
	scenariotest.Pair(fresh, (*store).addGuarded, "Two", two).Verify(t, "")
	scenariotest.Pair(fresh, (*store).addGuarded, "One", neither).ExpectViolation(t, "", "One")
	scenariotest.Pair(fresh, (*store).addLeaky2, "Two", two).ExpectViolation(t, "", "")
}

// A stub for a method stands in where the method is called directly, and
// the release the stub returns runs there. A call through an interface runs
// the method's own body, so its own release runs there.
func TestAStubOfAMethodAndAnInterfaceCall(t *testing.T) {
	stubbed := func(run func(*store), name string, rule func(*store) bool) go2tla.Scenario[*store] {
		s := scenariotest.Pair(fresh, run, name, rule)
		s.Stubs = map[string]any{"guard.acquire": func(g *guard) (func(), error) {
			return func() {
				var m map[string]int
				m["released"] = 1
			}, nil
		}}
		return s
	}
	stubbed((*store).addGuarded, "Two", two).Verify(t, "")
	scenariotest.PanicWithPrefix(t, stubbed((*store).addDirect, "Any", func(s *store) bool { return true }), "",
		"panic: assignment to entry in nil map")
}

// A method value holds the integer past 32 bits it was made on.
func TestAMethodValueOnALargeInteger(t *testing.T) {
	s := fresh()
	s.largeMethod()
	if !s.ok {
		t.Fatal("Go calls 1<<32 small")
	}
	scenariotest.Verify(t, fresh, (*store).largeMethod, "OK", isOK)
	scenariotest.Breaks(t, fresh, (*store).largeMethod, "NotOK", func(s *store) bool { return !go2tla.Done("a") || !s.ok })
}
