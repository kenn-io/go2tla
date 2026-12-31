package interfaces

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.kenn.io/go2tla/internal/scenariotest"
)

func fresh() *box { return &box{} }

// The model of each function stores what Go stores, and its control stores
// the other number Go stores, in Go and in the model.
func TestTheModelOfAnInterfaceStoresWhatGoStores(t *testing.T) {
	scenariotest.Stores42(t, fresh, func(b *box) int { return b.out }, []scenariotest.StoreCase[*box]{
		{"an error result that is nil", (*box).nilError, (*box).nilErrorControl},
		{"one pointer in two interfaces", (*box).samePointer, (*box).samePointerControl},
		{"two types with one number", (*box).differentTypes, (*box).differentTypesControl},
		{"a nil pointer in an interface", (*box).nilPointerInside, (*box).nilPointerInsideControl},
		{"a function field and nil", (*box).functions, (*box).functionsControl},
		{"a value put in an interface where it goes", (*box).everywhere, (*box).everywhereControl},
		{"an alias and the type it names", (*box).alias, (*box).aliasControl},
		{"several values put in interfaces", (*box).severalIntoInterfaces, (*box).severalIntoInterfacesControl},
		{"a function of another package", (*box).otherPackage, (*box).otherPackageControl},
		{"a switch on a number with a case that is an interface", (*box).switchOnANumber, (*box).switchOnANumberControl},
		{"a type assertion that finds its type", (*box).asserted, (*box).assertedControl},
		{"a type assertion of nil", (*box).assertedNil, (*box).assertedNilControl},
		{"a type assertion that misses gives the zero value", (*box).assertedZero, (*box).assertedZeroControl},
		{"a map of any in an interface, asserted back", (*box).assertedAnyMap, (*box).assertedAnyMapControl},
	})
}

// A contract reads an interface as its type, by the name Go prints for it,
// and its value.
func TestAContractReadsTheTypeAnInterfaceHolds(t *testing.T) {
	name := fmt.Sprintf("%T", error(&fault{}))
	rule := func(want string) string {
		return scenariotest.Contract(t, "Held", "EXTENDS GoData\nHeld == GoDone(\"A\") => GoTypeOf(goHeap[goRoot][\"err\"]) = \""+want+"\"\n", "INVARIANT Held")
	}
	scenariotest.WithContract(scenariotest.Actor(fresh, (*box).samePointer), rule(name)).Verify(t)
	scenariotest.WithContract(scenariotest.Actor(fresh, (*box).samePointer), rule("*interfaces.other")).ExpectViolation(t, "Held")
	// The type and the value.
	whole := func(want string) string {
		return scenariotest.Contract(t, "Whole", "EXTENDS GoData\nWhole == GoDone(\"A\") => LET e == goHeap[goRoot][\"err\"] IN "+want+"\n", "INVARIANT Whole")
	}
	scenariotest.WithContract(scenariotest.Actor(fresh, (*box).samePointer), whole(`GoTypeOf(e) = "*interfaces.fault" /\ GoValueOf(e) = "fault@interfaces.go:50#A.1"`)).Verify(t)
	scenariotest.WithContract(scenariotest.Actor(fresh, (*box).samePointer), whole(`GoTypeOf(e) = "*interfaces.fault" /\ GoValueOf(e) = "fault@interfaces.go:59#A.1"`)).ExpectViolation(t, "Whole")
	scenariotest.WithContract(scenariotest.Actor(fresh, (*box).nilErrorControl), whole(`e = <<"", "">>`)).Verify(t)
}

