package tla

import (
	"slices"
	"testing"
)

// The readers of generated steps split an EXCEPT at the ", " between its
// clauses. A tuple's elements are separated the same way, so a tuple is one
// value to them, as a record or a set is: a reader that cut <<1, 0>> at its
// comma wrote a module the checker could not load.
func TestATupleIsOneValueToTheReaders(t *testing.T) {
	const clauses = `!.l[2][3] = <<1, 0>>, !.l[2][4] = [id |-> <<<<2, 0>>, <<3>>>>, text |-> ">>, "], !.pc = IF 1 < 2 THEN 4 ELSE 5`
	want := []string{`!.l[2][3] = <<1, 0>>`, `!.l[2][4] = [id |-> <<<<2, 0>>, <<3>>>>, text |-> ">>, "]`, `!.pc = IF 1 < 2 THEN 4 ELSE 5`}
	if got := slices.Collect(Split(clauses, ", ")); !slices.Equal(got, want) {
		t.Errorf("the clauses split as %q, want %q", got, want)
	}
	if got := ClauseValue(`<<1, 0>>, !.pc = 4`); got != `<<1, 0>>` {
		t.Errorf("the value of the clause is %q", got)
	}
	const state = `{[s EXCEPT !.l[1] = <<1, !.pc = 0>>, !.pc = 7]}`
	if s, ok := SingleState(state); !ok || s.PC != "7" || s.Writes != `!.l[1] = <<1, !.pc = 0>>` {
		t.Errorf("lost the destination of %s", state)
	}
	const nested = `<<<<1>>, <<2>>>> tail`
	if got := Closing(nested, 0); got != len(`<<<<1>>, <<2>>>>`)-1 {
		t.Errorf("the tuple closes at %d", got)
	}
}

func TestReplaceLeavesStringsAlone(t *testing.T) {
	const text = `A(s) \o "A(s) \" A(s)" \o A(s)`
	if got, want := Replace(text, "A(s)", "B", -1), `B \o "A(s) \" A(s)" \o B`; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
	if got, want := Replace(text, "A(s)", "B", 1), `B \o "A(s) \" A(s)" \o A(s)`; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
	if got, want := Code(text), `A(s) \o "" \o A(s)`; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
	// The caller a"b stands in a comment.
	if got, want := Code("\\* a\"b\nA(s) == \"x\" \\* c\"\nB"), "\nA(s) == \"\" \nB"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
