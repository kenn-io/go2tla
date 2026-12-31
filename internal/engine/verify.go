package go2tla

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"go/ast"
	"go/token"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"go.opentelemetry.io/otel/attribute"
	"golang.org/x/tools/go/cfg"

	"go.kenn.io/go2tla/internal/everystate"
	"go.kenn.io/go2tla/internal/telemetry"
	"go.kenn.io/go2tla/internal/tla"
)

// Verify runs [Check] on a [Model] and its .tla contract, failing t on a
// counterexample or incomplete check. On a developer machine it skips t when
// no checker is found and none can be fetched; in CI (or with
// GO2TLA_REQUIRE_EVERYSTATE set) it fails t. See [ErrNoChecker].
func Verify(t testing.TB, model Model, contract string, opts ...Option) {
	t.Helper()
	if err := Check(testContext(t), model, contract, opts...); err != nil {
		unchecked(t, err)
		t.Fatal(err)
	}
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
	return expected(t, Check(testContext(t), model, contract, opts...), contract, name)
}

// expected returns the counterexample for the rule called name that err
// holds, and fails the test for any other result of a check. The empty name
// is a deadlock's. A program that stopped has that name too and meets no
// expectation: a control waits for a rule to break or for callers to block
// each other, and a crash is neither.
func expected(t testing.TB, err error, contract, name string) *Violation {
	t.Helper()
	if v, ok := errors.AsType[*Violation](err); ok && v.Name == name && v.Status != "panic" {
		return v
	}
	want := name + " to fail"
	if name == "" {
		want = "a deadlock"
	}
	if err == nil {
		t.Fatalf("go2tla: expected %s, but every interleaving satisfies %s", want, cmp.Or(contract, "the scenario's rules"))
	}
	unchecked(t, err)
	if _, stopped := errors.AsType[*Unfinished](err); stopped {
		t.Fatal(err)
	}
	t.Fatalf("go2tla: expected %s, got: %v", want, err)
	return nil
}

// ErrNoChecker reports that there is no Everystate checker to run, so nothing
// was checked: this machine has none and it could not be fetched. Verify and
// ExpectViolation skip the test for it, unless the CI or
// GO2TLA_REQUIRE_EVERYSTATE environment variable is set: a missing checker must
// not pass where the result gates a merge.
var ErrNoChecker = everystate.ErrNone

// Version is the Everystate release this package runs. The first check on a
// machine fetches it from GitHub into the user's cache directory, unless PATH
// has the same release. EVERYSTATE_BIN names another checker to run.
const Version = everystate.Version

func unchecked(t testing.TB, err error) {
	t.Helper()
	if !errors.Is(err, ErrNoChecker) || os.Getenv("CI") != "" || os.Getenv("GO2TLA_REQUIRE_EVERYSTATE") != "" {
		return
	}
	t.Skip(err)
}

// DefaultMaxStates is the number of distinct states a search may find unless
// MaxStates says otherwise. It is low because one state can be large: a
// contract that appends to a sequence on every trip of a loop used 1.5 GB to
// reach it.
const DefaultMaxStates = 100_000

// Option changes how Check, Verify and ExpectViolation run one search.
type Option func(*options)

type options struct{ maxStates int }

func (s *search) configure(opts []Option) error {
	o := options{maxStates: DefaultMaxStates}
	for _, opt := range opts {
		opt(&o)
	}
	if o.maxStates < 0 {
		return fmt.Errorf("go2tla: MaxStates(%d): want a positive limit, or 0 for none", o.maxStates)
	}
	s.maxStates = o.maxStates
	return nil
}

// MaxStates stops the search once it has found more than n distinct states,
// and Check then returns an *Unfinished error. MaxStates(0) removes the limit:
// a search that does not end then runs until its context is cancelled.
func MaxStates(n int) Option { return func(o *options) { o.maxStates = n } }

