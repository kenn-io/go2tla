package go2tla

import (
	"fmt"
	"go/token"
	"strconv"
	"strings"

	"go.kenn.io/go2tla/internal/tla"
)

// A projection keeps the programs in actor order and the state they share.
// Neither rendering nor explaining a check needs the walk's binding tables.
type projection struct {
	programs []program
	sync     *syncModel
	outlines []Outline              // for InspectModel
	loops    map[Process][]LoopSite // for an unfinished check
}

type edge struct {
	from, to                   int
	guard, effect, description string
	pos                        token.Position
	register, finish           bool
	// deferred is the actor's stack of deferred calls after the step, when
	// the step pushes or pops one.
	deferred string
	// starts names the actors a go statement starts, one per run.
	starts []string
}

// Actors running the same routine share its steps and conformance marks.
// Each actor has its own name and, if started by a go statement, its key.
type program struct {
	*routineBody
	actor string
	start string // key in Model.Go, empty for actors that run immediately
}

func (p program) idle() bool { return p.start != "" }

// A routine with one deferred action registered once keeps it in cleanup
// and one flag per actor. Other defers use a stack of registered calls,
// <<newest, <<older, ... <<0>>>>>>, run newest first on return.
type routineBody struct {
	process Process // the enclosing function for a goroutine literal
	edges   []edge
	cleanup string
	stack   bool
	probes  *probes // only for Conform
}

// Generate returns the generated GoFlow.tla module for model without running
// the checker. contractModule names the TLA+ contract module that supplies
// Init, vars, and the actions named in model's bindings. The companion .cfg
// file checks GoInit and GoNext.
func Generate(model Model, contractModule string) (string, error) {
	p, err := model.project(forGeneration)
	if err != nil {
		return "", err
	}
	return p.render(contractModule)
}

// GenerateSync returns GoSync.tla, the module that declares the state of the
// values in Model.Sync. Check writes it beside the generated GoFlow.tla. A
// contract that needs that state in a rule or an action, such as who holds a
// mutex, extends GoSync and reads GoSyncState("c.mu"). It returns "" for a
// model without Sync.
func GenerateSync(model Model) (string, error) {
	p, err := model.project(forGeneration)
	if err != nil || p.sync == nil {
		return "", err
	}
	return p.sync.module(), nil
}

// actionName is the generated action for one step of one actor, both counted
// from zero: the actor's place in Model.Actors and the step's place in its
// program.
func actionName(actor, step int) string {
	return "Actor" + strconv.Itoa(actor+1) + "Step" + strconv.Itoa(step+1)
}

// actionLabel translates a checker action back to its actor and Go step.
// Keep an unrecognized action visible in the counterexample.
func (m *projection) actionLabel(action string) string {
	if action == "" {
		return "Initial state"
	}
	actor, step, _ := strings.Cut(strings.TrimPrefix(action, "Actor"), "Step")
	i, err := strconv.Atoi(actor)
	if err != nil || i < 1 || i > len(m.programs) {
		return action
	}
	p := m.programs[i-1]
	n, err := strconv.Atoi(step)
	if err != nil || n < 1 || n > len(p.edges) {
		return action
	}
	e := p.edges[n-1]
	return strings.TrimRight(fmt.Sprintf("%s  %s  %s", p.actor, e.pos, e.description), " ")
}

