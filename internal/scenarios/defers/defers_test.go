package defers

import (
	"strconv"
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

// pair runs two callers of one function on one counter.
func pair(run func(*counter)) modelcheck.Scenario[*counter] {
	return scenariotest.TwoActors(fresh, run, run)
}

// A deferred unlock lets the lock go when the function returns, so the
// update under it is never lost. Each control lets the lock go in between.
func TestADeferredUnlockHoldsTheLockToTheReturn(t *testing.T) {
	contract := scenariotest.Contract(t, "Counted", "EXTENDS GoData\nCounted == GoDone(\"First\") /\\ GoDone(\"Second\") => goHeap[goRoot][\"n\"] = 2\n", "INVARIANT Counted")
	pair((*counter).add).Verify(t, contract)
	pair((*counter).addRelocked).ExpectViolation(t, contract, "Counted")
	// get returns under its lock and lets it go after: its caller then
	// locks again, so the add is not atomic.
	pair((*counter).addViaGet).ExpectViolation(t, contract, "Counted")
	// The same with the unlock in a deferred literal.
	pair((*counter).addInALiteral).Verify(t, contract)
	pair((*counter).addAfterTheUnlock).ExpectViolation(t, contract, "Counted")
}

// Deferred calls run when the function returns, the last one deferred
// first, on every way out, and a defer that did not run arms nothing. Each
// function runs in Go too, and the model must store what Go stores.
func TestDeferredCallsRunAsGoRunsThem(t *testing.T) {
	for name, run := range map[string]func(*counter){
		"the last defer first":                (*counter).twoDefers,
		"a defer that did not run":            (*counter).skipped,
		"every way out":                       (*counter).early,
		"each call arms its own":              (*counter).twice,
		"a literal sets a result":             (*counter).storeResult,
		"a literal reads late":                (*counter).readsLate,
		"a return in a literal ends it alone": (*counter).returnsEarly,
		"a constant of another package":       (*counter).importedConstant,
		"the receiver read at the defer":      (*counter).receiverChanges,
		"an argument read at the defer":       (*counter).argumentIsAField,
		"a struct copied at the defer":        (*counter).structChanges,
		"a named result read at the defer":    (*counter).callNamedResult,
		"a literal with a parameter":          (*counter).literalWithAParameter,
		"a mutex in a local struct":           (*counter).localLock,
		"a defer in an else branch":           (*counter).elseThenAfter,
		"a defer in a case":                   (*counter).caseThenAfter,
	} {
		t.Run(name, func(t *testing.T) {
			c := fresh()
			run(c)
			rule := func(name, op string) string {
				return scenariotest.Contract(t, name, "EXTENDS GoData\n"+name+" == GoDone(\"A\") => goHeap[goRoot][\"out\"] "+op+" "+strconv.Itoa(c.out)+"\n", "INVARIANT "+name)
			}
			check := scenariotest.Actor(fresh, run)
			check.Verify(t, rule("AsGo", "="))
			check.ExpectViolation(t, rule("NotGo", "#"), "NotGo")
		})
	}
}

// What the model does not read is refused, with what to do instead.
func TestADeferTheModelDoesNotReadIsRefused(t *testing.T) {
	for _, test := range []struct {
		run  func(*counter)
		want string
	}{
		{(*counter).inALoop, "does not read defer inside a loop, whose calls all wait for the function to return: where each belongs to one turn, move the loop's body"},
		{(*counter).deferInALiteral, "does not read a defer inside a deferred function literal"},
		{(*counter).literalWithAResult, "does not read a deferred function literal that returns values"},
		{(*counter).literalGivenTwoResults, "only when each parameter is given one argument"},
		{(*counter).packageMutex, "shared.Mu is not a field the check can read"},
		{(*counter).variadicLiteral, "with a variable number of parameters: give it fixed parameters"},
		{(*counter).callAgain, "is already running, and a scenario check does not read a function that reaches itself"},
	} {
		t.Run(test.want, func(t *testing.T) {
			scenariotest.Refused(t, scenariotest.Actor(fresh, test.run), test.want)
		})
	}
}
