package engine

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"go.opentelemetry.io/otel/attribute"

	"go.kenn.io/go2tla/internal/extract"
	"go.kenn.io/go2tla/internal/oneway"
	"go.kenn.io/go2tla/internal/reach"
	"go.kenn.io/go2tla/internal/steptext"
	"go.kenn.io/go2tla/internal/tla"
)

// contractName reports a contract module a scenario check cannot use.
func contractName(module string) error {
	switch {
	case !tla.Name(module):
		return fmt.Errorf("invalid contract module %q", module)
	case module == "GoFlow" || module == "GoProbe" || module == extract.DataModule:
		return fmt.Errorf("contract module %q is reserved for the generated model", module)
	}
	return nil
}

// checkScenario checks a scenario. A defect in the log must cost the log and not
// the check, so where one may have stopped it, it runs again without the log.
func checkScenario(ctx context.Context, r reader, contract string, opts []Option) error {
	var o Options
	for _, opt := range opts {
		opt(&o)
	}
	if o.OneWay == nil {
		return searchScenario(ctx, r, contract, opts)
	}
	panicked, defect := true, ""
	err := func() error {
		defer func() {
			if v := recover(); panicked {
				defect = fmt.Sprint("panic: ", v)
			}
		}()
		err := searchScenario(ctx, r, contract, opts)
		panicked = false
		return err
	}()
	failure, stopped := errors.AsType[*checkerFailure](err)
	stopped = stopped && failure.marked
	if !panicked && (!stopped || ctx.Err() != nil) {
		return err
	}
	again := searchScenario(ctx, r, contract, append(slices.Clip(opts), OneWay(nil)))
	if stopped {
		if ctx.Err() != nil {
			return err // the second run says nothing
		}
		if f, ok := errors.AsType[*checkerFailure](again); ok && f.status == failure.status {
			// The rule or the code did it, and the first model tells no more.
			os.RemoveAll(failure.dir)
			return again
		}
		defect = failure.Error()
	}
	*o.OneWay = oneway.Report{Defect: defect}
	return again
}