// render keeps the edge-major order, so a model whose actors share one
// function generates the same module as before Processes existed.
func (m *projection) render(contract string) (string, error) {
	if !tla.Name(contract) || contract == "GoFlow" {
		return "", fmt.Errorf("invalid or reserved contract module %q", contract)
	}
	// A model without Sync generates the module it always did. With Sync,
	// the module has more variables, and every step says what happens to them.
	syn, programs := m.sync, m.programs
	if syn != nil && contract == syncModule {
		return "", fmt.Errorf("contract module %q is reserved for the state of the values in Model.Sync", contract)
	}
	contractState, deferredState, restState := "vars", "goDeferred", "<<vars, goDeferred>>"
	if syn != nil {
		contractState, deferredState, restState = "<<vars, goSync>>", "<<goDeferred, goSync>>", "<<vars, goDeferred, goSync>>"
	}
	// own reports a contract action, which says what happens to the
	// contract's variables alone.
	own := func(op string) bool { return !syn.builtin(op) }
	actors := make([]string, len(programs))
	var stacked, waiting []string
	// The idle and exhausted counters lie past every step.
	idle, steps, total := 1, 0, 0
	for i, p := range programs {
		actors[i] = strconv.Quote(p.actor)
		if p.idle() {
			waiting = append(waiting, actors[i])
		}
		if p.stack {
			stacked = append(stacked, actors[i])
		}
		steps = max(steps, len(p.edges))
		total += len(p.edges)
		for _, e := range p.edges {
			idle = max(idle, e.from+1, e.to+1)
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "---- MODULE GoFlow ----\nEXTENDS %s%s\nVARIABLES goPC, goDeferred\nGoActors == {%s}\n", contract, syn.extends(), strings.Join(actors, ", "))
	// An actor whose function needs a stack of deferred calls starts with an
	// empty one. <<0>> is the bottom, so the top can always be read.
	deferred := "FALSE"
	switch {
	case len(stacked) == len(actors):
		deferred = "<<0>>"
	case len(stacked) > 0:
		deferred = fmt.Sprintf("IF goActor \\in {%s} THEN <<0>> ELSE FALSE", strings.Join(stacked, ", "))
	}
	actions := make([]string, 0, total+1)
	over := idle + 1
	finished, begin := "goPC[goActor] = 0", "1"
	if len(waiting) > 0 {
		finished = fmt.Sprintf("goPC[goActor] \\in {0, %d}", idle)
		begin = fmt.Sprintf("IF goActor \\in {%s} THEN %d ELSE 1", strings.Join(waiting, ", "), idle)
		fmt.Fprintf(&b, "%s == \\A goActor \\in GoActors : goPC[goActor] # %d\n", unstarted, over)
	}
	fmt.Fprintf(&b, "GoInit == /\\ Init\n          /\\ goPC = [goActor \\in GoActors |-> %s]\n          /\\ goDeferred = [goActor \\in GoActors |-> %s]\n", begin, deferred)
	b.WriteString(syn.init())
	b.WriteString(syn.definitions())
	for i := range steps {
		for j, a := range actors {
			p := programs[j]
			if i >= len(p.edges) {
				continue
			}
			e := p.edges[i]
			name := actionName(j, i)
			actions = append(actions, name)
			fmt.Fprintf(&b, "\\* %s %s\n%s == LET self == %s IN\n  /\\ goPC[self] = %d\n", e.pos, oneLine(e.description), name, a, e.from)
			if e.guard != "" {
				fmt.Fprintf(&b, "  /\\ (%s)\n", e.guard)
			}
			if syn != nil {
				// Nothing runs after a caller stops the program.
				fmt.Fprintf(&b, "  /\\ %s = \"\"\n", fatal)
			}
			switch {
			case len(e.starts) > 0:
				// Start the first actor still idle. With none left the caller
				// leaves the program, which the added invariant reports.
				fmt.Fprintf(&b, "  /\\ UNCHANGED %s\n  /\\ goPC' = ", restState)
				for _, child := range e.starts {
					fmt.Fprintf(&b, "IF goPC[%[1]q] = %[2]d THEN [goPC EXCEPT ![self] = %[3]d, ![%[1]q] = 1]\n              ELSE ", child, idle, e.to)
				}
				fmt.Fprintf(&b, "[goPC EXCEPT ![self] = %d]\n", over)
				continue
			// A built-in operator says what happens to the contract's state
			// and to the state Sync adds. A contract action knows only its own.
			case e.deferred != "":
				switch {
				case e.effect == "":
					fmt.Fprintf(&b, "  /\\ UNCHANGED %s\n", contractState)
				case own(e.effect) && syn != nil:
					fmt.Fprintf(&b, "  /\\ %s(self)\n  /\\ UNCHANGED goSync\n", e.effect)
				default:
					fmt.Fprintf(&b, "  /\\ %s(self)\n", e.effect)
				}
				fmt.Fprintf(&b, "  /\\ goDeferred' = [goDeferred EXCEPT ![self] = %s]\n", e.deferred)
			case e.register:
				fmt.Fprintf(&b, "  /\\ goDeferred' = [goDeferred EXCEPT ![self] = TRUE]\n  /\\ UNCHANGED %s\n", contractState)
			case e.finish && p.cleanup != "" && !own(p.cleanup):
				fmt.Fprintf(&b, "  /\\ (IF goDeferred[self] THEN %s(self) ELSE UNCHANGED %s)\n  /\\ UNCHANGED goDeferred\n", p.cleanup, contractState)
			case e.finish && p.cleanup != "":
				fmt.Fprintf(&b, "  /\\ (IF goDeferred[self] THEN %s(self) ELSE UNCHANGED vars)\n  /\\ UNCHANGED %s\n", p.cleanup, deferredState)
			case e.effect != "" && !own(e.effect):
				fmt.Fprintf(&b, "  /\\ %s(self)\n  /\\ UNCHANGED goDeferred\n", e.effect)
			case e.effect != "":
				fmt.Fprintf(&b, "  /\\ %s(self)\n  /\\ UNCHANGED %s\n", e.effect, deferredState)
			default:
				fmt.Fprintf(&b, "  /\\ UNCHANGED %s\n", restState)
			}
			fmt.Fprintf(&b, "  /\\ goPC' = [goPC EXCEPT ![self] = %d]\n", e.to)
		}
	}
	done := "(\\A goActor \\in GoActors : " + finished + ")"
	if syn != nil {
		done += " /\\ " + fatal + ` = ""`
	}
	actions = append(actions, done+" /\\ UNCHANGED "+strings.Replace(restState, "vars, ", "vars, goPC, ", 1))
	fmt.Fprintf(&b, "GoNext ==\n  \\/ %s\n====\n", strings.Join(actions, "\n  \\/ "))
	return b.String(), nil
}
