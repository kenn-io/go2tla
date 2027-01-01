package samename

import (
	"regexp"
	"strings"
	"testing"
	stduuid "uuid"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

func is1(d *desk) bool { return d.got == 0 || d.got == 1 }
func is2(d *desk) bool { return d.got == 0 || d.got == 2 }

func is2NoneYet(d *desk) bool { return !go2tla.Done("a") || d.got == 2 }
func otherwise(d *desk) bool  { return !go2tla.Done("a") || d.got == 1 }

// Each function finds in the check what it finds in Go.
func TestTypesThatPrintAlike(t *testing.T) {
	scenariotest.Results(t, fresh, func(d *desk) int { return d.got }, "AsGo", "Otherwise", []scenariotest.ResultCase[*desk, int]{
		{"one UUID twice", (*desk).sameUUID, 1, is1, is2},
		{"the UUIDs of two packages", (*desk).otherUUID, 2, is2, is1},
		{"a switch on one UUID", (*desk).switchGoogles, 1, is1, is2},
		{"a switch on the other", (*desk).switchOwn, 2, is2, is1},
		{"a key of a context", (*desk).sameKey, 1, is1, is2},
		{"a key of the other type", (*desk).otherKey, 2, is2, is1},
		{"one type of two packages of one name", (*desk).sameBox, 1, is1, is2},
		{"both types", (*desk).otherBox, 2, is2, is1},
		{"a slice of the type", (*desk).sameSlice, 1, is1, is2},
		{"a slice of the other", (*desk).otherSlice, 2, is2, is1},
		{"a map of the type", (*desk).sameMap, 1, is1, is2},
		{"a map of the other", (*desk).otherMap, 2, is2, is1},
		{"a pointer to the type", (*desk).samePointer, 1, is1, is2},
		{"a pointer to the other", (*desk).otherPointer, 2, is2, is1},
		{"a struct with the type", (*desk).sameStruct, 1, is1, is2},
		{"a struct with the other", (*desk).otherStruct, 2, is2, is1},
		{"texts that are names of types", (*desk).nameTexts, 2, is2NoneYet, otherwise},
		{"one local type", (*desk).sameLocal, 1, is1, is2},
		{"the local types of two functions", (*desk).otherLocal, 2, is2, is1},
	})
}

// A contract reads the one type a state can hold by the name Go prints, in
// whichever way it writes that, also where the code asks for another type that
// prints alike. Each rule that says otherwise is broken.
func TestAContractReadsATypeThatPrintsAlike(t *testing.T) {
	for name, tc := range map[string]struct {
		run     func(*desk)
		printed string
	}{
		"one": {(*desk).keepGoogles, "uuid.UUID"}, "the other": {(*desk).keepOwn, "uuid.UUID"},
		"asked by a generic function": {(*desk).keepAsked, "uuid.UUID"},
		"a nil pointer":               {(*desk).keepNil, "*uuid.UUID"}, "a type that prints alone": {(*desk).keepBox, "box.T"},
	} {
		forms := map[string]string{
			"GoTypeOf":       `GoTypeOf(x) OP "` + tc.printed + `"`,
			"the name first": `"` + tc.printed + `" OP GoTypeOf(x)`,
			"a pair":         `x OP <<"` + tc.printed + `", GoValueOf(x)>>`,
			"a pair again":   `x OP <<GoTypeOf(x), GoValueOf(x)>>`,
		}
		if tc.printed == "uuid.UUID" {
			forms["a name of the program"] = `x[1] OP goHeap[goRoot]["name"]`
		}
		for form, rule := range forms {
			t.Run(name+"/"+form, func(t *testing.T) {
				check := go2tla.Scenario[*desk]{Setup: fresh, Actors: map[string]func(*desk){"a": tc.run}}
				contract := func(op string) string {
					return scenariotest.Contract(t, "Named", "EXTENDS GoData\n\\* \"uuid.UUID\" in a comment\nNamed == LET x == goHeap[goRoot][\"kept\"] IN GoDone(\"a\") => "+strings.Replace(rule, "OP", op, 1)+"\n", "INVARIANT Named")
				}
				scenariotest.WithContract(check, contract("=")).Verify(t)
				scenariotest.WithContract(check, contract("#")).ExpectViolation(t, "Named")
			})
		}
	}
}

// Where a state may hold both, a contract could not tell them apart, and is
// refused. Rules in Go can, as the tests above show.
func TestAContractOfTwoTypesThatPrintAlikeIsRefused(t *testing.T) {
	for printed, run := range map[string]func(*desk){"uuid.UUID": (*desk).swapUUID, "box.T": (*desk).swapBox, "samename.local": (*desk).swapHere} {
		check := go2tla.Scenario[*desk]{Setup: fresh, Actors: map[string]func(*desk){"a": run}}
		scenariotest.Refused(t, check, "another type that prints as "+printed)
	}
}

// A step that puts a value of one type in the place of an equal one of the other
// says which is which.
func TestAStepTellsTypesThatPrintAlikeApart(t *testing.T) {
	const dir = "go.kenn.io/go2tla/internal/scenarios/samename"
	for name, tc := range map[string]struct {
		run      func(*desk)
		from, to string
	}{
		"arrays":      {(*desk).swapUUID, "github.com/google/uuid.UUID(", "uuid.UUID("},
		"structs":     {(*desk).swapBox, dir + "/x/box.T{N: 1}", dir + "/y/box.T{N: 1}"},
		"local types": {(*desk).swapHere, dir + ".local in func firstLocal{n: 1}", dir + ".local in func secondLocal{n: 1}"},
	} {
		t.Run(name, func(t *testing.T) {
			failure := scenariotest.One(fresh, tc.run, "Two", is2).ExpectViolation(t, "Two")
			text := failure.Error()
			if change := regexp.QuoteMeta(tc.from) + `[^\n]*\n?\s*-> ` + regexp.QuoteMeta(tc.to); !regexp.MustCompile(change).MatchString(text) {
				t.Errorf("want %q -> %q in:\n%s", tc.from, tc.to, text)
			}
			// The state has the model's name, which has the import path too.
			if state, printed := failure.State["goHeap"], strings.TrimRight(strings.TrimPrefix(tc.to, dir), "({n:N 1}"); !strings.Contains(state, printed) {
				t.Errorf("want %q in the state: %s", printed, state)
			}
		})
	}
}

// Go has one type for each instance of a generic function that declares one, and
// the reader has one for all, so a check does not put it in an interface.
func TestATypeOfAGenericFunctionIsRefused(t *testing.T) {
	if got := scenariotest.Run(t, fresh, (*desk).eachInstance).got; got != 2 {
		t.Fatalf("Go gives %d", got)
	}
	scenariotest.Refused(t, scenariotest.One(fresh, (*desk).eachInstance, "Two", is2), "samename.go:")
	scenariotest.Refused(t, scenariotest.One(fresh, (*desk).eachInstance, "Two", is2), "which a generic function declares: Go has one such type for each instance")
}

func same(d *desk) bool    { return !go2tla.Done("a") || d.same }
func differs(d *desk) bool { return !go2tla.Done("a") || !d.same }

// The types may come out of library bodies that the check follows.
func TestTypesOutOfFollowedLibraries(t *testing.T) {
	for name, tc := range map[string]struct {
		run         func(*desk)
		want        bool
		right, left func(*desk) bool
	}{
		"of two": {(*desk).fromLibraries, false, differs, same}, "of one": {(*desk).fromLibrary, true, same, differs},
	} {
		t.Run(name, func(t *testing.T) {
			if got := scenariotest.Run(t, fresh, tc.run).same; got != tc.want {
				t.Fatalf("Go gives %t, want %t", got, tc.want)
			}
			right, left := scenariotest.One(fresh, tc.run, "AsGo", tc.right), scenariotest.One(fresh, tc.run, "Otherwise", tc.left)
			right.FollowLibrarySource, left.FollowLibrarySource = true, true
			right.Verify(t)
			left.ExpectViolation(t, "Otherwise")
		})
	}
}

// A rule puts no type in an interface, so the names are decided without it.
func TestARuleConvertsNoTypeToAnInterface(t *testing.T) {
	rule := func(d *desk) bool { return any(stduuid.UUID{}) != d.kept }
	err := scenariotest.One(fresh, (*desk).keepGoogles, "Converted", rule).Check(t.Context())
	if want := "a rule compares booleans, integers, strings and pointers to structs"; err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("want %q, got: %v", want, err)
	}
}
