package engine

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// These tests hold the model to one rule: where a place may hold values of
// several kinds, what the checker orders first tells the kinds apart (see
// internal/extract/boxes.go). The checker stops where it has to order a text
// against a number, which it does only where two paths of one step reach states
// that differ in nothing before the two. So each program below picks one of
// several kinds, forgets which, and runs on into a loop, whose turns gather
// the states of every path in a set.

// mixedKind is a kind of value a check supports.
type mixedKind struct{ typ, value string }

// mixedKinds are the kinds, with values that differ in what holds them: a
// number, a text, a boolean, a tuple, a record and a set all appear, and so do
// tuples and records of one size.
var mixedKinds = []mixedKind{
	{"bool", "true"},
	{"int", "7"},
	{"string", `"a"`},
	{"count", "count(3)"},
	{"float64", "1.5"},
	{"time.Duration", "3 * time.Second"},
	{"time.Time", "time.Unix(5, 0)"},
	{"numbers", "numbers{1, 2, 3}"},
	{"texts", `texts{"x", "y", "z"}`},
	{"inner", "inner{v: 1, t: true}"},
	{"other", `other{t: "x", v: "y"}`},
	{"*node", "&node{v: 1}"},
	{"*node", "(*node)(nil)"},
	{"*int", "new(4)"},
	{"[]int", "[]int{1, 2}"},
	{"[]string", `[]string{"p"}`},
	{"map[string]int", `map[string]int{"k": 1}`},
	{"error", `errors.New("plain")`},
	{"error", `fmt.Errorf("wrapped: %w", errors.New("inner"))`},
	{"error", `errors.Join(errors.New("one"), errors.New("two"))`},
	{"error", "madeUp()"},
	{"context.Context", "context.Background()"},
	{"context.Context", `context.WithValue(context.Background(), inner{v: 2}, "carried")`},
	{"any", "nil"},
}

// plainKinds are the kinds that need no operator to compare or print them.
var plainKinds = slices.DeleteFunc(slices.Clone(mixedKinds), func(k mixedKind) bool {
	return k.typ == "error" || k.typ == "context.Context" || strings.HasPrefix(k.typ, "time.")
})

// mixedPlaces are the places that hold an any. set puts the value x in one.
var mixedPlaces = map[string]string{
	"variable": "var held any\n\tswitch pick {\n%s\t}\n\tpick = 0\n\tturns()\n\tb.kept = held",
	"field":    "switch pick {\n%s\t}\n\tpick = 0\n\tturns()",
	"element":  "b.list = make([]any, 1)\n\tswitch pick {\n%s\t}\n\tpick = 0\n\tturns()",
	"map":      "b.byName = map[string]any{}\n\tswitch pick {\n%s\t}\n\tpick = 0\n\tturns()",
	"channel":  "switch pick {\n%s\t}\n\tpick = 0\n\tturns()\n\tb.kept = <-b.ch",
	"result":   "b.kept = give(pick)\n\tpick = 0\n\tturns()",
}

var mixedStores = map[string]string{
	"variable": "held = %s",
	"field":    "b.kept = %s",
	"element":  "b.list[0] = %s",
	"map":      `b.byName["k"] = %s`,
	"channel":  "b.ch <- %s",
}

// mixedNames are names the generated module gives its own fields and
// variables, in the order that puts a value before what tells its kind.
var mixedNames = []string{"v", "t", "e", "f", "value", "key", "x", "ok", "w", "c", "run", "args", "site", "a", "k", "h", "l", "pc", "n", "by", "at", "me", "y"}