// Unfinished reports a search that stopped with states left to explore, so
// the check neither passed nor found a counterexample.
type Unfinished struct {
	// Contract is the path Check was given.
	Contract string
	// Limit is the MaxStates value in force. 0 means there was none.
	Limit int
	// States counts the distinct states found. Depth is how many steps the
	// search had gone from the initial state.
	States, Depth int
	// Loops lists the loops in the selected functions that the control flow
	// reaches, without evaluating the contract. A search that never ends goes
	// around one of them.
	Loops []LoopSite
	// Reason says why a scenario check stopped before any limit on states:
	// a step that ran too long or can be in too many states, a place that
	// made too many objects, or an integer that left the range of its type. Loops then holds the loop
	// the step was in, when it is known to have been in one, and is empty
	// otherwise.
	Reason string
	// scenario marks a check of a Scenario, whose loops have no key to bind.
	scenario bool
}

// LoopSite describes a loop reported in [Unfinished.Loops].
type LoopSite struct {
	// Function names the function that holds it, as Selector writes it.
	Function string
	// Pos is the loop's position in the Go source.
	Pos token.Position
	// Key is the Model.Conditions key that binds the loop. It is empty for a
	// for statement with no condition or with the condition true, which only
	// a branch inside it leaves.
	Key string
	// Bound is what the model reads to decide on another trip. For a
	// condition bound as a whole it is that expression. For one whose
	// operands are read one at a time, it lists each bound operand as
	// "key: expression" in the order Go reads them, joined by ", then ";
	// another actor can run between two reads. Bound covers only the loop's
	// own condition and is empty when no binding of it can end the loop. A
	// branch inside the loop may still end it.
	Bound string
}

func (u *Unfinished) Error() string {
	var b strings.Builder
	searched := cmp.Or(u.Contract, "the scenario")
	if u.Reason != "" {
		return fmt.Sprintf("go2tla: the search of %s was stopped: %s Nothing was proven.", searched, u.Reason)
	}
	fmt.Fprintf(&b, "go2tla: the search of %s was stopped after %s, %s from the initial state, with more left to explore. Nothing was proven.", searched, count(u.States, "distinct state"), count(u.Depth, "step"))
	if u.scenario && u.Limit > 0 && u.States > u.Limit && u.Depth > 0 && len(u.Loops) > 0 {
		fmt.Fprintf(&b, "\nThe limit is %s.\nThese loops are in the code the callers run. One that keeps counting across calls on a sync type makes a new state on each turn, and the search then never ends:", count(u.Limit, "state"))
		for _, l := range u.Loops {
			fmt.Fprintf(&b, "\n  %s  %s", l.Pos, l.Function)
		}
		b.WriteString("\nFor a model that is finite but larger than the limit, pass go2tla.MaxStates.")
		return b.String()
	}
	if u.Limit == 0 || u.States <= u.Limit {
		b.WriteString("\nNo limit on states was reached, so the contract ended the search itself, as TLCSet(\"exit\", TRUE) does.")
		return b.String()
	}
	fmt.Fprintf(&b, "\nThe limit is %s.", count(u.Limit, "state"))
	if u.Depth == 0 {
		b.WriteString(" Init alone allows more states than that. Give Init fewer states, or pass go2tla.MaxStates.")
		return b.String()
	}
	if len(u.Loops) == 0 {
		b.WriteString(" The selected functions have no loop, so every actor stops after a fixed number of steps. The model is finite but larger than the limit: pass go2tla.MaxStates.")
		return b.String()
	}
	groups := []struct {
		heading string
		in      func(LoopSite) bool
		line    func(LoopSite) string
	}{
		{
			"These loops have a condition the contract does not bind. If the search should end, bind the key in Model.Conditions, so the contract says when the loop ends:",
			func(l LoopSite) bool { return l.Key != "" && l.Bound == "" },
			func(l LoopSite) string { return l.Key },
		},
		{
			"These loops have no condition to bind. Each ends only at a return, a break, or a continue to an outer loop inside it, so check that Model.Conditions binds the condition around it. A loop with none of these never ends, and the contract must stop what it changes:",
			func(l LoopSite) bool { return l.Key == "" },
			func(LoopSite) string { return "for" },
		},
		{
			"These loops are bound, so the contract decides when each ends, through what the model reads or through a branch inside the loop:",
			func(l LoopSite) bool { return l.Bound != "" },
			func(l LoopSite) string { return l.Key + "  bound to  " + l.Bound },
		},
	}
	for _, g := range groups {
		heading := "\n" + g.heading
		for _, l := range u.Loops {
			if g.in(l) {
				fmt.Fprintf(&b, "%s\n  %s  %s  %s", heading, l.Pos, l.Function, g.line(l))
				heading = ""
			}
		}
	}
	b.WriteString("\nA search does not end when a contract action's value grows on every trip around a loop. Stop that value at the first one a rule forbids. For a model that is finite but larger than the limit, pass go2tla.MaxStates.")
	return b.String()
}

