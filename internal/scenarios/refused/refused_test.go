package refused

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/extract"
	"go.kenn.io/go2tla/internal/scenariotest"
)

// want is a line of the fixture that must be refused, with a pattern its
// message must match.
type want struct {
	line    int
	message *regexp.Regexp
	met     bool
}

var marked = regexp.MustCompile(`// want "((?:[^"\\]|\\.)*)"`)

// Every function of the fixture is read as a scenario's one caller, or as
// its Setup. What the check refuses must be the lines the fixture marks, each
// with the message it gives, and nothing else: a refusal that names the wrong
// line is as much a fault as one that is missing.
func TestCodeTheCheckCannotReadIsRefused(t *testing.T) {
	const file = "refused.go"
	fset := token.NewFileSet()
	parsed, err := parser.ParseFile(fset, file, nil, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	var wants []*want
	for _, group := range parsed.Comments {
		for _, comment := range group.List {
			if m := marked.FindStringSubmatch(comment.Text); m != nil {
				pattern := strings.NewReplacer(`\"`, `"`, `\\`, `\`).Replace(m[1])
				wants = append(wants, &want{line: fset.Position(comment.Pos()).Line, message: regexp.MustCompile(pattern)})
			}
		}
	}
	checked := 0
	for _, decl := range parsed.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv != nil {
			continue
		}
		// Two callers run the function, so its code is read twice. What is
		// refused must be the same as for one.
		check := modelcheck.SourceScenario{File: file, Setup: "fresh", Actors: map[string]string{"A": fn.Name.Name, "B": fn.Name.Name}}
		switch {
		case fn.Name.Name == "fresh":
			continue
		case fn.Type.Params.NumFields() == 0 && fn.Type.Results.NumFields() == 1:
			check = modelcheck.SourceScenario{File: file, Setup: fn.Name.Name, Actors: map[string]string{"A": "nothing"}}
		case fn.Type.Params.NumFields() != 1 || fn.Type.Results.NumFields() != 0 || fn.Type.TypeParams != nil:
			// A helper the callers call.
			continue
		}
		checked++
		t.Run(fn.Name.Name, func(t *testing.T) {
			first, last := fset.Position(fn.Pos()).Line, fset.Position(fn.End()).Line
			_, err := check.Generate("Rule")
			var refused *extract.Refused
			if err != nil && !errors.As(err, &refused) {
				t.Fatalf("want the code read or refused, got: %v", err)
			}
			var items []extract.Refusal
			if refused != nil {
				items = refused.Items
			}
			// Only this function's marks count. A refusal that names a line
			// of another function is wrong here, and must not meet that
			// function's mark for it.
			var mine []*want
			for _, w := range wants {
				if w.line >= first && w.line <= last {
					mine = append(mine, &want{line: w.line, message: w.message})
				}
			}
		next:
			for _, item := range items {
				for _, w := range mine {
					if !w.met && w.line == item.Pos.Line && item.Pos.Filename == file && w.message.MatchString(item.Message) {
						w.met = true
						continue next
					}
				}
				t.Errorf("%s: refused where the fixture marks no such refusal: %s", item.Pos, item.Message)
			}
			for _, w := range mine {
				if !w.met {
					t.Errorf("%s:%d: not refused with a message that matches %q", file, w.line, w.message)
				}
			}
		})
	}
	if checked < 25 {
		t.Errorf("read %d functions of the fixture, which has more", checked)
	}
}

// docs/reference.md shows what a refusal says. It shows this one, as it is.
func TestTheReferenceShowsARefusalAsItIs(t *testing.T) {
	_, err := modelcheck.SourceScenario{File: "shown.go", Setup: "fresh", Actors: map[string]string{"A": "threeAtOnce"}}.Generate("Rule")
	if err == nil {
		t.Fatal("threeAtOnce is read, and the fixture is written to be refused")
	}
	reference, readErr := os.ReadFile("../../../docs/reference.md")
	if readErr != nil {
		t.Fatal(readErr)
	}
	if shown := "```text\n" + err.Error() + "\n```"; !strings.Contains(string(reference), shown) {
		t.Errorf("docs/reference.md does not show this refusal as it is now:\n%s", shown)
	}
}

// Two functions that reach each other are refused where the second calls
// the first again, from a declared caller and from a function literal.
func TestFunctionsThatReachEachOtherAreRefused(t *testing.T) {
	const want = "mutual.go:14:2: ping is already running"
	for name, check := range map[string]interface{ Generate(string) (string, error) }{
		"a declared caller":  modelcheck.SourceScenario{File: "mutual.go", Setup: "fresh", Actors: map[string]string{"A": "mutual"}},
		"a function literal": modelcheck.Scenario[*thing]{Setup: fresh, Actors: map[string]func(*thing){"A": func(th *thing) { ping(th, 1) }}},
	} {
		t.Run(name, func(t *testing.T) {
			scenariotest.Refused(t, check, want)
		})
	}
}

// A function literal can read a variable of the test around it, and the
// check never runs the test, so it cannot know what the variable holds.
func TestACallerThatReadsAVariableOfItsTestIsRefused(t *testing.T) {
	n := 3
	// The literal is three lines below this call.
	_, _, line, _ := runtime.Caller(0)
	_, err := modelcheck.Scenario[*thing]{
		Setup:  fresh,
		Actors: map[string]func(*thing){"A": func(th *thing) { th.n = n }},
	}.Generate("Rule")
	// The refusal names the place in this file where the literal reads n.
	if want := fmt.Sprintf("refused_test.go:%d:65: n is a variable of the function around this one", line+3); err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("want an error that says %q, got: %v", want, err)
	}
}

func freshMutex() *sync.Mutex { return &sync.Mutex{} }

// What makes a scenario no scenario at all is an error before any code is
// read.
func TestAScenarioThatCannotBeReadIsAnError(t *testing.T) {
	for _, test := range []struct {
		name  string
		check interface{ Generate(string) (string, error) }
		want  string
	}{
		{"no Setup", modelcheck.Scenario[*thing]{Actors: map[string]func(*thing){"A": nothing}}, "a scenario needs Setup"},
		{"no actors", modelcheck.Scenario[*thing]{Setup: fresh}, "a scenario needs at least one actor"},
		{"an actor with no name", modelcheck.Scenario[*thing]{Setup: fresh, Actors: map[string]func(*thing){"": nothing}}, "an actor needs a name"},
		{"an actor with no function", modelcheck.Scenario[*thing]{Setup: fresh, Actors: map[string]func(*thing){"A": nil}}, `actor "A": a nil function has no code to read`},
		{"a function the file does not have", modelcheck.SourceScenario{File: "refused.go", Setup: "fresh", Actors: map[string]string{"A": "missing"}}, `actor "A": refused.go: no function missing in package refused`},
		{"a Setup that takes a value", modelcheck.SourceScenario{File: "refused.go", Setup: "nothing", Actors: map[string]string{"A": "nothing"}}, "Setup takes nothing and returns one value"},
		{"a caller that takes another type", modelcheck.SourceScenario{File: "refused.go", Setup: "fresh", Actors: map[string]string{"A": "double"}}, `the function of actor "A" takes one value, what Setup returns, a *thing`},
		{"a generic function named as a caller", modelcheck.SourceScenario{File: "refused.go", Setup: "fresh", Actors: map[string]string{"A": "genericCaller"}}, "genericCaller is a generic function"},
		{"functions of two packages", modelcheck.Scenario[*sync.Mutex]{Setup: freshMutex, Actors: map[string]func(*sync.Mutex){"A": (*sync.Mutex).Lock}}, "the functions read together are of one package"},
		{"an external test package", modelcheck.SourceScenario{File: "testdata/external/external_test.go", Setup: "setup", Actors: map[string]string{"A": "caller"}}, "an external test package; write it in package external"},
		{"a reserved contract name", modelcheck.Scenario[*thing]{Setup: fresh, Actors: map[string]func(*thing){"A": nothing}}, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			module := "Rule"
			if test.want == "" {
				module, test.want = "GoData", `contract module "GoData" is reserved`
			}
			_, err := test.check.Generate(module)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Errorf("want an error that says %q, got: %v", test.want, err)
			}
		})
	}
}