// mixedHeader is what the programs share. fields are the names of int fields,
// which the module meets in this order.
func mixedHeader(fields []string) string {
	var b strings.Builder
	b.WriteString(`package mixed

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

var (
	_ = context.Background
	_ = errors.New
	_ = fmt.Errorf
	_ = strconv.Atoi
	_ = strings.TrimSpace
	_ sync.Mutex
	_ = time.Unix
)

type count int

type numbers [3]int

type texts [3]string

type inner struct {
	v int
	t bool
}

type other struct{ t, v string }

type node struct{ v int }

type box struct {
`)
	for _, name := range fields {
		b.WriteString("\t" + name + " int\n")
	}
	b.WriteString(`	picks  map[int]bool
	kept   any
	list   []any
	byName map[string]any
	ch     chan any
}

func madeUp() error { _, err := os.Stat("x"); return err }

func turns() {
	for i := 0; i < 2; i++ {
	}
}

func choose(b *box) int {
	for n := range b.picks {
		return n
	}
	return 0
}
`)
	return b.String()
}

// mixedProgram puts values of the kinds given in one place, a kind on each
// path. With wide, the caller has more than 32 slots.
func mixedProgram(place string, kinds []mixedKind, fields []string, wide bool) string {
	var b, cases, picks strings.Builder
	b.WriteString(mixedHeader(fields))
	for i, k := range kinds {
		fmt.Fprintf(&picks, "%d: true, ", i)
		if place == "result" {
			fmt.Fprintf(&cases, "\tcase %d:\n\t\treturn %s\n", i, k.value)
			continue
		}
		fmt.Fprintf(&cases, "\tcase %d:\n\t\t"+mixedStores[place]+"\n", i, k.value)
	}
	fmt.Fprintf(&b, "\nfunc setup() *box { return &box{picks: map[int]bool{%s}, ch: make(chan any, 1)} }\n", picks.String())
	body := mixedPlaces[place]
	if place == "result" {
		b.WriteString("\nfunc give(pick int) any {\n\tswitch pick {\n" + cases.String() + "\t}\n\treturn nil\n}\n")
	} else {
		body = fmt.Sprintf(body, cases.String())
	}
	b.WriteString("\nfunc run(b *box) {\n\tpick := choose(b)\n\t" + body + "\n" + mixedPadding(wide) + "}\n")
	return b.String()
}

// mixedPadding is locals that do nothing but bring a function over 32 slots.
func mixedPadding(wide bool) string {
	if !wide {
		return ""
	}
	var names, zeros, blanks []string
	for i := range 32 {
		names, zeros, blanks = append(names, fmt.Sprintf("p%d", i)), append(zeros, "0"), append(blanks, "_")
	}
	return "\t" + strings.Join(names, ", ") + " := " + strings.Join(zeros, ", ") + "\n\t" + strings.Join(blanks, ", ") + " = " + strings.Join(names, ", ") + "\n"
}

// helpersProgram calls a helper for each kind, one after another. The helpers
// are alike but for the kind they return, so in a wide caller their frames are
// of one length and share a place. A helper returns early where Atoi fails, so
// one path is in the next helper while another is still in this one.
func helpersProgram(kinds []mixedKind, fields []string) string {
	var b, calls strings.Builder
	b.WriteString(mixedHeader(fields))
	b.WriteString("\nfunc setup() *box { return &box{} }\n")
	for i, k := range kinds {
		fmt.Fprintf(&b, "\nfunc helper%d(text string) %s {\n\tvar x, zero %[2]s\n\t_, err := strconv.Atoi(text)\n\tif err != nil {\n\t\treturn zero\n\t}\n\t_ = strings.TrimSpace(text)\n\tx = %s\n\treturn x\n}\n", i, k.typ, k.value)
		fmt.Fprintf(&calls, "\t_ = helper%d(\"x\")\n", i)
	}
	b.WriteString("\nfunc run(b *box) {\n" + calls.String() + mixedPadding(true) + "}\n")
	return b.String()
}

