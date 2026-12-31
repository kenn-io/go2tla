package engine

import (
	"go/ast"
	"iter"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

type located struct{ n int }

func (l *located) bump() { l.n++ }

// func1 is a method with the name the runtime gives a function literal.
func (l *located) func1() func(*located) {
	return func(l *located) { l.n = 6 }
}

type locatedAlias = located

// byValue has a value receiver.
func (l located) byValue() int { return l.n }

// viaAlias is declared on an alias of its receiver's type.
func (l *locatedAlias) viaAlias() { l.n = 7 }

// locatedPointer is an alias of a pointer to the type, which a scenario
// refuses as a receiver.
type locatedPointer = *located

func (l locatedPointer) viaPointerAlias() { l.n = 12 }

// glob is an ordinary function, and a literal in it is found like any other.
func glob() func(*located) {
	return func(l *located) { l.n = 11 }
}

var packageLiteral = func(l *located) { l.n = 8 }

// packageLiterals holds literals as a package's shared rules are held. The
// second holds another, which the runtime names after it.
var packageLiterals = map[string]func(*located) func(){
	"plain": func(l *located) func() { return nil },
	"inner": func(l *located) func() {
		return func() { l.n = 13 }
	},
}

// The runtime gives both of these one line, and names neither variable.
var packageFirst, packageSecond = func(*located) {}, func(*located) {}

var initLiteral func(*located)

func init() {
	initLiteral = func(l *located) {
		helper := func() { l.n = 9 }
		helper()
		l.n = 10
	}
}

func declaredCaller(l *located) { l.bump() }

var keptLiteral func(*located)

// keeping keeps a function and returns something to range over.
func keeping(fn func(*located)) iter.Seq[int] {
	keptLiteral = fn
	return slices.Values([]int{1})
}

func generic[T any](T) {}

// shown says which function a lookup found: a declaration by its name, and a
// literal by its text.
func shown(node ast.Node) string {
	if fn, ok := node.(*ast.FuncDecl); ok {
		return "declaration of " + Selector(fn)
	}
	return spelling(node)
}

// The tool reads a caller from its source, and it gets the caller as a
// function value. A wrong match would check code the test did not name, so
// each form has to come back as the one function it is.
func TestSourceOfAFunctionValue(t *testing.T) {
	oneLine := func(l *located) { l.n = 1 }
	split := func(l *located) {
		l.n = 2
	}
	// The first statement sits two lines below the func keyword.
	spaced := func(
		l *located,
	) {
		l.n = 3
	}
	for _, test := range []struct {
		name string
		fn   any
		want string
	}{
		{"a literal on one line", oneLine, "func(l *located) {\n\tl.n = 1\n}"},
		{"a literal whose body starts on the next line", split, "func(l *located) {\n\tl.n = 2\n}"},
		{"a literal whose parameters span lines", spaced, "func(l *located) {\n\tl.n = 3\n}"},
		{"a declared function", declaredCaller, "declaration of declaredCaller"},
		{"a method named like a literal", (*located).func1, "declaration of located.func1"},
		{"a literal in a method named like a literal", (&located{}).func1(), "func(l *located) {\n\tl.n = 6\n}"},
		{"a method declared on an alias of its type", (*located).viaAlias, "declaration of locatedAlias.viaAlias"},
		{"a literal in a function named glob", glob(), "func(l *located) {\n\tl.n = 11\n}"},
		{"a literal of a package variable", packageLiteral, "func(l *located) {\n\tl.n = 8\n}"},
		{"a literal in a map a package variable holds", packageLiterals["plain"], "func(l *located) func() {\n\treturn nil\n}"},
		{"a literal inside a literal of a package variable", packageLiterals["inner"](nil), "func() {\n\tl.n = 13\n}"},
		{"a method with a value receiver", located.byValue, "declaration of located.byValue"},
	} {
		t.Run(test.name, func(t *testing.T) {
			src, node, err := sourceOf(test.fn)
			if err != nil {
				t.Fatal(err)
			}
			if got := shown(node); got != test.want {
				t.Errorf("got\n%s\nwant\n%s", got, test.want)
			}
			if got := filepath.Base(src.fset.Position(node.Pos()).Filename); got != "scenario_locate_test.go" {
				t.Errorf("found in %s", got)
			}
		})
	}
}

func TestSourceOfAFunctionValueRefusesWhatItCannotPlace(t *testing.T) {
	// gofmt keeps two literals on one line when they are this short.
	first, second := func(*located) {}, func(*located) {}
	var l located
	for _, test := range []struct {
		name string
		fn   any
		want string
	}{
		{"two literals on one line", first, "2 function literals have line"},
		{"the second of two literals on one line", second, "2 function literals have line"},
		{"a method value", l.bump, "a method value"},
		{"a generic function", generic[int], "generic"},
		{"two literals of package variables on one line", packageFirst, "2 function literals have line"},
		{"the second of two literals of package variables on one line", packageSecond, "2 function literals have line"},
		// The literal's first statement declares another literal. A lookup
		// that took the init function's number for a literal would find it.
		{"a literal of an init function", initLiteral, "of an init function, which the Go runtime does not name by its declaration"},
		{"a method declared on an alias of a pointer", (*located).viaPointerAlias, "declared on an alias of a pointer type"},
		{"a nil function", (func(*located))(nil), "nil"},
		{"a value that is not a function", 3, "not a function"},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, node, err := sourceOf(test.fn)
			if err == nil {
				t.Fatalf("want an error, found %s", spelling(node))
			}
			if !strings.Contains(err.Error(), test.want) {
				t.Errorf("want an error that says %q, got: %v", test.want, err)
			}
		})
	}
}

