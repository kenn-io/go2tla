package values

import (
	"strings"
	"testing"

	"go.kenn.io/go2tla/internal/scenariotest"
)

func fresh() *box { return &box{} }

func TestTheModelStoresWhatGoStores(t *testing.T) {
	scenariotest.Stores42(t, fresh, func(b *box) int { return b.out }, []scenariotest.StoreCase[*box]{
		{"if and else", (*box).ifElse, (*box).ifElseControl},
		{"a for loop with a counter", (*box).forLoop, (*box).forLoopControl},
		{"continue and break", (*box).continued, (*box).continuedControl},
		{"a switch on a value, with fallthrough", (*box).switchValue, (*box).switchValueControl},
		{"a switch whose default is not last", (*box).switchDefault, (*box).switchDefaultControl},
		{"a switch on conditions", (*box).switchConditions, (*box).switchConditionsControl},
		{"a switch with an initializer", (*box).switchInit, (*box).switchInitControl},
		{"a labeled break", (*box).labeledBreak, (*box).labeledBreakControl},
		{"&& and || stop when the result is known", (*box).shortCircuit, (*box).shortCircuitControl},
		{"&& and || as a value", (*box).shortCircuitValue, (*box).shortCircuitValueControl},
		{"division and remainder of negative integers", (*box).division, (*box).divisionControl},
		{"operator assignments", (*box).operators, (*box).operatorsControl},
		{"the whole seconds of a duration", (*box).wholeSeconds, (*box).wholeSecondsControl},
		{"floats stored, copied, compared and behind a pointer", (*box).floatsHeld, (*box).floatsHeldControl},
		{"the seconds of a duration, before a later call changes it", (*box).secondsBeforeACall, (*box).secondsBeforeACallControl},
		{"the seconds of the duration a call gives", (*box).secondsOfACall, (*box).secondsOfACallControl},
		{"integers narrower than int", (*box).narrowIntegers, (*box).narrowIntegersControl},
		{"a named constant", (*box).namedConstant, (*box).namedConstantControl},
		{"string equality", (*box).stringEquality, (*box).stringEqualityControl},
		{"booleans", (*box).booleans, (*box).booleansControl},
		{"a name declared again in an inner block", (*box).shadowed, (*box).shadowedControl},
		{"a variable declared in a loop", (*box).declaredInLoop, (*box).declaredInLoopControl},
		{"pointers and nil", (*box).pointers, (*box).pointersControl},
		{"two objects made at one place", (*box).twoObjects, (*box).twoObjectsControl},
		{"division of the smallest 32-bit integer", (*box).smallestInteger, (*box).smallestIntegerControl},
	})
}

func TestAWalkedCallGivesWhatGoGives(t *testing.T) {
	scenariotest.Stores42(t, fresh, func(b *box) int { return b.out }, []scenariotest.StoreCase[*box]{
		{"one result", (*box).callResult, (*box).callResultControl},
		{"two results", (*box).twoResults, (*box).twoResultsControl},
		{"a result as a condition", (*box).callCondition, (*box).callConditionControl},
		{"a named result and a bare return", (*box).namedResult, (*box).namedResultControl},
		{"a call inside a called function", (*box).callInACall, (*box).callInACallControl},
		{"a function called twice", (*box).calledTwice, (*box).calledTwiceControl},
		{"one call run again in a loop", (*box).calledInALoop, (*box).calledInALoopControl},
		{"a return from inside a loop", (*box).returnFromALoop, (*box).returnFromALoopControl},
		{"an argument is a copy", (*box).argumentCopy, (*box).argumentCopyControl},
		{"a call inside a call, inside an expression", (*box).nestedCalls, (*box).nestedCallsControl},
		{"a result assigned to a field", (*box).resultToAField, (*box).resultToAFieldControl},
		{"a division and a field read that use a result", (*box).usesAResult, (*box).usesAResultControl},
		{"&& read as a value, with no call", (*box).guardedValue, (*box).guardedValueControl},
		{"a place found before a result is assigned to its pointer", (*box).resultPlaceBeforeItsPointer, (*box).resultPlaceBeforeItsPointerControl},
		{"two variables that trade their values", (*box).swapped, (*box).swappedControl},
		{"two fields that trade their values", (*box).swappedFields, (*box).swappedFieldsControl},
		{"a place found before the pointer to it is assigned", (*box).placeBeforeTheAssignment, (*box).placeBeforeTheAssignmentControl},
		{"several variables declared with their values", (*box).declaredTogether, (*box).declaredTogetherControl},
		{"a call of a function with nothing in it", (*box).callsAnEmptyFunction, (*box).callsAnEmptyFunctionControl},
		{"a method declared on an alias of a pointer", (*box).methodOnAPointerAlias, (*box).methodOnAPointerAliasControl},
	})
}