// The state holds a tag in place of the type's name, so a contract that writes
// the pair by hand would find it unequal to every value, and is refused.
func TestAContractWritesNoPairWithATypesName(t *testing.T) {
	const pair = `goHeap[goRoot]["err"] # <<"*interfaces.fault", "fault@interfaces.go:50#A.1">>`
	check := scenariotest.Actor(fresh, (*box).samePointer)
	for name, tc := range map[string]struct {
		body, helper string
		refused      bool
	}{
		"in the rule":            {"EXTENDS GoData\nPair == " + pair + "\n", "", true},
		"over two lines":         {"EXTENDS GoData\nPair == goHeap[goRoot][\"err\"] # <<\n  \"*interfaces.fault\"\n  , \"x\">>\n", "", true},
		"with a name for it":     {"EXTENDS GoData\nFault == \"*interfaces.fault\"\nPair == goHeap[goRoot][\"err\"] # <<Fault, \"x\">>\n", "", true},
		"in a module it extends": {"EXTENDS GoData, Helper\nPair == Differs\n", "EXTENDS GoData\nDiffers == " + pair + "\n", true},
		"in an instance":         {"EXTENDS GoData\nH == INSTANCE Helper\nPair == H!Differs\n", "EXTENDS GoData\nDiffers == " + pair + "\n", true},
		"in comments":            {"EXTENDS GoData\n\\* " + pair + "\n(* " + pair + " (* and *) again " + pair + " *)\nPair == GoValueOf(goHeap[goRoot][\"err\"]) # \"x\"\n", "", false},
		"a type of no package":   {"EXTENDS GoData\nPair == goHeap[goRoot][\"err\"] # <<\"int\", 1>>\n", "", false},
	} {
		t.Run(name, func(t *testing.T) {
			path := scenariotest.Contract(t, "Pair", tc.body, "INVARIANT Pair")
			if tc.helper != "" {
				if err := os.WriteFile(filepath.Join(filepath.Dir(path), "Helper.tla"), []byte("---- MODULE Helper ----\n"+tc.helper+"====\n"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if !tc.refused {
				scenariotest.WithContract(check, path).Verify(t)
				return
			}
			err := scenariotest.WithContract(check, path).Check(t.Context())
			if want := `Compare GoTypeOf(x) with "*interfaces.fault"`; err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("want %q, got: %v", want, err)
			}
		})
	}
}

// Comparing two interfaces that hold values Go cannot compare stops the
// program, with Go's message.
func TestComparingInterfacesThatHoldASliceStopsTheProgram(t *testing.T) {
	for name, run := range map[string]func(*box){
		"two interfaces":                   (*box).slicesCompared,
		"a struct type Go cannot compare":  (*box).uncomparableStruct,
		"a slice and one through an alias": (*box).aliasedSlicesCompared,
	} {
		t.Run(name, func(t *testing.T) {
			want := scenariotest.GoPanic(t, fresh(), run) + " at interfaces.go:"
			scenariotest.PanicWithPrefix(t, scenariotest.WithContract(scenariotest.Actor(fresh, run), scenariotest.Stored(t, 0)), want)
		})
	}
}

// The type an interface holds is named as Go prints it with %T.
func TestATypeIsNamedAsGoPrintsIt(t *testing.T) {
	for _, run := range []func(*box){(*box).keepMap, (*box).keepByte, (*box).keepAnyMap, (*box).keepMapPointer} {
		b := fresh()
		run(b)
		name := fmt.Sprintf("%T", b.kept)
		t.Run(name, func(t *testing.T) {
			rule := func(want string) string {
				return scenariotest.Contract(t, "Named", "EXTENDS GoData\nNamed == GoDone(\"A\") => GoTypeOf(goHeap[goRoot][\"kept\"]) = \""+want+"\"\n", "INVARIANT Named")
			}
			scenariotest.WithContract(scenariotest.Actor(fresh, run), rule(name)).Verify(t)
			scenariotest.WithContract(scenariotest.Actor(fresh, run), rule(name+"x")).ExpectViolation(t, "Named")
		})
	}
}

// A struct that holds an interface goes in an interface, and two compare
// field by field, in order, as Go compares them: the program stops where
// a pair of interface fields holds a type Go cannot compare, unless a
// field before it differs.
func TestAStructThatHoldsAnInterfaceInAnInterface(t *testing.T) {
	for _, run := range []func(*box){(*box).boxedStructsCompared, (*box).boxedFirstDiffers} {
		want := scenariotest.Run(t, fresh, run).out
		if want != 42 {
			t.Fatalf("Go stores %d, and the fixture is written to store 42", want)
		}
		scenariotest.WithContract(scenariotest.Actor(fresh, run), scenariotest.Stored(t, 42)).Verify(t)
		scenariotest.WithContract(scenariotest.Actor(fresh, run), scenariotest.Stored(t, 41)).ExpectViolation(t, "Stored")
	}
	want := scenariotest.GoPanic(t, fresh(), (*box).boxedSlicesCompared) + " at interfaces.go:"
	scenariotest.PanicWithPrefix(t, scenariotest.WithContract(scenariotest.Actor(fresh, (*box).boxedSlicesCompared), scenariotest.Stored(t, 0)), want)
}

// Two structs in interfaces whose fields hold errors another package
// returned compare errors whose identity the check does not know, which
// ends the check.
func TestStructsThatHoldOutsideErrorsEndTheCheck(t *testing.T) {
	scenariotest.UnfinishedBecause(t, scenariotest.WithContract(scenariotest.Actor(fresh, (*box).boxedErrorsCompared), scenariotest.Contract(t, "Holds", "EXTENDS GoData\nHolds == TRUE\n", "INVARIANT Holds")),
		"compares structs in interfaces whose fields hold an error")
	// Where a field before the errors differs, Go stops there, and so does
	// the check.
	scenariotest.WithContract(scenariotest.Actor(fresh, (*box).boxedErrorsDiffer), scenariotest.Stored(t, 42)).Verify(t)
	scenariotest.WithContract(scenariotest.Actor(fresh, (*box).boxedErrorsDiffer), scenariotest.Stored(t, 41)).ExpectViolation(t, "Stored")
}

// A type that is not a named type, a pointer to one, a basic type, a struct
// with no name, a slice or a map, as an array, is refused in an interface. Comparing two structs that hold an
// interface with == outside an interface is refused.
func TestWhatAnInterfaceDoesNotHoldIsRefused(t *testing.T) {
	for _, r := range []struct {
		run  func(*box)
		want string
	}{
		{(*box).keepFields, "puts in an interface only named types"},
		{(*box).structsCompared, "does not compare structs that hold an interface"},
	} {
		scenariotest.Refused(t, scenariotest.Actor(fresh, r.run), r.want)
	}
	// Control: the fields compared one by one are read.
	b := fresh()
	b.fieldsCompared()
	if b.out != 42 {
		t.Fatalf("Go stores %d, and the fixture is written to store 42", b.out)
	}
	scenariotest.WithContract(scenariotest.Actor(fresh, (*box).fieldsCompared), scenariotest.Stored(t, 42)).Verify(t)
}

// A function value is not put in an interface. A function value in a field
// or a variable, compared with nil, is read.
func TestAFunctionValueInAnInterfaceIsRefused(t *testing.T) {
	scenariotest.Refused(t, scenariotest.Actor(fresh, (*box).functionsCompared),
		"does not put a function value in an interface")
	if _, err := scenariotest.Actor(fresh, (*box).functions).Generate("Rule"); err != nil {
		t.Errorf("want a function field compared with nil read, got: %v", err)
	}
}

// A type assertion to an interface type holds where the value has its
// methods. The fixtures of internal/scenarios/ifaceasserts hold the
// controls.
func TestATypeAssertionToAnInterfaceIsRead(t *testing.T) {
	scenariotest.WithContract(scenariotest.Actor(fresh, (*box).assertedInterface), scenariotest.Stored(t, 42)).Verify(t)
	scenariotest.WithContract(scenariotest.Actor(fresh, (*box).assertedInterface), scenariotest.Stored(t, 0)).ExpectViolation(t, "Stored")
}

// A type assertion with one result is refused.
func TestATypeAssertionWithOneResultIsRefused(t *testing.T) {
	scenariotest.Refused(t, scenariotest.Actor(fresh, (*box).assertedAlone), "does not read err.(*fault)")
}
