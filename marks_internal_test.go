package modelcheck

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"go.kenn.io/go2tla/internal/instrument"
)

const marked = `package m
import "sync"
type box struct { mu sync.Mutex; n int; ok bool }
func (b *box) bump() {
	b.mu.Lock()
	b.mu.Unlock()
}
`

func markSource(t testing.TB, source string) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "m.go")
	WriteTestFile(t, file, source, 0o600)
	return file
}

// projectMarked projects the one actor and checks that every cycle has a probe.
func projectMarked(t testing.TB, model Model) program {
	t.Helper()
	if model.File == "" {
		model.File = "testdata/marks/marks.go"
	}
	model.Actors = []string{"Only"}
	if model.Sync == nil {
		model.Sync = map[string]Primitive{"b.mu": {Kind: Mutex}}
	}
	return markedPrograms(t, model)[0]
}

func markedPrograms(t testing.TB, model Model) []program {
	t.Helper()
	// Both projections read the same file. Share its package type check.
	seen := model.usage(forConformance)
	recording, err := model.projectUsing(seen)
	if err != nil {
		t.Fatal(err)
	}
	// Varying the control flow in the property tests exercises both
	// projections. Observing the steps must never change the model.
	generation := model.usage(forGeneration)
	generation.types = seen.types
	plain, err := model.projectUsing(generation)
	if err != nil {
		t.Fatal(err)
	}
	want, err := plain.render("Contract")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := recording.render("Contract"); err != nil || got != want {
		t.Fatalf("recording changed the model (%v)\nwith probes:\n%s\nwithout probes:\n%s", err, got, want)
	}
	if (recording.sync == nil) != (plain.sync == nil) || plain.sync != nil && recording.sync.module() != plain.sync.module() {
		t.Fatal("recording changed the synchronization module")
	}
	for i, p := range recording.programs {
		if p.probes == nil || plain.programs[i].probes != nil {
			t.Fatalf("%s: only conformance should collect probes", model.Actors[i])
		}
		if at, ok := p.unmarkedCycle(); ok {
			t.Errorf("%s: steps with no mark go around through %s", model.Actors[i], at)
		}
	}
	return recording.programs
}

// text is what a mark's extent holds in its file.
func (e extent) text(t testing.TB) string {
	t.Helper()
	data, err := os.ReadFile(e.file)
	if err != nil {
		t.Fatal(err)
	}
	return string(data[e.start:e.end])
}

func marksOf(p program, kind instrument.Kind) []mark {
	var found []mark
	for _, m := range p.probes.marks {
		if m.kind == kind {
			found = append(found, m)
		}
	}
	return found
}

func TestSyncCallsAreMarked(t *testing.T) {
	p := projectMarked(t, Model{Function: "box.add"})
	syncs := marksOf(p, instrument.Sync)
	if len(syncs) != 2 {
		t.Fatalf("want a mark for the Lock and one for the Unlock, got %+v", p.probes.marks)
	}
	for i, want := range []string{"b.mu.Lock()", "b.mu.Unlock()"} {
		m := syncs[i]
		if got := m.at.text(t); got != want {
			t.Errorf("mark %d is at %q, want %q", i, got, want)
		}
		if len(m.steps) != 1 || len(m.starts) != 1 || m.frame != 1 || m.optional || m.deferred {
			t.Fatalf("mark %d: want one step and one start in the actor's own frame, got %+v", i, m)
		}
		step := p.edges[m.steps[0]]
		if !strings.HasSuffix(step.description, "Mutex."+strings.TrimSuffix(strings.TrimPrefix(want, "b.mu."), "()")) || step.from != m.starts[0] {
			t.Errorf("mark %d names step %+v, starts %v", i, step, m.starts)
		}
	}
}

