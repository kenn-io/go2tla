package go2tla

import (
	"context"
	"testing"

	"go.kenn.io/go2tla/internal/engine"
	"go.kenn.io/go2tla/internal/oneway"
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
// so the functions can reach unexported fields. State the rules in Rules, or
// leave Rules empty and name a hand-written TLA+ contract in Contract. A check
// needs one of the two and refuses both.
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
	// way to state rules.
	Rules map[string]func(T) bool
	// Reached names states the check must come to, written as Rules are. Each
	// function must report true in at least one state of some order of the
	// callers, the state Setup returns included. If the rules hold and no order
	// comes to one of the states, Check returns an [*Unreached] error: a
	// passing check says nothing about a state it never got to. Reached needs
	// Rules, and cannot be used with Contract. Generate ignores it.
	Reached map[string]func(T) bool
	// Contract is the path of a hand-written .tla contract with a sibling .cfg
	// file, for rules in TLA+ instead of Rules. A relative path starts at the
	// working directory, which in a test is the directory of its package.
	// Generate ignores it and takes a module name instead.
	Contract string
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

// Generate returns the text of the generated GoFlow TLA+ module for s without
// running the checker. Pass the name of a .tla contract module; Check adds the
// contract config's rule names, which Generate does not read.
func (s Scenario[T]) Generate(contractModule string) (string, error) {
	module, err := engine.Scenario[T](s).Generate(contractModule)
	return module, public(err)
}

// Check reads s, runs the Everystate checker, and returns nil when every
// explored order satisfies every rule and some order comes to each state in
// Reached. Otherwise it returns a [*Violation], an [*Unfinished], an
// [*Unreached], an error wrapping [ErrNoChecker], or an error explaining why
// code could not be read, with its position.
func (s Scenario[T]) Check(ctx context.Context, opts ...Option) error {
	return public(engine.Scenario[T](s).Check(ctx, inner(opts)...))
}

// Verify runs [Scenario.Check] and fails t on any error. When the rules hold
// it logs which of them no state put to the test, and the conditions of the
// checked code that only ever went one way, also where it then fails for a
// state in Reached. go test shows the log of a pass with -v. On a developer
// machine it skips t when no checker is found and none can be fetched; in CI
// (or with GO2TLA_REQUIRE_EVERYSTATE set) it fails t. See [ErrNoChecker].
func (s Scenario[T]) Verify(t testing.TB, opts ...Option) {
	t.Helper()
	var oneWay oneway.Report
	err := engine.Scenario[T](s).Check(engine.TestContext(t), append(inner(opts), engine.OneWay(&oneWay))...)
	engine.LogOneWay(t, oneWay)
	engine.Report(t, public(err))
}

// ExpectViolation requires a counterexample for the rule called name (or ""
// for a deadlock) and returns it. Use it for a control test whose guard is
// removed or misplaced. A panic does not satisfy an expectation. The search
// ends at the counterexample, so states in Reached that it did not come to do
// not matter. Missing checkers skip on a developer machine and fail in CI; see
// [ErrNoChecker].
//
// The Steps of the result leave out what takes another run of the checker: the Go
// line of each change, reads of false, 0 and "", and calls that a step entered
// again. A test that looks for one of those reads the text of Error, which makes
// that run, or calls Check.
func (s Scenario[T]) ExpectViolation(t testing.TB, name string, opts ...Option) *Violation {
	t.Helper()
	err := engine.Scenario[T](s).Check(engine.TestContext(t), append(inner(opts), engine.Unprinted)...)
	return violation(engine.Expected(t, err, public(err), s.Contract, name))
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
	// Contract is the path of the .tla contract that holds the rules, with a
	// sibling .cfg file, as in [Scenario].
	Contract string
}

// Generate returns the text of the generated GoFlow TLA+ module for s without
// running the checker. Check adds the contract config's rule names, which
// Generate does not read.
func (s SourceScenario) Generate(contractModule string) (string, error) {
	module, err := engine.SourceScenario(s).Generate(contractModule)
	return module, public(err)
}

// Check is [Scenario.Check] for a scenario whose functions are named in
// source and whose rules are in s.Contract.
func (s SourceScenario) Check(ctx context.Context, opts ...Option) error {
	return public(engine.SourceScenario(s).Check(ctx, inner(opts)...))
}

// Verify runs [SourceScenario.Check] and fails t on any error. On a pass it
// logs what [Scenario.Verify] does. On a developer
// machine it skips t when no checker is found and none can be fetched; in CI
// it fails t. See [ErrNoChecker].
func (s SourceScenario) Verify(t testing.TB, opts ...Option) {
	t.Helper()
	var oneWay oneway.Report
	err := engine.SourceScenario(s).Check(engine.TestContext(t), append(inner(opts), engine.OneWay(&oneWay))...)
	engine.LogOneWay(t, oneWay)
	engine.Report(t, public(err))
}

// ExpectViolation requires a counterexample for the rule called name (or ""
// for a deadlock) and returns it. Missing checkers skip on a developer machine
// and fail in CI; see [ErrNoChecker]. The Steps of the result leave out what those
// of [Scenario.ExpectViolation] do.
func (s SourceScenario) ExpectViolation(t testing.TB, name string, opts ...Option) *Violation {
	t.Helper()
	err := engine.SourceScenario(s).Check(engine.TestContext(t), append(inner(opts), engine.Unprinted)...)
	return violation(engine.Expected(t, err, public(err), s.Contract, name))
}

// All stands, in a rule of a Scenario, for every object of the type P that
// the program has made so far, as in
//
//	for _, c := range go2tla.All[*candidate]() {
//
// P is a pointer to a struct type of the package. A rule is never run, so
// All is never called: the check reads the rule's source. Calling it
// anywhere else panics.
func All[P any]() []P {
	panic("go2tla.All is read in a rule of a Scenario, and is never called")
}

// Done stands, in a rule of a Scenario, for whether the actor of that name
// has returned. Calling it anywhere else panics.
func Done(actor string) bool {
	panic("go2tla.Done is read in a rule of a Scenario, and is never called")
}
