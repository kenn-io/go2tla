package modelcheck

import (
	"context"
	"errors"
	"fmt"
	"go/ast"
	"go/build"
	"go/types"
	"maps"
	"slices"
	"strings"
	"testing"

	"go.kenn.io/go2tla/internal/effects"
	"go.kenn.io/go2tla/internal/extract"
)

// Scenario is a race check written in Go. Setup builds the objects the
// callers share and returns them. Each function in Actors is one caller: it
// takes what Setup returned and runs once, while the others run.
//
// The functions are never called. The check finds the source of each one and
// reads it, with the functions of the package it calls, and keeps the values
// that code touches in state of its own. So a scenario has no Calls, Assigns
// or Conditions: the code says what it does. Code the check cannot read is
// refused with its position.
//
// The callers switch only at synchronization points: a call on a sync.Mutex.
// The code from one such call to the next is one step. Go behaves this way
// for a program without data races, which the check assumes and does not
// test; `go test -race` reports a race on a schedule the tests run.
//
// The test must be in the package under test, not in an external test
// package, so the functions can reach unexported fields.
type Scenario[T any] struct {
	Setup  func() T
	Actors map[string]func(T)
	// Rules are the rules of the check written in Go, by name: each
	// reports whether a state is allowed, given what Setup returned. They
	// are read, never run. With Rules, Check, Verify and ExpectViolation
	// take no contract: pass "".
	Rules map[string]func(T) bool
	// FollowLibrarySource reads closed library functions that return a
	// literal or zero composite, and the constructors and value methods of
	// structs that keep only scalars, all private, as pgconn.CommandTag, and
	// the hashicorp/golang-lru cache. It refuses one it cannot read. It
	// applies only to checks with Go rules.
	// Stubs take precedence. Generate always uses ordinary dispatch.
	FollowLibrarySource bool
	// Stubs stand in for calls the check cannot read, by the call's name
	// as a refusal gives it: "time.Now", "Store.Get". Each is a function of
	// the test that takes what a method is called on, then the call's
	// arguments, and returns what the call returns. The check reads it in
	// place of the call.
	Stubs map[string]any
}

// SourceScenario is a Scenario whose functions are named, for code the test
// binary does not build, such as a fixture under testdata. File is a Go file
// of the package. Setup and each value of Actors name a function of that
// package, declared in any of its files.
type SourceScenario struct {
	File, Setup string
	Actors      map[string]string
}

// scenario is a scenario's functions as found in a type-checked package.
type scenario struct {
	src                 *checked
	setup               ast.Node
	actors              []extract.Actor
	rules               []extract.GoRule
	followLibrarySource bool
	stubs               []extract.Stub
}

// read finds the source of every function of s.
func (s Scenario[T]) read(ctx context.Context) (*scenario, error) {
	if s.Setup == nil {
		return nil, errors.New("a scenario needs Setup, the function that builds what the callers share")
	}
	found := &scenario{
		followLibrarySource: s.FollowLibrarySource,
		actors:              make([]extract.Actor, len(s.Actors)),
		rules:               make([]extract.GoRule, len(s.Rules)),
		stubs:               make([]extract.Stub, len(s.Stubs)),
	}
	// Keep each function with its destination while packageOf resolves
	// the paths for all of them together.
	type input struct {
		what string
		fn   any
		dest *ast.Node
	}
	all := make([]input, 0, 1+len(s.Actors)+len(s.Rules)+len(s.Stubs))
	all = append(all, input{"Setup", s.Setup, &found.setup})
	for i, name := range slices.Sorted(maps.Keys(s.Actors)) {
		found.actors[i].Name = name
		all = append(all, input{fmt.Sprintf("actor %q", name), s.Actors[name], &found.actors[i].Func})
	}
	for i, name := range slices.Sorted(maps.Keys(s.Rules)) {
		found.rules[i].Name = name
		all = append(all, input{fmt.Sprintf("rule %q", name), s.Rules[name], &found.rules[i].Func})
	}
	for i, name := range slices.Sorted(maps.Keys(s.Stubs)) {
		found.stubs[i].Name = name
		all = append(all, input{fmt.Sprintf("stub %q", name), s.Stubs[name], &found.stubs[i].Func})
	}
	places := make([]placed, len(all))
	for i, f := range all {
		at, err := whereIs(f.fn)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f.what, err)
		}
		places[i] = at
	}
	// packageOf refuses functions of two packages, of the external test
	// package, and of files that are not there.
	src, err := packageOf(ctx, places)
	if err != nil {
		return nil, err
	}
	found.src = src
	for i, f := range all {
		if *f.dest, err = places[i].find(src); err != nil {
			return nil, fmt.Errorf("%s: %w", f.what, err)
		}
	}
	return found, found.valid()
}

