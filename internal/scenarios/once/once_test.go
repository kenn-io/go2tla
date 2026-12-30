package once

import (
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

type actors = map[string]func(*cache)

func check(setup func() *cache, a actors, rules map[string]func(*cache) bool) modelcheck.Scenario[*cache] {
	return modelcheck.Scenario[*cache]{Setup: setup, Actors: a, Rules: rules}
}

func loadedOnce(c *cache) bool { return c.loads <= 1 }
func neverStale(c *cache) bool { return c.stale == 0 }
func loadedOnceDone(c *cache) bool {
	return !modelcheck.Done("a") || !modelcheck.Done("b") || c.loads == 1
}

// Exactly one caller runs the function, and a caller that comes while it
// runs waits until it returns: none reads the value before it is loaded.
func TestOneCallerRunsAndTheOthersWait(t *testing.T) {
	rules := map[string]func(*cache) bool{"Once": loadedOnce, "Fresh": neverStale, "Loaded": loadedOnceDone}
	check(fresh, actors{"a": (*cache).get, "b": (*cache).get}, rules).Verify(t, "")
	check(fresh, actors{"a": (*cache).getLiteral, "b": (*cache).getLiteral}, rules).Verify(t, "")
	check(withShared, actors{"a": (*cache).byPointer, "b": (*cache).byPointer}, rules).Verify(t, "")
}

// Controls: without the Once, two callers can both load, and a caller
// that does not wait for the load reads the value before it is there.
func TestWithoutTheOnce(t *testing.T) {
	check(fresh, actors{"a": (*cache).getUnguarded, "b": (*cache).getUnguarded},
		map[string]func(*cache) bool{"Once": loadedOnce}).ExpectViolation(t, "", "Once")
	noWait := actors{"a": (*cache).getNoWait, "b": (*cache).getNoWait}
	check(fresh, noWait, map[string]func(*cache) bool{"Once": loadedOnce}).Verify(t, "")
	check(fresh, noWait, map[string]func(*cache) bool{"Fresh": neverStale}).ExpectViolation(t, "", "Fresh")
}

// A Once Setup ran is done: the callers do not run the function again.
func TestSetupRunsTheOnce(t *testing.T) {
	a := actors{"a": (*cache).get, "b": (*cache).get}
	check(loaded, a, map[string]func(*cache) bool{"Once": loadedOnce, "Fresh": neverStale}).Verify(t, "")
	check(loaded, a, map[string]func(*cache) bool{"None": func(c *cache) bool { return c.loads == 0 }}).ExpectViolation(t, "", "None")
}

// Do called from the function Do runs waits for itself, as in Go.
func TestDoInsideDoDeadlocks(t *testing.T) {
	scenariotest.Deadlock(t, check(fresh, actors{"a": (*cache).again}, map[string]func(*cache) bool{"Any": func(c *cache) bool { return true }}), "")
}

// A Once that is a local variable is one Once for the goroutines that
// capture it.
func TestALocalOnceIsShared(t *testing.T) {
	rules := map[string]func(*cache) bool{"Once": loadedOnce, "Fresh": neverStale}
	check(fresh, actors{"a": (*cache).fanOut}, rules).Verify(t, "")
	check(fresh, actors{"a": (*cache).fanOutUnguarded}, map[string]func(*cache) bool{"Once": loadedOnce}).ExpectViolation(t, "", "Once")
}

type pactors = map[string]func(*pool)

func pcheck(setup func() *pool, a pactors, name string, rule func(*pool) bool) modelcheck.Scenario[*pool] {
	return modelcheck.Scenario[*pool]{Setup: setup, Actors: a, Rules: map[string]func(*pool) bool{name: rule}}
}

func releasedOnce(p *pool) bool { return p.held >= 0 && p.released <= 1 }

// A function sync.OnceFunc makes runs what it wraps once, however often
// and by however many callers it is called.
func TestOnceFuncRunsOnce(t *testing.T) {
	pcheck(newPool, pactors{"a": (*pool).releaseTwice}, "Once", releasedOnce).Verify(t, "")
	pcheck(newPool, pactors{"a": (*pool).releasePlainTwice}, "Once", releasedOnce).ExpectViolation(t, "", "Once")
	two := pactors{"a": (*pool).callRelease, "b": (*pool).callRelease}
	pcheck(shared, two, "Once", releasedOnce).Verify(t, "")
	pcheck(sharedPlain, two, "Once", releasedOnce).ExpectViolation(t, "", "Once")
}

// OnceValue and OnceValues load once, and every caller gets what the one
// load returned.
func TestOnceValueLoadsOnce(t *testing.T) {
	once := func(p *pool) bool { return p.stale == 0 }
	loadsOnce := func(p *pool) bool { return p.loads <= 1 }
	for _, a := range []pactors{
		{"a": (*pool).readValue, "b": (*pool).readValue},
		{"a": (*pool).readPair, "b": (*pool).readPair},
	} {
		pcheck(cached, a, "Fresh", once).Verify(t, "")
		pcheck(cached, a, "Once", loadsOnce).Verify(t, "")
		pcheck(uncached, a, "Once", loadsOnce).ExpectViolation(t, "", "Once")
	}
}

// Each function sync.OnceFunc makes has its own Once.
func TestEachOnceFuncHasItsOwnOnce(t *testing.T) {
	both := func(p *pool) bool { return !modelcheck.Done("a") || p.released == 2 && p.held == 0 }
	pcheck(newPool, pactors{"a": (*pool).twoReleases}, "Both", both).Verify(t, "")
	pcheck(newPool, pactors{"a": (*pool).twoReleases}, "One", func(p *pool) bool { return !modelcheck.Done("a") || p.released == 1 }).ExpectViolation(t, "", "One")
}

// A panic in the function Do runs stops the program.
func TestAPanicInDoStops(t *testing.T) {
	scenariotest.PanicContaining(t, check(fresh, actors{"a": (*cache).panics}, map[string]func(*cache) bool{"Any": func(c *cache) bool { return true }}), "",
		"assignment to entry in nil map")
}

// Type arguments written out read as inferred ones do.
func TestExplicitTypeArguments(t *testing.T) {
	a := pactors{"a": (*pool).readValue, "b": (*pool).readPair}
	pcheck(explicit, a, "Fresh", func(p *pool) bool { return p.stale == 0 }).Verify(t, "")
	pcheck(explicit, a, "Twice", func(p *pool) bool { return p.loads < 2 }).ExpectViolation(t, "", "Twice")
}

// A caller of a function OnceFunc made waits while another runs it.
func TestOnceFuncCallersWait(t *testing.T) {
	onTime := map[string]func(*gate) bool{"OnTime": func(g *gate) bool { return g.early == 0 }}
	two := map[string]func(*gate){"a": (*gate).pass, "b": (*gate).pass}
	modelcheck.Scenario[*gate]{Setup: gated, Actors: two, Rules: onTime}.Verify(t, "")
	modelcheck.Scenario[*gate]{Setup: claimedGate, Actors: two, Rules: onTime}.ExpectViolation(t, "", "OnTime")
}

// Do promoted from an embedded *sync.Once is refused, naming the Once.
func TestAnEmbeddedOncePointerIsRefused(t *testing.T) {
	scenariotest.Refused(t, check(fresh, actors{"a": (*cache).promoted}, map[string]func(*cache) bool{"Any": func(c *cache) bool { return true }}),
		"is a method of a *sync.Once embedded in a struct, which a scenario check does not read yet: embed the sync.Once itself")
}
