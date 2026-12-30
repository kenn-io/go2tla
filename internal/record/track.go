package record

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
)

// Tracker follows the actors of one run through their steps as their probes
// arrive, and writes the trace. A probe names a marked step. The steps an
// actor took since its last probe have no mark, so the tracker works them
// out: they are the path of unmarked steps from where the actor was to the
// marked step. There must be exactly one such path. With none, the code did
// what the model has no step for. With several, the probes do not show
// which way the code went, and the run has no verdict: every step of a
// trace is named, and nothing is left for the checker to fill in.
type Tracker struct {
	plan   *Plan
	actors map[string]*tracked
	// at is each actor's program counter, and lines the trace so far.
	at    map[string]int
	lines []Line
}

// tracked is what the probes say about one actor.
type tracked struct {
	actor             *Actor
	started, finished bool
	// frames are the functions the actor is in that the model reads, its
	// own first.
	frames []entered
	// unread counts the functions it is in that the model does not read.
	unread int
	// expect is a followed call whose function the actor has yet to enter.
	expect *Mark
	// plain lists, by counter, the steps the actor can take with no probe:
	// those in no mark, and those of an optional one.
	plain map[int][]int
	// flags gives, for a step of an optional mark, the variable that says
	// whether the mark's probe fires there.
	flags map[int]string
}

type entered struct{ site, frame, done int }

// NewTracker starts every actor of the plan before its first step.
func NewTracker(p *Plan) *Tracker {
	tr := &Tracker{plan: p, actors: map[string]*tracked{}, at: map[string]int{}}
	for i := range p.Actors {
		a := &p.Actors[i]
		t := &tracked{actor: a, plain: map[int][]int{}}
		shown := map[int]bool{}
		for _, m := range a.Marks {
			for _, step := range m.Steps {
				if !m.Optional {
					shown[step] = true
				} else if m.Flag != "" {
					if t.flags == nil {
						t.flags = map[int]string{}
					}
					t.flags[step] = m.Flag
				}
			}
		}
		for step, s := range a.Steps {
			if !shown[step] {
				t.plain[s.From] = append(t.plain[s.From], step)
			}
		}
		tr.actors[a.Name] = t
		tr.at[a.Name] = a.Start
	}
	tr.lines = []Line{{JSON: tr.observation("", nil)}}
	return tr
}

// Lines is the trace so far. The first line is the state before any step.
func (tr *Tracker) Lines() []Line { return tr.lines }

// Finish says the run is over: every caller has returned. That is an
// observation too. The last line states it and names no step, so it fits
// only the step by which the model itself ends a run.
func (tr *Tracker) Finish() {
	tr.lines = append(tr.lines, Line{JSON: tr.observation("", nil), Text: "the run ends"})
}

