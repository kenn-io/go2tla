package go2tla

import (
	"context"
	"testing"

	"go.kenn.io/go2tla/internal/engine"
	"go.kenn.io/go2tla/internal/everystate"
)

// Version is the Everystate release this package runs. The first check on a
// machine fetches it from GitHub into the user's cache directory, unless PATH
// has the same release. EVERYSTATE_BIN names another checker to run.
const Version = everystate.Version

// Model annotates Go control flow and binds selected calls, assignments,
// conditions, channel operations, goroutines, and sync primitives to a
// hand-written TLA+ contract. Use it when a [Scenario] cannot read the code
// under check.
//
// Bindings in Calls, Follow, Assigns, Conditions, Sends, Receives, Closes, and
// Go are shared across every selected function and matched by spelling. To
// limit a key to one function, prefix it with that function's name and a colon,
// as in "Resolver.reserve: ok"; that scoped entry takes precedence over the
// plain key inside that function. Unbound branches explore both outcomes;
// unbound calls and assignments leave the contract state unchanged.
type Model struct {
	// File is the Go source file holding the modeled function. Function names
	// that function (or "Type.method" / "(*Type).method" when several types
	// share the method name). An empty Function selects the single function
	// marked //tla:process in File.
	File, Function string
	// Actors lists the unique, non-empty names of the concurrent callers. Each
	// actor executes its function once.
	Actors []string
	// Processes assigns a different Process to named actors, such as a
	// launch racing a deletion. Actors without an entry run File and Function.
	// Each bound call and assignment must appear in at least one selected
	// function.
	Processes map[string]Process
	// Calls binds a Go callee, as written in source, to one or more TLA+
	// actions taking self. Unbound calls leave the modeled state unchanged.
	Calls map[string][]string
	// Follow maps a call as written to the function it runs, such as
	// "r.reserve": "Resolver.reserve", so the actor steps through that
	// function at the call site. The target is looked up in the caller's file
	// or sibling Go files, or in another file as
	// "path/file.go:Resolver.reserve". Function literals called in place are
	// always followed. Inside a followed function, its receiver and parameters
	// are spelled as the caller passed them.
	Follow map[string]string
	// Assigns binds a left-hand target as written (such as "c.loaded") or a
	// whole assignment statement to actions that run on =, operator
	// assignments, :=, ++, --, var declarations with a value, and range
	// assignments. Code that changes shared state by assignment under a lock
	// needs an entry here, because an unbound assignment changes nothing in
	// the model.
	Assigns map[string][]string
	// Conditions binds formatted Go branch or loop conditions to TLA+
	// predicates over contract variables and self. Unbound branches explore
	// both outcomes.
	Conditions map[string]string
	// Sends binds a channel expression as written to actions that run on a
	// send. The first action determines when the send is enabled, so the actor
	// waits while it is disabled. Unbound channel operations never wait and
	// change nothing.
	Sends map[string][]string
	// Receives binds a channel expression as written (or "range ch" for a
	// range loop over a channel, receiving once per turn) to actions that run
	// on a receive. The first action determines when the receive is enabled.
	// In a select, any enabled bound case can run, and default runs only when
	// no bound case is enabled.
	Receives map[string][]string
	// Closes binds a channel expression as written to actions that run on
	// close(ch).
	Closes map[string][]string
	// Go binds a go statement's callee as written (or "func" for a function
	// literal, whose body the actors run) to the actors it starts. Those
	// actors stay idle until the statement runs, and each execution starts the
	// next idle one; named callees get their function from Processes. An empty
	// list states that the go statement starts nothing modeled. Leaving a go
	// statement unbound is an error wrapping ErrUnboundGo when its callee
	// may run code of this package or its literal does bound work; any other
	// unbound go statement starts nothing.
	Go map[string][]string
	// Sync maps a Go sync value as written (such as "c.mu") to a Primitive
	// so the generator supplies Go's semantics in separate state without
	// mentioning it in the contract. Unlisted values keep the default rule:
	// their calls change nothing unless bound.
	Sync map[string]Primitive
}

// inner gives the model to the package that reads it. A type of its own has
// to be converted field by field where its fields have named types.
// TestEveryFieldCrossesTheBorder fails for a field left out here.
func (m Model) inner() engine.Model {
	return engine.Model{
		File: m.File, Function: m.Function, Actors: m.Actors,
		Processes: converted(m.Processes, func(p Process) engine.Process { return engine.Process(p) }),
		Calls:     m.Calls, Follow: m.Follow, Assigns: m.Assigns, Conditions: m.Conditions,
		Sends: m.Sends, Receives: m.Receives, Closes: m.Closes, Go: m.Go,
		Sync: converted(m.Sync, func(p Primitive) engine.Primitive {
			return engine.Primitive{Kind: engine.Kind(p.Kind), Name: p.Name, ByActor: p.ByActor}
		}),
	}
}