// Project both actors from one file. The calls of bump have distinct
// frames and every return of later must complete its deferred unlock.
func checkControlFlow(t testing.TB, file, receiver string, calls, deferred int, conditions []string) {
	t.Helper()
	var body strings.Builder
	body.WriteString("func (x *box) later() {\nx.mu.Lock()\ndefer x.mu.Unlock()\n")
	bindings := map[string]string{}
	for i, cond := range conditions {
		bindings[cond] = "ok" + strconv.Itoa(i)
		body.WriteString("if " + cond + " { return }\n")
	}
	body.WriteString("x.n++\n}\n")
	method := receiver + ".bump"
	body.WriteString("func done() {}\nfunc (" + receiver + " *box) run() {\n")
	body.WriteString(strings.Repeat("defer done()\n", deferred))
	body.WriteString(strings.Repeat(method+"()\n", calls) + "}")
	var actions map[string][]string
	if deferred > 0 {
		actions = map[string][]string{"done": {"Done"}}
	}
	WriteTestFile(t, file, marked+body.String(), 0o600)
	programs := markedPrograms(t, Model{
		File: file, Function: "box.later", Conditions: bindings, Calls: actions,
		Actors:    []string{"Returning", "Calling"},
		Processes: map[string]Process{"Calling": {File: file, Function: "box.run"}},
		Follow:    map[string]string{method: "box.bump"},
		Sync:      map[string]Primitive{"x.mu": {Kind: Mutex}, receiver + ".mu": {Kind: Mutex}},
	})
	caller := programs[1]
	checkCallFrames(t, caller, method, calls)
	// Each registration must be observed at the caller's return, even
	// when the following calls return through their own frames first.
	runs := marksOf(caller, instrument.Run)
	if len(runs) != deferred {
		t.Fatalf("%d defers have %d probes", deferred, len(runs))
	}
	for _, run := range runs {
		if run.frame != 1 || !run.deferred || len(run.steps) != 1 || run.optional != (deferred == 1) {
			t.Fatalf("wrong defer probe %+v", run)
		}
		step := caller.edges[run.steps[0]]
		if run.optional && (!step.finish || caller.cleanup != "Done") || !run.optional && step.effect != "Done" {
			t.Fatalf("%d defers, unexpected return step %+v for %+v", deferred, step, run)
		}
	}
	p := programs[0]
	conds := marksOf(p, instrument.Cond)
	if len(conds) != len(conditions) {
		t.Fatalf("got %d condition marks for %q", len(conds), conditions)
	}
	for i, m := range conds {
		cond := conditions[i]
		guard := bindings[cond]
		if m.at.text(t) != cond || len(m.steps) != 2 || p.edges[m.steps[0]].guard != guard || p.edges[m.steps[1]].guard != "~("+guard+")" {
			t.Fatalf("want true then false steps for %q, got %+v", cond, m)
		}
	}
	checkDeferredUnlock(t, p, len(conditions)+1)
}

func checkDeferredUnlock(t testing.TB, p program, count int) {
	t.Helper()
	syncs := marksOf(p, instrument.Sync)
	if len(syncs) != 2 || syncs[0].deferred || !syncs[1].deferred || !syncs[1].optional || syncs[1].at.text(t) != "x.mu.Unlock()" {
		t.Fatalf("want a lock and one optional deferred unlock, got %+v", syncs)
	}
	var returns, starts []int
	for i, e := range p.edges {
		if e.finish {
			returns = append(returns, i)
			starts = append(starts, e.from)
		}
	}
	if len(returns) != count || !slices.Equal(syncs[1].steps, returns) || !slices.Equal(syncs[1].starts, starts) {
		t.Errorf("want returns %v from %v, got %+v", returns, starts, syncs[1])
	}
}

func TestCallFramesAndDeferredReturns(t *testing.T) {
	file := filepath.Join(t.TempDir(), "m.go")
	checkControlFlow(t, file, "b", 2, 0, []string{"x.ok"})
	// The same returns complete the call even without a bound condition.
	checkDeferredUnlock(t, projectMarked(t, Model{File: file, Function: "box.later", Sync: map[string]Primitive{"x.mu": {Kind: Mutex}}}), 2)
}

// A function that never returns never runs its deferred call, so the model
// has no step for it. A mark with no step would stand for nothing.
func TestDeferredCallOfAFunctionThatNeverReturnsHasNoMark(t *testing.T) {
	p := projectMarked(t, Model{Function: "box.serve"})
	for _, m := range p.probes.marks {
		if len(m.steps) == 0 || m.deferred {
			t.Errorf("want no mark for the deferred Unlock, got %+v", m)
		}
	}
	if len(marksOf(p, instrument.Sync)) != 1 || len(marksOf(p, instrument.Turn)) != 1 {
		t.Errorf("want the Lock and the loop marked, got %+v", p.probes.marks)
	}
}