// Event follows one probe of an actor. stop reports a sync call the model
// has a step for: the actor is about to make it, and another may run first.
// An error is a *Failure of kind "mismatch": the code did what the model
// has no step for.
func (tr *Tracker) Event(actor string, e Event) (stop bool, err error) {
	t := tr.actors[actor]
	if t == nil {
		return false, fmt.Errorf("the plan has no actor %q", actor)
	}
	switch e.Op {
	case "enter":
		return false, tr.enter(t, e.Site)
	case "leave":
		return false, tr.leave(t)
	case "panic":
		// A function the model does not read may be left any way.
		if !t.started || t.finished {
			return false, nil
		}
		if t.unread > 0 {
			t.unread--
			return false, nil
		}
		// The steps to the function's return did not run, and a model has
		// none for what did. Nothing is written for it.
		at := tr.plan.Sites[e.Site]
		return false, &Failure{Kind: "panicked", Actor: actor, Pos: at.Pos, Text: at.Text, Message: "this function was left by a panic, which a recording cannot follow"}
	case "exit":
		// Goexit is ending the goroutine, and with it a function the actor
		// was still in. The steps to its return did not run.
		if !t.started || t.finished {
			return false, nil
		}
		at := tr.plan.Sites[e.Site]
		return false, &Failure{Kind: "exited", Actor: actor, Pos: at.Pos, Text: at.Text, Message: "this function was left because runtime.Goexit ended the goroutine. " + exited}
	case "lost":
		at := tr.plan.Sites[e.Site]
		return false, &Failure{Kind: "lost", Actor: actor, Pos: at.Pos, Text: at.Text, Message: lost(e.Above)}
	case "unwind":
		// The function is still to be left, by the panic or by a return
		// if one of its deferred calls recovers. One the model does not
		// read may do either.
		if !t.started || t.finished || t.unread > 0 {
			return false, nil
		}
		// A return after a recovery would look like any return, and the
		// steps the panic skipped would be taken for run.
		at := tr.plan.Sites[e.Site]
		return false, &Failure{Kind: "panicked", Actor: actor, Pos: at.Pos, Text: at.Text, Message: "a panic reached a deferred call of this function, which a recording cannot follow: the call may recover it, and recovering from a panic in a function the model reads is not supported"}
	}
	if !t.started || t.finished || t.unread > 0 {
		return false, nil
	}
	if t.expect != nil {
		return false, tr.unentered(t)
	}
	m := t.mark(e.Site)
	if m == nil {
		// The model read this node another way for this actor, or not at
		// all: one mutex spelled two ways, or a condition one walk reads
		// whole and another by its operands.
		return false, nil
	}
	switch {
	case e.Op == "call" && m.Kind == Call:
		if err := tr.take(t, m, m.Steps, nil); err != nil {
			return false, err
		}
		t.expect = m
	case e.Op == "before" && m.Kind == Sync:
		if err := tr.move(t, m.Site, m.Starts); err != nil {
			return false, err
		}
		return true, nil
	case e.Op == "after" && m.Kind == Sync && m.Result != "":
		// The call said whether it got the lock, and the model keeps that.
		// The checker reads "..." as "and others".
		kept := map[string]any{m.Result: e.Value, "...": 0}
		return false, tr.take(t, m, m.Steps, map[string]any{tr.plan.Results: map[string]any{actor: kept, "...": 0}})
	case e.Op == "before" && m.Kind == Run, e.Op == "after" && m.Kind == Sync, e.Op == "ran" && m.Kind == Ran:
		return false, tr.take(t, m, m.Steps, nil)
	case e.Op == "turn" && m.Kind == Turn:
		steps := m.Steps
		// At a case with several values the probe says which matched,
		// and each has its own step. With none, the code fell into it.
		switch {
		case m.Values == 0:
		case e.Which >= 1 && e.Which <= m.Values:
			// The code may also have fallen into the case, with a value
			// of it equal to the switch's by chance. Where the actor is
			// says which: no place leads to both steps.
			steps = append([]int{m.Steps[e.Which-1]}, m.Steps[m.Values:]...)
		case e.Which == -1:
			steps = m.Steps[m.Values:]
		default:
			return false, fmt.Errorf("the probe at a case with %d values says value %d matched", m.Values, e.Which)
		}
		return false, tr.take(t, m, steps, nil)
	case e.Op == "cond" && m.Kind == Cond:
		step := m.Steps[0]
		if !e.Value {
			step = m.Steps[1]
		}
		return false, tr.take(t, m, []int{step}, nil)
	}
	return false, nil
}

// Returned says the actor's call has returned. A caller that never ran the
// function the model reads has checked nothing.
func (tr *Tracker) Returned(actor string) error {
	t := tr.actors[actor]
	if t == nil {
		return fmt.Errorf("the plan has no actor %q", actor)
	}
	site := tr.plan.Sites[t.actor.Root]
	if !t.started {
		return &Failure{Kind: "unused", Actor: actor, Pos: site.Pos, Text: site.Text, Message: "its call returned without running the function the model reads for it, so nothing was checked"}
	}
	if !t.finished {
		return &Failure{Kind: "mismatch", Actor: actor, Pos: site.Pos, Text: site.Text, Message: "its call returned while the function the model reads for it was still running"}
	}
	return nil
}

// mark is the mark of a probe in the function the actor is in.
func (t *tracked) mark(site int) *Mark {
	frame := t.frames[len(t.frames)-1].frame
	for i := range t.actor.Marks {
		if m := &t.actor.Marks[i]; m.Site == site && m.Frame == frame {
			return m
		}
	}
	return nil
}

func (tr *Tracker) enter(t *tracked, site int) error {
	if !t.started || t.finished {
		// Outside the function the model reads, only its own entry counts,
		// whatever the actor's call ran first on the way to it.
		switch {
		case site != t.actor.Root:
		case t.finished:
			// The model is not at fault here: the test's caller is.
			at := tr.plan.Sites[site]
			return &Failure{Kind: "twice", Actor: t.actor.Name, Pos: at.Pos, Text: at.Text, Message: "its call ran the function the model reads for it a second time, and an actor runs its function once: give the second run an actor of its own"}
		default:
			t.started = true
			t.frames = []entered{{site: site, frame: 1, done: 0}}
		}
		return nil
	}
	switch {
	case t.unread > 0:
		t.unread++
	case t.expect != nil && t.expect.Enter == site:
		t.frames = append(t.frames, entered{site: site, frame: t.expect.Callee, done: t.expect.Done})
		t.expect = nil
	case t.expect != nil:
		return tr.unentered(t)
	default:
		// A call the model does not follow, or the function calling itself.
		t.unread = 1
	}
	return nil
}

func (tr *Tracker) leave(t *tracked) error {
	switch {
	case !t.started || t.finished:
		return nil
	case t.unread > 0:
		t.unread--
		return nil
	case t.expect != nil:
		return tr.unentered(t)
	}
	top := t.frames[len(t.frames)-1]
	if err := tr.move(t, top.site, []int{top.done}); err != nil {
		return err
	}
	t.frames = t.frames[:len(t.frames)-1]
	t.finished = len(t.frames) == 0
	return nil
}