// A literal inside another is found by its own line, not the outer one's.
func TestSourceOfALiteralInsideALiteral(t *testing.T) {
	var inner func(*located)
	outer := func() {
		inner = func(l *located) { l.n = 4 }
	}
	outer()
	_, node, err := sourceOf(inner)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := node.(*ast.FuncLit); !ok || spelling(node) != "func(l *located) {\n\tl.n = 4\n}" {
		t.Errorf("got %s", spelling(node))
	}
}

// The runtime's name says which package a function is of. A directory can
// hold two, a package and its external test package, each with a function
// of one name.
func TestSourceKnowsTheFunctionsPackage(t *testing.T) {
	at, err := whereIs(declaredCaller)
	if err != nil {
		t.Fatal(err)
	}
	if at.pkg != "go.kenn.io/go2tla/internal/engine" || at.name != "declaredCaller" {
		t.Errorf("got package %q and name %q", at.pkg, at.name)
	}
}

type literalSource struct {
	name string
	fn   func(*located)
	want string
}

func checkLiteralSources(t *testing.T, cases []literalSource) {
	t.Helper()
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			_, node, err := sourceOf(test.fn)
			if err != nil {
				t.Fatal(err)
			}
			if got := spelling(node); !strings.Contains(got, test.want) {
				t.Errorf("found\n%s\nwhich has no %q", got, test.want)
			}
		})
	}
}

const never = false

// The runtime gives a function the line of its first instruction. That is
// not always the line of its first statement: a statement can compile to
// nothing. Each literal below is found in a build without the race detector
// too, where its first instruction is on a later line.
func TestSourceOfALiteralWhoseFirstStatementCompilesToNothing(t *testing.T) {
	checkLiteralSources(t, []literalSource{
		{"a constant kept in a variable", func(l *located) {
			x := 1
			l.n = x
		}, "x := 1"},
		{"a variable declared without a value", func(l *located) {
			var x int
			l.n = x + 1
		}, "var x int"},
		{"a constant declared in the literal", func(l *located) {
			const c = 1
			l.n = c
		}, "const c = 1"},
		{"a switch", func(l *located) {
			switch {
			case true:
				l.n = 1
			}
		}, "switch {"},
		{"a block", func(l *located) {
			{
				l.n = 1
			}
		}, "{\n\t\tl.n = 1"},
		{"an empty literal on three lines", func(l *located) {

		}, "func(l *located) {\n}"},
	})
}

// A literal whose statements all compile to nothing has its one instruction
// on the line of its closing brace. When the next literal opens on that
// line, the line is in both. The lookup must not take the next one: it
// refuses, or it finds the right one.
func TestSourceOfALiteralThatSharesALineWithTheNext(t *testing.T) {
	first, second := func(l *located) {
		if never {
			l.n = 1
		}
	}, func(l *located) {
		l.n = 2
	}
	_ = second
	_, node, err := sourceOf(first)
	if err == nil && !strings.Contains(spelling(node), "if never") {
		t.Errorf("the lookup of the first literal returned another:\n%s", spelling(node))
	}
}