// A writer's Lock completes only when the last reader leaves. A probe
// on the first step would let a recording count the call as done halfway.
func TestSyncCallOfSeveralStepsMarksWhereItEnds(t *testing.T) {
	p := projectMarked(t, Model{Function: "shared.write", Sync: map[string]Primitive{"s.rw": {Kind: RWMutex}}})
	lock := marksOf(p, instrument.Sync)[0]
	if lock.at.text(t) != "s.rw.Lock()" || len(lock.steps) != 1 {
		t.Fatalf("want one step for the writer's Lock, got %+v", lock)
	}
	if step := p.edges[lock.steps[0]]; !strings.HasSuffix(step.description, "(the readers have left)") || step.from == lock.starts[0] {
		t.Errorf("want the second step of the Lock, which does not start where the call does, got %+v from %v", step, lock.starts)
	}
}

// A Do can finish with or without running its function. The probe at
// the function itself distinguishes the two paths.
func TestOnceDoMarksTheFunctionItRuns(t *testing.T) {
	p := projectMarked(t, Model{Function: "shared.start", Sync: map[string]Primitive{"s.once": {Kind: Once}}, Calls: map[string][]string{"s.once.Do": {"Setup"}}})
	ran := marksOf(p, instrument.Ran)
	if len(ran) != 1 || ran[0].at.text(t) != "s.setup" || len(ran[0].steps) != 1 {
		t.Fatalf("want one mark at the function given to Do, got %+v", ran)
	}
	if step := p.edges[ran[0].steps[0]]; !strings.HasSuffix(step.description, "(runs the function)") {
		t.Errorf("want the step that starts the function, got %+v", step)
	}
	do := marksOf(p, instrument.Sync)[0]
	if do.refuse != "" {
		t.Errorf("the Do is refused: %s", do.refuse)
	}
	var ends []string
	for _, step := range do.steps {
		ends = append(ends, p.edges[step].description)
	}
	slices.Sort(ends)
	if len(ends) != 2 || !strings.HasSuffix(ends[0], "(already done)") || !strings.HasSuffix(ends[1], "(the function returned)") {
		t.Errorf("want the two steps that end the Do, got %q", ends)
	}
}

// A deferred call the model follows runs where the function's deferred
// calls run, and comes back there when it returns, for the next of them.
func TestDeferredFollowedCallReturnsToWhereDeferredCallsRun(t *testing.T) {
	p := projectMarked(t, Model{Function: "box.closing", Follow: map[string]string{"b.bump": "box.bump"}})
	calls := marksOf(p, instrument.Call)
	if len(calls) != 1 || !calls[0].deferred || calls[0].refuse != "" {
		t.Fatalf("want the one deferred followed call, got %+v", calls)
	}
	entered := p.edges[calls[0].steps[0]]
	if entered.description != "run deferred b.bump" || calls[0].done != entered.from {
		t.Errorf("want its returns to go back to %d, where the step that runs it leaves from, got %d", entered.from, calls[0].done)
	}
	// And the caller's own return goes there first.
	back := false
	for _, e := range p.edges {
		back = back || e.description == "deferred calls done" && e.from == calls[0].done
	}
	if !back {
		t.Errorf("no step ends the deferred calls from %d", calls[0].done)
	}
}

