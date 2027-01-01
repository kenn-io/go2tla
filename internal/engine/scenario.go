package engine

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
	"go.kenn.io/go2tla/internal/oneway"
	"go.kenn.io/go2tla/internal/reach"
)

// Scenario is go2tla.Scenario, whose comments say what each field means.
type Scenario[T any] struct {
	Setup               func() T
	Actors              map[string]func(T)
	Rules               map[string]func(T) bool
	Reached             map[string]func(T) bool
	Contract            string
	FollowLibrarySource bool
	Stubs               map[string]any
}

// SourceScenario is go2tla.SourceScenario, whose comments say what each field means.
type SourceScenario struct {
	File, Setup string
	Actors      map[string]string
	Contract    string
}

// scenario is a scenario's functions as found in a type-checked package.
type scenario struct {
	src                 *checked
	setup               ast.Node
	actors              []extract.Actor
	rules, reached      []extract.GoRule
	followLibrarySource bool
	stubs               []extract.Stub
	oneWay              bool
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
		reached:             make([]extract.GoRule, len(s.Reached)),
		stubs:               make([]extract.Stub, len(s.Stubs)),
	}
	// Keep each function with its destination while packageOf resolves
	// the paths for all of them together.
	type input struct {
		what string
		fn   any
		dest *ast.Node
	}
	all := make([]input, 0, 1+len(s.Actors)+len(s.Rules)+len(s.Reached)+len(s.Stubs))
	all = append(all, input{"Setup", s.Setup, &found.setup})
	for i, name := range slices.Sorted(maps.Keys(s.Actors)) {
		found.actors[i].Name = name
		all = append(all, input{fmt.Sprintf("actor %q", name), s.Actors[name], &found.actors[i].Func})
	}
	for i, name := range slices.Sorted(maps.Keys(s.Rules)) {
		found.rules[i].Name = name
		all = append(all, input{fmt.Sprintf("rule %q", name), s.Rules[name], &found.rules[i].Func})
	}
	for i, name := range slices.Sorted(maps.Keys(s.Reached)) {
		if _, ok := s.Rules[name]; ok {
			return nil, fmt.Errorf("%q is in both Rules and Reached: give one of them another name", name)
		}
		found.reached[i].Name, found.reached[i].State = name, true
		all = append(all, input{fmt.Sprintf("reached %q", name), s.Reached[name], &found.reached[i].Func})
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
		rules = slices.Concat(s.rules, s.reached)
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
	}, extract.Scenario{Setup: s.setup, Actors: s.actors, Stubs: s.stubs, Rules: rules, FollowLibrarySource: s.followLibrarySource, OneWay: s.oneWay})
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
	var oneWay oneway.Report
	err := checkScenario(TestContext(t), r, contract, append(slices.Clip(opts), OneWay(&oneWay)))
	LogOneWay(t, oneWay)
	Report(t, err)
}

func expectScenarioViolation(t testing.TB, r reader, contract, name string, opts []Option) *Violation {
	t.Helper()
	err := checkScenario(TestContext(t), r, contract, append(slices.Clip(opts), Unprinted))
	return Expected(t, err, err, contract, name)
}

// Generate is go2tla.Scenario.Generate.
func (s Scenario[T]) Generate(contractModule string) (string, error) {
	return generateScenario(s, contractModule)
}

// Check is go2tla.Scenario.Check.
func (s Scenario[T]) Check(ctx context.Context, opts ...Option) error {
	return checkScenario(ctx, s, s.Contract, opts)
}

// Verify is go2tla.Scenario.Verify.
func (s Scenario[T]) Verify(t testing.TB, opts ...Option) {
	t.Helper()
	verifyScenario(t, s, s.Contract, opts)
}

// ExpectViolation is go2tla.Scenario.ExpectViolation.
func (s Scenario[T]) ExpectViolation(t testing.TB, name string, opts ...Option) *Violation {
	t.Helper()
	return expectScenarioViolation(t, s, s.Contract, name, opts)
}

// Generate is go2tla.SourceScenario.Generate.
func (s SourceScenario) Generate(contractModule string) (string, error) {
	return generateScenario(s, contractModule)
}

// Check is go2tla.SourceScenario.Check.
func (s SourceScenario) Check(ctx context.Context, opts ...Option) error {
	return checkScenario(ctx, s, s.Contract, opts)
}

// Verify is go2tla.SourceScenario.Verify.
func (s SourceScenario) Verify(t testing.TB, opts ...Option) {
	t.Helper()
	verifyScenario(t, s, s.Contract, opts)
}

// ExpectViolation is go2tla.SourceScenario.ExpectViolation.
func (s SourceScenario) ExpectViolation(t testing.TB, name string, opts ...Option) *Violation {
	t.Helper()
	return expectScenarioViolation(t, s, s.Contract, name, opts)
}

// goRuleExprs translates the rules the scenario states in Go, and the states
// it has to reach, into TLA+ expressions.
func (s *scenario) goRuleExprs(p *extract.Program) (rules []extract.TranslatedRule, reached reach.States, err error) {
	var callers []string
	for _, a := range s.actors {
		callers = append(callers, a.Name)
	}
	slices.Sort(callers)
	all, err := extract.RuleExprs(extract.Package{
		Fset: s.src.fset, Files: s.src.files, Info: s.src.info, Pkg: s.src.pkg,
	}, slices.Concat(s.rules, s.reached), callers, p)
	if err != nil {
		return nil, nil, err
	}
	return all[:len(s.rules)], all[len(s.rules):], nil
}

// buildContext is the build the check reads packages for, with its tags,
// for the extractor to read another package's source as the build takes it.
func buildContext() *build.Context {
	ctx := building().ctx
	return &ctx
}