// The functions read together are of one package, and not of an external
// test package. A trimmed path must lead to the same declaration.
func TestPackageOfTheFunctionsReadTogether(t *testing.T) {
	here, err := whereIs(declaredCaller)
	if err != nil {
		t.Fatal(err)
	}
	external := here
	external.pkg += "_test"
	trimmed := here
	trimmed.file = "go.kenn.io/go2tla/internal/engine/scenario_locate_test.go"
	places := []placed{trimmed}
	src, err := packageOf(t.Context(), places)
	if err != nil {
		t.Fatal(err)
	}
	if node, err := places[0].find(src); err != nil || shown(node) != "declaration of declaredCaller" {
		t.Fatalf("want declaredCaller, got %v, %v", node, err)
	}
	missing := here
	missing.file = here.pkg + "/missing.go"
	directed := here
	directed.file = "generated/other.go"
	named := here
	named.pkg = "command-line-arguments"
	for _, test := range []struct {
		name   string
		placed []placed
		want   string
	}{
		{"two packages", []placed{here, external}, "the functions read together are of one package"},
		{"the external test package", []placed{external}, "an external test package"},
		{"a file that is not there", []placed{missing}, "missing.go"},
		{"a line directive", []placed{directed}, "line directives"},
		{"files named on the command line", []placed{named}, "run go test on the package"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := packageOf(t.Context(), test.placed); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Errorf("want an error that says %q, got: %v", test.want, err)
			}
		})
	}
}

// Both the main module and a dependency provide example.org/m/p.
func TestAmbiguousTrimmedSource(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("GOWORK", "off")
	for name, contents := range map[string]string{
		"go.mod":     "module example.org/m\nrequire example.org/m/p v0.0.0\nreplace example.org/m/p => ./dep\n",
		"p/p.go":     "package p\nfunc F() {}\n",
		"dep/go.mod": "module example.org/m/p\n",
		"dep/p.go":   "package p\nfunc F() {}\n",
	} {
		name = filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			t.Fatal(err)
		}
		WriteTestFile(t, name, contents, 0o600)
	}
	if _, err := packageDir(t.Context(), dir, "example.org/m/p"); err == nil || !strings.Contains(err.Error(), "ambiguous import") {
		t.Fatalf("want an ambiguous import, got %v", err)
	}
}

// A function declared without a body is written in assembly, and there is
// nothing of it to read.
func TestSourceRefusesAFunctionWithoutABody(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "p.go")
	WriteTestFile(t, file, "package p\n\nfunc quick(n int) int\n", 0o644)
	src, err := parse(file)
	if err != nil {
		t.Fatal(err)
	}
	node, err := placed{file: file, pkg: "p", name: "quick", line: 3}.find(src)
	if err == nil || !strings.Contains(err.Error(), "no function quick with a body") {
		t.Errorf("want the lookup refused, got %v and: %v", node, err)
	}
}

// Two declarations can share a line. The one the runtime names is found,
// whichever of them comes first.
func TestSourceOfADeclarationThatSharesALine(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "p.go")
	WriteTestFile(t, file, "package p\n\nfunc first() {}; func second() {}\n", 0o644)
	src, err := parse(file)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"first", "second"} {
		node, err := placed{file: file, pkg: "p", name: name, line: 3}.find(src)
		if err != nil || shown(node) != "declaration of "+name {
			t.Errorf("for %s, found %v and: %v", name, node, err)
		}
	}
}

// The body of a loop that ranges over a function is a function of its own
// to the compiler. A literal in it is refused by its name. The literals
// around the loop are counted as the compiler counts them: one the loop
// ranges over is the function's own, and one in the loop's body is not.
func TestSourceAroundALoopThatRangesOverAFunction(t *testing.T) {
	var inLoop, inNamedLoop func(*located)
	before := func(l *located) { l.n = 20 }
	for range func(yield func(int) bool) { yield(1) } {
		inLoop = func(l *located) { l.n = 21 }
	}
	between := func(l *located) { l.n = 22 }
	// slices.Values returns an iter.Seq, a named type.
	for range slices.Values([]int{1}) {
		inNamedLoop = func(l *located) { l.n = 23 }
	}
	// A literal written in what a loop ranges over is the function's own.
	for range keeping(func(l *located) { l.n = 25 }) {
	}
	after := func(l *located) { l.n = 24 }
	checkLiteralSources(t, []literalSource{
		{"before the loops", before, "l.n = 20"},
		{"after a loop over a function literal", between, "l.n = 22"},
		{"in what a loop ranges over", keptLiteral, "l.n = 25"},
		{"after a loop over a function of a named type", after, "l.n = 24"},
	})
	for name, fn := range map[string]func(*located){"in a loop over a function literal": inLoop, "in a loop over a function of a named type": inNamedLoop} {
		t.Run(name, func(t *testing.T) {
			_, node, err := sourceOf(fn)
			if err == nil || !strings.Contains(err.Error(), "is a function literal inside a loop that ranges over a function") {
				t.Errorf("want the literal refused, got %v and: %v", node, err)
			}
		})
	}
}