// searchScenario reads a scenario, writes its modules beside a copy of the
// contract, runs the checker and says what it found.
func searchScenario(ctx context.Context, r reader, contract string, opts []Option) (err error) {
	ctx, check := startCheck(ctx, contract)
	defer func() { check.close(err) }()
	if err := check.configure(opts); err != nil {
		return err
	}
	s, err := r.read(ctx)
	if err != nil {
		return err
	}
	check.span.SetAttributes(attribute.Int("go2tla.packages", s.src.packages))
	s.oneWay = check.oneWay != nil
	p, err := s.compile(ctx, contract == "")
	if err != nil {
		return err
	}
	check.span.SetAttributes(attribute.Int("go2tla.functions_lowered", p.Lowered()))
	check.emitting(ctx)
	// The rules are in a contract, or in Go, which are inlined directly into
	// GoFlow as GoRule1, GoRule2, ... so the checker compiles them natively
	// without crossing an INSTANCE boundary.
	var contractModule string
	var goRules []extract.TranslatedRule
	var reached reach.States
	switch {
	case contract == "" && len(s.rules) == 0:
		return errors.New("go2tla: a scenario check needs rules: state them in Go in Rules, or give the path of a .tla contract in Contract (a SourceScenario takes only Contract)")
	case contract != "" && len(s.rules) > 0:
		return errors.New("go2tla: the scenario has both Rules and Contract, and a check takes its rules from one: remove Rules or Contract")
	case contract != "" && len(s.reached) > 0:
		return errors.New("go2tla: the scenario has both Reached and Contract, and Reached works only beside Rules: state the rules in Go, or remove Reached")
	case contract == "":
		if goRules, reached, err = s.goRuleExprs(p); err != nil {
			return err
		}
	default:
		var ok bool
		if contractModule, ok = strings.CutSuffix(filepath.Base(contract), ".tla"); !ok {
			return fmt.Errorf("expected a .tla contract, got %q", contract)
		}
		if err := contractName(contractModule); err != nil {
			return err
		}
	}
	defs, config, rules, err := scenarioRules(contract, goRules)
	if err != nil {
		return err
	}
	// A stopped step or Setup must fail even if no user rule sees it.
	config.data = append(config.data, "\nINVARIANT "+extract.Follows+"\nINVARIANT "+extract.SetUp+"\n"...)
	if contract != "" && p.Unknowns() {
		config.data = append(config.data, "INVARIANT "+extract.KnownState+"\n"...)
	}
	config.data = append(config.data, reached.Config()...)
	marks, printing := p.Marks().Module()
	config.data = append(config.data, printing...)
	if err := check.stage(config, companionModule{name: extract.DataModule + ".tla", source: p.Data}); err != nil {
		return err
	}
	report, err := check.run(ctx, p.Flow(contractModule, defs+reached.Definitions()+marks))
	if failure, ok := errors.AsType[*checkerFailure](err); ok {
		failure.marked = p.Marks().Len() > 0
	}
	if err == nil && check.oneWay != nil {
		*check.oneWay = p.Marks().Read(report.printed)
	}
	if err == nil {
		return unreached(reached, report.printed)
	}
	unfinished := func(reason string) *Unfinished {
		return &Unfinished{Contract: contract, Limit: check.maxStates, States: report.Distinct, Depth: report.Depth - 1, Reason: readableNumbers(reason), Scenario: true}
	}
	// A rule may not have a value in a state the program or the model stopped
	// in, as one that reads through what Setup never returned. The stop is the
	// result, whichever the checker met first.
	if v, ok := err.(*checkerFailure); ok && v.status == "error" && len(report.Trace) > 0 {
		last := report.Trace[len(report.Trace)-1].State
		if unquoted(last["goFatal"]) != "" || unquoted(last["goStop"]) != "" {
			err = &Violation{Status: "deadlock"}
		}
	}
	switch v := err.(type) {
	case *statePredicates:
		for i, name := range v.names {
			v.names[i] = cmp.Or(rules[name], name)
		}
	case *checkerFailure:
		reader := "the code or a rule"
		if name := reached.Failed(v.message); name != "" {
			reader = "the state " + name + " in Reached"
		}
		// A contract asked for the objects of a type the package does not have.
		if v.status == "error" && strings.Contains(v.message, extract.NoType) {
			_, asked, _ := strings.Cut(v.message, "the second argument was:")
			return fmt.Errorf("%s asks for the objects of a type that is not there: %s. GoObjects takes the name of a struct type of the package: %s", contract, oneLine(asked), strings.Join(p.Types(), ", "))
		}
		// The checker reports the result of an addition, a subtraction or a
		// multiplication that is outside 32 bits as an error. Go computes it, and
		// the model cannot follow, so nothing was proven.
		if v.status == "error" && strings.Contains(v.message, "Overflow when computing") {
			return unfinished("an integer left the 32 bits the checker computes in, so the model cannot follow the code: " + strings.TrimSpace(v.message) + ".")
		}
		// The checker stopped at a number or a text the check does not know.
		if at := unknownValue.FindStringSubmatch(v.message); v.status == "error" && at != nil {
			return unfinished(reader + " reads " + at[1] + p.UnknownRead() + ".")
		}
		// A contract, or an operator with no form for it, read an integer past 32
		// bits.
		if at := wideNumber.FindString(v.message); v.status == "error" && at != "" {
			return unfinished(reader + " reads " + at + extract.WideRead + ".")
		}
		// A rule missed in a map of a type a library gave.
		if v.status == "error" && strings.Contains(v.message, extract.UnknownEntry) {
			return unfinished("a rule reads a time or a duration under a key a map does not hold, and a call of another package gives such a map, whose other keys the check does not know: read it in the code as v, ok := m[k], and keep the answer for the rule, or give the call a stub.")
		}
		// A rule asked for a duration only the machine's clock knows.
		if v.status == "error" && strings.Contains(v.message, extract.UnknownDuration) {
			return unfinished("a rule reads a duration that depends on how much time passes between two readings of the clock, which the check does not know: compare it in the code, and keep the answer for the rule, or give time.Now a stub that returns a time of your own, as time.Unix(1000, 0).")
		}
	case *Unfinished:
		// A search the limit on states stopped may be going around any loop.
		// A step that stopped itself names its own loop, when it was in one.
		v.Scenario = true
		for _, loop := range p.Loops() {
			v.Loops = append(v.Loops, LoopSite{Function: loop.Function, Pos: loop.Pos})
		}
	case *Violation:
		// The checker names a broken INVARIANT as the config does, and a broken
		// PROPERTY as the generated module defines it, through the contract.
		// A Setup that stopped broke no rule of the contract. The model's rule
		// for that is known by the checker's name for it: a contract may have a
		// rule it calls the same.
		if v.Name == extract.SetUp {
			v.Name = ""
		} else {
			v.Name = cmp.Or(rules[v.Name], strings.TrimPrefix(v.Name, extract.Contract+"!"))
		}
		// The caller whose step came last, or Setup for the initial state.
		last := ""
		var final map[string]string
		states := make([]map[string]string, len(report.Trace))
		for i, step := range report.Trace {
			states[i] = step.State
		}
		labels := make([]string, len(report.Trace))
		for i, step := range report.Trace {
			label := cmp.Or(step.Action, "Initial state")
			if actor, pc := p.Action(step.Action); actor != "" {
				if pc == 0 {
					last = actor
					pc, _ = counter(final["goPC"], actor)
				}
				if stop, ok := p.StopAt(actor, pc); ok {
					last = actor
					label = fmt.Sprintf("%s  %s  %s%s", actor, stop.Pos, stop.Text, []string{"", "  (waits for the readers)", "  (has the lock)"}[stop.Part])
					if at, ok := p.CalledAt(actor, pc); ok {
						label += "  (called from " + at.String() + ")"
					}
				}
			} else if step.Action == extract.StartStep {
				last, label = started(p, step.State["goPC"])
			} else if step.Action == extract.CloseDone {
				label = "a Done channel closes"
			}
			labels[i] = label
			final = step.State
		}
		// A step that could not go on stopped part way, so the state it left
		// is not one the program reaches, whatever rule it happens to break.
		if reason := unquoted(final["goStop"]); reason != "" {
			u := unfinished(reason)
			u.stopped(p, last)
			return u
		}
		ran, actions := make([]string, len(report.Trace)), make([]string, len(report.Trace))
		for i, step := range report.Trace {
			ran[i], _ = p.Action(step.Action)
			actions[i] = step.Action
		}
		reader := func() *steptext.Reader {
			r := steptext.New(p, states, func(text string) string { return readableNumbers(readableTimes(p, text)) })
			r.Ran(ran)
			return r
		}
		// The checker is that of the search, whatever the environment names when
		// somebody prints the text.
		bin, missing := checker(ctx)
		follow := func(ctx context.Context) func() (map[int][]extract.Ran, string) {
			return func() (map[int][]extract.Ran, string) {
				if missing != nil {
					return nil, oneLine(missing.Error())
				}
				return retrace(ctx, bin, p, actions, states)
			}
		}
		if check.unprinted {
			// The test may be over by the time somebody prints it.
			later := context.WithoutCancel(ctx)
			v.Printed = &Printed{tell: func() ([]string, []string, bool) { return told(labels, reader, follow(later)) }}
			v.Steps, v.Final, _ = told(labels, func() *steptext.Reader {
				r := reader()
				r.Unprinted()
				return r
			}, func() (map[int][]extract.Ran, string) { return nil, "" })
		} else {
			v.Steps, v.Final, _ = told(labels, reader, follow(ctx))
		}
		v.State = visible(p, final)
		// Go stops the whole program, so no caller takes another step. The
		// checker reports that as a deadlock, or as a rule the stopped state
		// happens to break. Either way the program stopped, and the result
		// says that and names no rule: a control that waits for its rule to
		// break must not be met by a crash.
		if message := unquoted(final["goFatal"]); message != "" {
			// The state holds Go's message alone. Where a caller stopped
			// is the instruction it is at.
			if pc, ok := counter(final["goPC"], last); ok && last != "" {
				if at, ok := p.PosAt(last, pc); ok {
					message += " at " + at.String()
				}
			}
			v.Status, v.Name, v.Broke = "panic", "", v.Name
			v.State["fatal error"] = message
		}
		if v.Status == "deadlock" {
			var steps *steptext.Reader
			holder := func(actor string) (text string) {
				defer func() {
					// As in told: the violation stays.
					if why := recover(); why != nil {
						text = oneLine(fmt.Sprintf(" (go2tla failed to say who has it: %v)", why))
					}
				}()
				if steps == nil {
					steps = reader()
				}
				return steps.Holder(actor)
			}
			for _, actor := range p.Runners() {
				if pc, ok := counter(final["goPC"], actor); ok {
					if stop, ok := p.StopAt(actor, pc); ok {
						v.Waiting = append(v.Waiting, fmt.Sprintf("%s waits at %s  %s%s", actor, stop.Pos, stop.Text, cmp.Or(holder(actor), []string{"", "", ", for the readers to leave"}[stop.Part])))
					}
				}
			}
		}
	}
	return err
}