// samePath reports whether two spellings of a file, such as a relative and an
// absolute one, name the same path.
func samePath(a, b string) bool {
	if abs, err := filepath.Abs(a); err == nil {
		a = abs
	}
	if abs, err := filepath.Abs(b); err == nil {
		b = abs
	}
	return a == b
}

func count(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// loopSites lists the reachable loops of each actor and the conditions
// bound to them. The walk includes followed calls and goroutine literals
// but skips unreachable code, such as a loop after a return.
func (m *projection) loopSites() []LoopSite {
	var sites []LoopSite
	var done []Process
	for _, p := range m.programs {
		// A literal's loops belong to the function that starts it.
		proc := p.process
		if slices.Contains(done, proc) {
			continue
		}
		done = append(done, proc)
		found := slices.Clone(m.loops[proc])
		slices.SortStableFunc(found, func(x, y LoopSite) int {
			if c := strings.Compare(x.Pos.Filename, y.Pos.Filename); c != 0 {
				return c
			}
			return x.Pos.Offset - y.Pos.Offset
		})
		// Actors may name one function in different ways, such as
		// "pool.closeAll" and "(*pool).closeAll", or spell its file as
		// "loops.go" and "./loops.go". A function walked twice, as by two
		// call sites, lists its loop once for each key and binding it has.
		for _, site := range found {
			same := func(l LoopSite) bool {
				return l.Pos.Offset == site.Pos.Offset && samePath(l.Pos.Filename, site.Pos.Filename) && l.Key == site.Key && l.Bound == site.Bound
			}
			if !slices.ContainsFunc(sites, same) {
				sites = append(sites, site)
			}
		}
	}
	return sites
}

// loopAt returns the loop a block of the graph starts, with the binding
// conditions give it. Positions match Inspect: the condition where there is
// one.
func loopAt(b *cfg.Block, fset *token.FileSet, function string, conditions map[string]string) (LoopSite, bool) {
	site := LoopSite{Function: function}
	switch s := b.Stmt.(type) {
	case *ast.RangeStmt:
		if b.Kind != cfg.KindRangeLoop {
			return site, false
		}
		site.Key, site.Pos = rangeKey(s), fset.Position(s.Pos())
		site.Bound = conditions[site.Key]
	case *ast.ForStmt:
		// A for with no condition has no head; its body is where it starts.
		if b.Kind != cfg.KindForLoop && (b.Kind != cfg.KindForBody || s.Cond != nil) {
			return site, false
		}
		site.Pos = fset.Position(s.Pos())
		if s.Cond != nil {
			key := spelling(s.Cond)
			if key == "true" {
				return site, true
			}
			site.Key, site.Pos = key, fset.Position(s.Cond.Pos())
			if site.Bound = conditions[key]; site.Bound == "" && !free(s.Cond, conditions, true) {
				var reads strings.Builder
				boundReads(&reads, s.Cond, conditions)
				// A condition of constants alone has nothing to list.
				site.Bound = cmp.Or(reads.String(), "FALSE")
			}
		}
	default:
		return site, false
	}
	return site, true
}

// free reports whether a condition can read as want whatever the contract
// says. It follows projectFunction, which reads the operands of && and || one
// at a time once any of them is bound. An operand with no binding may read
// either way, so it is free. A bound one is the contract's to decide.
func free(e ast.Expr, bindings map[string]string, want bool) bool {
	name := spelling(e)
	switch {
	case name == "true" || name == "false":
		return (name == "true") == want
	case bindings[name] != "":
		return false
	}
	switch x := splitCondition(e, bindings).(type) {
	case *ast.ParenExpr:
		return free(x.X, bindings, want)
	case *ast.UnaryExpr:
		return free(x.X, bindings, !want)
	case *ast.BinaryExpr:
		// Both must read as wanted for && to be true, or for || to be false.
		if (x.Op == token.LAND) == want {
			return free(x.X, bindings, want) && free(x.Y, bindings, want)
		}
		return free(x.X, bindings, want) || free(x.Y, bindings, want)
	}
	return true
}

// boundReads lists the bound operands in the order Go reads them.
func boundReads(out *strings.Builder, e ast.Expr, bindings map[string]string) {
	name := spelling(e)
	if g := bindings[name]; g != "" {
		if out.Len() > 0 {
			out.WriteString(", then ")
		}
		out.WriteString(name)
		out.WriteString(": ")
		out.WriteString(g)
		return
	}
	switch x := splitCondition(e, bindings).(type) {
	case *ast.ParenExpr:
		boundReads(out, x.X, bindings)
	case *ast.UnaryExpr:
		boundReads(out, x.X, bindings)
	case *ast.BinaryExpr:
		boundReads(out, x.X, bindings)
		boundReads(out, x.Y, bindings)
	}
}

// Violation is a counterexample returned by [Check] or [Scenario.Check] when a
// rule breaks, callers deadlock, or code stops the program.
type Violation struct {
	// Status is the failure kind: "invariant", "invariant-init",
	// "action-property", "implied-init", "liveness", "deadlock", or "panic".
	// Name is the broken invariant or property, or empty for "deadlock" and
	// "panic".
	Status, Name string
	// Steps holds one line per step starting from "Initial state", with the
	// actor, Go position, step text, and variables changed by that step.
	Steps []string
	// State holds the final variable values. For "panic" (and fatal sync
	// errors in a Model), it holds Go's message under "fatal error".
	State map[string]string
	// Waiting lists, for Status "deadlock", each unfinished caller and the
	// steps it is waiting to take.
	Waiting []string
	// Broke holds, for Status "panic", the rule that the stopped state also
	// breaks when the checker reached that state through that rule.
	Broke string
}

func (v *Violation) Error() string {
	var b strings.Builder
	switch v.Status {
	case "deadlock":
		fmt.Fprintf(&b, "go2tla: deadlock after %d steps: a caller waits for a step that can never happen", max(len(v.Steps)-1, 0))
	case "panic":
		fmt.Fprintf(&b, "go2tla: the program stopped after %d steps: %s", max(len(v.Steps)-1, 0), v.State["fatal error"])
		if v.Broke != "" {
			fmt.Fprintf(&b, " (the state it stopped in breaks %s)", v.Broke)
		}
	default:
		fmt.Fprintf(&b, "go2tla: %s %s violated after %d steps", v.Status, v.Name, max(len(v.Steps)-1, 0))
	}
	for i, step := range v.Steps {
		fmt.Fprintf(&b, "\n%4d  %s", i, step)
	}
	for _, waiting := range v.Waiting {
		fmt.Fprintf(&b, "\n      %s", waiting)
	}
	b.WriteString("\nfinal state:")
	for _, name := range slices.Sorted(maps.Keys(v.State)) {
		if !bookkeeping(name) {
			fmt.Fprintf(&b, " %s=%s", name, v.State[name])
		}
	}
	return b.String()
}

// bookkeeping reports a variable the generated module adds to follow each
// actor through its function. It says nothing about the contract's state.
func bookkeeping(name string) bool {
	return name == "goPC" || name == "goDeferred" || name == results
}

// changes lists the contract variables that differ between two states.
func changes(before, after map[string]string) string {
	var changed []string
	for _, name := range slices.Sorted(maps.Keys(after)) {
		if old, ok := before[name]; ok && old != after[name] && !bookkeeping(name) {
			changed = append(changed, fmt.Sprintf("%s: %s -> %s", name, old, after[name]))
		}
	}
	if len(changed) == 0 {
		return ""
	}
	return "  [" + strings.Join(changed, ", ") + "]"
}

// renderContract prepares the same generated module and config for Check and Conform.
func (m *projection) renderContract(contract string) (string, checkerConfig, error) {
	module, ok := strings.CutSuffix(filepath.Base(contract), ".tla")
	if !ok {
		return "", checkerConfig{}, fmt.Errorf("expected a .tla contract, got %q", contract)
	}
	source, err := m.render(module)
	if err != nil {
		return "", checkerConfig{}, err
	}
	config, err := contractConfig(contract, nil)
	return source, config, err
}

// names are the user's rule names for diagnostics and telemetry.
// properties are the names to probe in the generated module.
type checkerConfig struct {
	data              []byte
	names, properties []string
}

// Keep the test config small. In particular, Everystate accepts an empty
// config as a successful search and allows NEXT to select an unrelated action.
func contractConfig(contract string, rename func(kind, name string) string) (checkerConfig, error) {
	if _, err := os.Stat(contract); err != nil {
		return checkerConfig{}, err
	}
	path := strings.TrimSuffix(contract, ".tla") + ".cfg"
	data, err := os.ReadFile(path)
	if err != nil {
		return checkerConfig{}, err
	}
	cfg := checkerConfig{data: data}
	var init, next bool
	lines := strings.Split(string(data), "\n")
	for i, line := range lines {
		line, _, _ = strings.Cut(line, `\*`)
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		if len(fields) == 2 {
			switch {
			case fields[0] == "INIT" && fields[1] == "GoInit" && !init:
				init = true
				continue
			case fields[0] == "NEXT" && fields[1] == "GoNext" && !next:
				next = true
				continue
			case (fields[0] == "INVARIANT" || fields[0] == "PROPERTY") && configName(fields[1]):
				kind, name := fields[0], fields[1]
				cfg.names = append(cfg.names, name)
				if rename != nil {
					name = rename(kind, name)
					lines[i] = kind + " " + name
				}
				if kind == "PROPERTY" {
					cfg.properties = append(cfg.properties, name)
				}
				continue
			}
		}
		return checkerConfig{}, fmt.Errorf("%s:%d: expected INIT GoInit, NEXT GoNext, INVARIANT name or PROPERTY name", path, i+1)
	}
	if !init || !next || len(cfg.names) == 0 {
		return checkerConfig{}, fmt.Errorf("%s: require INIT GoInit, NEXT GoNext and at least one INVARIANT or PROPERTY", path)
	}
	if rename != nil {
		cfg.data = []byte(strings.Join(lines, "\n"))
	}
	return cfg, nil
}

// Everystate treats a config keyword after INVARIANT or PROPERTY as the
// start of another section, leaving the preceding property list empty.
func configName(name string) bool {
	switch name {
	case "CONSTANT", "CONSTANTS", "INIT", "NEXT", "SPECIFICATION", "INVARIANT", "INVARIANTS",
		"PROPERTY", "PROPERTIES", "CONSTRAINT", "CONSTRAINTS", "ACTION_CONSTRAINT", "ACTION_CONSTRAINTS",
		"SYMMETRY", "VIEW", "CHECK_DEADLOCK", "ALIAS", "POSTCONDITION", "POSTCONDITIONS",
		"_POSSIBLE", "_PERIODIC", "_RL_REWARD", "TYPE", "TYPE_CONSTRAINT":
		return false
	}
	return tla.Name(name)
}

// counter reads one actor's program counter from the checker's text for
// goPC: [Waiter |-> 3, Opener |-> 0] when every name is an identifier, and
// ("the waiter" :> 3 @@ "Opener" :> 0) otherwise.
func counter(pcs, actor string) (int, bool) {
	// Match a complete key, including its left boundary. A quoted name
	// can itself contain an override operator or the end of another name.
	text, record := strings.CutPrefix(pcs, "[")
	key, sep := actor+" |-> ", ", "
	if !record {
		text = strings.TrimPrefix(pcs, "(")
		name := strings.ReplaceAll(strings.ReplaceAll(actor, `\`, `\\`), `"`, `\"`)
		key, sep = `"`+name+`" :> `, "@@ "
	}
	digits, ok := strings.CutPrefix(text, key)
	if !ok {
		_, digits, ok = strings.Cut(text, sep+key)
	}
	if !ok {
		return 0, false
	}
	n := 0
	for n < len(digits) && digits[n] >= '0' && digits[n] <= '9' {
		n++
	}
	pc, err := strconv.Atoi(digits[:n])
	return pc, err == nil
}

// Check generates a fresh GoFlow module from model and checks it against
// contract (.tla) with its sibling .cfg file. It returns nil on pass, a
// [*Violation], an [*Unfinished] (by default after [DefaultMaxStates] distinct
// states; [MaxStates] changes that limit), an error wrapping [ErrNoChecker],
// or a setup error. See [Version] for the checker it runs.
func Check(ctx context.Context, model Model, contract string, opts ...Option) (err error) {
	ctx, check := startCheck(ctx, contract)
	defer func() { check.close(err) }()
	if err := check.configure(opts); err != nil {
		return err
	}
	_, lower := telemetry.Start(ctx, "go2tla.lower", attribute.Int("go2tla.actors", len(model.Actors)))
	projected, err := model.project(forCheck)
	lower.SetAttributes(attribute.Int("go2tla.programs", len(projected.programs)))
	lower.End()
	if err != nil {
		return err
	}
	check.emitting(ctx)
	source, config, err := projected.renderContract(contract)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(projected.programs, program.idle) {
		// A go statement that runs with no actor left to start must fail the
		// check, or the goroutines the model does not name go unchecked.
		config.data = append(config.data, "\nINVARIANT "+unstarted+"\n"...)
	}
	if err := check.stage(config, projected.sync.companion()); err != nil {
		return err
	}
	report, err := check.run(ctx, source)
	switch v := err.(type) {
	case *Unfinished:
		v.Loops = projected.loopSites()
	case *Violation:
		for _, step := range report.Trace {
			// A mutex or flag from Model.Sync is shown under the test's name for it.
			state := projected.sync.readable(step.State)
			v.Steps = append(v.Steps, projected.actionLabel(step.Action)+changes(v.State, state))
			v.State = state
		}
		if v.Status == "deadlock" {
			v.Waiting = projected.waiting(v.State["goPC"])
		}
	}
	return err
}

// waiting lists, for each actor, the steps that leave the place where the
// final state of a deadlock has it. pcs is the checker's text for goPC:
// [Waiter |-> 3, Opener |-> 0] when every name is an identifier, and
// ("the waiter" :> 3 @@ "Opener" :> 0) otherwise. An actor that has returned,
// or was never started, has no such step.
func (m *projection) waiting(pcs string) []string {
	var lines []string
	for _, p := range m.programs {
		pc, ok := counter(pcs, p.actor)
		if !ok {
			continue
		}
		var steps []string
		for _, e := range p.edges {
			if e.from != pc {
				continue
			}
			if step := fmt.Sprintf("%s  %s", e.pos, oneLine(e.description)); !slices.Contains(steps, step) {
				steps = append(steps, step)
			}
		}
		for _, step := range steps {
			lines = append(lines, p.actor+" waits at "+step)
		}
	}
	return lines
}