// read finds the functions s names.
func (s SourceScenario) read(ctx context.Context) (*scenario, error) {
	if s.File == "" || s.Setup == "" {
		return nil, errors.New("a scenario needs File, a Go file of the package, and Setup, the function that builds what the callers share")
	}
	src, err := parseIn(ctx, s.File)
	if err != nil {
		return nil, err
	}
	if err := inside(src); err != nil {
		return nil, err
	}
	function := func(name string) (ast.Node, error) {
		for _, f := range src.files {
			for _, decl := range f.Decls {
				if fn, ok := decl.(*ast.FuncDecl); ok && fn.Recv == nil && fn.Name.Name == name && fn.Body != nil {
					if fn.Type.TypeParams != nil {
						return nil, fmt.Errorf("%s: %s is a generic function, which a scenario cannot read yet", s.File, name)
					}
					return fn, nil
				}
			}
		}
		return nil, fmt.Errorf("%s: no function %s in package %s", s.File, name, src.file.Name.Name)
	}
	found := &scenario{src: src}
	if found.setup, err = function(s.Setup); err != nil {
		return nil, fmt.Errorf("Setup: %w", err)
	}
	for _, name := range slices.Sorted(maps.Keys(s.Actors)) {
		node, err := function(s.Actors[name])
		if err != nil {
			return nil, fmt.Errorf("actor %q: %w", name, err)
		}
		found.actors = append(found.actors, extract.Actor{Name: name, Func: node})
	}
	return found, found.valid()
}

// inside reports a scenario written in an external test package, whose
// functions cannot reach the unexported fields the callers use.
func inside(src *checked) error {
	name := src.file.Name.Name
	file := src.fset.PositionFor(src.file.Pos(), false).Filename
	if strings.HasSuffix(file, "_test.go") && strings.HasSuffix(name, "_test") {
		return fmt.Errorf("the scenario is in package %s, an external test package; write it in package %s, so its functions reach the unexported fields the callers use", name, strings.TrimSuffix(name, "_test"))
	}
	return nil
}

// valid reports what keeps a scenario from being read at all.
func (s *scenario) valid() error {
	if len(s.actors) == 0 {
		return errors.New("a scenario needs at least one actor")
	}
	for _, a := range s.actors {
		if a.Name == "" {
			return errors.New("an actor needs a name")
		}
	}
	return nil
}

// compile lowers the scenario's functions to the instructions of a model.
func (s *scenario) compile(ctx context.Context, goRules bool) (*extract.Program, error) {
	var rules []extract.GoRule
	if goRules {
		rules = s.rules
	}
	for {
		p, missing, err := s.lower(ctx, rules)
		if missing == nil {
			return p, err
		}
		// Each round adds a package, so the rounds end.
		s.src = s.src.withBodies(ctx, missing.Path())
	}
}

// lower stops where it needs a body the build has not read, and gives the
// package that holds it. A large scenario takes seconds to lower, and none
// of what follows such a call would be kept.
func (s *scenario) lower(ctx context.Context, rules []extract.GoRule) (p *extract.Program, missing *types.Package, err error) {
	type stop struct{ pkg *types.Package }
	defer func() {
		if r := recover(); r != nil {
			at, ok := r.(stop)
			if !ok {
				panic(r)
			}
			missing = at.pkg
		}
	}()
	p, err = extract.Compile(ctx, extract.Package{
		Fset: s.src.fset, Files: s.src.files, Info: s.src.info, Pkg: s.src.pkg, Facts: s.src.facts, Build: buildContext(), Source: s.src.graph,
		Need: func(pkg *types.Package) { panic(stop{pkg}) }, Effects: s.src.effects(),
	}, extract.Scenario{Setup: s.setup, Actors: s.actors, Stubs: s.stubs, Rules: rules, FollowLibrarySource: s.followLibrarySource})
	return p, nil, err
}

