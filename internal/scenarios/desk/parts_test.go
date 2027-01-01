package desk

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/everystate"
	"go.kenn.io/go2tla/internal/scenariotest"
)

// A line shows the elements of a slice only where nothing wrote to its array
// after that line in the step. Otherwise it names the part of the array, and the
// elements have lines of their own: what a line shows was so when it ran.
func TestALineShowsNoLaterElement(t *testing.T) {
	for name, test := range map[string]struct {
		run  func(*Shelf)
		want []string
		not  string
	}{
		"the same slice again": {(*Shelf).Again, []string{
			"Ann's xs: nil -> []int#1[0:1]  (parts.go:31)", "Shelf.items[0] ([]int#1): 3 -> 4  (parts.go:32)", "Ann's xs is []int#1[0:1]  (parts.go:31)"}, "xs is [4]"},
		"a slice sent twice": {(*Shelf).Sends, []string{
			"Shelf.line buffer: [[2] of []int#1] -> [[]int#1[0:1], []int#1[0:1]]", "Shelf.items[0] ([]int#1): 2 -> 5  (parts.go:43)"}, "[5]"},
		"a slice in structs": {(*Shelf).Deep, []string{
			"Shelf.deep: {} -> {a: {b: {c: {d: {e: []int#1[0:1]}}}}}  (parts.go:49)", "[]int#1[0]: 2 -> 6  (parts.go:50)"}, "[6]"},
		"written before": {(*Shelf).Before, []string{
			"Shelf.deep: {} -> {a: {b: {c: {d: {e: [7] of []int#1}}}}}  (parts.go:57)", "[]int#1[0]: 2 -> 7  (parts.go:56)"}, "[0:1]"},
		"an array of its own": {(*Shelf).Makes, []string{
			"Shelf.items: [2] -> [8, 9, 1] ([]int#1 -> []int@parts.go:67#Ann.1)", "Ann's xs: nil -> []int@parts.go:63#Ann.1[0:2]", "new []int@parts.go:63#Ann.1 [8, 9]  (parts.go:63, 64, 66)"}, "xs: nil -> [8"},
		"made in one line": {(*Shelf).Lists, []string{"Shelf.items: [2] -> [4, 5] ([]int#1 -> []int#Ann.1)  (parts.go:73)"}, "new []int"},
		"a slice in a context": {(*Shelf).Carries, []string{
			`Shelf.ctx: nil -> context with "k" = []int([]int#Ann.1[0:1])  (parts.go:92)`, "new []int#Ann.1 [9]  (parts.go:91, 93)"}, "([9]"},
		"a second look that finds the same": {(*Shelf).Looks, []string{
			"Ann's ok is false  (parts.go:102)"}, ""},
		"a parameter given its value again": {(*Shelf).Takes, []string{
			"Ann's n is 0  (parts.go:117)"}, "(parts.go:113)\n          Shelf"},
		"a lock below a field called v": {(*Shelf).Write, []string{
			"Shelf.row.v.mu: unlocked -> Ann waits to write", "Shelf.row.v.mu: Ann waits to write -> locked by Ann"}, "Shelf.row.mu"},
	} {
		t.Run(name, func(t *testing.T) {
			v := scenariotest.Printed(t, go2tla.Scenario[*Shelf]{
				Setup: newShelf, Actors: map[string]func(*Shelf){"Ann": test.run},
				Rules: map[string]func(*Shelf) bool{"Rule": func(*Shelf) bool { return !go2tla.Done("Ann") }},
			}, "Rule")
			text := strings.Join(v.Steps, "\n") + "\n"
			for _, want := range test.want {
				if !strings.Contains(text, " "+want+"\n") {
					t.Errorf("the text has no %q:\n%s", want, text)
				}
			}
			if test.not != "" && strings.Contains(text, test.not) {
				t.Errorf("the text has %q:\n%s", test.not, text)
			}
		})
	}
}