// What stops a Go program stops the model at the same place, with Go's
// message.
func TestWhatStopsAGoProgramStopsTheModel(t *testing.T) {
	for _, test := range []struct {
		name string
		run  func(*box)
		at   string
	}{
		{"a read through a nil pointer", (*box).nilRead, "values.go:421:2"},
		{"a write through a nil pointer", (*box).nilWrite, "values.go:426:2"},
		{"a division by zero", (*box).divideByZero, "values.go:431:2"},
		{"a remainder by zero", (*box).remainderByZero, "values.go:436:2"},
		{"a division on the right of an assignment through a nil pointer", (*box).divideBeforeTheStore, "values.go:468:2"},
		{"a store through a pointer that was nil before the statement assigned it", (*box).resultPlaceThroughNil, "calls.go:222:2"},
	} {
		t.Run(test.name, func(t *testing.T) {
			want := scenariotest.GoPanic(t, fresh(), test.run) + " at " + test.at
			failure := scenariotest.Panic(t, scenariotest.WithContract(scenariotest.Actor(fresh, test.run), scenariotest.Stored(t, 42)))
			if got := failure.State["fatal error"]; got != want {
				t.Errorf("fatal error %q, want %q", got, want)
			}
		})
	}
}

// Go wraps an integer that leaves the range of its type. In a type narrower
// than 64 bits the model does not follow the wrapped value, so the check
// ends without a verdict, and never with a pass. The same holds for a value
// the checker cannot compute, though Go can.
func TestAnIntegerOutOfRangeEndsTheCheckUnfinished(t *testing.T) {
	for _, test := range []struct {
		name string
		run  func(*box)
		want []string
	}{
		{"an int8 below -128", (*box).int8Underflow, []string{"forms.go:134:2", "a int8 left the range"}},
		{"an int16 above 32767", (*box).int16Overflow, []string{"forms.go:140:2", "a int16 left the range"}},
		{"a uint16 above 65535", (*box).uint16Overflow, []string{"forms.go:146:2", "a uint16 left the range"}},
		{"a uint64 below 0", (*box).uint64Underflow, []string{"forms.go:152:2", "a uint64 went below 0"}},
		{"a sum that fits a uint64 and not an int64", (*box).wideUnsignedSum, []string{"wide.go:20:7", "uint64"}},
		{"an int8 above 127", (*box).int8Overflow, []string{"values.go:441:2", "int8"}},
		{"a uint below 0", (*box).uintUnderflow, []string{"values.go:447:2", "uint"}},
		{"a conversion that does not fit", (*box).narrowingConversion, []string{"values.go:453:14", "uint8"}},
		{"an int above what the checker computes", (*box).aboveTheCheckersRange, []string{"the 32 bits the checker computes in", "2147483647+1"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			// Go runs the function to its end: the value wrapped around.
			scenariotest.Run(t, fresh, test.run)
			stopped := scenariotest.UnfinishedBecause(t, scenariotest.WithContract(scenariotest.Actor(fresh, test.run), scenariotest.Stored(t, 42)),
				test.want...)
			if !strings.Contains(stopped.Error(), "Nothing was proven") {
				t.Errorf("the error does not say that nothing was proven: %v", stopped)
			}
		})
	}
}

// GoObjects gives a contract the objects of a Go type made so far.
func TestGoObjectsListsWhatWasMade(t *testing.T) {
	made := func(n string) string {
		return scenariotest.Contract(t, "Made",
			"EXTENDS GoData, FiniteSets\nMade == GoDone(\"A\") => Cardinality(GoObjects(\"node\")) = "+n+"\n", "INVARIANT Made")
	}
	// twoObjects makes two nodes at one place, and its control makes one.
	scenariotest.WithContract(scenariotest.Actor(fresh, (*box).twoObjects), made("2")).Verify(t)
	scenariotest.WithContract(scenariotest.Actor(fresh, (*box).twoObjectsControl), made("2")).ExpectViolation(t, "Made")
	scenariotest.WithContract(scenariotest.Actor(fresh, (*box).twoObjectsControl), made("1")).Verify(t)
}

// A statement that reads a place and writes it evaluates the place once. An
// object the place makes is made once.
func TestAPlaceReadAndWrittenIsEvaluatedOnce(t *testing.T) {
	one := scenariotest.Contract(t, "One",
		"EXTENDS GoData, FiniteSets\nOne == GoDone(\"A\") => Cardinality(GoObjects(\"node\")) = 1\n", "INVARIANT One")
	scenariotest.WithContract(scenariotest.Actor(fresh, (*box).incrementsANewObject), one).Verify(t)
	scenariotest.WithContract(scenariotest.Actor(fresh, (*box).addsToANewObject), one).Verify(t)
	// Control: a function that makes two fails the rule.
	scenariotest.WithContract(scenariotest.Actor(fresh, (*box).twoObjects), one).ExpectViolation(t, "One")
}