// verdictOf runs the checker on a program with one caller, or on two where it
// declares a function run2. edit may change the generated modules first.
func verdictOf(t *testing.T, source string, edit func(data, flow string) (string, string)) verdict {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "mixed.go")
	WriteTestFile(t, path, source, 0o600)
	s := SourceScenario{File: path, Setup: "setup", Actors: map[string]string{"a": "run"}}
	if strings.Contains(source, "\nfunc run2(") {
		s.Actors["b"] = "run2"
	}
	found, err := s.read(t.Context())
	if err != nil {
		t.Fatalf("%v\n%s", err, source)
	}
	p, err := found.compile(t.Context(), false)
	if err != nil {
		t.Fatalf("%v\n%s", err, source)
	}
	data, flow := p.Data(), p.Flow("", "")
	if edit != nil {
		data, flow = edit(data, flow)
	}
	root, config := filepath.Join(dir, "GoFlow.tla"), filepath.Join(dir, "GoFlow.cfg")
	WriteTestFile(t, filepath.Join(dir, "GoData.tla"), data, 0o600)
	WriteTestFile(t, root, flow, 0o600)
	WriteTestFile(t, config, "INIT GoInit\nNEXT GoNext\nINVARIANT GoFollows\n", 0o600)
	v, err := runSearch(t.Context(), root, config, nil, "mixed")
	if errors.Is(err, ErrNoChecker) && os.Getenv("CI") == "" {
		t.Skip(err)
	}
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// passes requires a program to be checked to its end.
func passes(t *testing.T, source string) {
	t.Helper()
	if v := verdictOf(t, source, nil); v.Status != "ok" || !v.clean {
		t.Fatalf("%s %s: %s\n%s", v.Status, v.Name, v.Message, source)
	}
}

func TestPlacesThatHoldEveryKind(t *testing.T) {
	reversed := slices.Clone(mixedNames)
	slices.Reverse(reversed)
	for place := range mixedPlaces {
		for name, fields := range map[string][]string{"value first": mixedNames, "kind first": reversed} {
			for _, wide := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/%s/wide=%v", place, name, wide), func(t *testing.T) {
					ParallelGo(t)
					passes(t, mixedProgram(place, mixedKinds, fields, wide))
					// An error, a context and a time bring operators into the
					// module, whose text may meet the names in a better order.
					passes(t, mixedProgram(place, plainKinds, fields, wide))
				})
			}
		}
	}
}

func TestHelpersWhoseFramesShareAPlace(t *testing.T) {
	// Each helper doubles the states of the step, so a program has a few.
	for few := range slices.Chunk(mixedKinds[:len(mixedKinds)-1], 4) {
		t.Run(few[0].value, func(t *testing.T) {
			ParallelGo(t)
			passes(t, helpersProgram(few, mixedNames))
		})
	}
}

// layout is a place whose label the generated module writes in a form of its
// own, with a program that needs it. old puts back a layout without the label
// first, by editing the generated modules.
type layout struct {
	source string
	old    func(t *testing.T, data, flow string) (string, string)
}

// inFlow is an edit of GoFlow alone: a pattern and what replaces it.
func inFlow(pattern, with string) func(*testing.T, string, string) (string, string) {
	return func(t *testing.T, data, flow string) (string, string) {
		t.Helper()
		edited := regexp.MustCompile(pattern).ReplaceAllString(flow, with)
		if edited == flow {
			t.Fatalf("the generated module has nothing that matches %s:\n%s", pattern, flow)
		}
		return data, edited
	}
}