// The text of a violation that nobody printed compares two states. Those do not
// say whether a call is the one that stood there before, so it claims no change
// of what may be another call's variable.
func TestStatesAloneClaimNoChangeInAnotherCall(t *testing.T) {
	v := go2tla.Scenario[*Hall]{
		Setup: newHall, Actors: map[string]func(*Hall){"Ann": (*Hall).Rounds},
		Rules: map[string]func(*Hall) bool{"Rule": func(*Hall) bool { return !go2tla.Done("Ann") }},
	}.ExpectViolation(t, "Rule")
	text := strings.Join(slices.Concat(v.Steps, v.Final), "\n")
	for _, want := range []string{"Ann's n in Hall.Rounds: 1 -> 2", "Ann's n in Hall.round is 2", "Ann's ok is false", "Ann's ok: false -> true", "calls entered again"} {
		if !strings.Contains(text, want) {
			t.Errorf("the text has no %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "true -> false") || strings.Contains(text, "Hall.round: 1 -> 2") {
		t.Errorf("a variable of one call changes to that of another:\n%s", text)
	}
}

// A result that the step has read is not one that waits to be used, also where
// the code may come by there again.
func TestAUsedResultIsNotCalledUnused(t *testing.T) {
	v := scenariotest.Printed(t, go2tla.Scenario[*Office]{
		Setup: newOffice, Actors: map[string]func(*Office){"Ann": (*Office).Work},
		Rules: map[string]func(*Office) bool{"Rule": func(o *Office) bool { return o.seats > 0 }},
	}, "Rule")
	if text := strings.Join(v.Steps, "\n"); strings.Contains(text, "has the result of") || !strings.Contains(text, "Ann's raw: nil -> paper#Ann.1  (tickets.go:64)") {
		t.Errorf("want the variable and no unused result:\n%s", text)
	}
}

// Each kind of object names the line that made it, those too that the model has a
// form of its own for.
func TestEveryNewObjectNamesItsLine(t *testing.T) {
	v := scenariotest.Printed(t, go2tla.Scenario[*Store]{
		Setup: emptyStore, Actors: map[string]func(*Store){"Ann": (*Store).Fill},
		Rules: map[string]func(*Store) bool{"Rule": func(*Store) bool { return !go2tla.Done("Ann") }},
	}, "Rule")
	text := strings.Join(v.Steps, "\n")
	for _, want := range []string{
		"new sync.OnceFunc: not run  (kinds.go:31)", "new sync.OnceValue: not run  (kinds.go:38)", "characters}  (kinds.go:41)",
		"new chan int#Ann.1 {buffer: [], capacity: 1}  (kinds.go:45)", `new error "no store: gone" wrapping errGone  (kinds.go:46)`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the text has no %q:\n%s", want, text)
		}
	}
}

// A value that is about to be returned is called by a variable only where the
// variable has that very value. A copy of a slice reads the same, and is another.
func TestACopyIsNotCalledTheOriginal(t *testing.T) {
	for name, test := range map[string]struct {
		run  func(*Office)
		same bool
	}{"a copy": {(*Office).Copy, false}, "the slice itself": {(*Office).Same, true}} {
		t.Run(name, func(t *testing.T) {
			v := scenariotest.Printed(t, go2tla.Scenario[*Office]{
				Setup: newOffice, Actors: map[string]func(*Office){"Ann": test.run},
				Rules: map[string]func(*Office) bool{"Rule": func(*Office) bool { return !go2tla.Done("Ann") }},
			}, "Rule")
			if text := strings.Join(v.Steps, "\n"); strings.Contains(text, "about to return what Ann's src is") != test.same || !strings.Contains(text, "is about to return") {
				t.Errorf("want the value named after the variable: %v\n%s", test.same, text)
			}
		})
	}
}

// A long value that is about to be returned stands once in a step.
func TestAReturnedValueIsNotRepeated(t *testing.T) {
	v := scenariotest.Printed(t, go2tla.Scenario[*Office]{
		Setup: newOffice, Actors: map[string]func(*Office){"Ann": (*Office).Tell},
		Rules: map[string]func(*Office) bool{"Rule": func(*Office) bool { return !go2tla.Done("Ann") }},
	}, "Rule")
	text := strings.Join(v.Steps, "\n")
	if value := `{title: "the office  (at noon)", seats: 2, taken: 7, last: 12}`; strings.Count(text, value) != 1 ||
		!strings.Contains(text, "Ann is about to return what Ann's r is from Office.report") {
		t.Errorf("want the value once, and its variable where it is returned:\n%s", text)
	}
}

// A write to an array shows for everyone who has a part of it: the line of one
// slice does not tell the holder of another that its elements changed.
func TestAWriteToASharedArrayShows(t *testing.T) {
	for name, test := range map[string]struct {
		actors map[string]func(*Shelf)
		rule   func(*Shelf) bool
		shows  bool
	}{
		"held by another":         {map[string]func(*Shelf){"Ann": (*Shelf).Send, "Bob": (*Shelf).Drop}, func(s *Shelf) bool { return s.count != 3 }, true},
		"held by a shorter slice": {map[string]func(*Shelf){"Ann": (*Shelf).Peek, "Bob": (*Shelf).Drop}, func(s *Shelf) bool { return s.count != 3 }, true},
		"widened again":           {map[string]func(*Shelf){"Ann": (*Shelf).Widen, "Bob": (*Shelf).Drop}, notThree, true},
		"a result not used yet":   {map[string]func(*Shelf){"Ann": (*Shelf).Hand, "Bob": (*Shelf).Drop}, func(s *Shelf) bool { return s.count != 3 }, true},
		"on its way to a caller":  {map[string]func(*Shelf){"Ann": (*Shelf).Get, "Bob": (*Shelf).Give}, func(s *Shelf) bool { return s.count != 3 }, true},
		"held by one":             {map[string]func(*Shelf){"Bob": (*Shelf).Drop}, func(*Shelf) bool { return !go2tla.Done("Bob") }, false},
	} {
		t.Run(name, func(t *testing.T) {
			text := strings.Join(scenariotest.Printed(t, go2tla.Scenario[*Shelf]{
				Setup: threeItems, Actors: test.actors, Rules: map[string]func(*Shelf) bool{"Rule": test.rule},
			}, "Rule").Steps, "\n")
			// The element is named by the slice where that alone has a name.
			shows := strings.Contains(text, "[]int#1[1]: 2 -> 3  (parts.go:127)") || strings.Contains(text, "Shelf.items[1] ([]int#1): 2 -> 3  (parts.go:127)") ||
				strings.Contains(text, "Shelf.items[1]: 2 -> 3  (parts.go:127)")
			if !strings.Contains(text, "Shelf.items: [1, 2, 3] -> [1, 3]") || shows != test.shows || strings.Count(text, "2 -> 3") > 1 {
				t.Errorf("want the write to the shared array: %v\n%s", test.shows, text)
			}
		})
	}
}

// The line of a variable that is done with does not stand in for a field that has
// the same array: the field is where others read the write.
func TestADeadVariableHidesNoWrite(t *testing.T) {
	for name, run := range map[string]func(*Shelf){"a variable": (*Shelf).Shrink, "a parameter": (*Shelf).Helps, "slices.Delete": (*Shelf).Deletes} {
		t.Run(name, func(t *testing.T) {
			v := scenariotest.Printed(t, go2tla.Scenario[*Shelf]{
				Setup: threeItems, Actors: map[string]func(*Shelf){"Ann": (*Shelf).Second, "Bob": run}, Rules: map[string]func(*Shelf) bool{"Rule": notThree},
			}, "Rule")
			if text := strings.Join(v.Steps, "\n"); !strings.Contains(text, "Shelf.items[1] ([]int#1): 2 -> 3  (") {
				t.Errorf("the text does not have the write to the field's array:\n%s", text)
			}
		})
	}
}

func threeItems() *Shelf     { return &Shelf{items: []int{1, 2, 3}, line: make(chan []int)} }
func notThree(s *Shelf) bool { return s.count != 3 }

// A value is not named after what a deferred call keeps of it, nor after the
// parameter that the call will have.
func TestAReturnedValueIsNotNamedAfterADeferredCall(t *testing.T) {
	v := scenariotest.Printed(t, go2tla.Scenario[*Office]{
		Setup: newOffice, Actors: map[string]func(*Office){"Ann": (*Office).Defers},
		Rules: map[string]func(*Office) bool{"Rule": func(*Office) bool { return !go2tla.Done("Ann") }},
	}, "Rule")
	if text := strings.Join(v.Steps, "\n"); !strings.Contains(text, `Ann is about to return {title: "the office at noon", seats: 2, taken: 7, last: 12} from Office.deferred`) {
		t.Errorf("want the value itself:\n%s", text)
	}
}

// The states alone show that the next call has nothing for its deferred call yet.
// That is no value the caller keeps.
func TestStatesAloneKeepNothingForACallNotDeferredYet(t *testing.T) {
	v := go2tla.Scenario[*Hall]{
		Setup: newHall, Actors: map[string]func(*Hall){"Ann": (*Hall).Visits},
		Rules: map[string]func(*Hall) bool{"Rule": func(*Hall) bool { return !go2tla.Done("Ann") }},
	}.ExpectViolation(t, "Rule")
	text := strings.Join(v.Steps, "\n")
	if strings.Contains(text, "keeps for a deferred call") || strings.Count(text, "Ann defers h.mu.Unlock() with h = Hall") != 3 || !strings.Contains(text, "Ann has run the deferred h.mu.Unlock()") {
		t.Errorf("want what each call defers, and nothing kept before it does:\n%s", text)
	}
}

// The text of a step that the checker could not take again is what the states
// show. It claims no change in what may be another call either.
func TestATextWithoutTheWayClaimsNoChangeInAnotherCall(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the wrapper around the checker is a shell script")
	}
	found, err := everystate.Find(t.Context(), os.Stderr)
	if err != nil {
		t.Skip(err)
	}
	wrapper := filepath.Join(t.TempDir(), "everystate")
	if err := os.WriteFile(wrapper, []byte("#!/bin/sh\ncase \"$*\" in *go2tla-steps-*) exit 9 ;; esac\nexec '"+found.Path+"' \"$@\"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("EVERYSTATE_BIN", wrapper)
	text := scenariotest.Printed(t, go2tla.Scenario[*Hall]{
		Setup: newHall, Actors: map[string]func(*Hall){"Ann": (*Hall).Rounds},
		Rules: map[string]func(*Hall) bool{"Rule": func(*Hall) bool { return !go2tla.Done("Ann") }},
	}, "Rule").Error()
	if !strings.Contains(text, "Ann's ok is false") || !strings.Contains(text, "a second call of a function is not told from the first") ||
		strings.Contains(text, "true -> false") || strings.Contains(text, "Hall -> nil") {
		t.Errorf("want values and no change:\n%s", text)
	}
}

// What sync.OnceValues makes reads in words, before and after it has run.
func TestAOnceValuesSaysWhatItGave(t *testing.T) {
	v := scenariotest.Printed(t, go2tla.Scenario[*Store]{
		Setup: emptyStore, Actors: map[string]func(*Store){"Ann": (*Store).Uses},
		Rules: map[string]func(*Store) bool{"Rule": func(*Store) bool { return !go2tla.Done("Ann") }},
	}, "Rule")
	if text := strings.Join(v.Steps, "\n"); !strings.Contains(text, "sync.OnceValues: not run -> done, gave 4s, errGone\n") {
		t.Errorf("want words for what became of it:\n%s", text)
	}
}

// A map is no such function, whatever its keys are.
func TestAMapIsNotReadAsAOnceFunction(t *testing.T) {
	v := scenariotest.Printed(t, go2tla.Scenario[*Marks]{
		Setup: newMarks, Actors: map[string]func(*Marks){"Ann": (*Marks).Moves},
		Rules: map[string]func(*Marks) bool{"Rule": func(*Marks) bool { return !go2tla.Done("Ann") }},
	}, "Rule")
	if text := strings.Join(v.Steps, "\n"); !strings.Contains(text, `at["o"]: 0 -> 1`) || !strings.Contains(text, `at["r"]: 4 -> 5`) {
		t.Errorf("want both entries:\n%s", text)
	}
}