// The cases of a switch on a value and of a select have no condition a
// probe could wrap. Which one the code took is the body it enters, so each
// body is marked with the steps that lead into it.
func checkCaseBodies(t testing.TB, file string, values []string, bound int, fallsThrough bool) {
	t.Helper()
	clause := "case " + strings.Join(values, ", ") + ":"
	stop := "case \"stop\":\n\t\tb.n = 0"
	entries := len(values)
	if fallsThrough {
		stop += "\n\t\tfallthrough"
		entries++
	}
	WriteTestFile(t, file, `package m
type box struct{ n int }
func (b *box) pick(kind string, done chan bool) {
	switch kind {
	`+stop+`
	`+clause+`
		b.n++
		fallthrough
	case "step":
		b.n++
	default:
		b.n--
	}
	select {
	case <-done:
		b.n = 0
	default:
	}
}`, 0o600)
	conditions := map[string]string{}
	if bound >= 0 {
		conditions["kind == "+values[bound]] = "again"
	}
	p := projectMarked(t, Model{File: file, Function: "box.pick", Sync: map[string]Primitive{}, Conditions: conditions})
	bodies := marksOf(p, instrument.Turn)
	// Select cases are marked first. Every value enters its case by a
	// separate step. The following case also has the fallthrough edge.
	want := []struct {
		text          string
		steps, values int
	}{
		{"case <-done:\n\t\tb.n = 0", 1, 0},
		{"default:", 1, 0},
		{stop, 1, 0},
		{clause + "\n\t\tb.n++\n\t\tfallthrough", entries, len(values)},
		{`case "step":` + "\n\t\tb.n++", 2, 0},
		{"default:\n\t\tb.n--", 1, 0},
	}
	if len(bodies) != len(want) {
		t.Fatalf("want %d bodies marked, got %+v", len(want), bodies)
	}
	for i, w := range want {
		m := bodies[i]
		if m.at.text(t) != w.text || len(m.steps) != w.steps || m.values != w.values || m.refuse != "" {
			t.Fatalf("body %d: want %+v, got %q with %+v", i, w, m.at.text(t), m)
		}
	}
	m := bodies[3]
	if m.tag.text(t) != "kind" {
		t.Fatalf("missing switch tag in %+v", m)
	}
	for i, value := range values {
		key := "kind == " + value
		if step := p.edges[m.steps[i]]; step.description != key || step.guard != conditions[key] {
			t.Errorf("case %d: want %q guarded by %q, got %+v", i, key, conditions[key], step)
		}
	}
}

func TestCaseBodiesAreMarked(t *testing.T) {
	file := filepath.Join(t.TempDir(), "m.go")
	values := []string{`"start"`, `"restart"`}
	checkCaseBodies(t, file, values, -1, false)
	checkCaseBodies(t, file, values, 1, false)
}

// A default can stand first and fall through into a case. That case is then
// entered two ways, by its value and from the default, and the mark on the
// default's body is what tells a recording which.
func TestDefaultThatFallsThroughIsMarked(t *testing.T) {
	p := projectMarked(t, Model{Function: "box.route", Sync: map[string]Primitive{}, Assigns: map[string][]string{"b.n--": {"Down"}}})
	var fallen, one *mark
	for _, m := range marksOf(p, instrument.Turn) {
		switch {
		case strings.HasPrefix(m.at.text(t), "default:"):
			fallen = &m
		case strings.HasPrefix(m.at.text(t), "case 1:"):
			one = &m
		}
	}
	if fallen == nil || one == nil || len(fallen.steps) != 1 || len(one.steps) != 2 {
		t.Fatalf("want the default marked with its one way in, and case 1 with two, got %+v and %+v", fallen, one)
	}
	// With the default's way in marked, no path of unmarked steps leads
	// from the switch through the default to case 1.
	if p.edges[one.steps[0]].from == p.edges[one.steps[1]].from {
		t.Errorf("want the two ways into case 1 to start in different places, got %+v", one)
	}
}