// started names the step in which the callers run to their first
// synchronization point, and the caller it stopped in, if it stopped: the
// one that is not at a synchronization point. A caller after that one did
// not start, and is still at its start.
func started(p *extract.Program, pcs string) (stoppedIn, label string) {
	var each []string
	for _, stop := range p.Starts() {
		pc, ok := counter(pcs, stop.Actor)
		if !ok || pc == 1 {
			continue
		}
		each = append(each, fmt.Sprintf("%s  %s  %s", stop.Actor, stop.Pos, stop.Text))
		if _, at := p.StopAt(stop.Actor, pc); pc != 0 && !at {
			stoppedIn = stop.Actor
		}
	}
	return stoppedIn, strings.Join(each, "; ")
}

// visible gives a checker state without the variables that only follow
// each caller through its code.
func visible(p *extract.Program, state map[string]string) map[string]string {
	shown := maps.Clone(state)
	for _, name := range []string{"goPC", "goAlloc", "goRanged", "goStop", "goFatal"} {
		delete(shown, name)
	}
	for name, text := range shown {
		shown[name] = readableNumbers(readableTimes(p, text))
	}
	return shown
}

// scenarioRules gives each rule a private name in GoFlow and keeps the
// original for diagnostics. Only invariants need a completed Setup.
func scenarioRules(contract string, goRules []extract.TranslatedRule) (string, checkerConfig, map[string]string, error) {
	var defs strings.Builder
	rules := map[string]string{}
	define := func(kind, name, expr string) string {
		key := extract.Rule(len(rules) + 1)
		rules[key] = name
		guard := ""
		if kind == "INVARIANT" {
			guard = extract.SetUp + " => "
		}
		fmt.Fprintf(&defs, "%s == %s%s\n", key, guard, expr)
		return key
	}
	if contract != "" {
		defs.WriteString("\\* The rules the contract's config names.\n")
		cfg, err := contractConfig(contract, func(kind, name string) string {
			return define(kind, name, extract.Contract+"!"+name)
		})
		return defs.String(), cfg, rules, err
	}
	defs.WriteString("\\* The rules the scenario states in Go.\n")
	cfg := checkerConfig{data: []byte("INIT GoInit\nNEXT GoNext\n")}
	for _, r := range goRules {
		cfg.names = append(cfg.names, r.Name)
		key := define("INVARIANT", r.Name, "("+r.Expr+")")
		cfg.data = append(cfg.data, "INVARIANT "+key+"\n"...)
	}
	return defs.String(), cfg, rules, nil
}

