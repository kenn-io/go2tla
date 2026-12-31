package steptext

import (
	"fmt"
	"strings"
	"testing"
)

func TestALongLineBreaksBetweenItsLargestParts(t *testing.T) {
	long := strings.Repeat("x", 60)
	for name, test := range map[string]struct{ line, want string }{
		"short": {`A enters f(a: 1, b: 2)`, `A enters f(a: 1, b: 2)`},
		"between arguments": {
			`A enters f(a: {p: 1, q: 2}, b: {p: "` + long + `", q: 2, r: "` + long + `"})`,
			"A enters f(a: {p: 1, q: 2},\n    " + `b: {p: "` + long + `", q: 2,` + "\n    " + `r: "` + long + `"})`,
		},
		"not in a text": {
			`d.name: "" -> "` + long + `, ` + long + `"`,
			`d.name: "" -> "` + long + `, ` + long + `"`,
		},
		"a part longer than a line": {
			`f("` + long + long + `", 2)`,
			`f("` + long + long + `",` + "\n    2)",
		},
	} {
		t.Run(name, func(t *testing.T) {
			if got := wrap(test.line, ""); got != test.want {
				t.Errorf("got\n%s\nwant\n%s", got, test.want)
			}
		})
	}
}

// Two values that read the same are shown as the checker has them, from where
// they differ.
func TestValuesThatReadTheSameShowTheCheckersText(t *testing.T) {
	r := New(newProgram(t), nil, func(string) string { return "2026-01-01T00:00:00Z" })
	long := strings.Repeat("0, ", 40)
	was, is := r.rawPair("<<"+long+`"mono">>`, "<<"+long+`"wall">>`)
	if was == is || !strings.Contains(was, "mono") || !strings.Contains(is, "wall") {
		t.Errorf("got %s and %s", was, is)
	}
}

// What woke a caller is what the state before its next step held, not what the
// caller has made of it since.
func TestAWokenCallerGotTheEarlierValue(t *testing.T) {
	p := newProgram(t)
	state := func(first, wake string) map[string]string {
		return map[string]string{
			"goHeap": fmt.Sprintf("(%q :> [e |-> <<%s>>, c |-> -1])", idsID, first), "goLocals": "[A |-> <<>>]",
			"goPC": "[A |-> 0]", "goWake": "[A |-> " + wake + "]",
		}
	}
	before, after := state("1", fmt.Sprintf("<<1, [a |-> %q, o |-> 0, n |-> 1], TRUE, FALSE>>", idsID)), state("2", "<<>>")
	text := joined(New(p, []map[string]string{before, after}, times).Changes(before, after))
	if !strings.Contains(text, "A goes on from its wait, woken with case 1: [1]") {
		t.Errorf("got\n%s", text)
	}
}

// Only what sync.OnceFunc makes holds a function. The receiver of a method
// value may be a tuple too.
func TestAReceiverIsNoFunction(t *testing.T) {
	w := (&Reader{p: newProgram(t), readable: times}).step(state{}, state{}).after()
	for text, want := range map[string]string{
		`<<"names.Join", <<"left", "right">>>>`:     `func names.Join with <<"left", "right">>`,
		`<<"sync.OnceFunc at p.go:3", <<"stop">>>>`: "func sync.OnceFunc at p.go:3 with func stop",
	} {
		if got, ok := w.function(parse(text)); !ok || got != want {
			t.Errorf("%s: got %s, want %s", text, got, want)
		}
	}
}
