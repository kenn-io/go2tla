package anyheld

import (
	"testing"

	"go.kenn.io/go2tla/internal/scenariotest"
)

// A literal given to a library is made once in each call, as in Go: nine
// calls at one place stay within the 16 objects a caller may make there.
// Seventeen do not, so the check counts them.
func TestALiteralGivenToALibraryIsMadeOnce(t *testing.T) {
	for name, run := range map[string]func(*state){
		"spread literal": (*state).loopLiteral,
		"conversion":     (*state).loopConversion,
	} {
		t.Run(name, func(t *testing.T) {
			scenariotest.Verify(t, reading, run, "Ends", ends)
			scenariotest.Breaks(t, reading, run, "NotEnds", notEnds)
		})
	}
	const want = "this place made 16 objects"
	scenariotest.UnfinishedBecause(t, scenariotest.One(reading, (*state).loopTooOften, "Ends", ends), "", want)
}

// Each operand here gives the value that writes the first time it is read,
// and a number after. Go reads it once and runs the method, so the check
// must judge what that one read gave.
func TestAnOperandIsJudgedByItsOneRead(t *testing.T) {
	for name, run := range map[string]func(*state){
		"result":           (*state).onceResult,
		"conversion":       (*state).onceConversion,
		"index":            (*state).onceIndex,
		"spread literal":   (*state).onceLiteral,
		"spread result":    (*state).onceSpread,
		"spread slicing":   (*state).onceSlicing,
		"deferred result":  (*state).onceDeferred,
		"deferred literal": (*state).onceDeferredLiteral,
	} {
		t.Run(name, func(t *testing.T) {
			if n := count(another, run); n != 1 {
				t.Fatalf("Go runs the method %d times", n)
			}
			const want = "holds a value of type far.Counting. fmt.Sprint may run far.Counting.String"
			scenariotest.UnfinishedBecause(t, scenariotest.One(another, run, "Never", never), "", want)
		})
	}
}

// An operand read beside a call that changes it is judged by the value Go
// gives the library, whichever way the call changes it.
func TestAnOperandBesideACallThatChangesItIsJudgedAsGoReadsIt(t *testing.T) {
	for name, run := range map[string]func(*state){
		"field":            (*state).besideField,
		"index":            (*state).besideIndex,
		"conversion":       (*state).besideConversion,
		"spread literal":   (*state).besideLiteral,
		"deferred operand": (*state).besideDeferred,
	} {
		t.Run(name, func(t *testing.T) {
			if n := count(another, run); n != 0 {
				t.Fatalf("Go runs the method %d times", n)
			}
			scenariotest.Verify(t, another, run, "Never", never)
			scenariotest.Breaks(t, another, run, "NotEnds", notEnds)
		})
	}
	if n := count(reading, (*state).besideFieldPut); n != 1 {
		t.Fatalf("Go runs the method %d times", n)
	}
	const want = "s.v holds a value of type far.Counting. fmt.Sprint may run far.Counting.String"
	scenariotest.UnfinishedBecause(t, scenariotest.One(reading, (*state).besideFieldPut, "Never", never), "", want)
}