// The probe in a case's body reads the values a second time, to compare
// them with the switch's own. A value that is a call cannot be read twice,
// and a switch with a statement before its value has no place to keep it.
func TestCaseWhoseValuesCannotBeReadAgainIsRefused(t *testing.T) {
	p := projectMarked(t, Model{Function: "box.route", Sync: map[string]Primitive{}})
	var two *mark
	for _, m := range marksOf(p, instrument.Turn) {
		if strings.HasPrefix(m.at.text(t), "case 2, b.index():") {
			two = &m
		}
	}
	if two == nil || !strings.Contains(two.refuse, "the probe would have to read b.index() a second time") {
		t.Fatalf("want the case refused, naming the value that is a call, got %+v", two)
	}

	const source = `package m

type box struct{ n int }

const low, high = 1, 2

var limit = 3

func (b *box) weigh(n int) {
	switch scale := 2; n * scale {
	case low, high:
		b.n++
	}
	switch n {
	case low, high, limit:
		b.n++
	}
}
`
	p = projectMarked(t, Model{File: markSource(t, source), Function: "box.weigh", Sync: map[string]Primitive{}})
	several := marksOf(p, instrument.Turn)
	if len(several) != 2 {
		t.Fatalf("want the two cases marked, got %+v", several)
	}
	if !strings.Contains(several[0].refuse, "the switch has a statement before its value, scale := 2") {
		t.Errorf("want the switch with a statement of its own refused, got %q", several[0].refuse)
	}
	// Constants and a plain variable read the same twice.
	if several[1].refuse != "" || several[1].values != 3 {
		t.Errorf("want the case of two constants and a variable recorded, got %+v", several[1])
	}

	// In a followed function the walk spells *p as what the caller passed,
	// and the pointer's type stays on the name. The values are still of
	// the kind *p is.
	const pointed = `package m

type box struct{ n int }

func (b *box) run() { b.check(&b.n, 1, 2) }

func (b *box) check(p *int, low, high int) {
	switch *p {
	case low, high:
		b.n++
	}
}
`
	p = projectMarked(t, Model{File: markSource(t, pointed), Function: "box.run", Sync: map[string]Primitive{}, Follow: map[string]string{"b.check": "box.check"}})
	if turns := marksOf(p, instrument.Turn); len(turns) != 1 || turns[0].refuse != "" || turns[0].values != 2 {
		t.Errorf("want the case in the followed function recorded, got %+v", turns)
	}
	// The walk spells a value *p as the caller's name too. The file still
	// has *p, which the probe would read a second time, and reading through
	// a pointer is not nothing: the switch may have stopped before it.
	through := strings.Replace(pointed, "case low, high:", "case low, *p:", 1)
	p = projectMarked(t, Model{File: markSource(t, through), Function: "box.run", Sync: map[string]Primitive{}, Follow: map[string]string{"b.check": "box.check"}})
	if turns := marksOf(p, instrument.Turn); len(turns) != 1 || !strings.Contains(turns[0].refuse, "the probe would have to read *p a second time") {
		t.Errorf("want the value read through a pointer refused, as the file has it, got %+v", turns)
	}
}

// A recording sees the followed function entered after the call's probe,
// and not who entered it. A call that really runs a function with no
// probes, which then calls the followed one, would pass for a call of it.
// So the types must say the call runs the function the model follows.
func TestFollowTheTypesDoNotBackIsRefused(t *testing.T) {
	const source = `package m

type box struct {
	n  int
	fn func()
	it interface{ target() }
}

func (b *box) run() {
	b.wrapper()
	b.fn()
	b.it.target()
	b.target()
	b.near()
	b.same()
}

func (b *box) wrapper() {
	b.target()
	b.target()
}

func (b *box) target() { b.n++ }; func (b *box) near() { b.target(); b.target() }

type other = box

func (b *other) same() { b.n++ }
`
	file := markSource(t, source)
	for call, want := range map[string]string{
		// near is declared on the line of target, so the line alone
		// would not tell them apart.
		"b.near":      "the model follows the call b.near into box.target, and the types say the call runs (*m.box).near",
		"b.wrapper":   "the model follows the call b.wrapper into box.target, and the types say the call runs (*m.box).wrapper",
		"b.fn":        "the followed call b.fn calls a function held in b.fn",
		"b.it.target": "the followed call b.it.target goes through an interface",
		"b.target":    "",
		// A method can be declared on another name for its type.
		"b.same": "",
	} {
		follow := map[string]string{call: "box.target"}
		if call == "b.same" {
			follow[call] = "other.same"
		}
		p := projectMarked(t, Model{File: file, Function: "box.run", Sync: map[string]Primitive{}, Follow: follow})
		calls := marksOf(p, instrument.Call)
		if len(calls) != 1 {
			t.Fatalf("%s: want the one followed call, got %+v", call, calls)
		}
		if got := calls[0].refuse; want == "" && got != "" || want != "" && !strings.Contains(got, want) {
			t.Errorf("%s: want a refusal with %q, got %q", call, want, got)
		}
	}
}