// unentered reports a followed call that ran something else.
func (tr *Tracker) unentered(t *tracked) error {
	entry := tr.plan.Sites[t.expect.Enter]
	return tr.mismatch(t, t.expect.Site, fmt.Sprintf("the model follows this call into the function at %s, but the call did not enter it", entry.Pos))
}

func (tr *Tracker) mismatch(t *tracked, site int, message string) error {
	at := tr.plan.Sites[site]
	return &Failure{Kind: "mismatch", Actor: t.actor.Name, Pos: at.Pos, Text: at.Text, Message: message}
}

// path finds the unmarked steps leading to a probe. Before a call
// the probe identifies a counter. After a call it identifies a step,
// so two different steps from the same counter count as two paths.
func (t *tracked) path(from int, counters map[int]bool, steps []int) (run []int, count int) {
	if len(steps) == 0 && len(counters) == 0 {
		return nil, 0
	}
	visited := map[int]bool{}
	var path []int
	var walk func(int)
	walk = func(pc int) {
		if visited[pc] || count > 1 {
			return
		}
		visited[pc] = true
		before := count
		if counters[pc] {
			run = slices.Clone(path)
			count++
		}
		// Repeated references to the same step are one observation.
		matched := -1
		for _, step := range steps {
			if step != matched && t.actor.Steps[step].From == pc {
				if count > 0 {
					count = 2
					return
				}
				matched = step
				run = slices.Concat(path, []int{step})
				count++
			}
		}
		for _, step := range t.plain[pc] {
			if count > 1 {
				return
			}
			path = append(path, step)
			walk(t.actor.Steps[step].To)
			path = path[:len(path)-1]
		}
		// Memoize dead ends. A second route to a successful counter
		// must still count as a second way to the probe.
		if count != before {
			delete(visited, pc)
		}
	}
	walk(from)
	return run, count
}

func (tr *Tracker) take(t *tracked, m *Mark, steps []int, shown map[string]any) error {
	return tr.advance(t, m.Site, nil, steps, shown)
}

func (tr *Tracker) move(t *tracked, site int, counters []int) error {
	wanted := map[int]bool{}
	for _, pc := range counters {
		wanted[pc] = true
	}
	return tr.advance(t, site, wanted, nil, nil)
}

// Commit the trace only once there is exactly one way to the probe.
func (tr *Tracker) advance(t *tracked, site int, counters map[int]bool, steps []int, seen map[string]any) error {
	name := t.actor.Name
	run, count := t.path(tr.at[name], counters, steps)
	switch count {
	case 0:
		none := "the code got here, but the model cannot from where "
		if counters == nil {
			none = "the code ran this, but the model has no step for it from where "
		}
		return tr.mismatch(t, site, none+name+" is"+tr.after(t))
	case 1:
	default:
		return tr.ambiguous(t, site)
	}
	for i, step := range run {
		s := t.actor.Steps[step]
		tr.at[name] = s.To
		// What the probe showed belongs to the step it showed.
		last := counters == nil && i == len(run)-1
		var shown map[string]any
		if last {
			shown = seen
		}
		// A step whose probe may or may not fire says which it was.
		if flag := t.flags[step]; flag != "" {
			if shown == nil {
				shown = map[string]any{}
			}
			// The checker reads "..." as "and other actors".
			shown[flag] = map[string]any{name: last, "...": 0}
		}
		tr.lines = append(tr.lines, Line{JSON: tr.observation(s.Action, shown), Actor: name, Pos: s.Pos, Text: s.Text})
	}
	return nil
}

func (tr *Tracker) ambiguous(t *tracked, site int) error {
	at := tr.plan.Sites[site]
	return &Failure{
		Kind: "ambiguous", Actor: t.actor.Name, Pos: at.Pos, Text: at.Text,
		Message: "the probes do not show which way the code went to get here: the model has more than one path to this" + tr.after(t) + ", through steps no probe is on, so the run cannot be checked",
	}
}

// after says where the last step the trace has for the actor was.
func (tr *Tracker) after(t *tracked) string {
	for _, line := range slices.Backward(tr.lines) {
		if line.Actor == t.actor.Name {
			return fmt.Sprintf(", after %s (%s)", line.Pos, line.Text)
		}
	}
	return ", at its start"
}

// observation is one line of the trace: the action, every actor's counter
// after it, what the plan says holds at every line, and what else the step
// showed.
func (tr *Tracker) observation(action string, shown map[string]any) string {
	line := struct {
		Action string `json:"action,omitempty"`
		State  any    `json:"state"`
	}{Action: action}
	if len(tr.plan.Observe) == 0 && len(shown) == 0 {
		line.State = struct {
			PC map[string]int `json:"goPC"`
		}{tr.at}
	} else {
		state := map[string]any{"goPC": tr.at}
		maps.Copy(state, tr.plan.Observe)
		maps.Copy(state, shown)
		line.State = state
	}
	data, err := json.Marshal(line)
	if err != nil {
		panic(err) // strings and ints always encode
	}
	return string(data)
}