// converted applies f to each value of m, and keeps a nil map nil.
func converted[From, To any](m map[string]From, f func(From) To) map[string]To {
	if m == nil {
		return nil
	}
	to := make(map[string]To, len(m))
	for key, value := range m {
		to[key] = f(value)
	}
	return to
}

// Process selects the Go function one actor in [Model.Processes] executes.
type Process struct {
	// File is the Go source file. Function selects the function in File, or
	// the single function marked //tla:process when empty.
	File, Function string
}

// Kind names a Go type whose calls the generator gives a meaning of its own,
// so the contract does not have to describe them.
type Kind string

const (
	// Mutex is a sync.Mutex: Lock, Unlock and TryLock.
	Mutex Kind = "Mutex"
	// RWMutex is a sync.RWMutex: Lock, Unlock, TryLock, RLock, RUnlock and
	// TryRLock. A writer that is waiting holds back new readers, as in Go.
	RWMutex Kind = "RWMutex"
	// Once is a sync.Once: Do. A variable that holds a function made by
	// sync.OnceFunc, OnceValue or OnceValues is a Once too, keyed by its name,
	// and calling it is its Do.
	Once Kind = "Once"
)

// Primitive says that the calls on one Go value mean what the calls on a
// sync type mean. It is the value of a Model.Sync entry. The entry's key is a
// receiver as written, such as "c.mu", and each method called on it is taken
// by its Go name: c.mu.Lock, c.mu.Unlock. The Go types must say the value is
// of the Kind's type.
type Primitive struct {
	// Kind is the built-in Go sync type (Mutex, RWMutex, or Once).
	Kind Kind
	// Name says which object the key means. Entries with one Name are one
	// object, so "r.mu" in a caller and "st.mu" in the function it calls can
	// be the same mutex. Empty means the key.
	Name string
	// ByActor names the object for one actor, when the same expression is a
	// different object for different callers: a lock per request or per key.
	// An actor without an entry uses Name.
	ByActor map[string]string
}

// ErrorGuard reads an inline error-returning callback passed to Call within
// Function, for use with a [Model] contract when the function under check
// receives its guard as a parameter. Its ordered "if predicate { return error }"
// clauses and final return are read from source.
type ErrorGuard struct {
	// File is the Go source file, Function selects the function holding the
	// call, and Call is the callee expression as written whose inline callback
	// is read.
	File, Function, Call string
	// Conditions maps Go predicate expressions in the callback's if statements
	// to TLA+ predicates, with the same composition rules as Model.Conditions.
	Conditions map[string]string
	// Refused lists returned error expressions, as written in source, that
	// count as non-nil rejections.
	Refused []string
}

// Predicate returns a TLA+ expression that is true when the callback rejects
// (returns an expression listed in Refused). If the callback returns an
// expression that is neither nil nor in Refused, Predicate returns an error.
func (g ErrorGuard) Predicate() (string, error) { return engine.ErrorGuard(g).Predicate() }

// Generate returns the generated GoFlow.tla module for model without running
// the checker. contractModule names the TLA+ contract module that supplies
// Init, vars, and the actions named in model's bindings. The companion .cfg
// file checks GoInit and GoNext.
func Generate(model Model, contractModule string) (string, error) {
	module, err := engine.Generate(model.inner(), contractModule)
	return module, public(err)
}

// GenerateSync returns GoSync.tla, the module that declares the state of the
// values in Model.Sync. Check writes it beside the generated GoFlow.tla. A
// contract that needs that state in a rule or an action, such as who holds a
// mutex, extends GoSync and reads GoSyncState("c.mu"). It returns "" for a
// model without Sync.
func GenerateSync(model Model) (string, error) {
	module, err := engine.GenerateSync(model.inner())
	return module, public(err)
}

// DefaultMaxStates is the number of distinct states a search may find unless
// MaxStates says otherwise. It is low because one state can be large: a
// contract that appends to a sequence on every trip of a loop used 1.5 GB to
// reach it.
const DefaultMaxStates = engine.DefaultMaxStates

// Option changes how Check, Verify and ExpectViolation run one search.
type Option func(*options)

type options engine.Options

func inner(opts []Option) []engine.Option {
	all := make([]engine.Option, len(opts))
	for i, opt := range opts {
		all[i] = func(o *engine.Options) { opt((*options)(o)) }
	}
	return all
}

// MaxStates stops the search once it has found more than n distinct states,
// and Check then returns an *Unfinished error. MaxStates(0) removes the limit:
// a search that does not end then runs until its context is cancelled.
func MaxStates(n int) Option { return func(o *options) { o.MaxStates = n } }