// What TryLock returns depends on who holds the lock, and the run shows it.
// Where the model keeps the result, the mark names where, so the line of
// that step can state what the call really returned. Where the model keeps
// none, nothing could be stated, and the call cannot be recorded.
func TestTryCallNamesWhereItsResultIsKept(t *testing.T) {
	p := projectMarked(t, Model{Function: "box.tries"})
	var kept, refused []string
	for _, m := range marksOf(p, instrument.Sync) {
		if m.at.text(t) != "b.mu.TryLock()" {
			if m.result != "" || m.refuse != "" {
				t.Errorf("%s is no try: result %q, refuse %q", m.at.text(t), m.result, m.refuse)
			}
			continue
		}
		if m.refuse != "" {
			refused = append(refused, m.refuse)
			continue
		}
		kept = append(kept, m.result)
	}
	// The condition, the switch's value and the local each keep theirs.
	if len(kept) != 3 || slices.Contains(kept, "") {
		t.Errorf("want the three kept results named, got %q", kept)
	}
	// The call that is a statement and the one that is returned keep none.
	if len(refused) != 2 || !strings.Contains(refused[0], "b.mu.TryLock returned") || !strings.Contains(refused[0], "the model keeps the result of such a call only where") {
		t.Errorf("want the two unkept results refused, naming the call, got %q", refused)
	}
}

// A deferred Try call keeps no result either, whether the model holds the
// one deferred call in a flag or several in a stack.
func TestDeferredTryCallIsRefused(t *testing.T) {
	for _, function := range []string{"box.triesLast", "box.triesLater"} {
		p := projectMarked(t, Model{Function: function})
		var refused int
		for _, m := range marksOf(p, instrument.Sync) {
			if m.at.text(t) == "b.mu.TryLock()" && strings.Contains(m.refuse, "b.mu.TryLock returned") {
				refused++
			}
		}
		if refused != 1 {
			t.Errorf("%s: want the deferred try refused, got %+v", function, marksOf(p, instrument.Sync))
		}
	}
}

// Go runs the body of a range over a function inside that function, as the
// function it is handed to call. When the function has probes of its own,
// because another caller runs it, a recording takes the body for part of a
// call the model does not read, and leaves it out. So such a loop cannot be
// recorded, and every other kind of range can.
func TestRangeOverAFunctionIsRefused(t *testing.T) {
	p := projectMarked(t, Model{Function: "box.over", Sync: map[string]Primitive{}})
	turns := marksOf(p, instrument.Turn)
	if len(turns) != 7 {
		t.Fatalf("want the seven loops marked, got %+v", turns)
	}
	if !strings.Contains(turns[0].refuse, "range b.each ranges over a function") {
		t.Errorf("want the range over b.each refused, naming it, got %q", turns[0].refuse)
	}
	for i, turn := range turns[1:] {
		if turn.refuse != "" {
			t.Errorf("loop %d ranges over no function and is refused: %s", i+2, turn.refuse)
		}
	}
}

// When the types do not say what a loop ranges over, it may be a function.
func TestRangeOverSomethingOfNoKnownTypeIsRefused(t *testing.T) {
	const source = `package m

import "example.invalid/missing"

type box struct{ n int }

// things has a name of this package and a kind the types cannot give.
type things missing.Things

func (b *box) over(named things) {
	for range missing.Things() {
		b.n++
	}
	for range named {
		b.n++
	}
}
`
	p := projectMarked(t, Model{File: markSource(t, source), Function: "box.over", Sync: map[string]Primitive{}})
	turns := marksOf(p, instrument.Turn)
	if len(turns) != 2 || !strings.Contains(turns[0].refuse, "the types do not say what range missing.Things() ranges over") {
		t.Fatalf("want the loop refused for its unknown type, got %+v", turns)
	}
	// A named type hides nothing: what it is a name for is unknown too.
	if !strings.Contains(turns[1].refuse, "range named") {
		t.Errorf("want the loop over a named type of unknown kind refused, got %q", turns[1].refuse)
	}
}

