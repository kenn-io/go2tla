package steptext

import (
	"fmt"
	"go/token"
	"go/types"
	"maps"
	"slices"
	"strings"
	"testing"

	"go.kenn.io/go2tla/internal/extract"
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
		"not in a type": {
			`new Cache[int, string] {a: "` + long + `", b: "` + long + `"}  (cache.go:3)`,
			`new Cache[int, string] {a: "` + long + `",` + "\n    " + `b: "` + long + `"}  (cache.go:3)`,
		},
		"a place does not count": {
			`d.name: "" -> f(1, 2, "` + long + long[:20] + `")  (somewhere/file.go:100)`,
			`d.name: "" -> f(1, 2, "` + long + long[:20] + `")  (somewhere/file.go:100)`,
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

// The step in which a woken caller goes on claims nothing of what woke it. That
// stands in the step that did, and the caller may have changed it since.
func TestAWokenCallerGoesOn(t *testing.T) {
	p := newProgram(t)
	state := func(first, wake string) map[string]string {
		return map[string]string{
			"goHeap": fmt.Sprintf("(%q :> [range |-> <<%s>>, const |-> -1])", idsID, first), "goLocals": "[A |-> <<>>]",
			"goPC": "[A |-> 0]", "goWake": "[A |-> " + wake + "]",
		}
	}
	before, after := state("1", fmt.Sprintf("<<1, [a |-> %q, o |-> 0, n |-> 1], TRUE, FALSE>>", idsID)), state("2", "<<>>")
	text := joined(New(p, []map[string]string{before, after}, times).Changes(before, after))
	if !strings.Contains(text, "A goes on from its wait") || strings.Contains(text, "wait, ") {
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

// Objects that one place made alike have one line, in whatever order the
// checker has them, and one that differs, or is missing from the row, has its
// own. The object of a field stands after the one it is a field of.
func TestObjectsAlikeShareALine(t *testing.T) {
	p := newProgram(t)
	heap := []string{}
	made := func(id, value string) {
		number := id[strings.Index(id, "#")+1:]
		p.objects[id] = extract.Object{Kind: extract.CellObject, Name: "n", Number: number, Type: types.Typ[types.Int]}
		heap = append(heap, fmt.Sprintf("%q :> [var |-> %s]", id, value))
	}
	for _, i := range []int{1, 10, 11, 12, 2, 3, 4, 5, 6, 7, 8, 9} {
		made(fmt.Sprintf("var@p.go:1#A.%d", i), "0")
	}
	made("var@p.go:1#A.14", "5")
	made("var@p.go:1#A.15", "0")
	state := map[string]string{"goHeap": "<<>>", "goLocals": "[A |-> <<>>]", "goPC": "[A |-> 0]", "goWake": "[A |-> <<>>]"}
	after := maps.Clone(state)
	after["goHeap"] = "(" + strings.Join(heap, " @@ ") + ")"
	r := New(p, []map[string]string{state, after}, times)
	if got, want := r.Changes(state, after), []string{"new n#A.1 to 12 = 0", "new n#A.14 = 5", "new n#A.15 = 0"}; !slices.Equal(got, want) {
		t.Errorf("a step has %q, want %q", got, want)
	}
	if got, want := r.Final(), []string{"n#A.1 to 12 = 0", "n#A.14 = 5", "n#A.15 = 0"}; !slices.Equal(got, want) {
		t.Errorf("the final state has %q, want %q", got, want)
	}
	lines := []string{"job#A.10 {}", "job#A.15.n = 0", "job#A.2 {}", "job#A.15 {}"}
	slices.SortFunc(lines, byNumber)
	if want := []string{"job#A.2 {}", "job#A.10 {}", "job#A.15 {}", "job#A.15.n = 0"}; !slices.Equal(lines, want) {
		t.Errorf("got %q, want %q", lines, want)
	}
}

// A step whose instructions the checker did not tell names no line, and the
// final state says so. The step in which all callers start is one of them.
func TestAStepWithoutAPathIsCounted(t *testing.T) {
	p := newProgram(t)
	state := func(pc string) map[string]string {
		return map[string]string{"goHeap": "<<>>", "goLocals": "[A |-> <<>>]", "goPC": "[A |-> " + pc + "]", "goWake": "[A |-> <<>>]"}
	}
	path := map[int][]extract.Ran{1: {{To: extract.WayEnd, Actor: "A", PC: 1, Heap: "<<>>"}}}
	for name, test := range map[string]struct {
		from string
		by   []string
		path map[int][]extract.Ran
		says bool
	}{
		"start without a path":  {"1", []string{"", ""}, nil, true},
		"start with one":        {"1", []string{"", ""}, path, false},
		"caller without a path": {"2", []string{"", "A"}, nil, true},
		"no caller's step":      {"0", []string{"", ""}, nil, false},
	} {
		t.Run(name, func(t *testing.T) {
			r := New(p, []map[string]string{state(test.from), state("0")}, times)
			r.Ran(test.by)
			r.Paths(test.path, "")
			r.Step(1, "")
			if final := joined(r.Final()); strings.Contains(final, "could not follow 1 of the steps") != test.says {
				t.Errorf("want it said: %v\n%s", test.says, final)
			}
		})
	}
}

// The file stands before a line that is not in the file of the line before it.
func TestLinesNameTheirFile(t *testing.T) {
	at := func(file string, line int) token.Position { return token.Position{Filename: file, Line: line} }
	for _, test := range []struct {
		places []token.Position
		want   string
	}{
		{[]token.Position{at("a.go", 1), at("a.go", 2), at("b.go", 3), at("a.go", 4)}, "a.go:1, 2, b.go:3, a.go:4"},
		{[]token.Position{at("a.go", 1), at("b.go", 2), at("a.go", 3), at("a.go", 4), at("a.go", 5)}, "a.go:1, b.go:2, ..., a.go:5"},
		{[]token.Position{at("a.go", 1), at("a.go", 2), at("b.go", 3), at("b.go", 4), at("a.go", 5)}, "a.go:1, 2, ..., 5"},
	} {
		if got := listed(test.places); got != test.want {
			t.Errorf("got %s, want %s", got, test.want)
		}
	}
}

// A parameter that no instruction changed has what the call gave it. Without the
// instructions of the step, nobody knows that none did.
func TestAParameterNamesItsCallOnlyWhereTheStepWasFollowed(t *testing.T) {
	p := newProgram(t)
	n := p.slots[1]
	n.Given, n.Start, n.At = true, 1, token.Position{Filename: "p.go", Line: 9}
	p.slots = []extract.Slot{n}
	state := func(pc, value string) map[string]string {
		return map[string]string{"goHeap": "<<>>", "goLocals": `[A |-> ("1.n" :> ` + value + `)]`, "goPC": "[A |-> " + pc + "]", "goWake": "[A |-> <<>>]"}
	}
	for followed, want := range map[bool]string{true: "A's n is 0  (p.go:9)", false: "A's n is 0"} {
		r := New(p, []map[string]string{state("1", "0"), state("2", "0")}, times)
		r.Ran([]string{"", "A"})
		if followed {
			r.Paths(map[int][]extract.Ran{1: {{To: extract.WayEnd, Actor: "A", PC: 1, Heap: "<<>>"}}}, "")
		}
		if got := r.Step(1, ""); !strings.HasSuffix(got, want) {
			t.Errorf("followed %v: got %q, want %q", followed, got, want)
		}
	}
}

// Equal values are read once. Two locks that hold the same stay two: the text
// says of a writer which of them it has and which it waits for.
func TestEqualLocksStayApart(t *testing.T) {
	read := func(text string) (*node, *node) {
		p := parsed{}
		n := p.parse("[front |-> " + text + ", back |-> " + text + "]")
		return n.items[0], n.items[1]
	}
	for text, one := range map[string]bool{
		`[w |-> "A", r |-> 0]`:                   false,
		`[mu |-> [w |-> "A", r |-> 0], n |-> 1]`: false,
		`<<[w |-> "", r |-> 0]>>`:                false,
		`[n |-> 1, m |-> 2]`:                     true,
		`<<1, 2>>`:                               true,
	} {
		if a, b := read(text); (a == b) != one || !same(a, b) {
			t.Errorf("%s: read as one: %v, want %v", text, a == b, one)
		}
	}
}

// Closing a channel ends the wait of those who receive from it, and of those who
// send on it, which then panic.
func TestAClosedChannelEndsAWait(t *testing.T) {
	p := newProgram(t)
	// The channel of a Done method in another package has no type.
	const doneID = "done-chan@p.go:9#A.1"
	p.objects[doneID] = extract.Object{Kind: extract.ChanObject, Name: "done-chan", Number: "A.1"}
	state := func(id, closed, receivers, senders, wake string) map[string]string {
		return map[string]string{
			"goHeap":   fmt.Sprintf("(%q :> [buf |-> <<>>, cap |-> 0, closed |-> %s, rq |-> <<%s>>, sq |-> <<%s>>])", id, closed, receivers, senders),
			"goLocals": "[A |-> <<>>]", "goPC": "[A |-> 0]", "goWake": "[A |-> " + wake + "]",
		}
	}
	const receives, sends = "A's wait is over: the channel it receives from was closed", "A's wait is over: the channel it sends on was closed"
	for _, test := range []struct{ id, receivers, senders, wake, want string }{
		{callsID, `[g |-> "A", c |-> 1]`, "", "<<1, 0, FALSE, FALSE>>", receives},
		{callsID, "", `[g |-> "A", c |-> 1, v |-> 5]`, "<<1, 0, FALSE, TRUE>>", sends},
		{doneID, `[g |-> "A", c |-> 1]`, "", "<<1, 0, FALSE, FALSE>>", receives},
	} {
		before, after := state(test.id, "FALSE", test.receivers, test.senders, "<<>>"), state(test.id, "TRUE", "", "", test.wake)
		if text := joined(New(p, []map[string]string{before, after}, times).Changes(before, after)); !strings.Contains(text, test.want) {
			t.Errorf("%s: got\n%s\nwant %s", test.id, text, test.want)
		}
	}
}
