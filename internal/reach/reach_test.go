package reach

import (
	"slices"
	"strings"
	"testing"
)

const verdict = `{"status":"ok","generated":9,"distinct":6,"queue":0,"depth":6}` + "\n"

// An answer that is missing or that has another form than the one asked for is
// an error. Read as nothing missed, it would let a check pass wrongly.
func TestOnlyAWholeAnswerIsRead(t *testing.T) {
	states := States{{Name: "A"}, {Name: "B"}, {Name: "C"}}
	const first, second = "<<\"GoReached\", 1, TRUE>>\n", "<<\"GoReached\", 2, FALSE>>\n"
	const third = "<<\"GoReached\", 3, FALSE>>\n"
	for name, printed := range map[string]string{
		"as asked":      first + second + third + verdict,
		"another order": "a line of the model\n" + third + first + second + verdict,
		"line ends":     strings.ReplaceAll(first+second+third+verdict, "\n", "\r\n"),
	} {
		if missed, err := states.Missed([]byte(printed)); err != nil || !slices.Equal(missed, []string{"B", "C"}) {
			t.Errorf("%s: missed %q, %v, want B and C", name, missed, err)
		}
	}
	for name, printed := range map[string]string{
		"nothing":            "",
		"no answer":          verdict,
		"one is lost":        first + third + verdict,
		"one comes twice":    first + first + second + third + verdict,
		"one too many":       first + second + third + "<<\"GoReached\", 4, TRUE>>\n" + verdict,
		"number zero":        "<<\"GoReached\", 0, TRUE>>\n" + first + second + third + verdict,
		"another value":      first + second + "<<\"GoReached\", 3, 7>>\n" + verdict,
		"broken over lines":  first + second + "<< \"GoReached\",\n   3,\n   FALSE >>\n" + verdict,
		"a set over lines":   "<< \"GoReached\",\n   { 1,\n     2,\n     3 } >>\n" + verdict,
		"a run of numbers":   "<<\"GoReached\", 1..3>>\n" + verdict,
		"a set on one line":  "<<\"GoReached\", {}>>\n" + verdict,
		"cut off in the end": first + second + "<<\"GoReached\", 3, FAL",
	} {
		if missed, err := states.Missed([]byte(printed)); err == nil {
			t.Errorf("%s: read as %q missed, want an error", name, missed)
		}
	}
}

// A model without states to reach is left as it was.
func TestNoStatesAddNothing(t *testing.T) {
	var none States
	if none.Definitions() != "" || none.Config() != "" {
		t.Errorf("want nothing added, got %q and %q", none.Definitions(), none.Config())
	}
	if missed, err := none.Missed([]byte(verdict)); len(missed) != 0 || err != nil {
		t.Errorf("want nothing missed, got %q, %v", missed, err)
	}
}

// The checker names the invariant it could not evaluate, and the first of
// twelve is not the twelfth.
func TestFailedNamesTheState(t *testing.T) {
	states := make(States, 12)
	for i := range states {
		states[i].Name = string(rune('A' + i))
	}
	for message, want := range map[string]string{
		"Evaluating invariant GoReached1 failed.\nThe first":  "A",
		"Evaluating invariant GoReached12 failed.\nThe first": "L",
		"Evaluating invariant GoRule1 failed.\nThe first":     "",
		"Overflow when computing 2 * 3":                       "",
	} {
		if got := states.Failed(message); got != want {
			t.Errorf("%q is about %q, want %q", message, got, want)
		}
	}
}
