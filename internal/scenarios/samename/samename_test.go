package samename

import (
	"strings"
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

func is1(d *desk) bool { return d.got == 0 || d.got == 1 }
func is2(d *desk) bool { return d.got == 0 || d.got == 2 }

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
		{"one local type", (*desk).sameLocal, 1, is1, is2},
		{"the local types of two functions", (*desk).otherLocal, 2, is2, is1},
	})
}

// A contract reads each of two types that print alike by the name Go prints.
func TestAContractReadsTypesThatPrintAlike(t *testing.T) {
	for name, run := range map[string]func(*desk){"one": (*desk).keepGoogles, "other": (*desk).keepOwn} {
		check := go2tla.Scenario[*desk]{Setup: fresh, Actors: map[string]func(*desk){"a": run}}
		named := func(want string) string {
			return scenariotest.Contract(t, "Named", "EXTENDS GoData\nNamed == GoDone(\"a\") => GoTypeOf(goHeap[goRoot][\"kept\"]) = \""+want+"\"\n", "INVARIANT Named")
		}
		scenariotest.WithContract(check, named("uuid.UUID")).Verify(t)
		text := scenariotest.WithContract(check, named("other")).ExpectViolation(t, "Named").Error()
		if !strings.Contains(text, "uuid.UUID") || strings.Contains(text, "uuid.UUID~") {
			t.Errorf("%s: the text shows the tag, or no type: %s", name, text)
		}
	}
}

// A pair with the name of such a type equals nothing, so a contract that has
// the name in a string is refused, and one of a type that prints alone is not.
func TestAContractWritesNoPairOfATypeThatPrintsAlike(t *testing.T) {
	check := go2tla.Scenario[*desk]{Setup: fresh, Actors: map[string]func(*desk){"a": (*desk).keepOwn}}
	for name, body := range map[string]string{
		"a pair":                 "Differs == goHeap[goRoot][\"kept\"] # <<\"uuid.UUID\", <<1>>>>\n",
		"a pair beside GoTypeOf": "Differs == LET e == goHeap[goRoot][\"kept\"] IN GoTypeOf(e) = \"uuid.UUID\" => e # <<\"uuid.UUID\", GoValueOf(e)>>\n",
		"a name":                 "UUID == \"uuid.UUID\"\nDiffers == goHeap[goRoot][\"kept\"] # <<UUID, <<1>>>>\n",
	} {
		err := scenariotest.WithContract(check, scenariotest.Contract(t, "Differs", "EXTENDS GoData\n"+body, "INVARIANT Differs")).Check(t.Context())
		if want := `Ask for the type with GoTypeOf(x) = "uuid.UUID"`; err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: want %q, got: %v", name, want, err)
		}
	}
	alone := scenariotest.Contract(t, "Differs", "EXTENDS GoData\nDiffers == goHeap[goRoot][\"kept\"] # <<\"box.T\", 1>>\n", "INVARIANT Differs")
	scenariotest.WithContract(check, alone).Verify(t)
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
			if !strings.Contains(text, "-> "+tc.from) || !strings.Contains(text, "-> "+tc.to) || strings.Contains(text, "~") {
				t.Errorf("want %q and then %q in:\n%s", tc.from, tc.to, text)
			}
			if state := failure.State["goHeap"]; strings.Contains(state, "~") {
				t.Errorf("the state shows a tag: %s", state)
			}
		})
	}
}