// unquoted reads a string as the checker prints it.
func unquoted(text string) string {
	if s, err := strconv.Unquote(text); err == nil {
		return s
	}
	return text
}

// stopped explains a step that stopped itself and names the loop it was in.
func (u *Unfinished) stopped(p *extract.Program, actor string) {
	kind, at, found := strings.Cut(u.Reason, ":")
	if !found || kind != extract.StopDeep && kind != extract.StopWide {
		return
	}
	pc, err := strconv.Atoi(at)
	if err != nil {
		return
	}
	who := "Setup"
	if actor != "" {
		who = "caller " + actor
	}
	where := ""
	if loop, ok := p.LoopAt(actor, pc); ok {
		u.Loops = []LoopSite{{Function: loop.Function, Pos: loop.Pos}}
		where = fmt.Sprintf(" inside the loop at %s", loop.Pos)
	} else if pos, ok := p.PosAt(actor, pc); ok {
		where = " at " + pos.String()
	}
	const boundary = "A step runs from one call on a sync type to the next, and the checker cannot stop inside one."
	if kind == extract.StopWide {
		u.Reason = fmt.Sprintf("one step of %s can be in more than 1,000 different states%s. %s Go leaves the order of a statement's operands open, and each order is a state. This is a limit of the tool, not something to change in the code.", who, where, boundary)
		return
	}
	u.Reason = fmt.Sprintf("%s ran 1,000 instructions in one step without reaching a synchronization point%s. %s A loop with no such call in it has to end.", who, where, boundary)
}