func (src *checked) effects() *effects.Analysis {
	if src.build == nil {
		return nil
	}
	return src.build.effects
}

// reader is either kind of scenario.
type reader interface {
	read(ctx context.Context) (*scenario, error)
}

func generateScenario(r reader, contractModule string) (string, error) {
	s, err := r.read(context.Background())
	if err != nil {
		return "", err
	}
	if err := contractName(contractModule); err != nil {
		return "", err
	}
	// Generate exposes the model to an arbitrary TLA+ contract.
	p, err := s.compile(context.Background(), false)
	if err != nil {
		return "", err
	}
	return p.Flow(contractModule, ""), nil
}

func verifyScenario(t testing.TB, r reader, contract string, opts []Option) {
	t.Helper()
	if err := checkScenario(testContext(t), r, contract, opts); err != nil {
		unchecked(t, err)
		t.Fatal(err)
	}
}

func expectScenarioViolation(t testing.TB, r reader, contract, name string, opts []Option) *Violation {
	t.Helper()
	err := checkScenario(testContext(t), r, contract, opts)
	return expected(t, err, contract, name)
}

// Generate returns the text of the GoFlow module the scenario produces,
// without running the checker. Check adds to it one name for each rule the
// contract's config lists, which Generate does not read.
func (s Scenario[T]) Generate(contractModule string) (string, error) {
	return generateScenario(s, contractModule)
}

// Check reads the scenario, runs the checker against the rules contract and
// its config name, and returns nil, a *Violation, an *Unfinished, or an error
// that says why the scenario could not be read or checked.
func (s Scenario[T]) Check(ctx context.Context, contract string, opts ...Option) error {
	return checkScenario(ctx, s, contract, opts)
}

// Verify fails the test on any error from Check.
func (s Scenario[T]) Verify(t testing.TB, contract string, opts ...Option) {
	t.Helper()
	verifyScenario(t, s, contract, opts)
}

// ExpectViolation requires a counterexample for the rule called name and
// returns it. Use it for a control, as the function of that name.
func (s Scenario[T]) ExpectViolation(t testing.TB, contract, name string, opts ...Option) *Violation {
	t.Helper()
	return expectScenarioViolation(t, s, contract, name, opts)
}

// Generate returns the text of the GoFlow module the scenario produces,
// without running the checker. Check adds to it one name for each rule the
// contract's config lists, which Generate does not read.
func (s SourceScenario) Generate(contractModule string) (string, error) {
	return generateScenario(s, contractModule)
}

// Check is Scenario.Check for a scenario whose functions are named.
func (s SourceScenario) Check(ctx context.Context, contract string, opts ...Option) error {
	return checkScenario(ctx, s, contract, opts)
}

// Verify fails the test on any error from Check.
func (s SourceScenario) Verify(t testing.TB, contract string, opts ...Option) {
	t.Helper()
	verifyScenario(t, s, contract, opts)
}

// ExpectViolation requires a counterexample for the rule called name and
// returns it.
func (s SourceScenario) ExpectViolation(t testing.TB, contract, name string, opts ...Option) *Violation {
	t.Helper()
	return expectScenarioViolation(t, s, contract, name, opts)
}

// goRuleExprs translates the rules the scenario states in Go into TLA+ expressions.
func (s *scenario) goRuleExprs(p *extract.Program) ([]extract.TranslatedRule, error) {
	var callers []string
	for _, a := range s.actors {
		callers = append(callers, a.Name)
	}
	slices.Sort(callers)
	return extract.RuleExprs(extract.Package{
		Fset: s.src.fset, Files: s.src.files, Info: s.src.info, Pkg: s.src.pkg,
	}, s.rules, callers, p)
}

// buildContext is the build the check reads packages for, with its tags,
// for the extractor to read another package's source as the build takes it.
func buildContext() *build.Context {
	ctx := building().ctx
	return &ctx
}