// A function made by sync.OnceFunc was given its function where the
// variable was made. No probe is there, so its call cannot be recorded.
func TestCallOfAFunctionMadeByOnceFuncIsRefused(t *testing.T) {
	p := projectMarked(t, Model{Function: "box.loaded", Sync: map[string]Primitive{"load": {Kind: Once}, "b.mu": {Kind: Mutex}}})
	refused := 0
	multi := map[string]bool{}
	for _, m := range marksOf(p, instrument.Sync) {
		multi[m.at.text(t)] = m.multi
		if m.refuse != "" {
			refused++
			if m.at.text(t) != "load()" || !strings.Contains(m.refuse, "sync.OnceFunc") {
				t.Errorf("want the call of load refused, got %q: %s", m.at.text(t), m.refuse)
			}
		}
	}
	if refused != 1 || len(marksOf(p, instrument.Ran)) != 0 {
		t.Errorf("want only the call of load refused, and no function marked, got %d refusals", refused)
	}
	// load has two results, TryLock one, and Unlock none.
	if want := map[string]bool{"load()": true, "b.mu.TryLock()": false, "b.mu.Unlock()": true}; !maps.Equal(multi, want) {
		t.Errorf("want %v, got %v", want, multi)
	}
}

// With two deferred calls each runs in a step of its own at the return.
func TestDeferredCallsAreMarkedWhereTheyRun(t *testing.T) {
	p := projectMarked(t, Model{Function: "box.stacked", Calls: map[string][]string{"b.done": {"Done"}}})
	runs := marksOf(p, instrument.Run)
	if len(runs) != 1 || runs[0].at.text(t) != "b.done()" || !runs[0].deferred || len(runs[0].steps) != 1 {
		t.Fatalf("want one mark at the deferred b.done(), got %+v", runs)
	}
	if step := p.edges[runs[0].steps[0]]; step.effect != "Done" || step.from != step.to {
		t.Errorf("want the step that runs Done at the return, got %+v", step)
	}
	var unlock *mark
	for _, m := range marksOf(p, instrument.Sync) {
		if m.deferred {
			unlock = &m
		}
	}
	if unlock == nil || unlock.optional || len(unlock.steps) != 1 || unlock.starts[0] != p.edges[unlock.steps[0]].from {
		t.Fatalf("want a mark at the deferred Unlock that names its own step, got %+v", unlock)
	}
}

// Calls of the same method must have distinct frames. The probe at
// each lock and unlock must identify which invocation ran it.
func checkCallFrames(t testing.TB, p program, method string, n int) {
	t.Helper()
	calls := marksOf(p, instrument.Call)
	if len(calls) != n {
		t.Fatalf("want %d calls, got %+v", n, calls)
	}
	inside := map[int]int{}
	for _, m := range marksOf(p, instrument.Sync) {
		// The binding follows the caller's spelling but a probe must
		// still cover the receiver in the original method.
		if got := m.at.text(t); got != "b.mu.Lock()" && got != "b.mu.Unlock()" {
			t.Fatalf("sync probe in %s covers %q", method, got)
		}
		inside[m.frame]++
	}
	for _, call := range calls {
		if call.frame != 1 || call.callee == 1 || inside[call.callee] != 2 || call.at.text(t) != method+"()" || !strings.HasPrefix(call.body.text(t), "{\n\tb.mu.Lock()") || call.refuse != "" {
			t.Fatalf("want a distinct frame with lock and unlock, got %+v with marks %v", call, inside)
		}
		delete(inside, call.callee)
		if len(call.steps) != 1 || p.edges[call.steps[0]].description != "call "+method || !slices.ContainsFunc(p.edges, func(e edge) bool {
			return e.description == "return" && e.to == call.done
		}) {
			t.Errorf("missing entry or return for %+v", call)
		}
	}
	if len(inside) != 0 {
		t.Errorf("sync probes outside the called frames: %v", inside)
	}
}