func layouts() map[string]layout {
	intAndText := []mixedKind{{"int", "7"}, {"string", `"a"`}}
	program := func(text string) string { return mixedHeader(mixedNames) + text }
	return map[string]layout{
		"an interface": {
			mixedProgram("field", intAndText, mixedNames, false),
			func(t *testing.T, data, flow string) (string, string) {
				// The checker orders the fields of a record as it first met them,
				// so v has to come before t.
				const types = "\\* The type an interface holds, as Go"
				data = broken(t, data, "GoValueOf(x) == x[2]\n", "")
				data = strings.ReplaceAll(broken(t, data, types, "GoValueOf(x) == x.v\n"+types), "x[1]", "x.t")
				flow = broken(t, flow, "GoTag(x) == x[1]\n", "GoFirst(x) == x.v\nGoTag(x) == x.t\n")
				for _, box := range [][2]string{{`""`, `""`}, {`"int"`, "7"}, {`"string"`, `"a"`}} {
					flow = broken(t, flow, "<<"+box[0]+", "+box[1]+">>", "[t |-> "+box[0]+", v |-> "+box[1]+"]")
				}
				return data, flow
			},
		},
		"a frame": {
			helpersProgram(intAndText, mixedNames),
			inFlow(`(?m)^(GoFrame\d+_\d+ == <<)"[^"]*"`, `${1}""`),
		},
		"a function value": {
			program(`
type text string

func (n count) show() {}
func (s text) show()  {}

type hook struct {
	picks map[int]bool
	run   func()
}

func setup() *hook { return &hook{picks: map[int]bool{0: true, 1: true}} }

func run(h *hook) {
	pick := choose(&box{picks: h.picks})
	n, s := count(7), text("a")
	if pick == 0 {
		h.run = n.show
	} else {
		h.run = s.show
	}
	pick = 0
	turns()
}
`),
			inFlow(`<<("[^"]*\.show"), ([^<>]*)>>`, "<<$2, $1>>"),
		},
		"what wakes a caller": {
			program(`
type desk struct {
	picks   map[int]bool
	numbers chan int
	texts   chan string
	got     string
}

func setup() *desk {
	return &desk{picks: map[int]bool{0: true, 1: true}, numbers: make(chan int), texts: make(chan string)}
}

func run(d *desk) {
	select {
	case <-d.numbers:
		d.got = "number"
	case s := <-d.texts:
		d.got = s
	}
}

func run2(d *desk) {
	select {
	case d.numbers <- 7:
	case d.texts <- "a":
	}
}
`),
			inFlow(`<<(w\.c), ([^<>,]*), (TRUE|FALSE), (TRUE|FALSE)>>`, "<<$2, $1, $3, $4>>"),
		},
		"an array of a generic function": {
			program(genericProgram("[]int", "[]string", "[]T{v}", "[]T")),
			inFlow(`\[string\]#`, "[int]#"),
		},
		"a map of a generic function": {
			program(genericProgram("map[string]int", "map[string]string", `map[string]T{"k": v}`, "map[string]T")),
			inFlow(`\[map\[string\]string\]#`, "[map[string]int]#"),
		},
		"a cell of a generic function": {
			program(genericProgram("*int", "*string", "new(v)", "*T")),
			inFlow(`\[string\]#`, "[int]#"),
		},
	}
}

// genericProgram calls one generic function with a number or with a text, so
// one allocation makes an object that holds either.
func genericProgram(number, text, made, result string) string {
	return fmt.Sprintf(`
type shelf struct {
	picks   map[int]bool
	numbers %s
	texts   %s
}

func setup() *shelf { return &shelf{picks: map[int]bool{0: true, 1: true}} }

func make1[T any](v T) %s { return %s }

func run(s *shelf) {
	pick := choose(&box{picks: s.picks})
	if pick == 0 {
		s.numbers = make1(7)
	} else {
		s.texts = make1("a")
	}
	pick = 0
	s.numbers, s.texts = nil, nil
	turns()
}
`, number, text, result, made)
}

func TestLayoutsWithALabel(t *testing.T) {
	for name, l := range layouts() {
		t.Run(name, func(t *testing.T) {
			ParallelGo(t)
			passes(t, l.source)
			// The label is what lets the check end: without it, the checker
			// stops where it orders the two kinds, or asks whether they are equal.
			v := verdictOf(t, l.source, func(data, flow string) (string, string) { return l.old(t, data, flow) })
			if v.Status != "error" || !strings.Contains(v.Message, "Attempted to compare") && !strings.Contains(v.Message, "Attempted to check equality") {
				t.Errorf("want the old layout to stop the checker, got %s %s: %s", v.Status, v.Name, v.Message)
			}
		})
	}
}