// Check generates a fresh GoFlow module from model and checks it against
// contract (.tla) with its sibling .cfg file. It returns nil on pass, a
// [*Violation], an [*Unfinished] (by default after [DefaultMaxStates] distinct
// states; [MaxStates] changes that limit), an error wrapping [ErrNoChecker],
// or a setup error. See [Version] for the checker it runs.
func Check(ctx context.Context, model Model, contract string, opts ...Option) error {
	return public(engine.Check(ctx, model.inner(), contract, inner(opts)...))
}

// Verify runs [Check] on a [Model] and its .tla contract, failing t on a
// counterexample or incomplete check. On a developer machine it skips t when
// no checker is found and none can be fetched; in CI (or with
// GO2TLA_REQUIRE_EVERYSTATE set) it fails t. See [ErrNoChecker].
func Verify(t testing.TB, model Model, contract string, opts ...Option) {
	t.Helper()
	engine.Report(t, Check(engine.TestContext(t), model, contract, opts...))
}

// ExpectViolation requires a counterexample for the named invariant or
// property (or "" for a deadlock) on a [Model] and returns it. Use it for a
// control: a copy of the model with the guard under test removed or misplaced,
// which must fail for the passing check to mean anything. It skips on a
// developer machine when no checker is found and none can be fetched, fails in
// CI (see [ErrNoChecker]), and fails with the [*Unfinished] error alone when
// the search stopped early.
func ExpectViolation(t testing.TB, model Model, contract, name string, opts ...Option) *Violation {
	t.Helper()
	err := engine.Check(engine.TestContext(t), model.inner(), contract, inner(opts)...)
	return (*Violation)(engine.Expected(t, err, public(err), contract, name))
}

// Conform runs the real code a model was read from and fails the test when
// the model does not allow what the code did. It tests the model, where
// Verify tests the code: a model that cannot take a step the code just took
// is wrong, and a check of it proves nothing about the code.
//
// What it checks is what a recording states: which step each caller took
// and in what order, which way each branch went, which case and which
// function a call entered, where a caller had to wait, what a TryLock
// returned, and that the program did not stop. It states no other value. So a wrong effect on state,
// such as a lost Unlock, is caught only when a later step of the same run
// depends on it, as another caller's Lock does. A run of a single caller
// checks no such effect at its end.
//
// callers builds the objects of one run and returns each actor's call, with
// its arguments, under the actor's name. The call must run the function the
// model reads for that actor. Each run is a process of its own, in which
// callers is called once, so every run starts from the same state, the
// package's own variables included.
//
// Conform rewrites a copy of the source to report what it does, builds it
// with go test -overlay, and runs the calling test once per order. The
// files on disk do not change. In such a run it lets one actor go at a time,
// and an actor waits for its turn only before a call on a Model.Sync value.
// Each run is then given to the checker as a trace.
//
// With no Run it records one run for each actor going first, the others
// following in the order of Model.Actors, each actor finishing before the
// next starts.
//
// A test or subtest calls Conform once, because the second run finds its
// callers by the test's name. In that second run Conform records and then
// ends the test, so nothing after the call runs there.
//
// Like [Verify], Conform skips the test on a developer machine when no checker
// is found and none can be fetched, and fails it in CI; see [ErrNoChecker].
func Conform(t testing.TB, model Model, contract string, callers func() map[string]func(), runs ...Run) {
	t.Helper()
	orders := make([]engine.Run, len(runs))
	for i, run := range runs {
		orders[i] = run.order
	}
	engine.Report(t, public(engine.Conform(t, model.inner(), contract, callers, orders...)))
}

// Run is one order in which Conform lets the actors run.
type Run struct{ order engine.Run }

// OneAtATime is a run in which each actor finishes before the next starts,
// in the order given. Actors left out follow in the order of Model.Actors.
func OneAtATime(order ...string) Run { return Run{engine.OneAtATime(order...)} }

// Interleave is a run of turns. Each turn lets the named actor run from
// where it waits to its next call on a Model.Sync value, or to its end. An
// actor's first turn takes it to its first such call. Actors left
// unfinished then finish one at a time, in the order of Model.Actors.
//
// A turn the program cannot take, such as one for an actor about to lock a
// mutex another actor holds, fails the check: it is not a run of the code.
func Interleave(turns ...string) Run { return Run{engine.Interleave(turns...)} }

// FlushTelemetry exports the spans and metrics of the checks that have
// ended. Verify, ExpectViolation and the Scenario methods that take a test
// flush when the test ends. A program that calls Check outside a test calls
// FlushTelemetry before it exits. It does nothing when telemetry is off,
// which it is unless OTEL_EXPORTER_OTLP_ENDPOINT is set.
func FlushTelemetry(ctx context.Context) error { return engine.FlushTelemetry(ctx) }