func TestEveryLoopHasATurn(t *testing.T) {
	p := projectMarked(t, Model{Function: "box.loops", Sync: map[string]Primitive{}})
	turns := marksOf(p, instrument.Turn)
	if len(turns) != 2 {
		t.Fatalf("want a turn for the range and one for the for, got %+v", p.probes.marks)
	}
	for i, want := range []string{"{\n\t\tb.n++\n\t}", "{\n\t\tif b.ok {\n\t\t\treturn\n\t\t}\n\t}"} {
		if got := turns[i].at.text(t); got != want {
			t.Errorf("turn %d is at %q, want the loop's body %q", i, got, want)
		}
		if len(turns[i].steps) == 0 {
			t.Errorf("turn %d names no step", i)
		}
	}

	// A loop with its turn taken away must break the invariant.
	p.probes.marks = marksOf(p, instrument.Cond)
	if _, ok := p.unmarkedCycle(); !ok {
		t.Error("a loop with no marked step was not reported")
	}
}

// Another call between a followed call's probe and its entry could enter the
// followed function first, so the run could not tell the two entries apart.
func TestFollowedCallBehindAnotherCallIsRefused(t *testing.T) {
	for follow, refused := range map[string]bool{"b.value": false, "b.use": true} {
		p := projectMarked(t, Model{Function: "box.nested", Sync: map[string]Primitive{}, Follow: map[string]string{follow: "box." + strings.TrimPrefix(follow, "b.")}})
		calls := marksOf(p, instrument.Call)
		if len(calls) != 1 {
			t.Fatalf("%s: want one followed call, got %+v", follow, calls)
		}
		if got := calls[0].refuse; (got != "") != refused || refused && !strings.Contains(got, "b.index()") {
			t.Errorf("%s: refuse is %q, want refused %t naming b.index()", follow, got, refused)
		}
	}
}

// Inside a followed function the walk spells a parameter as the caller
// passed it, by renaming it in the syntax tree. A mark must still name the
// bytes the file has.
func TestMarkInARenamedFunctionKeepsTheFilesText(t *testing.T) {
	p := projectMarked(t, Model{Function: "box.outer", Sync: map[string]Primitive{}, Follow: map[string]string{"b.check": "box.check"}})
	conds := marksOf(p, instrument.Cond)
	if len(conds) != 2 {
		t.Fatalf("want the two conditions of check, got %+v", conds)
	}
	for i, want := range []string{"enabled", "*flag"} {
		if got := conds[i].at.text(t); got != want {
			t.Errorf("condition %d is at %q, want %q", i, got, want)
		}
	}
	// The renaming did happen: the steps are described in the caller's words.
	if step := p.edges[conds[0].steps[0]]; step.description != "on" {
		t.Errorf("want the first condition spelled as the caller passed it, got %q", step.description)
	}
}

// A deferred function literal runs at the return, in steps of its own that
// lead back to where the deferred calls are run.
func TestDeferredFunctionLiteralIsMarkedWhereItRuns(t *testing.T) {
	p := projectMarked(t, Model{Function: "box.sealed"})
	runs := marksOf(p, instrument.Run)
	if len(runs) != 1 || !runs[0].deferred || !strings.HasPrefix(runs[0].at.text(t), "func() {") || len(runs[0].steps) != 1 {
		t.Fatalf("want one mark at the deferred literal, got %+v", runs)
	}
	if step := p.edges[runs[0].steps[0]]; !strings.HasPrefix(step.description, "run deferred") {
		t.Errorf("want the step that enters the literal at the return, got %+v", step)
	}
}

// A conversion and a call of a built-in enter nothing, and Go read a
// deferred call's arguments at its defer statement. None of them can come
// between a probe and the entry it announces.
func TestFollowedCallBehindAHarmlessCallIsAccepted(t *testing.T) {
	p := projectMarked(t, Model{Function: "box.harmless", Sync: map[string]Primitive{}, Follow: map[string]string{"b.use": "box.use"}})
	calls := marksOf(p, instrument.Call)
	if len(calls) != 3 {
		t.Fatalf("want the three followed calls, got %+v", calls)
	}
	for _, call := range calls {
		if call.refuse != "" {
			t.Errorf("%s is refused: %s", call.at.text(t), call.refuse)
		}
	}
}
