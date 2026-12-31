package go2tla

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

// Scenario is a concurrency check written in Go. Setup builds the shared state,
// Actors names the concurrent callers that run on it, and Rules states what
// must hold in every reachable state.
//
// The check reads the Go source of each function and the package functions it
// calls, and never runs them. Because the functions are read rather than run,
// a function literal cannot read variables from the enclosing test. Code the
// check cannot read is refused with its source position.
//
// Callers switch only at synchronization points: a call on a sync type, an
// atomic operation, or a channel operation. Everything from one
// synchronization point to the next is a single step. Go behaves this way for
// programs without data races; Scenario assumes there are no data races and
// does not test for them, so keep running go test -race.
//
// Write the check in the package under test, not in an external _test package,
// so the functions can reach unexported fields. State rules in Rules and pass
// "" as the contract argument to Verify, ExpectViolation, and Check, or leave
// Rules empty and pass a hand-written .tla contract with a sibling .cfg file.
type Scenario[T any] struct {
	// Setup builds the shared state each run starts from and returns it. It
	// runs once, alone, before any caller starts.
	Setup func() T
	// Actors maps each caller's name to the function it runs. Each caller
	// takes what Setup returned and runs once while the others run. A caller
	// can be a function literal, a declared function, or a method expression
	// such as (*counter).add.
	Actors map[string]func(T)
	// Rules holds the check's rules in Go, keyed by rule name. Each function
	// takes what Setup returned and reports whether a state is allowed; rules
	// are read, never run, and can use All and Done. This is the normal
	// way to state rules: pass "" as the contract to Check, Verify, and
	// ExpectViolation.
	Rules map[string]func(T) bool
	// FollowLibrarySource lets a check with Go rules read three kinds of
	// library function from source instead of sampling their results:
	// functions that return a literal or empty struct, constructors and value
	// methods of structs whose fields are all unexported booleans, integers,
	// or strings (such as pgconn.CommandTag), and lru.New, Cache.Add, and
	// Cache.Get from github.com/hashicorp/golang-lru/v2. For a struct of
	// private scalars, the check reads the function or refuses the check. It
	// defaults to false, Stubs take precedence, and Generate ignores it.
	FollowLibrarySource bool
	// Stubs replaces calls the check cannot read, keyed by the call name a
	// refusal reports (for example, "time.Now" or "Store.Get"). Each entry is
	// a Go function written in the test, in the package under test. It takes
	// the receiver (for a method) followed by the call's arguments, and
	// returns the call's results. The check reads the stub in place of the
	// call.
	Stubs map[string]any
}

// SourceScenario is a [Scenario] whose functions are named as strings rather
// than Go function values, for code the test binary does not build (such as a
// fixture under testdata). It checks rules from a .tla contract file.
type SourceScenario struct {
	// File is any Go file of the package under check. Setup names the
	// zero-argument setup function declared in that package.
	File, Setup string
	// Actors maps each caller's name to the name of a function declared in the
	// package.
	Actors map[string]string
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

// Generate returns the text of the generated GoFlow TLA+ module for s without
// running the checker. Pass the name of a .tla contract module; Check adds the
// contract config's rule names, which Generate does not read.
func (s Scenario[T]) Generate(contractModule string) (string, error) {
	return generateScenario(s, contractModule)
}

// Check reads s, runs the Everystate checker, and returns nil when every
// explored order satisfies every rule. Pass "" for contract when rules are in
// s.Rules, or the path to a .tla contract (with a sibling .cfg file) when
// s.Rules is empty. Otherwise Check returns a [*Violation], an [*Unfinished],
// an error wrapping [ErrNoChecker], or an error explaining why code could not
// be read, with its position.
func (s Scenario[T]) Check(ctx context.Context, contract string, opts ...Option) error {
	return checkScenario(ctx, s, contract, opts)
}

// Verify runs [Scenario.Check] and fails t on any error. Pass "" for contract
// when rules are in s.Rules, or a .tla contract path otherwise. On a developer
// machine it skips t when no checker is found and none can be fetched; in CI
// (or with GO2TLA_REQUIRE_EVERYSTATE set) it fails t. See [ErrNoChecker].
func (s Scenario[T]) Verify(t testing.TB, contract string, opts ...Option) {
	t.Helper()
	verifyScenario(t, s, contract, opts)
}

// ExpectViolation requires a counterexample for the rule called name (or ""
// for a deadlock) and returns it. Use it for a control test whose guard is
// removed or misplaced. Pass "" for contract when rules are in s.Rules. A
// panic does not satisfy an expectation. Missing checkers skip on a developer
// machine and fail in CI; see [ErrNoChecker].
func (s Scenario[T]) ExpectViolation(t testing.TB, contract, name string, opts ...Option) *Violation {
	t.Helper()
	return expectScenarioViolation(t, s, contract, name, opts)
}

// Generate returns the text of the generated GoFlow TLA+ module for s without
// running the checker. Check adds the contract config's rule names, which
// Generate does not read.
func (s SourceScenario) Generate(contractModule string) (string, error) {
	return generateScenario(s, contractModule)
}

// Check is [Scenario.Check] for a scenario whose functions are named in
// source. contract is the path to a .tla contract with a sibling .cfg file.
func (s SourceScenario) Check(ctx context.Context, contract string, opts ...Option) error {
	return checkScenario(ctx, s, contract, opts)
}

// Verify runs [SourceScenario.Check] and fails t on any error. On a developer
// machine it skips t when no checker is found and none can be fetched; in CI
// it fails t. See [ErrNoChecker].
func (s SourceScenario) Verify(t testing.TB, contract string, opts ...Option) {
	t.Helper()
	verifyScenario(t, s, contract, opts)
}

// ExpectViolation requires a counterexample for the rule called name (or ""
// for a deadlock) and returns it. Missing checkers skip on a developer machine
// and fail in CI; see [ErrNoChecker].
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
