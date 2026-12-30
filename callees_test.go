package modelcheck_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.kenn.io/go2tla"
)

// fetchModel checks a resolver function with its helpers followed. The helpers
// name the issuer s, state and target; the bindings name it st, as the
// function the callers run does.
func fetchModel(function string) modelcheck.Model {
	return modelcheck.Model{
		File: "testdata/callees/resolver.go", Function: function,
		Actors: []string{"First", "Second"},
		Follow: map[string]string{
			"st.lookup": "issuer.lookup", // a method on another type, in another file
			"r.reserve": "resolver.reserve",
			"r.publish": "resolver.publish",
		},
		Calls: map[string][]string{
			"st.mu.Lock": {"Acquire"}, "st.mu.Unlock": {"Release"},
			"fetch": {"StartFetch", "EndFetch"},
		},
		Assigns: map[string][]string{
			// get assigns ok too, after lookup has unlocked. Only the read
			// under the lock is the caller's view of the cache.
			"issuer.lookup: ok":             {"See"},
			"st.keys":                       {"Store"},
			"resolver.reserve: st.fetching": {"Reserve"},
			"resolver.publish: st.fetching": {"Finish"},
		},
		Conditions: map[string]string{
			"key, ok := st.lookup(kid); ok": `self \in saw`,
			"st.fetching":                   "fetching",
			"r.reserve(st)":                 `self \in owners`,
		},
	}
}

// The lock that keeps two callers from fetching at once is taken inside
// reserve. Following the call puts it in the model.
func TestFollowedCallsRunTheHelpersLocks(t *testing.T) {
	const contract = "testdata/callees/Fetch.tla"
	model := fetchModel("resolver.get")
	modelcheck.Verify(t, model, contract)

	// Control: without the lock both callers pass reserve's check before
	// either sets the flag, so the pass above depends on the helper's lock.
	delete(model.Calls, "st.mu.Lock")
	delete(model.Calls, "st.mu.Unlock")
	failure := modelcheck.ExpectViolation(t, model, contract, "AtMostOneFetch")
	steps := strings.Join(failure.Steps, "\n")
	for _, want := range []string{
		// A step inside a helper names the helper's line, and spells the
		// issuer as the caller does.
		"First  testdata/callees/helpers.go:15:5  st.fetching",
		"Second  testdata/callees/helpers.go:18:2  st.fetching = ... / Reserve",
		"testdata/callees/resolver.go:24:5  call r.reserve",
		"testdata/callees/resolver.go:27:2  fetch / StartFetch",
	} {
		if !strings.Contains(steps, want) {
			t.Errorf("counterexample has no step %q:\n%v", want, failure)
		}
	}
}

// A call that is not followed keeps its meaning: it changes nothing. With
// reserve not followed, nothing in the model sets or reads the flag under a
// lock, so the bindings inside it match no code.
func TestCallThatIsNotFollowedChangesNothing(t *testing.T) {
	model := fetchModel("resolver.get")
	delete(model.Follow, "r.reserve")
	rejectedBy(t, model, "Fetch", `modeled assignment to "resolver.reserve: st.fetching" not found`)
	delete(model.Assigns, "resolver.reserve: st.fetching")
	generated := mustGenerate(t, model, "Fetch")
	if strings.Contains(generated, "Reserve(self)") || strings.Contains(generated, "call r.reserve") {
		t.Fatalf("a call that is not followed ran its function:\n%s", generated)
	}
}

// publish is followed where get calls it and where refresh defers it. Deferred,
// it runs when refresh returns: after the fetch, not at the defer statement.
func TestDeferredFollowedCallRunsAtTheReturn(t *testing.T) {
	const contract = "testdata/callees/Fetch.tla"
	refresh := fetchModel("resolver.refresh")
	delete(refresh.Follow, "st.lookup") // refresh does not look the key up
	delete(refresh.Assigns, "issuer.lookup: ok")
	modelcheck.Verify(t, refresh, contract)

	// The deferred publish does run, and only once refresh has fetched.
	dir := t.TempDir()
	modelcheck.WriteTestFile(t, filepath.Join(dir, "Fetch.cfg"), "INIT GoInit\nNEXT GoNext\nINVARIANT StaysReserved\n", 0o600)
	module, err := os.ReadFile(contract)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "Fetch.tla"), module, 0o600); err != nil {
		t.Fatal(err)
	}
	refresh.Actors = []string{"First"}
	published := modelcheck.ExpectViolation(t, refresh, filepath.Join(dir, "Fetch.tla"), "StaysReserved")
	steps := strings.Join(published.Steps, "\n")
	fetched, ran := strings.Index(steps, "resolver.go:39:2  fetch / EndFetch"), strings.Index(steps, "resolver.go:38:2  run deferred r.publish")
	if fetched < 0 || ran < fetched || !strings.HasSuffix(steps, "helpers.go:28:3  st.fetching = ... / Finish  [fetching: TRUE -> FALSE]") {
		t.Errorf("want the fetch, then the deferred publish, then its write as the last step:\n%v", published)
	}

	// Control: publishing before the fetch lets the second caller reserve
	// while the first still fetches.
	failure := modelcheck.ExpectViolation(t, fetchModel("resolver.getEagerly"), contract, "AtMostOneFetch")
	wantLastStep(t, failure, "the second fetch", "resolver.go:48:2  fetch / StartFetch")
}

// An argument that is a constant reaches the function it is passed to: publish
// tests done, and both callers pass true.
func TestFollowedFunctionReadsItsArgumentsAsTheCallerWroteThem(t *testing.T) {
	generated := mustGenerate(t, fetchModel("resolver.get"), "Fetch")
	if !strings.Contains(generated, "helpers.go:27:5 true\n") || !strings.Contains(generated, "  /\\ (TRUE)\n") {
		t.Errorf("publish does not branch on the true it was passed:\n%s", generated)
	}
	if strings.Contains(generated, "target.") || strings.Contains(generated, "state.") {
		t.Errorf("a helper still spells the issuer by its own parameter name:\n%s", generated)
	}
}

func TestFollowNamesAFunctionInThePackage(t *testing.T) {
	for name, test := range map[string]struct {
		follow map[string]string
		want   string
	}{
		"missing":         {map[string]string{"r.reserve": "resolver.reserved"}, `resolver.go:24:5: follow r.reserve: no function "resolver.reserved" in testdata/callees`},
		"unused":          {map[string]string{"res.reserve": "resolver.reserve"}, `followed call "res.reserve" not found in any selected function; the code calls r.reserve`},
		"other file":      {map[string]string{"r.reserve": "testdata/callees/helpers.go:resolver.reserve"}, ""},
		"by name":         {map[string]string{"r.reserve": "reserve"}, ""},
		"pointer":         {map[string]string{"r.reserve": "(*resolver).reserve"}, ""},
		"wrong file":      {map[string]string{"r.reserve": "testdata/callees/resolver.go:resolver.reserve"}, `follow r.reserve: testdata/callees/resolver.go: no function "resolver.reserve"`},
		"other directory": {map[string]string{"fetch": "testdata/teardown/teardown.go:launch"}, ""},
	} {
		model := modelcheck.Model{File: "testdata/callees/resolver.go", Function: "resolver.get", Actors: []string{"First"}, Follow: test.follow}
		_, err := modelcheck.Generate(model, "Fetch")
		if test.want == "" && err != nil || test.want != "" && (err == nil || !strings.Contains(err.Error(), test.want)) {
			t.Errorf("%s: want %q, got %v", name, test.want, err)
		}
	}

	// Two types in the package have a method named bump once this file is
	// beside the fixtures, so the name alone does not say which one runs.
	dir := t.TempDir()
	for _, name := range []string{"literals.go", "twice.go"} {
		data, err := os.ReadFile(filepath.Join("testdata/callees", name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	const other = "package callees\n\ntype gauge struct{}\n\nfunc (g *gauge) bump() {}\n"
	model := modelcheck.Model{File: filepath.Join(dir, "twice.go"), Function: "counter.bumpTwice", Actors: []string{"First"}, Follow: map[string]string{"c.bump": "bump"}}
	// A test file beside the caller is not searched.
	modelcheck.WriteTestFile(t, filepath.Join(dir, "gauge_test.go"), other, 0o600)
	mustGenerate(t, model, "Count")
	modelcheck.WriteTestFile(t, filepath.Join(dir, "gauge.go"), other, 0o600)
	rejectedBy(t, model, "Count", `function "bump" is ambiguous`, `gauge.go:gauge.bump"`, `twice.go:counter.bump"`)
	model.Follow["c.bump"] = "counter.bump"
	mustGenerate(t, model, "Count")
}

// A followed function must be one the generator can model. The error names
// the call and every construct in the way.
func TestFollowedFunctionMustBeSupported(t *testing.T) {
	const code = "package worker\n\nfunc run(done chan bool) {\n\twait(done)\n}\n\nfunc wait(done chan bool) {\n\tgoto end\nend:\n}\n"
	source := writeSource(t, "worker.go", code)
	model := modelcheck.Model{File: source, Function: "run", Actors: []string{"Worker"}, Follow: map[string]string{"wait": "wait"}}
	rejectedBy(t, model, "Jobs", "worker.go:4:2: follow wait: ", "worker.go:8:2: goto is not supported")
}

// A followed call needs one place in the order of steps, as a bound call does.
func TestFollowedCallMustHaveOnePlaceInTheOrderOfSteps(t *testing.T) {
	const code = "package nested\n\nfunc run() {\n\tuse(pick(), 1)\n}\n\nfunc pick() int { return 1 }\n"
	source := writeSource(t, "nested.go", code)
	model := modelcheck.Model{File: source, Function: "run", Actors: []string{"First"}, Follow: map[string]string{"pick": "pick"}}
	rejectedBy(t, model, "Nested", "nested.go:4:2: followed call pick must be a whole statement")
}

// What a call passes decides how the function it runs is spelled. Each call
// in run is followed, and each helper has one bound line. The action a line
// is bound to says which spelling the line was given.
func TestFollowedFunctionSpellsWhatItIsPassed(t *testing.T) {
	const code = `package pass

func (c *counter) run(other *counter) {
	lock(&c.mu)
	unlock(c)
	counter.unlock(other)
	unlock(newCounter())
	drop(nil)
	swap(c)
	fill(c.items)
	n := c.size()
	show(n)
	v := c.value
	edit(v)
	c.all(other, c)
	c.onClose()
	job := fetchJob{c: other}
	start(c, job)
out:
	for {
		skip(c)
		break out
	}
}

func lock(mu *sync.Mutex) { take(mu) }

func take(m *sync.Mutex) { m.Lock() }

func (held *counter) unlock() { held.mu.Unlock() }

func unlock(held *counter) { held.mu.Unlock() }

func drop(gone *counter) { gone.mu.Unlock() }

func swap(old *counter) {
	old = newCounter()
	old.mu.Lock()
}

func fill(items map[string]int) { items["a"] = 1 }

func show(count int) {
	if count > 0 {
		hit()
	}
}

func edit(w value) { w.x = 1 }

func (q *counter) all(first *counter, rest ...*counter) {
	first.mu.Lock()
	rest[0].mu.Lock()
}

func (conn *connection) close() { conn.mu.Lock() }

func start(state *counter, job fetchJob) {
	next := fetchJob{state: state}
	state.mu.Lock()
	next.run()
}

func skip(out *counter) {
out:
	for {
		out.mu.Lock()
		break out
	}
}
`
	source := writeSource(t, "pass.go", code)
	model := modelcheck.Model{
		File: source, Function: "counter.run", Actors: []string{"First"},
		Follow: map[string]string{
			"lock": "lock", "take": "take", "unlock": "unlock", "drop": "drop", "counter.unlock": "counter.unlock", "swap": "swap",
			"fill": "fill", "show": "show", "edit": "edit", "c.all": "counter.all", "c.onClose": "connection.close",
			"start": "start", "skip": "skip",
		},
		Calls: map[string][]string{
			"c.mu.Unlock": {"UnlockC"}, "other.mu.Unlock": {"UnlockOther"}, "gone.mu.Unlock": {"UnlockNil"},
			"old.mu.Lock": {"LockAssigned"}, "other.mu.Lock": {"LockFirst"}, "rest[0].mu.Lock": {"LockRest"},
			"conn.mu.Lock": {"LockConn"},
			// c.mu.Lock is reached four ways, each through names of the helper.
			"take: c.mu.Lock": {"LockThroughTwo"}, "start: c.mu.Lock": {"LockState"}, "skip: c.mu.Lock": {"LockPastLabel"},
		},
		Assigns:    map[string][]string{`c.items["a"]`: {"FillMap"}, "w.x": {"EditCopy"}},
		Conditions: map[string]string{"n > 0": "ownCopyRead"},
	}
	generated := mustGenerate(t, model, "Pass")
	for want, why := range map[string]string{
		"c.mu.Lock / LockThroughTwo":    "&c.mu is passed for mu, and mu is passed on for m",
		"c.mu.Unlock / UnlockC":         "c is passed for held",
		"other.mu.Unlock / UnlockOther": "in counter.unlock(other) the first argument is the receiver",
		"gone.mu.Unlock / UnlockNil":    "nil has no name in the caller",
		"old.mu.Lock / LockAssigned":    "swap assigns to old, so old is no longer what was passed",
		`c.items["a"] = ... / FillMap`:  "a map reaches what the caller passed",
		"(ownCopyRead)":                 "a copy of the caller's own n, only read, is n",
		"w.x = ... / EditCopy":          "a copy the function writes to is not the caller's v",
		"other.mu.Lock / LockFirst":     "the first parameter of a variadic method is the first argument",
		"rest[0].mu.Lock / LockRest":    "a variadic parameter holds several arguments",
		"conn.mu.Lock / LockConn":       "c.onClose is a field that holds a method, not a call on c",
		"c.mu.Lock / LockState":         "state is spelled c where it is a variable",
		"c.mu.Lock / LockPastLabel":     "a label named like the parameter is not the parameter",
	} {
		if !strings.Contains(generated, want) {
			t.Errorf("no step %q: %s", want, why)
		}
	}
	// unlock runs twice: once on c, where its line is spelled c.mu.Unlock,
	// and once on a new counter, which has no name in the caller, so the
	// line keeps the name held. held.mu.Unlock binds that run alone.
	model.Calls["held.mu.Unlock"] = []string{"UnlockNew"}
	generated, err := modelcheck.Generate(model, "Pass")
	if err != nil || strings.Count(generated, "held.mu.Unlock / UnlockNew") != 1 || strings.Count(generated, "c.mu.Unlock / UnlockC") != 1 {
		t.Errorf("want one unlock bound as c's and one as the new counter's, got %v:\n%s", err, generated)
	}
	delete(model.Calls, "held.mu.Unlock")
	// The field key of a struct literal keeps its name beside the variable.
	outlines := mustInspectModel(t, model)
	var listed []string
	for _, o := range outlines {
		for _, a := range o.Assigns {
			if o.Function == "start" {
				listed = append(listed, a.Key)
			}
		}
	}
	if got := strings.Join(listed, ", "); got != "next" {
		t.Errorf("start assigns %s, want next", got)
	}
	if strings.Contains(generated, "fetchJob{c: c}") {
		t.Errorf("a field key was spelled as the caller's variable:\n%s", generated)
	}
}

// A key limited to one function is preferred there to the plain key.
func TestKeyLimitedToAFunctionIsPreferredThere(t *testing.T) {
	model := fetchModel("resolver.get")
	model.Assigns["st.fetching"] = []string{"Finish"}
	delete(model.Assigns, "resolver.publish: st.fetching")
	generated := mustGenerate(t, model, "Fetch")
	if !strings.Contains(generated, "helpers.go:18:2 st.fetching = ... / Reserve") || !strings.Contains(generated, "helpers.go:28:3 st.fetching = ... / Finish") {
		t.Errorf("want Reserve in reserve and the plain key's Finish in publish:\n%s", generated)
	}
}

// A call is followed or bound, not both.
func TestFollowedCallCannotAlsoBeBound(t *testing.T) {
	model := fetchModel("resolver.get")
	model.Calls["r.reserve"] = []string{"Reserve"}
	rejectedBy(t, model, "Fetch", "resolver.go:24:5: call r.reserve is both bound in Calls and followed")
}

const countingContract = `EXTENDS Naturals
VARIABLES lock, n, read, done, heldAtNotify, closed, closedUnlocked
vars == <<lock, n, read, done, heldAtNotify, closed, closedUnlocked>>
Init == /\ lock = "" /\ n = 0 /\ done = {} /\ heldAtNotify = FALSE
        /\ closed = FALSE /\ closedUnlocked = FALSE
        /\ read = [caller \in {"First", "Second"} |-> 0]
Acquire(self) == lock = "" /\ lock' = self /\ UNCHANGED <<n, read, done, heldAtNotify, closed, closedUnlocked>>
Release(self) == lock = self /\ lock' = "" /\ UNCHANGED <<n, read, done, heldAtNotify, closed, closedUnlocked>>
\* c.n++ reads the count and then writes it.
Read(self) == read' = [read EXCEPT ![self] = n] /\ UNCHANGED <<lock, n, done, heldAtNotify, closed, closedUnlocked>>
Write(self) == n' = (IF read[self] < 3 THEN read[self] + 1 ELSE 3) /\ UNCHANGED <<lock, read, done, heldAtNotify, closed, closedUnlocked>>
Notify(self) == /\ done' = done \cup {self} /\ heldAtNotify' = (heldAtNotify \/ lock = self)
                /\ UNCHANGED <<lock, n, read, closed, closedUnlocked>>
Close(self) == /\ closed' = TRUE /\ closedUnlocked' = (closedUnlocked \/ lock # self)
               /\ UNCHANGED <<lock, n, read, done, heldAtNotify>>
EveryAddCounts == done = {"First", "Second"} => n = 2
NotifiesAfterUnlocking == ~heldAtNotify
ClosesUnderTheLock == ~closedUnlocked
NeverCloses == ~closed
CountsAtMostOnce == n <= 1
CountsAtMostTwice == n <= 2
`

func countModel(function string) modelcheck.Model {
	return modelcheck.Model{
		File: "testdata/callees/literals.go", Function: function, Actors: []string{"First", "Second"},
		Calls: map[string][]string{
			"c.mu.Lock": {"Acquire"}, "c.mu.Unlock": {"Release"}, "c.notify": {"Notify"},
		},
		Assigns: map[string][]string{"c.n": {"Read", "Write"}},
	}
}

// A function literal called in place is part of the function: its steps run
// where the call is, and its deferred unlock runs when the literal returns.
func TestFunctionLiteralCalledInPlaceRunsWhereItIsCalled(t *testing.T) {
	model := countModel("counter.add")
	modelcheck.Verify(t, model, contract(t, "Counting", countingContract, "EveryAddCounts", "NotifiesAfterUnlocking"))

	// Control: without the lock in the literal one caller's count is lost.
	delete(model.Calls, "c.mu.Lock")
	delete(model.Calls, "c.mu.Unlock")
	failure := modelcheck.ExpectViolation(t, model, contract(t, "Counting", countingContract, "EveryAddCounts"), "EveryAddCounts")
	if steps := strings.Join(failure.Steps, "\n"); !strings.Contains(steps, "literals.go:17:3  c.n = ... / Write") {
		t.Errorf("want the write inside the literal named by its line:\n%v", failure)
	}
}

// A deferred function literal runs at every return of the function, a step
// at a time: here it closes the counter and then unlocks.
func TestDeferredFunctionLiteralRunsAtEveryReturn(t *testing.T) {
	model := countModel("counter.drain")
	model.Assigns = map[string][]string{"c.closed": {"Close"}}
	delete(model.Calls, "c.notify")
	modelcheck.Verify(t, model, contract(t, "Counting", countingContract, "ClosesUnderTheLock"))

	// Control: the literal does run, on the early return as well.
	model.Actors = []string{"First"}
	for condition, line := range map[string]string{"TRUE": "literals.go:31:3", "FALSE": "literals.go:34:1"} {
		model.Conditions = map[string]string{"c.n == 0": condition}
		failure := modelcheck.ExpectViolation(t, model, contract(t, "Counting", countingContract, "NeverCloses"), "NeverCloses")
		steps := strings.Join(failure.Steps, "\n")
		if !strings.Contains(steps, line+"  return\n") || !strings.HasSuffix(steps, "literals.go:27:3  c.closed = ... / Close  [closed: FALSE -> TRUE]") {
			t.Errorf("c.n == 0 is %s: want the return at %s and then the close in the deferred literal:\n%v", condition, line, failure)
		}
	}
}

// A deferred function literal and a deferred call share the stack: the
// literal runs first and the unlock registered before it still runs. A second
// caller that could never take the lock would be a deadlock.
func TestDeferredLiteralLeavesTheOtherDeferredCallsToRun(t *testing.T) {
	model := countModel("counter.seal")
	model.Assigns = map[string][]string{"c.closed": {"Close"}}
	delete(model.Calls, "c.notify")
	modelcheck.Verify(t, model, contract(t, "Counting", countingContract, "ClosesUnderTheLock"))

	model.Actors = []string{"First"}
	failure := modelcheck.ExpectViolation(t, model, contract(t, "Counting", countingContract, "NeverCloses"), "NeverCloses")
	generated := mustGenerate(t, model, "Counting")
	closed, unlocked := strings.Index(generated, "literals.go:53:3 c.closed = ... / Close"), strings.Index(generated, "literals.go:51:2 deferred c.mu.Unlock / Release")
	if closed < 0 || unlocked < 0 || !strings.HasSuffix(strings.Join(failure.Steps, "\n"), "Close  [closed: FALSE -> TRUE]") {
		t.Errorf("want the literal's write and the deferred unlock both as steps:\n%s", generated)
	}
}

// Inspect, without a model, lists the keys of a called function literal as
// the generator spells them: its parameters as the call passes them, and a
// condition with the statement before it.
func TestInspectListsTheKeysOfACalledFunctionLiteral(t *testing.T) {
	for function, want := range map[string]string{
		"counter.reset": "calls: c.mu.Lock c.mu.Unlock; assigns: c.n; conditions:",
		"counter.check": "calls: c.notify; assigns: n; conditions: n := c.n; n > 0",
		"counter.read":  "calls:; assigns: v; conditions:",
	} {
		o := mustInspect(t, "testdata/callees/literals.go", function)
		var calls, assigns, conditions []string
		for _, c := range o.Calls {
			calls = append(calls, c.Key)
		}
		for _, a := range o.Assigns {
			assigns = append(assigns, a.Key)
		}
		for _, c := range o.Conditions {
			conditions = append(conditions, c.Key)
		}
		got := strings.TrimSpace("calls: " + strings.Join(calls, " ") + "; assigns: " + strings.Join(assigns, " ") + "; conditions: " + strings.Join(conditions, " "))
		if got != strings.Replace(want, "calls:;", "calls: ;", 1) && got != want {
			t.Errorf("%s:\n got %s\nwant %s", function, got, want)
		}
	}
	// A key for a whole statement is spelled as the generator spells it, so
	// binding the one Inspect lists runs its action.
	o := mustInspect(t, "testdata/callees/literals.go", "counter.read")
	if len(o.Assigns) != 1 || len(o.Assigns[0].Statements) != 1 || strings.Contains(o.Assigns[0].Statements[0], "target.n") {
		t.Fatalf("want one statement key that reads the counter as c, got %+v", o.Assigns)
	}
	model := modelcheck.Model{
		File: "testdata/callees/literals.go", Function: "counter.read", Actors: []string{"First"},
		Assigns: map[string][]string{o.Assigns[0].Statements[0]: {"Read"}},
	}
	if generated, err := modelcheck.Generate(model, "Counting"); err != nil || !strings.Contains(generated, "Read(self)") {
		t.Errorf("binding the listed statement key ran nothing, or: %v", err)
	}
}

// A function in a test file can be followed from that file.
func TestFollowFindsAFunctionInTheCallersOwnTestFile(t *testing.T) {
	source := writeSource(t, "flow_test.go", "package flow\n\nfunc run() {\n\thelp()\n}\n\nfunc help() {\n\tstep()\n}\n")
	model := modelcheck.Model{File: source, Function: "run", Actors: []string{"First"}, Follow: map[string]string{"help": "help"}, Calls: map[string][]string{"step": {"Step"}}}
	generated, err := modelcheck.Generate(model, "Flow")
	if err != nil || !strings.Contains(generated, "flow_test.go:8:2 step / Step") {
		t.Fatalf("want help followed inside the test file, got %v:\n%s", err, generated)
	}
}

// A parameter of a function literal is spelled as the call passes it, so the
// bindings for c.mu and c.n apply inside reset, which calls the counter target.
func TestFunctionLiteralParameterIsSpelledAsTheArgument(t *testing.T) {
	model := countModel("counter.reset")
	delete(model.Calls, "c.notify")
	generated := mustGenerate(t, model, "Counting")
	for _, want := range []string{"c.mu.Lock / Acquire", "c.n = ... / Write", "c.mu.Unlock / Release"} {
		if !strings.Contains(generated, want) {
			t.Errorf("the literal has no step %q:\n%s", want, generated)
		}
	}
}

// A function reached from two call sites runs once for each, and returns to
// the site that called it.
func TestFunctionFollowedFromTwoCallSitesRunsAtEach(t *testing.T) {
	model := countModel("counter.bumpTwice")
	model.File, model.Actors = "testdata/callees/twice.go", []string{"First"}
	model.Follow = map[string]string{"c.bump": "counter.bump"}
	delete(model.Calls, "c.notify")
	modelcheck.Verify(t, model, contract(t, "Counting", countingContract, "CountsAtMostTwice"))

	failure := modelcheck.ExpectViolation(t, model, contract(t, "Counting", countingContract, "CountsAtMostOnce"), "CountsAtMostOnce")
	steps := strings.Join(failure.Steps, "\n")
	if writes := strings.Count(steps, "twice.go:6:2  c.n = ... / Write"); writes != 2 {
		t.Errorf("want the count written twice at bump's line, got %d:\n%v", writes, failure)
	}
	first, second := strings.Index(steps, "twice.go:12:2  call c.bump"), strings.Index(steps, "twice.go:16:2  call c.bump")
	if first < 0 || second < first {
		t.Errorf("want bump called from line 12 and then line 16:\n%v", failure)
	}
}

// A function cannot be followed into itself. A Follow key limited to the
// first caller follows one run of it, and the call it makes to itself keeps
// the meaning of a call that is not followed.
func TestFunctionIsNotFollowedIntoItself(t *testing.T) {
	model := countModel("start")
	model.File, model.Actors = "testdata/callees/twice.go", []string{"First"}
	model.Follow = map[string]string{"c.retry": "counter.retry", "c.bump": "counter.bump"}
	delete(model.Calls, "c.notify")
	rejectedBy(t, model, "Counting", "twice.go:23:3: follow c.retry: counter.retry is already running")

	model.Follow = map[string]string{"start: c.retry": "counter.retry", "c.bump": "counter.bump"}
	modelcheck.Verify(t, model, contract(t, "Counting", countingContract, "CountsAtMostOnce"))

	// Two functions that call each other end the same way.
	source := writeSource(t, "turns.go", "package turns\n\nfunc ping() {\n\tpong()\n}\n\nfunc pong() {\n\tping()\n}\n")
	turns := modelcheck.Model{File: source, Function: "ping", Actors: []string{"First"}, Follow: map[string]string{"ping": "ping", "pong": "pong"}}
	rejectedBy(t, turns, "Turns", "turns.go:8:2: follow ping: ping is already running")

	// A function is not offered to follow from inside itself.
	outline := mustInspect(t, "testdata/callees/twice.go", "counter.retry")
	for _, c := range outline.Calls {
		if want := map[string]string{"c.bump": "counter.bump", "c.retry": ""}[c.Key]; strings.Join(c.Follow, ",") != want {
			t.Errorf("Inspect offers %v to follow %s from retry, want %q", c.Follow, c.Key, want)
		}
	}

	// A Calls key limited to retry wins there over the plain Follow key, so
	// the call is followed from start and bound inside retry.
	limited := countModel("start")
	limited.File, limited.Actors = "testdata/callees/twice.go", []string{"First"}
	limited.Follow = map[string]string{"c.retry": "counter.retry", "c.bump": "counter.bump"}
	limited.Calls = map[string][]string{"c.mu.Lock": {"Acquire"}, "c.mu.Unlock": {"Release"}, "counter.retry: c.retry": {"Notify"}}
	generated, err := modelcheck.Generate(limited, "Counting")
	if err != nil || !strings.Contains(generated, "twice.go:29:2 call c.retry") || !strings.Contains(generated, "twice.go:23:3 c.retry / Notify") {
		t.Fatalf("want retry followed from start and bound inside itself by a key limited to it, got %v:\n%s", err, generated)
	}

	// The call retry makes to itself can be bound instead: a call is
	// followed from one function and bound in the others.
	model.Calls["c.retry"] = []string{"Notify"}
	generated, err = modelcheck.Generate(model, "Counting")
	if err != nil || !strings.Contains(generated, "twice.go:29:2 call c.retry") || !strings.Contains(generated, "twice.go:23:3 c.retry / Notify") {
		t.Fatalf("want retry followed from start and bound inside itself, got %v:\n%s", err, generated)
	}
}

// Deferred calls run in the reverse of the order they were deferred.
func TestDeferredCallsRunNewestFirst(t *testing.T) {
	const contract = "testdata/callees/Transfer.tla"
	model := modelcheck.Model{
		File: "testdata/callees/defers.go", Function: "transfer", Actors: []string{"First", "Second"},
		Calls: map[string][]string{
			"from.mu.Lock": {"LockFrom"}, "from.mu.Unlock": {"UnlockFrom"},
			"to.mu.Lock": {"LockTo"}, "to.mu.Unlock": {"UnlockTo"},
		},
	}
	modelcheck.Verify(t, model, contract)

	// Control: deferred in the other order, the first account is let go
	// while the second is still held.
	model.Function = "transferLoose"
	failure := modelcheck.ExpectViolation(t, model, contract, "SecondHeldInsideFirst")
	wantLastStep(t, failure, "the deferred unlock of the first account", "defers.go:27:2  deferred from.mu.Unlock / UnlockFrom")
}

// A defer statement in a loop defers one call per trip, and the return runs
// them all.
func TestDeferInALoopDefersOneCallPerTrip(t *testing.T) {
	const locking = `EXTENDS Naturals
VARIABLES taken, released, worked
vars == <<taken, released, worked>>
Init == taken = 0 /\ released = 0 /\ worked = FALSE
Take(self) == taken' = taken + 1 /\ UNCHANGED <<released, worked>>
Release(self) == released' = released + 1 /\ UNCHANGED <<taken, worked>>
Work(self) == worked' = TRUE /\ UNCHANGED <<taken, released>>
HoldsEveryLockUntilItWorked == released > 0 => worked
ReleasesWhatItTook == released <= taken
ReleasesAtMostOne == released <= 1
`
	model := modelcheck.Model{
		File: "testdata/callees/defers.go", Function: "lockAll", Actors: []string{"First"},
		Calls:      map[string][]string{"l.Lock": {"Take"}, "l.Unlock": {"Release"}, "work": {"Work"}},
		Conditions: map[string]string{"range locks": "taken < 2"},
	}
	modelcheck.Verify(t, model, contract(t, "Locking", locking, "HoldsEveryLockUntilItWorked", "ReleasesWhatItTook"))

	failure := modelcheck.ExpectViolation(t, model, contract(t, "Locking", locking, "ReleasesAtMostOne"), "ReleasesAtMostOne")
	if releases := strings.Count(strings.Join(failure.Steps, "\n"), "defers.go:36:3  deferred l.Unlock / Release"); releases != 2 {
		t.Errorf("want one release for each of the two trips, got %d:\n%v", releases, failure)
	}
}

// A deferred call bound to several actions runs them in order, one step each.
func TestDeferredCallRunsEachOfItsActions(t *testing.T) {
	model := modelcheck.Model{
		File: "testdata/cache/cache.go", Function: "cache.get", Actors: []string{"First"},
		Calls: map[string][]string{"c.mu.Unlock": {"Flush", "Release"}},
	}
	const flushing = `VARIABLES log
vars == <<log>>
Init == log = <<>>
Flush(self) == log' = <<"flush">> /\ UNCHANGED <<>>
Release(self) == log' = <<log[1], "release">> /\ UNCHANGED <<>>
NeverReleases == log # <<"flush", "release">>
`
	failure := modelcheck.ExpectViolation(t, model, contract(t, "Flushing", flushing, "NeverReleases"), "NeverReleases")
	wantLastStep(t, failure, "the second action of the deferred call", "deferred c.mu.Unlock / Release")
}

// InspectModel lists a followed function under the call that runs it, with
// its keys spelled as the caller spells them.
func TestInspectModelListsFollowedFunctionsInTheCallersTerms(t *testing.T) {
	outlines := mustInspectModel(t, fetchModel("resolver.get"))
	var listed []string
	for _, o := range outlines {
		listed = append(listed, o.Function+" by "+o.Call)
	}
	if got, want := strings.Join(listed, ", "), "resolver.get by , issuer.lookup by st.lookup, resolver.reserve by r.reserve, resolver.publish by r.publish, issuer.lookup by st.lookup"; got != want {
		t.Fatalf("followed functions:\n got %s\nwant %s", got, want)
	}
	reserve := outlines[2]
	if reserve.From.Line != 24 || reserve.Pos.Line != 12 || !strings.HasSuffix(reserve.Pos.Filename, "helpers.go") {
		t.Errorf("reserve is at %v, called from %v", reserve.Pos, reserve.From)
	}
	var keys []string
	for _, c := range reserve.Calls {
		keys = append(keys, c.Key)
	}
	for _, a := range reserve.Assigns {
		keys = append(keys, a.Key)
	}
	for _, c := range reserve.Conditions {
		keys = append(keys, c.Key)
	}
	if got, want := strings.Join(keys, ", "), "st.mu.Lock, st.mu.Unlock, st.fetching, st.fetching"; got != want {
		t.Errorf("reserve's keys:\n got %s\nwant %s", got, want)
	}

	// Inspect offers the functions a call could follow, by name.
	outline := mustInspect(t, "testdata/callees/resolver.go", "resolver.get")
	offered := map[string]string{}
	for _, c := range outline.Calls {
		offered[c.Key] = strings.Join(c.Follow, ", ")
	}
	for key, want := range map[string]string{"st.lookup": "issuer.lookup", "r.reserve": "resolver.reserve", "r.publish": "resolver.publish", "fetch": "fetch"} {
		if offered[key] != want {
			t.Errorf("Inspect offers %q to follow %s, want %q", offered[key], key, want)
		}
	}

	// A function the generator cannot model is not offered.
	const code = "package worker\n\nfunc run(done chan bool) {\n\twait(done)\n\tstop()\n}\n\nfunc wait(done chan bool) {\n\tgoto end\nend:\n}\n\nfunc stop() {}\n"
	source := writeSource(t, "worker.go", code)
	outline = mustInspect(t, source, "run")
	if got := outline.Calls; len(got) != 2 || len(got[0].Follow) != 0 || strings.Join(got[1].Follow, ",") != "stop" {
		t.Errorf("want stop offered and wait, which has a goto, left out: %+v", got)
	}
}

// A helper's own variable is not the caller's variable of the same name. A
// key that would bind both is an error that says how to limit it. The
// receiver and parameters are the caller's variables, so they do not clash.
func TestKeyThatNamesTwoThingsAcrossFunctionsIsRejected(t *testing.T) {
	model := fetchModel("resolver.get")
	delete(model.Assigns, "issuer.lookup: ok")
	model.Assigns["ok"] = []string{"See"}
	rejectedBy(t, model, "Fetch", `Assigns key "ok" names one thing here in resolver.get and another at testdata/callees/helpers.go:7:2 in issuer.lookup`, `"resolver.get: ok"`)
	outlines := mustInspectModel(t, fetchModel("resolver.get"))
	for _, o := range outlines {
		for _, a := range o.Assigns {
			if want := a.Key == "ok" || a.Key == "key"; a.Ambiguous != want {
				t.Errorf("%s: assignment key %q ambiguous: %v, want %v", o.Function, a.Key, a.Ambiguous, want)
			}
		}
		for _, c := range o.Calls {
			if c.Ambiguous {
				t.Errorf("%s: call key %q is ambiguous, but every function locks the issuer the caller passed", o.Function, c.Key)
			}
		}
	}

	// The same spelling reaches another lock in a helper: the caller locks
	// its own c.mu, and the helper locks the c.mu of a counter it made.
	dir := t.TempDir()
	write := func(code string) string {
		file := filepath.Join(dir, "locks.go")
		modelcheck.WriteTestFile(t, file, code, 0o600)
		return file
	}
	const other = `package locks

func (c *counter) add() {
	c.mu.Lock()
	fresh()
	c.mu.Unlock()
}

func fresh() {
	c := &counter{}
	c.mu.Lock()
	c.mu.Unlock()
}
`
	locks := modelcheck.Model{
		File: write(other), Function: "counter.add", Actors: []string{"First"},
		Follow: map[string]string{"fresh": "fresh"},
		Calls:  map[string][]string{"c.mu.Lock": {"Acquire"}, "c.mu.Unlock": {"Release"}},
	}
	rejectedBy(t, locks, "Locks", `locks.go:11:2: Calls key "c.mu.Lock" names one thing here in fresh and another at`, `"fresh: c.mu.Lock"`)
	locks.Calls = map[string][]string{
		"counter.add: c.mu.Lock": {"Acquire"}, "counter.add: c.mu.Unlock": {"Release"},
		"fresh: c.mu.Lock": {"AcquireFresh"}, "fresh: c.mu.Unlock": {"ReleaseFresh"},
	}
	generated, err := modelcheck.Generate(locks, "Locks")
	if err != nil || !strings.Contains(generated, "locks.go:11:2 c.mu.Lock / AcquireFresh") || !strings.Contains(generated, "locks.go:4:2 c.mu.Lock / Acquire\n") {
		t.Fatalf("want each lock bound in its own function, got %v:\n%s", err, generated)
	}

	// A Follow key is held to the same rule: c.bump in the helper is a call
	// on the helper's own c.
	const followed = `package locks

func (c *counter) add() {
	c.bump()
	fresh()
}

func (c *counter) bump() {}

func fresh() {
	c := &counter{}
	c.bump()
}
`
	steps := modelcheck.Model{
		File: write(followed), Function: "counter.add", Actors: []string{"First"},
		Follow: map[string]string{"fresh": "fresh", "c.bump": "counter.bump"},
	}
	rejectedBy(t, steps, "Locks", `locks.go:12:2: Follow key "c.bump" names one thing here in fresh and another at`)

	// A parameter keeps its own name when the caller's name for it is one the
	// function already uses for something else. global reads the package's
	// st, and is passed the caller's own st for p.
	const packaged = `package locks

var st flags

func root(st *flags) {
	global(st)
}

func global(p *flags) {
	p.on = true
	if st.on {
		bad()
	}
}
`
	global := modelcheck.Model{
		File: write(packaged), Function: "root", Actors: []string{"First"}, Follow: map[string]string{"global": "global"},
		Assigns: map[string][]string{"p.on": {"Set"}}, Conditions: map[string]string{"st.on": "packageFlag"},
	}
	generated, err = modelcheck.Generate(global, "Locks")
	if err != nil || !strings.Contains(generated, "locks.go:10:2 p.on = ... / Set") || !strings.Contains(generated, "(packageFlag)") {
		t.Fatalf("want the write through p kept apart from the package's st, got %v:\n%s", err, generated)
	}
	global.Assigns = map[string][]string{"st.on": {"Set"}}
	rejectedBy(t, global, "Locks", `modeled assignment to "st.on" not found`)

	// The same for a local: merge has an other of its own, so from keeps its
	// name. A key the two functions then share is still told apart.
	const shadowed = `package locks

func (c *counter) add(other *counter) {
	other.mu.Lock()
	merge(other)
}

func merge(from *counter) {
	other := &counter{}
	other.mu.Lock()
	from.mu.Lock()
}
`
	clash := modelcheck.Model{
		File: write(shadowed), Function: "counter.add", Actors: []string{"First"}, Follow: map[string]string{"merge": "merge"},
		Calls: map[string][]string{"from.mu.Lock": {"LockPassed"}},
	}
	generated, err = modelcheck.Generate(clash, "Locks")
	if err != nil || !strings.Contains(generated, "locks.go:11:2 from.mu.Lock / LockPassed") {
		t.Fatalf("want from to keep its name, got %v:\n%s", err, generated)
	}
	clash.Calls["other.mu.Lock"] = []string{"LockOther"}
	rejectedBy(t, clash, "Locks", `locks.go:10:2: Calls key "other.mu.Lock" names one thing here in merge and another at`)

	// One helper run twice, passed two variables that the callers spell
	// alike: no key can tell the two locks apart.
	const twice = `package locks

func (l *ledger) move() {
	l.debit()
	l.credit()
}

func (l *ledger) debit() {
	acct := l.from
	lock(acct)
	l.total--
	unlock(acct)
}

func (l *ledger) credit() {
	acct := l.to
	lock(acct)
	l.total++
	unlock(acct)
}

func lock(x *account)   { x.mu.Lock() }
func unlock(x *account) { x.mu.Unlock() }
`
	ledger := modelcheck.Model{
		File: write(twice), Function: "ledger.move", Actors: []string{"First", "Second"},
		Follow: map[string]string{"l.debit": "ledger.debit", "l.credit": "ledger.credit", "lock": "lock", "unlock": "unlock"},
		Calls:  map[string][]string{"acct.mu.Lock": {"Acquire"}, "acct.mu.Unlock": {"Release"}},
	}
	rejectedBy(t, ledger, "Locks", `Calls key "acct.mu.Lock" names one thing in the run of lock called at`, "locks.go:17:2 and another in the run called at", "locks.go:10:2")
	ledger.Calls = map[string][]string{"lock: acct.mu.Lock": {"Acquire"}, "lock: acct.mu.Unlock": {"Release"}}
	rejectedBy(t, ledger, "Locks", "no key tells the two apart")
	ledger.Calls = nil
	outlines = mustInspectModel(t, ledger)
	conflicts := 0
	for _, o := range outlines {
		for _, c := range o.Calls {
			if c.Conflict != (o.Function == "lock" || o.Function == "unlock") {
				t.Errorf("%s: call key %q conflict: %v", o.Function, c.Key, c.Conflict)
			}
			if c.Conflict {
				conflicts++
			}
		}
	}
	if conflicts != 4 {
		t.Errorf("want the lock and the unlock marked in both runs, got %d", conflicts)
	}
}

// Two types can each name a lock s.mu. A plain key gives both one meaning. A
// key limited to each function gives the two locks their own.
func TestKeyLimitedToAFunctionTellsTwoLocksApart(t *testing.T) {
	const code = `package pair

func (s *Server) open() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.conns++
}

func (s *Session) close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.srv.conns--
}
`
	source := writeSource(t, "pair.go", code)
	const conns = `EXTENDS Integers
VARIABLES serverLock, sessionLock, conns, read, done
vars == <<serverLock, sessionLock, conns, read, done>>
Init == /\ serverLock = "" /\ sessionLock = "" /\ conns = 0 /\ done = {}
        /\ read = [caller \in {"Opener", "Closer"} |-> 0]
AcquireServer(self) == serverLock = "" /\ serverLock' = self /\ UNCHANGED <<sessionLock, conns, read, done>>
ReleaseServer(self) == serverLock = self /\ serverLock' = "" /\ done' = done \cup {self} /\ UNCHANGED <<sessionLock, conns, read>>
AcquireSession(self) == sessionLock = "" /\ sessionLock' = self /\ UNCHANGED <<serverLock, conns, read, done>>
ReleaseSession(self) == sessionLock = self /\ sessionLock' = "" /\ done' = done \cup {self} /\ UNCHANGED <<serverLock, conns, read>>
Read(self) == read' = [read EXCEPT ![self] = conns] /\ UNCHANGED <<serverLock, sessionLock, conns, done>>
Add(self) == conns' = read[self] + 1 /\ UNCHANGED <<serverLock, sessionLock, read, done>>
Drop(self) == conns' = read[self] - 1 /\ UNCHANGED <<serverLock, sessionLock, read, done>>
EveryChangeCounts == done = {"Opener", "Closer"} => conns = 0
`
	model := modelcheck.Model{
		Actors: []string{"Opener", "Closer"},
		Processes: map[string]modelcheck.Process{
			"Opener": {File: source, Function: "Server.open"},
			"Closer": {File: source, Function: "Session.close"},
		},
		Calls:   map[string][]string{"s.mu.Lock": {"AcquireServer"}, "s.mu.Unlock": {"ReleaseServer"}},
		Assigns: map[string][]string{"s.conns": {"Read", "Add"}, "s.srv.conns": {"Read", "Drop"}},
	}
	path := contract(t, "Conns", conns, "EveryChangeCounts")
	// One binding for both: the model has exclusion the code does not have.
	modelcheck.Verify(t, model, path)

	model.Calls = map[string][]string{
		"Server.open: s.mu.Lock": {"AcquireServer"}, "Server.open: s.mu.Unlock": {"ReleaseServer"},
		"Session.close: s.mu.Lock": {"AcquireSession"}, "Session.close: s.mu.Unlock": {"ReleaseSession"},
	}
	failure := modelcheck.ExpectViolation(t, model, path, "EveryChangeCounts")
	if steps := strings.Join(failure.Steps, "\n"); !strings.Contains(steps, "s.mu.Lock / AcquireServer") || !strings.Contains(steps, "s.mu.Lock / AcquireSession") {
		t.Errorf("want each function to take its own lock:\n%v", failure)
	}
}

const flagging = `VARIABLES flag, failed
vars == <<flag, failed>>
Init == flag = FALSE /\ failed = FALSE
Set(self) == flag' = TRUE /\ UNCHANGED failed
Clear(self) == flag' = FALSE /\ UNCHANGED failed
Bad(self) == failed' = TRUE /\ UNCHANGED flag
NeverBad == ~failed
`

// A parameter that is not a reference holds a copy made at the call. Each of
// these functions reaches bad() when Go runs it, so each check must fail. A
// copy spelled as what the caller passed would read or write the caller's
// state later instead, and every one of them would pass.
func TestParameterThatHoldsACopyIsNotTheCallersState(t *testing.T) {
	model := func(function string, follow map[string]string) modelcheck.Model {
		return modelcheck.Model{
			File: "testdata/callees/values.go", Function: function, Actors: []string{"First"},
			Follow:     follow,
			Calls:      map[string][]string{"bad": {"Bad"}},
			Assigns:    map[string][]string{"st.on = true": {"Set"}},
			Conditions: map[string]string{"st.on": "flag"},
		}
	}
	path := contract(t, "Flagging", flagging, "NeverBad")

	// The deferred literal's argument is read at the defer statement.
	snap := model("snap", nil)
	snap.Assigns["st.on = false"] = []string{"Clear"}
	modelcheck.ExpectViolation(t, snap, path, "NeverBad")

	// A flag passed by value is read at the call. Another caller clearing it
	// while the helper pauses does not change what the helper tests.
	peek := model("peek", map[string]string{"late": "late"})
	peek.Actors = []string{"First", "Second"}
	peek.Calls["pause"] = []string{"Clear"}
	modelcheck.ExpectViolation(t, peek, path, "NeverBad")

	// A write to a copy of the struct is not a write to the caller's.
	keep := model("keep", map[string]string{"reset": "reset"})
	generated, err := modelcheck.Generate(keep, "Flagging")
	if err != nil || strings.Contains(generated, "st.on = false") {
		t.Fatalf("reset's write to its copy is spelled as a write to st, or: %v\n%s", err, generated)
	}
	modelcheck.ExpectViolation(t, keep, path, "NeverBad")
}

// In (*Type).method(x, y) the first argument is the receiver, whatever
// parameters the method has.
func TestMethodCalledByItsTypeTakesTheFirstArgumentAsReceiver(t *testing.T) {
	model := modelcheck.Model{
		File: "testdata/callees/values.go", Function: "through", Actors: []string{"First"},
		Follow:     map[string]string{"(*flags).test": "flags.test"},
		Calls:      map[string][]string{"bad": {"Bad"}},
		Conditions: map[string]string{"other.on": "TRUE", "st.on": "flag"},
	}
	failure := modelcheck.ExpectViolation(t, model, contract(t, "Flagging", flagging, "NeverBad"), "NeverBad")
	if steps := strings.Join(failure.Steps, "\n"); !strings.Contains(steps, "values.go:49:5  other.on") {
		t.Errorf("want test to read the flag of its second argument:\n%v", failure)
	}
}

// A function literal has no key, so no binding can stand in for its body.
func TestFunctionLiteralCannotBeBoundAway(t *testing.T) {
	model := countModel("counter.add")
	model.Calls["function literal"] = []string{"Notify"}
	rejectedBy(t, model, "Counting", `modeled call "function literal" not found`)
}

// A followed call in code that never runs is reported as a bound one is.
func TestFollowedCallInCodeThatNeverRunsIsReported(t *testing.T) {
	source := writeSource(t, "dead.go", "package dead\n\nfunc run() {\n\treturn\n\thelp()\n}\n\nfunc help() {}\n")
	model := modelcheck.Model{File: source, Function: "run", Actors: []string{"First"}, Follow: map[string]string{"help": "help"}}
	rejectedBy(t, model, "Dead", `followed call "help" is only in code that never runs`)
}

// writeFiles writes Go sources into a new directory and returns it.
func writeFiles(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, code := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		modelcheck.WriteTestFile(t, path, code, 0o600)
	}
	return dir
}

// A receiver or parameter that keeps its own name stands for what one call
// passed. Two calls that pass different things cannot share a key, whether
// the function is called through a method value or passed a call's result.
func TestCallsThatPassUnnamedThingsAreToldApart(t *testing.T) {
	dir := writeFiles(t, map[string]string{"acct.go": `package acct

func transfer(a, b *Account) {
	lockA := a.lock
	lockB := b.lock
	lockA()
	lockB()
}

func (acc *Account) lock() { acc.mu.Lock() }

func twice() {
	touch(first())
	touch(second())
}

func touch(x *Account) { x.mu.Lock() }
`})
	file := filepath.Join(dir, "acct.go")
	values := modelcheck.Model{
		File: file, Function: "transfer", Actors: []string{"First"},
		Follow: map[string]string{"lockA": "Account.lock", "lockB": "Account.lock"},
		Calls:  map[string][]string{"acc.mu.Lock": {"Acquire"}},
	}
	rejectedBy(t, values, "Acct", `Calls key "acc.mu.Lock" names one thing in the run of Account.lock called at`)
	results := modelcheck.Model{
		File: file, Function: "twice", Actors: []string{"First"},
		Follow: map[string]string{"touch": "touch"},
		Calls:  map[string][]string{"x.mu.Lock": {"Acquire"}},
	}
	rejectedBy(t, results, "Acct", `Calls key "x.mu.Lock" names one thing in the run of touch called at`)
	// Called once, the key binds.
	values.Follow = map[string]string{"lockA": "Account.lock"}
	if generated, err := modelcheck.Generate(values, "Acct"); err != nil || !strings.Contains(generated, "acc.mu.Lock / Acquire") {
		t.Fatalf("want the one run bound, got %v", err)
	}
}

// Two functions of one name in two packages are two functions, and a key
// limited by the name cannot tell them apart.
func TestFunctionsOfOneNameInTwoPackagesAreToldApart(t *testing.T) {
	dir := writeFiles(t, map[string]string{
		"one/a.go": "package one\n\nfunc get() {\n\tmu := newMutex()\n\tmu.Lock()\n\tfetch()\n}\n",
		"two/b.go": "package two\n\nfunc get() {\n\tmu := newMutex()\n\tmu.Lock()\n}\n",
	})
	model := modelcheck.Model{
		File: filepath.Join(dir, "one/a.go"), Function: "get", Actors: []string{"First"},
		Follow: map[string]string{"fetch": filepath.Join(dir, "two/b.go") + ":get"},
		Calls:  map[string][]string{"mu.Lock": {"Acquire"}},
	}
	rejectedBy(t, model, "Get", "b.go:5:2: Calls key \"mu.Lock\" names one thing here in get and another at", "in a different function also named get")
}

// A method promoted from an embedded field runs on that field. Where the
// caller declares its type, the receiver is spelled as the field.
func TestMethodOfAnEmbeddedFieldRunsOnTheField(t *testing.T) {
	dir := writeFiles(t, map[string]string{"embed.go": `package embed

type Base struct{ mu sync.Mutex }

func (b *Base) lock() { b.mu.Lock() }

type Derived struct {
	Base
	mu sync.Mutex
}

func (d *Derived) run() {
	d.mu.Lock()
	d.lock()
}
`})
	model := modelcheck.Model{
		File: filepath.Join(dir, "embed.go"), Function: "Derived.run", Actors: []string{"First"},
		Follow: map[string]string{"d.lock": "Base.lock"},
		Calls:  map[string][]string{"d.mu.Lock": {"LockDerived"}, "d.Base.mu.Lock": {"LockBase"}},
	}
	generated, err := modelcheck.Generate(model, "Embed")
	if err != nil || !strings.Contains(generated, "embed.go:5:25 d.Base.mu.Lock / LockBase") || !strings.Contains(generated, "embed.go:13:2 d.mu.Lock / LockDerived") {
		t.Fatalf("want the base's lock and the derived lock apart, got %v:\n%s", err, generated)
	}
}

// A function passed &x reads and writes x through *p, which is spelled x.
func TestPointerToAVariableIsSpelledAsTheVariable(t *testing.T) {
	file := writeSource(t, "set.go", "package set\n\nfunc caller() {\n\tvar x int\n\tset(&x)\n}\n\nfunc set(p *int) {\n\t*p = 1\n}\n")
	model := modelcheck.Model{
		File: file, Function: "caller", Actors: []string{"First"},
		Follow: map[string]string{"set": "set"}, Assigns: map[string][]string{"x": {"Set"}},
	}
	if generated, err := modelcheck.Generate(model, "Set"); err != nil || !strings.Contains(generated, "set.go:9:3 x = ... / Set") {
		t.Fatalf("want *p = 1 bound as x, got %v:\n%s", err, generated)
	}
}

// A switch on a value lists its true and false cases. A condition already
// decided by a constant it was passed lists nothing to bind.
func TestInspectListsConstantCasesAndLeavesDecidedConditionsOut(t *testing.T) {
	dir := writeFiles(t, map[string]string{"sw.go": `package sw

func sw(flag bool) {
	switch flag {
	case true:
		a()
	case false:
		b()
	}
	helper(true)
}

func helper(done bool) {
	if !done {
		a()
	}
}
`})
	file := filepath.Join(dir, "sw.go")
	outlines := mustInspectModel(t, modelcheck.Model{File: file, Function: "sw", Actors: []string{"First"}, Follow: map[string]string{"helper": "helper"}})
	var keys []string
	for _, o := range outlines {
		for _, c := range o.Conditions {
			keys = append(keys, o.Function+": "+c.Key+" "+strings.Join(c.Terms, ","))
		}
	}
	if got := strings.Join(keys, "; "); got != "sw: flag == true ; sw: flag == false " {
		t.Errorf("conditions listed: %q", got)
	}
	model := modelcheck.Model{File: file, Function: "sw", Actors: []string{"First"}, Conditions: map[string]string{"flag == true": "on", "flag == false": "off"}}
	if generated, err := modelcheck.Generate(model, "Sw"); err != nil || !strings.Contains(generated, "(on)") || !strings.Contains(generated, "(off)") {
		t.Errorf("want both cases bound, got %v", err)
	}
}

// A followed function can wait on a channel, in a select too. Its parameter
// is spelled as the caller passed it, so one channel key binds the caller's
// channel inside the helper, and the select's cases go where the helper's
// statements are.
func TestFollowedFunctionWaitsOnTheCallersChannel(t *testing.T) {
	dir := writeFiles(t, map[string]string{
		"wait.go": `package wait

func (s *server) serve() {
	await(s.ready)
	s.handle()
}

func (s *server) open() {
	s.ready <- struct{}{}
}

func await(ch chan struct{}) {
	select {
	case <-ch:
	}
}
`,
		"Ready.tla": "---- MODULE Ready ----\nVARIABLES ready, handled, early\nvars == <<ready, handled, early>>\nInit == ready = FALSE /\\ handled = FALSE /\\ early = FALSE\n" +
			"Open(self) == ready' = TRUE /\\ UNCHANGED <<handled, early>>\n" +
			"Take(self) == ready /\\ UNCHANGED vars\n" +
			"Handle(self) == handled' = TRUE /\\ early' = (early \\/ ~ready) /\\ UNCHANGED ready\n" +
			"NeverEarly == ~early\n====\n",
		"Ready.cfg": "INIT GoInit\nNEXT GoNext\nINVARIANT NeverEarly\n",
	})
	file, contract := filepath.Join(dir, "wait.go"), filepath.Join(dir, "Ready.tla")
	model := modelcheck.Model{
		Actors: []string{"Server", "Opener"},
		Processes: map[string]modelcheck.Process{
			"Server": {File: file, Function: "server.serve"}, "Opener": {File: file, Function: "server.open"},
		},
		Follow:   map[string]string{"await": "await"},
		Calls:    map[string][]string{"s.handle": {"Handle"}},
		Sends:    map[string][]string{"s.ready": {"Open"}},
		Receives: map[string][]string{"s.ready": {"Take"}},
	}
	modelcheck.Verify(t, model, contract)

	// Control: not followed, the wait is gone and the server handles early.
	delete(model.Follow, "await")
	delete(model.Receives, "s.ready")
	failure := modelcheck.ExpectViolation(t, model, contract, "NeverEarly")
	wantLastStep(t, failure, "the early handle", "wait.go:5:2  s.handle / Handle")
}

// The parent and the goroutine each hit once. The second hit breaks AtMostOne.
func writeHits(t *testing.T, name, source string) string {
	t.Helper()
	return writeFiles(t, map[string]string{
		name: source,
		"Hits.tla": "---- MODULE Hits ----\nEXTENDS Naturals\nVARIABLES count\nvars == <<count>>\nInit == count = 0\n" +
			"Hit(self) == count' = IF count < 2 THEN count + 1 ELSE count\nAtMostOne == count <= 1\n====\n",
		"Hits.cfg": "INIT GoInit\nNEXT GoNext\nINVARIANT AtMostOne\n",
	})
}

// A followed function can start a goroutine from a function literal. The
// actor Model.Go names runs the literal's body, with the helper's names.
func TestFollowedFunctionStartsAGoroutine(t *testing.T) {
	dir := writeHits(t, "spawn.go", `package spawn

func run() {
	kick()
	hit()
}

func kick() {
	go func() {
		hit()
	}()
}

func hit() {}
`)
	file, contract := filepath.Join(dir, "spawn.go"), filepath.Join(dir, "Hits.tla")
	model := modelcheck.Model{
		File: file, Function: "run", Actors: []string{"Runner"},
		Follow: map[string]string{"kick": "kick"}, Calls: map[string][]string{"hit": {"Hit"}},
	}
	// Unnamed, the literal would drop its bound call.
	rejectedBy(t, model, "Hits", "spawn.go:9:2: go statement not bound: this go statement starts a function literal that contains the bound call hit")
	model.Actors = append(model.Actors, "Kicked")
	model.Go = map[string][]string{"kick func": {"Kicked"}}
	failure := modelcheck.ExpectViolation(t, model, contract, "AtMostOne")
	steps := strings.Join(failure.Steps, "\n")
	if !strings.Contains(steps, "spawn.go:9:2  go func (starts Kicked)") || !strings.Contains(steps, "Kicked  "+file+":10:3  hit / Hit") && !strings.Contains(steps, "Kicked  "+strings.TrimPrefix(file, "/")+":10:3  hit / Hit") {
		t.Errorf("want the literal started from kick and its hit run by Kicked:\n%v", failure)
	}
}

// A stopped search lists the loops of everything the model reads: a followed
// function, a function literal called in place, and a goroutine literal that
// a followed function starts. Each key is spelled as the model binds it.
func TestStoppedSearchListsTheLoopsOfFollowedCode(t *testing.T) {
	dir := writeFiles(t, map[string]string{
		"spin.go": `package spin

func run(c *counter) {
	spin(c)
	func() {
		for c.more() {
			c.tick()
		}
	}()
}

func spin(s *counter) {
	for s.busy {
		s.tick()
	}
	go func() {
		for {
			shared.tick()
		}
	}()
}

var shared *counter
`,
		"Spin.tla": "---- MODULE Spin ----\nEXTENDS Naturals\nVARIABLES n\nvars == <<n>>\nInit == n = 0\nTick(self) == n' = n + 1\nNeverNegative == n >= 0\n====\n",
		"Spin.cfg": "INIT GoInit\nNEXT GoNext\nINVARIANT NeverNegative\n",
	})
	model := modelcheck.Model{
		File: filepath.Join(dir, "spin.go"), Function: "run", Actors: []string{"Runner", "Spinner"},
		Follow: map[string]string{"spin": "spin"},
		Calls:  map[string][]string{"c.tick": {"Tick"}, "shared.tick": {"Tick"}},
		Go:     map[string][]string{"spin func": {"Spinner"}},
	}
	err := check(t, t.Context(), model, filepath.Join(dir, "Spin.tla"), modelcheck.MaxStates(200))
	stopped := mustBeUnfinished(t, err)
	var listed []string
	for _, l := range stopped.Loops {
		listed = append(listed, fmt.Sprintf("%d %s %s", l.Pos.Line, l.Function, l.Key))
	}
	if got, want := strings.Join(listed, "; "), "6 run c.more(); 13 spin c.busy; 17 spin "; got != want {
		t.Errorf("loops listed:\n got %s\nwant %s", got, want)
	}
}

// A go statement inside a literal called in place has a key like any other,
// counted in source order.
func TestGoStatementInACalledLiteralHasAKey(t *testing.T) {
	file := writeSource(t, "w.go", "package w\n\nfunc parent() {\n\tgo func() { hit() }()\n\tfunc() {\n\t\tgo func() { hit() }()\n\t}()\n}\n\nfunc hit() {}\n")
	model := modelcheck.Model{
		File: file, Function: "parent", Actors: []string{"Parent", "First", "Second"},
		Calls: map[string][]string{"hit": {"Hit"}}, Go: map[string][]string{"func": {"First"}},
	}
	rejectedBy(t, model, "Hits", "w.go:6:3: go statement not bound: this go statement starts a function literal that contains the bound call hit", `Model.Go["func#2"]`)
	model.Go["func#2"] = []string{"Second"}
	generated, err := modelcheck.Generate(model, "Hits")
	if err != nil || !strings.Contains(generated, "go func#2 (starts Second)") {
		t.Fatalf("want the second goroutine started, got %v", err)
	}
}

// A function followed twice with different arguments has one loop under two
// keys. Each is listed, so an unbound one is not hidden by a bound one.
func TestStoppedSearchListsALoopUnderEachKey(t *testing.T) {
	dir := writeFiles(t, map[string]string{
		"spin.go":  "package spin\n\nfunc run(a, b *counter) {\n\tspin(a)\n\tspin(b)\n}\n\nfunc spin(s *counter) {\n\tfor s.busy {\n\t\ts.tick()\n\t}\n}\n",
		"Spin.tla": "---- MODULE Spin ----\nEXTENDS Naturals\nVARIABLES n\nvars == <<n>>\nInit == n = 0\nTick(self) == n' = n + 1\nNeverNegative == n >= 0\n====\n",
		"Spin.cfg": "INIT GoInit\nNEXT GoNext\nINVARIANT NeverNegative\n",
	})
	model := modelcheck.Model{
		File: filepath.Join(dir, "spin.go"), Function: "run", Actors: []string{"Runner"},
		Follow:     map[string]string{"spin": "spin"},
		Calls:      map[string][]string{"a.tick": {"Tick"}, "b.tick": {"Tick"}},
		Conditions: map[string]string{"a.busy": "FALSE"},
	}
	err := check(t, t.Context(), model, filepath.Join(dir, "Spin.tla"), modelcheck.MaxStates(200))
	stopped := mustBeUnfinished(t, err)
	var listed []string
	for _, l := range stopped.Loops {
		listed = append(listed, l.Key+"="+l.Bound)
	}
	if got, want := strings.Join(listed, "; "), "a.busy=FALSE; b.busy="; got != want {
		t.Errorf("loops listed:\n got %s\nwant %s", got, want)
	}
}

// A key spelled with a followed function's own names matches nothing there,
// and the error names the spelling the code uses.
func TestKeyInAFollowedFunctionUsesTheCallersSpelling(t *testing.T) {
	file := writeSource(t, "spin.go", "package spin\n\nfunc run(a *counter) {\n\tspin(a)\n}\n\nfunc spin(s *counter) {\n\ts.tick()\n}\n")
	model := modelcheck.Model{
		File: file, Function: "run", Actors: []string{"Runner"},
		Follow: map[string]string{"spin": "spin"}, Calls: map[string][]string{"spin: s.tick": {"Tick"}},
	}
	rejectedBy(t, model, "Spin", `modeled call "spin: s.tick" not found in any selected function; the code calls a.tick`)
}

// An empty actor list suppresses just that start. The invariant still
// guards any other go statement that starts an actor.
func TestEmptyGoBinding(t *testing.T) {
	file := writeSource(t, "w.go", `package w

func hit() {}
func worker() { hit() }
func parent() { hit(); go worker() }
func other() {}
func second() { go other() }
`)
	m := modelcheck.Model{
		File: file, Function: "parent", Actors: []string{"Parent"},
		Calls: map[string][]string{"hit": {"Hit"}}, Go: map[string][]string{"worker": {}},
	}
	generated, err := modelcheck.Generate(m, "Hits")
	if err != nil || strings.Contains(generated, "EveryGoStatementStartsANamedActor") || strings.Contains(generated, "go worker") {
		t.Fatalf("want an empty list to start nothing, got %v:\n%s", err, generated)
	}
	m.Actors = []string{"Parent", "Second", "Other"}
	m.Processes = map[string]modelcheck.Process{"Second": {File: file, Function: "second"}, "Other": {File: file, Function: "other"}}
	m.Go["other"] = []string{"Other"}
	generated, err = modelcheck.Generate(m, "Hits")
	if err != nil || !strings.Contains(generated, "EveryGoStatementStartsANamedActor ==") {
		t.Fatalf("want the invariant for the bound go statement, got %v", err)
	}
}

// Bound, the goroutine runs worker and its call is counted; the refusal is
// what keeps that call from being dropped.
func TestGoStatementOfPackageCodeRunsWhenBound(t *testing.T) {
	dir := writeHits(t, "w.go", "package w\n\nfunc parent() {\n\thit()\n\tgo worker()\n}\n\nfunc worker() {\n\thit()\n}\n\nfunc hit() {}\n")
	file := filepath.Join(dir, "w.go")
	model := modelcheck.Model{
		File: file, Function: "parent", Actors: []string{"Parent", "Worker"},
		Calls:     map[string][]string{"hit": {"Hit"}},
		Go:        map[string][]string{"worker": {"Worker"}},
		Processes: map[string]modelcheck.Process{"Worker": {File: file, Function: "worker"}},
	}
	failure := modelcheck.ExpectViolation(t, model, filepath.Join(dir, "Hits.tla"), "AtMostOne")
	wantLastStep(t, failure, "the worker's hit", "w.go:9:2  hit / Hit")
}

// Inspect marks a go statement a model must bind, and leaves alone one that
// starts a function of an imported package.
func TestInspectMarksAGoStatementToBind(t *testing.T) {
	o := mustInspect(t, "testdata/callees/spawn.go", "pool.grow")
	marks := map[string]bool{}
	for _, g := range o.Goroutines {
		marks[g.Key] = g.Bind
	}
	if !marks["p.fill"] || marks["time.Sleep"] || len(marks) != 2 {
		t.Errorf("want p.fill marked and time.Sleep not, got %v", marks)
	}
}

// An empty list says a function literal's goroutine starts nothing modeled,
// though the literal does bound work.
func TestEmptyGoListLeavesALiteralOut(t *testing.T) {
	file := writeSource(t, "w.go", "package w\n\nfunc parent() {\n\thit()\n\tgo func() { hit() }()\n}\n\nfunc hit() {}\n")
	model := modelcheck.Model{File: file, Function: "parent", Actors: []string{"Parent"}, Calls: map[string][]string{"hit": {"Hit"}}}
	if _, err := modelcheck.Generate(model, "Hits"); !errors.Is(err, modelcheck.ErrUnboundGo) || !strings.Contains(err.Error(), `or write Model.Go["func"] = []string{} to say it starts nothing modeled`) {
		t.Fatalf("want the literal refused with both ways out, got %v", err)
	}
	model.Go = map[string][]string{"func": {}}
	if generated, err := modelcheck.Generate(model, "Hits"); err != nil || strings.Contains(generated, "go func") {
		t.Fatalf("want the literal left out, got %v", err)
	}
}

// A function literal a go statement starts is read as the generator reads
// it, so work it does through a literal it calls, or through a go statement
// of package code, keeps it from being left out unbound.
func TestUnboundLiteralIsReadAsTheGeneratorReadsIt(t *testing.T) {
	for name, tc := range map[string]struct{ code, calls, assigns, follow, want, also string }{
		"parameter of a called literal": {
			code:  "type counter struct{}\n\nfunc (c *counter) hit() {}\n\nfunc parent(c *counter) {\n\tc.hit()\n\tgo func() {\n\t\tfunc(target *counter) { target.hit() }(c)\n\t}()\n}\n",
			calls: "c.hit", want: "contains the bound call c.hit",
		},
		// The statement key is spelled after the called literal's
		// parameter takes the caller's name, as the generator spells it.
		"statement with a called literal": {
			code:  "type counter struct{ n int }\n\nfunc parent(c *counter) {\n\tx := func(target *counter) int { return target.n }(c)\n\t_ = x\n\tgo func() {\n\t\tx := func(target *counter) int { return target.n }(c)\n\t\t_ = x\n\t}()\n}\n",
			calls: "", assigns: "x := func(target *counter) int {\n\treturn c.n\n}(c)", want: "contains the bound assignment x := func(target *counter) int {",
		},
		// A function it follows is read too.
		"followed function": {
			code:  "func hit() {}\n\nfunc helper() { hit() }\n\nfunc parent() {\n\thelper()\n\tgo func() {\n\t\thelper()\n\t}()\n}\n",
			calls: "hit", follow: "helper", want: "contains the bound call hit",
		},
		"go statement of package code": {
			code:  "func hit() {}\n\nfunc worker() { hit() }\n\nfunc parent() {\n\thit()\n\tgo func() {\n\t\tgo worker()\n\t}()\n}\n",
			calls: "hit", want: "contains the go statement that must be bound (", also: "w.go:10:3: go statement not bound: it may start worker",
		},
	} {
		dir := writeFiles(t, map[string]string{"w.go": "package w\n\n" + tc.code})
		model := modelcheck.Model{File: filepath.Join(dir, "w.go"), Function: "parent", Actors: []string{"Parent"}}
		if tc.calls != "" {
			model.Calls = map[string][]string{tc.calls: {"Hit"}}
		}
		if tc.assigns != "" {
			model.Assigns = map[string][]string{tc.assigns: {"Read"}}
		}
		if tc.follow != "" {
			model.Follow = map[string]string{tc.follow: tc.follow}
		}
		if _, err := modelcheck.Generate(model, "Hits"); !errors.Is(err, modelcheck.ErrUnboundGo) || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), tc.also) {
			t.Errorf("%s: want the literal refused because it %s %s, got %v", name, tc.want, tc.also, err)
		}
		model.Go = map[string][]string{"func": {}}
		if _, err := modelcheck.Generate(model, "Hits"); err != nil {
			t.Errorf("%s: want an empty list to leave the literal out, got %v", name, err)
		}
	}
}

// Bound, the literal's actor runs the called literal as the parent's call,
// and the second hit breaks the rule.
func TestBoundLiteralCountsTheWorkOfALiteralItCalls(t *testing.T) {
	dir := writeHits(t, "w.go", "package w\n\ntype counter struct{}\n\nfunc (c *counter) hit() {}\n\nfunc parent(c *counter) {\n\tc.hit()\n\tgo func() {\n\t\tfunc(target *counter) { target.hit() }(c)\n\t}()\n}\n")
	model := modelcheck.Model{
		File: filepath.Join(dir, "w.go"), Function: "parent", Actors: []string{"Parent", "Spawned"},
		Calls: map[string][]string{"c.hit": {"Hit"}},
		Go:    map[string][]string{"func": {"Spawned"}},
	}
	failure := modelcheck.ExpectViolation(t, model, filepath.Join(dir, "Hits.tla"), "AtMostOne")
	wantLastStep(t, failure, "the called literal's hit", "w.go:10:27  c.hit / Hit")
}

// A test file's package includes the test files beside it, so a go statement
// of a function another test file declares must be bound. The directory's
// name is a name, not a pattern.
func TestGoStatementOfAFunctionInASiblingTestFileIsRefused(t *testing.T) {
	dir := filepath.Join(writeFiles(t, map[string]string{
		"project[1]/w.go":             "package w\n\nfunc hit() {}\n",
		"project[1]/parent_test.go":   "package w\n\nfunc parent() {\n\thit()\n\tgo worker()\n}\n",
		"project[1]/worker_test.go":   "package w\n\nfunc worker() { hit() }\n",
		"project[1]/external_test.go": "package w_test\n\nfunc other() {}\n",
	}), "project[1]")
	model := modelcheck.Model{File: filepath.Join(dir, "parent_test.go"), Function: "parent", Actors: []string{"Parent"}, Calls: map[string][]string{"hit": {"Hit"}}}
	if _, err := modelcheck.Generate(model, "Hits"); !errors.Is(err, modelcheck.ErrUnboundGo) || !strings.Contains(err.Error(), "it may start worker") {
		t.Fatalf("want go worker() refused, got %v", err)
	}
	// A test file of the external test package is another package.
	model.File = filepath.Join(dir, "external_test.go")
	modelcheck.WriteTestFile(t, model.File, "package w_test\n\nfunc hit() {}\n\nfunc parent() {\n\thit()\n\tgo worker()\n}\n", 0o600)
	mustGenerate(t, model, "Hits")
}

// A go statement in a literal called in place is keyed by the caller's name
// for what it starts, so a literal that runs it must be bound.
func TestUnboundLiteralThatStartsABoundGoroutineUnderTheCallersNameIsRefused(t *testing.T) {
	file := writeSource(t, "w.go", "package w\n\nfunc work() {}\n\nfunc parent(run func()) {\n\tgo run()\n\tgo func() {\n\t\tfunc(fn func()) { go fn() }(run)\n\t}()\n}\n")
	model := modelcheck.Model{
		File: file, Function: "parent", Actors: []string{"Parent", "W1", "W2"},
		Go:        map[string][]string{"run": {"W1", "W2"}},
		Processes: map[string]modelcheck.Process{"W1": {File: file, Function: "work"}, "W2": {File: file, Function: "work"}},
	}
	if _, err := modelcheck.Generate(model, "Hits"); !errors.Is(err, modelcheck.ErrUnboundGo) || !strings.Contains(err.Error(), "contains the bound go statement run") {
		t.Fatalf("want the literal refused for its go run, got %v", err)
	}
	model.Go["func"] = []string{}
	mustGenerate(t, model, "Hits")
}

// A binding that matches only inside a function literal the model leaves
// out says so, and not that its code never runs.
func TestKeyOnlyInALeftOutLiteralSaysSo(t *testing.T) {
	file := writeSource(t, "w.go", "package w\n\nfunc hit() {}\n\nfunc helper() {}\n\nfunc work() {}\n\nfunc parent(ch chan int) {\n\tgo func() {\n\t\thit()\n\t\thelper()\n\t\tch <- 1\n\t\tgo work()\n\t}()\n}\n")
	for key, model := range map[string]modelcheck.Model{
		`modeled call "hit"`:                 {Calls: map[string][]string{"hit": {"Hit"}}},
		`followed call "helper"`:             {Follow: map[string]string{"helper": "helper"}},
		`modeled send on "ch" (Model.Sends)`: {Sends: map[string][]string{"ch": {"Put"}}},
		`modeled go statement "work" (Model.Go)`: {
			Actors:    []string{"Parent", "W"},
			Go:        map[string][]string{"work": {"W"}},
			Processes: map[string]modelcheck.Process{"W": {File: file, Function: "work"}},
		},
	} {
		model.File, model.Function = file, "parent"
		if model.Go == nil {
			model.Actors = []string{"Parent"}
			model.Go = map[string][]string{}
		}
		model.Go["func"] = []string{}
		rejectedBy(t, model, "Hits", key+" is only in a function literal that a go statement starts and Model.Go leaves out")
	}
}

// A key limited to the caller does not hold in what the literal would run,
// as it does not when the literal is bound.
func TestUnboundLiteralIsReadWithTheModelAsWritten(t *testing.T) {
	file := writeSource(t, "w.go", "package w\n\nfunc hit() {}\n\nfunc noop() {}\n\nfunc helper() { hit() }\n\nfunc parent() {\n\thit()\n\thelper()\n\tgo func() {\n\t\thelper()\n\t}()\n}\n")
	model := modelcheck.Model{
		File: file, Function: "parent", Actors: []string{"Parent"},
		Calls:  map[string][]string{"hit": {"Hit"}},
		Follow: map[string]string{"parent: hit": "noop", "helper": "helper"},
	}
	if _, err := modelcheck.Generate(model, "Hits"); !errors.Is(err, modelcheck.ErrUnboundGo) || !strings.Contains(err.Error(), "contains the bound call hit") {
		t.Fatalf("want the literal refused for the hit its helper makes, got %v", err)
	}
}

// Two literals that each start a goroutine running the other's function end
// the reading instead of reading each other without end.
func TestLiteralsThatStartEachOthersFunctionsAreReadOnce(t *testing.T) {
	file := writeSource(t, "w.go", "package w\n\nfunc hit() {}\n\nfunc a() {\n\tgo func() {\n\t\tb()\n\t}()\n}\n\nfunc b() {\n\thit()\n\tgo func() {\n\t\ta()\n\t}()\n}\n")
	model := modelcheck.Model{
		File: file, Function: "a", Actors: []string{"A"},
		Calls:  map[string][]string{"hit": {"Hit"}},
		Follow: map[string]string{"a": "a", "b": "b"},
	}
	if _, err := modelcheck.Generate(model, "Hits"); !errors.Is(err, modelcheck.ErrUnboundGo) || !strings.Contains(err.Error(), "w.go:6:2") || !strings.Contains(err.Error(), "contains the bound call hit") {
		t.Fatalf("want a's literal refused for b's hit, got %v", err)
	}
}

// A literal the model runs is not left out, so a binding only in code of it
// that never runs says so.
func TestKeyOnlyInDeadCodeOfABoundLiteralSaysItNeverRuns(t *testing.T) {
	file := writeSource(t, "w.go", "package w\n\nfunc hit() {}\n\nfunc parent(ch chan int) {\n\tgo func() {\n\t\treturn\n\t\thit()\n\t\tch <- 1\n\t}()\n}\n")
	for want, model := range map[string]modelcheck.Model{
		`modeled call "hit" is only in code that never runs`:                 {Calls: map[string][]string{"hit": {"Hit"}}},
		`modeled send on "ch" (Model.Sends) is only in code that never runs`: {Sends: map[string][]string{"ch": {"Put"}}},
	} {
		model.File, model.Function, model.Actors = file, "parent", []string{"Parent", "L"}
		model.Go = map[string][]string{"func": {"L"}}
		rejectedBy(t, model, "Hits", want)
	}
}

// A goroutine literal in a followed function that reads a parameter the
// call spells as the caller's variable is refused. The goroutine can run
// after the call returns, when the variable may hold something else, and a
// second call can pass something else again.
func TestGoroutineOfAFollowedFunctionCannotReadACallersVariable(t *testing.T) {
	for name, tc := range map[string]struct{ code, call, want string }{
		"reference": {
			call: "c.hit",
			code: "type counter struct{}\n\nfunc (c *counter) hit() {}\n\nfunc parent(c *counter) {\n\tc.hit()\n\thelper(c)\n}\n\nfunc helper(target *counter) {\n\tgo func() {\n\t\ttarget.hit()\n\t}()\n}\n",
			want: "w.go:13:2: the function literal this go statement starts reads target, which this call of helper spells c,",
		},
		"two calls": {
			call: "a.hit",
			code: "type counter struct{}\n\nfunc (c *counter) hit() {}\n\nfunc parent(a, b *counter) {\n\ta.hit()\n\thelper(a)\n\thelper(b)\n}\n\nfunc helper(target *counter) {\n\tgo func() {\n\t\ttarget.hit()\n\t}()\n}\n",
			want: "reads target, which this call of helper spells a,",
		},
		"copy": {
			call: "hit",
			code: "func hit() {}\n\nfunc parent() {\n\tready := true\n\thelper(ready)\n\tready = false\n\t_ = ready\n}\n\nfunc helper(flag bool) {\n\tgo func() {\n\t\tif flag {\n\t\t\thit()\n\t\t}\n\t}()\n}\n",
			want: "reads flag, which this call of helper spells ready,",
		},
	} {
		model := modelcheck.Model{
			File: writeSource(t, "w.go", "package w\n\n"+tc.code), Function: "parent", Actors: []string{"Parent", "Spawned"},
			Calls:  map[string][]string{tc.call: {"Hit"}},
			Follow: map[string]string{"helper": "helper"},
			Go:     map[string][]string{"func": {"Spawned"}},
		}
		t.Run(name, func(t *testing.T) {
			rejectedBy(t, model, "Hits", tc.want, "bind the call in Model.Calls instead of following it")
			model.Go, model.Actors = nil, []string{"Parent"}
			rejectedBy(t, model, "Hits", tc.want)
		})
	}
}

// Only a parameter that took the caller's spelling is refused. One that keeps
// its own name, a struct literal's field key, and a goroutine an empty list
// leaves out are read as before.
func TestGoroutineOfAFollowedFunctionReadsWhatHolds(t *testing.T) {
	const counter = "type counter struct{}\n\nfunc (c *counter) hit() {}\n\nfunc hit() {}\n\n"
	generate := func(code string, goList []string) error {
		dir := writeFiles(t, map[string]string{"w.go": "package w\n\n" + counter + code})
		model := modelcheck.Model{
			File: filepath.Join(dir, "w.go"), Function: "parent", Actors: append([]string{"Parent"}, goList...),
			Calls:  map[string][]string{"hit": {"Hit"}},
			Follow: map[string]string{"helper": "helper"},
			Go:     map[string][]string{"func": goList},
		}
		_, err := modelcheck.Generate(model, "Hits")
		return err
	}
	for name, code := range map[string]string{
		"nil":        "func parent() {\n\thit()\n\thelper(nil)\n}\n\nfunc helper(target *counter) {\n\tgo func() {\n\t\tif target != nil {\n\t\t\thit()\n\t\t}\n\t}()\n}\n",
		"shared":     "type state struct{ on bool }\n\nfunc parent(st *state) {\n\thit()\n\thelper(st.on)\n}\n\nfunc helper(on bool) {\n\tgo func() {\n\t\tif on {\n\t\t\thit()\n\t\t}\n\t}()\n}\n",
		"field keys": "type item struct{ target int }\n\nfunc parent(c *counter) {\n\thit()\n\thelper(c)\n}\n\nfunc helper(target *counter) {\n\tgo func() {\n\t\t_ = item{target: 1}\n\t\t_ = struct{ target int }{target: 2}\n\t\thit()\n\t}()\n}\n",
	} {
		if err := generate(code, []string{"Spawned"}); err != nil {
			t.Errorf("%s: want the goroutine modeled, got %v", name, err)
		}
	}
	// The same name in caller and function is still the caller's variable.
	const same = "func parent(target *counter) {\n\thit()\n\thelper(target)\n}\n\nfunc helper(target *counter) {\n\tgo func() {\n\t\ttarget.hit()\n\t}()\n}\n"
	if err := generate(same, []string{"Spawned"}); err == nil || !strings.Contains(err.Error(), "reads target, which this call of helper spells target,") {
		t.Errorf("want the caller's target refused, got %v", err)
	}
	// An empty list leaves the goroutine out, so nothing reads it.
	if err := generate(same, []string{}); err != nil {
		t.Errorf("want an empty list to leave the goroutine out, got %v", err)
	}
	// A literal called in place has no Follow entry to remove.
	const inPlace = "func parent(c *counter) {\n\thit()\n\tfunc(p *counter) {\n\t\tgo func() {\n\t\t\tp.hit()\n\t\t}()\n\t}(c)\n}\n"
	err := generate(inPlace, []string{"Spawned"})
	if err == nil || !strings.Contains(err.Error(), "reads p, which this call of parent spells c,") || !strings.Contains(err.Error(), "move the function literal called in place into a named function") {
		t.Errorf("want the literal called in place refused with a way out that applies, got %v", err)
	}
}

// Whether a go statement may run code of this package is decided by what the
// type check says its callee is, not by its name. The cases follow the
// calls and noncalls of golang.org/x/tools/go/types/typeutil's callee_test.go
// (BSD-style license, Copyright The Go Authors).
func TestGoStatementCalleeIsWhatTheTypeCheckSays(t *testing.T) {
	checkGoCallees(t, t.TempDir(), 0, "int")
}

func checkGoCallees(t testing.TB, dir string, depth int, argument string) {
	t.Helper()
	// Give imports and interface methods local namesakes. The declaration
	// selected at the call site determines which goroutines need actors.
	modelcheck.WriteTestFile(t, filepath.Join(dir, "more.go"), `package w

type w struct{ f func() }
func (w) run() {}
type rival struct{}
func (rival) run() {}
func run() {}
func lock() {}
func (w) lock() {}
func (rival) lock() {}
func (w) Reset() {}
func (w) Sleep() {}
func (w) IntN(int) int { return 0 }
func (w) String() string { return "" }
func newW() w { return w{} }
type base struct{}
func (*base) spin() {}
type derived struct{ *base }
type runner interface{ run() }
type other interface{ elsewhere() }
func worker() {}
func noop() {}
func gen[T any]() {}
var task = func() {}
`, 0o600)
	cases := []struct {
		params, setup, fun, args string
		bind                     bool
	}{
		{"", "", "worker", "", true},
		{"", "", "(worker)", "", true},
		{"", "", "gen[" + argument + "]", "", true},
		{"x w", "", "x.run", "", true},
		{"", "var x w", "x.run", "", true},
		{"", "", "newW().run", "", true},
		{"", "var d derived", "d.spin", "", true},
		{"", "", "w.run", "w{}", true},
		{"x *base", "", "(*base).spin", "x", true},
		{"", "var r runner", "r.run", "", true},
		{"", "var o other", "o.elsewhere", "", false},
		{"", "var b bytes.Buffer", "b.Reset", "", false},
		{"", "", "bytes.NewBuffer", "nil", false},
		{"", "", "time.Sleep", "time.Second", false},
		{"", "", "time.Duration.String", "time.Second", false},
		{"", "", "rand.IntN", "3", false},
		{"", "f := worker", "f", "", false},
		{"", "var x w", "x.f", "", false},
		{"", "", "task", "", false},
		{"worker func()", "", "worker", "", false},
		{"", "worker := noop", "worker", "", false},
		{"b bool", "if b { worker := noop; _ = worker }", "worker", "", true},
	}
	var code strings.Builder
	code.WriteString(`package w
import (
	"bytes"
	"time"
	"math/rand/v2"
)
`)
	for i, tc := range cases {
		fun := strings.Repeat("(", depth) + tc.fun + strings.Repeat(")", depth)
		fmt.Fprintf(&code, "func parent%d(%s) {\n%s\ngo %s(%s)\n}\n", i, tc.params, tc.setup, fun, tc.args)
	}
	// With the same declarations, an ordinary call offers the exact
	// method, all possible methods for interface dispatch, or no target
	// for a parameter. Include a plain function with a method's name.
	generic := "gen[" + argument + "]"
	fmt.Fprintf(&code, `func parent(x *w, r runner, run func()) {
	x.lock()
	r.run()
	run()
	lock()
	%s()
	(worker)()
}
`, generic)
	file := filepath.Join(dir, "w.go")
	modelcheck.WriteTestFile(t, file, code.String(), 0o600)
	outlines, err := modelcheck.InspectFile(file)
	if err != nil || len(outlines) != len(cases)+1 {
		t.Fatalf("want %d parent functions, got %d, %v", len(cases)+1, len(outlines), err)
	}
	for i, tc := range cases {
		checkGoBinding(t, file, outlines[i], tc.bind)
	}
	o, err := modelcheck.Inspect(file, "parent")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]string{
		"x.lock": {"w.lock"}, "r.run": {"rival.run", "w.run"}, "run": nil,
		"lock": {"lock"}, generic: {"gen"}, "(worker)": {"worker"},
	}
	for _, c := range o.Calls {
		if targets, ok := want[c.Key]; !ok || !slices.Equal(c.Follow, targets) {
			t.Errorf("%s: want %v offered, got %v", c.Key, targets, c.Follow)
		}
		delete(want, c.Key)
	}
	if len(want) != 0 {
		t.Errorf("missing calls: %v", want)
	}
}

// Cases whose signature or package changes the set of declarations in scope.
func TestInspectMarksAGoStatementByItsDeclaration(t *testing.T) {
	for _, tc := range []struct {
		bind bool
		code string
	}{
		{true, "type w struct{}\nfunc (w) run() {}\nfunc parent() (x w) { go x.run(); return }"},
		{false, "func run() {}\nfunc parent() { go func(run func()) { go run() }(nil) }"},
		{false, "import \"example.com/pkg\"\ntype s struct{}\nfunc (s) Run() {}\nfunc parent(p pkg.Pair[int, string]) { go pkg.Pair[int, string].Run(p) }"},
		{false, "func parent(x interface{ run() }) { go x.run() }"},
		{true, "import \"io\"\ntype wrap struct{ io.Closer }\ntype file struct{}\nfunc (file) Close() error { return nil }\nfunc parent(w wrap) { go w.Close() }"},
		{true, "func parent(c *counter) { go c.run() }\nfunc (c *counter) run() {}"},
	} {
		file := writeSource(t, "w.go", "package w\n"+tc.code+"\n")
		checkGoBinding(t, file, mustInspect(t, file, "parent"), tc.bind)
	}
}

func checkGoBinding(t testing.TB, file string, o modelcheck.Outline, bind bool) {
	t.Helper()
	sites := o.Goroutines
	for len(sites) == 1 && sites[0].Body != nil {
		sites = sites[0].Body.Goroutines
	}
	if len(sites) != 1 || sites[0].Bind != bind {
		t.Fatalf("want one go statement with Bind %v, got %v", bind, sites)
	}
	_, err := modelcheck.Generate(modelcheck.Model{File: file, Function: o.Function, Actors: []string{"Parent"}}, "Hits")
	if !bind && err != nil {
		t.Errorf("go %s: want no binding required, got %v", sites[0].Key, err)
	}
	if bind && (!errors.Is(err, modelcheck.ErrUnboundGo) || !strings.Contains(err.Error(), "w.go:") || !strings.Contains(err.Error(), "name the actors it starts in Model.Go[") || !strings.Contains(err.Error(), "= []string{} to say it starts nothing modeled")) {
		t.Errorf("go %s: want refusal with both ways out, got %v", sites[0].Key, err)
	}
}

// The type check says what a parameter is and what a promoted method runs
// on, where the syntax alone does not: a parameter of a named map type
// shares what the caller passed, and a method promoted from an embedded
// field runs on that field even when the caller does not write the type.
func TestFollowedFunctionUsesTheTypes(t *testing.T) {
	dir := writeFiles(t, map[string]string{"w.go": `package w

type locks map[string]bool

type base struct{ held bool }

func (b *base) take() { b.held = true }

type store struct {
	base
	marks locks
}

func newStore() *store { return &store{} }

func parent(s *store) {
	mark(s.marks)
	d := newStore()
	d.take()
}

func mark(m locks) { m["x"] = true }
`})
	for key, action := range map[string]string{"s.marks[\"x\"]": "Mark", "d.base.held": "Take"} {
		model := modelcheck.Model{
			File: filepath.Join(dir, "w.go"), Function: "parent", Actors: []string{"Parent"},
			Follow:  map[string]string{"mark": "mark", "d.take": "base.take"},
			Assigns: map[string][]string{key: {action}},
		}
		if _, err := modelcheck.Generate(model, "Hits"); err != nil {
			t.Errorf("want %s in the caller's spelling to bind, got %v", key, err)
		}
	}
}

// raceEnabled is set by race_test.go in a build with -race.
var raceEnabled bool

// Review of the type-checked resolution: what each case below got wrong.
func TestTypedResolutionCases(t *testing.T) {
	generate := func(t *testing.T, files map[string]string, model modelcheck.Model) error {
		t.Helper()
		model.File = filepath.Join(writeFiles(t, files), "w.go")
		model.Function = "parent"
		if model.Actors == nil {
			model.Actors = []string{"Parent"}
		}
		_, err := modelcheck.Generate(model, "Hits")
		return err
	}
	wantOffer := func(t *testing.T, file, want string) {
		t.Helper()
		o := mustInspect(t, file, "parent")
		if len(o.Calls) != 1 || !slices.Equal(o.Calls[0].Follow, []string{want}) {
			t.Fatalf("%s: want %s offered, got %v", file, want, o.Calls)
		}
	}
	const embedded = "type Base struct{ held bool }\nfunc (b *Base) take() { b.held = true }\n"
	const derived = embedded + "type Derived struct{ Base }\n"
	const deferred = `type flags map[string]bool
func helper(m flags) { m["x"] = true }
`
	const onClose = `type handler struct{ n int }
func (h *handler) onClose() { h.n = 1 }
type server struct { n int; onClose func() }
func parent(s *server) { s.onClose() }
`
	for _, tc := range []struct{ name, code, call, target, key, wrong string }{
		{"promoted method expression runs on the embedded field", derived + "func parent(d *Derived) { (*Derived).take(d) }", "(*Derived).take", "Base.take", "d.Base.held", "d.held"},
		{"promoted through an address", derived + "func parent(d Derived) { (&d).take() }", "(&d).take", "Base.take", "d.Base.held", "d.held"},
		{"unresolved selection falls back to the declared type", embedded + "func parent(d *Derived) { d.take() }", "d.take", "Base.take", "d.Base.held", ""},
		{"unresolved local with declared type", embedded + "func parent() { var d Derived; d.take() }", "d.take", "Base.take", "d.Base.held", ""},
		{"deferred reference the caller assigns again keeps its own name", deferred + "func parent(s flags) { defer helper(s); s = flags{} }", "helper", "helper", `m["x"]`, `s["x"]`},
		{"stable deferred reference", deferred + "func parent(s flags) { defer helper(s) }", "helper", "helper", `s["x"]`, `m["x"]`},
		{"a field holding a function names no receiver", onClose, "s.onClose", "handler.onClose", "h.n", "s.n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := modelcheck.Model{
				File: writeSource(t, "w.go", "package w\n"+tc.code), Function: "parent", Actors: []string{"Parent"},
				Follow: map[string]string{tc.call: tc.target}, Assigns: map[string][]string{tc.key: {"Write"}},
			}
			mustGenerate(t, m, "Hits")
			if tc.wrong != "" {
				m.Assigns = map[string][]string{tc.wrong: {"Write"}}
				rejectedBy(t, m, "Hits", fmt.Sprintf("modeled assignment to %q not found", tc.wrong))
			}
		})
	}
	t.Run("Follow and the check read the files of the build the test runs", func(t *testing.T) {
		files := map[string]string{
			"go.mod":            "module example.com/w\n\ngo 1.24\n",
			"w.go":              "package w\n\nfunc parent() {\n\tworker()\n}\n",
			"worker.go":         "//go:build !feature\n\npackage w\n\nfunc worker() {}\n",
			"worker_feature.go": "//go:build feature\n\npackage w\n\nfunc worker() {}\n",
		}
		for tags, want := range map[string]string{"": "worker.go", "feature": "worker_feature.go"} {
			modelcheck.BuildTagsForTest(t, tags)
			dir := writeFiles(t, files)
			wantOffer(t, filepath.Join(dir, "w.go"), "worker")
			outlines, err := modelcheck.InspectModel(modelcheck.Model{File: filepath.Join(dir, "w.go"), Function: "parent", Actors: []string{"Parent"}, Follow: map[string]string{"worker": "worker"}})
			if err != nil || len(outlines) != 2 || filepath.Base(outlines[1].Pos.Filename) != want {
				t.Errorf("tags %q: want the worker of %s followed, got %v", tags, want, err)
			}
		}
	})
	t.Run("deferred address and field arguments", func(t *testing.T) {
		const code = "package w\n\ntype state struct{ values map[string]bool }\n\nfunc set(p *bool) { *p = true }\n\nfunc mark(m map[string]bool) { m[\"x\"] = true }\n\n"
		// &x names x itself, whatever x is assigned later.
		address := code + "func parent() {\n\tvar x bool\n\tdefer set(&x)\n\tx = true\n\t_ = x\n}\n"
		dir := writeFiles(t, map[string]string{
			"w.go": address,
			"Writes.tla": "---- MODULE Writes ----\nEXTENDS Naturals\nVARIABLES count\nvars == <<count>>\nInit == count = 0\n" +
				"Write(self) == count' = IF count < 2 THEN count + 1 ELSE count\nAtMostOne == count <= 1\n====\n",
			"Writes.cfg": "INIT GoInit\nNEXT GoNext\nINVARIANT AtMostOne\n",
		})
		model := modelcheck.Model{
			File: filepath.Join(dir, "w.go"), Function: "parent", Actors: []string{"Parent"},
			Follow: map[string]string{"set": "set"}, Assigns: map[string][]string{"x": {"Write"}},
		}
		// Both the caller's x = true and set's deferred *p = true write x.
		failure := modelcheck.ExpectViolation(t, model, filepath.Join(dir, "Writes.tla"), "AtMostOne")
		wantLastStep(t, failure, "the second write from set", "w.go:5:22  x = ... / Write")
		// A field may be replaced before the deferred call runs.
		field := code + "func parent(s *state) {\n\tdefer mark(s.values)\n\ts.values = nil\n}\n"
		model.File = writeSource(t, "w.go", field)
		model.Follow = map[string]string{"mark": "mark"}
		model.Assigns = map[string][]string{`s.values["x"]`: {"Write"}}
		rejectedBy(t, model, "Hits", "modeled assignment to")
	})
	t.Run("the inspected file offers its own helpers when the build leaves it out", func(t *testing.T) {
		file := writeSource(t, "w_no.go", "//go:build nosuchtag\n\npackage w\n\nfunc helper() {}\n\nfunc parent() {\n\thelper()\n}\n")
		wantOffer(t, file, "helper")
	})
	t.Run("an external test package runs the package under test", func(t *testing.T) {
		dir := writeFiles(t, map[string]string{
			"go.mod":    "module example.com/w\n\ngo 1.24\n",
			"w.go":      "package w\n\ntype T struct{}\n\nfunc (T) Run() {}\n",
			"w_test.go": "package w_test\n\nimport \"example.com/w\"\n\nfunc parent() {\n\tvar x w.T\n\tgo x.Run()\n}\n",
		})
		_, err := modelcheck.Generate(modelcheck.Model{File: filepath.Join(dir, "w_test.go"), Function: "parent", Actors: []string{"Parent"}}, "Hits")
		if !errors.Is(err, modelcheck.ErrUnboundGo) {
			t.Errorf("want go x.Run() refused, got %v", err)
		}
	})
	t.Run("an external test package, by a relative file, through an interface and an export_test.go", func(t *testing.T) {
		for name, body := range map[string]string{
			"method":         "var x w.T\n\tgo x.Run()",
			"interface":      "var r interface{ Run() } = w.T{}\n\tgo r.Run()",
			"export_test.go": "go w.WorkerForTest()",
		} {
			dir := writeFiles(t, map[string]string{
				"go.mod":         "module example.com/w\n\ngo 1.24\n",
				"w.go":           "package w\n\ntype T struct{}\n\nfunc (T) Run() {}\n\nfunc worker() {}\n",
				"export_test.go": "package w\n\nfunc WorkerForTest() { worker() }\n",
				"w_test.go":      "package w_test\n\nimport \"example.com/w\"\n\nfunc parent() {\n\t" + body + "\n}\n",
			})
			t.Chdir(dir)
			_, err := modelcheck.Generate(modelcheck.Model{File: "w_test.go", Function: "parent", Actors: []string{"Parent"}}, "Hits")
			if !errors.Is(err, modelcheck.ErrUnboundGo) {
				t.Errorf("%s: want the go statement refused, got %v", name, err)
			}
		}
	})
	t.Run("an external test package reads the package under test's files of the build", func(t *testing.T) {
		files := map[string]string{
			"go.mod":         "module example.com/w\n\ngo 1.24\n",
			"w.go":           "package w\n\ntype T struct{}\n\nfunc Worker() {}\n",
			"run_feature.go": "//go:build feature\n\npackage w\n\nfunc (T) Run() {}\n\nfunc Tagged() {}\n",
			"w_test.go":      "package w_test\n\nimport \"example.com/w\"\n\nfunc parent() {\n\tvar r interface{ Run() }\n\tgo r.Run()\n}\n\nfunc direct() {\n\tgo w.Tagged()\n}\n",
		}
		for _, tags := range []string{"", "feature"} {
			modelcheck.BuildTagsForTest(t, tags)
			dir := writeFiles(t, files)
			for _, function := range []string{"parent", "direct"} {
				_, err := modelcheck.Generate(modelcheck.Model{File: filepath.Join(dir, "w_test.go"), Function: function, Actors: []string{"Parent"}}, "Hits")
				// Without the tag, Run and Tagged are not in the build the
				// test runs, so nothing of the package can run there.
				if refused := errors.Is(err, modelcheck.ErrUnboundGo); refused != (tags == "feature") {
					t.Errorf("tags %q, %s: want refused %v, got %v", tags, function, tags == "feature", err)
				}
			}
		}
	})
	t.Run("a function of another test file is offered with its file", func(t *testing.T) {
		dir := writeFiles(t, map[string]string{
			"go.mod":         "module example.com/w\n\ngo 1.24\n",
			"w.go":           "package w\n\nfunc worker() {}\n",
			"export_test.go": "package w\n\nfunc WorkerForTest() { worker() }\n",
			"w_test.go":      "package w_test\n\nimport \"example.com/w\"\n\nfunc parent() {\n\tw.WorkerForTest()\n}\n",
		})
		file := filepath.Join(dir, "w_test.go")
		want := filepath.Join(dir, "export_test.go") + ":WorkerForTest"
		wantOffer(t, file, want)
		if _, err := modelcheck.Generate(modelcheck.Model{File: file, Function: "parent", Actors: []string{"Parent"}, Follow: map[string]string{"w.WorkerForTest": want}}, "Hits"); err != nil {
			t.Errorf("want the offer accepted, got %v", err)
		}
	})
	t.Run("a go statement is decided in the build the test runs", func(t *testing.T) {
		for name, files := range map[string]map[string]string{
			"method that overrides a promoted import": {
				"w.go":       "package w\n\nimport \"sync\"\n\ntype Worker struct{ sync.WaitGroup }\n\nfunc parent(w *Worker) {\n\tgo w.Wait()\n}\n",
				"feature.go": "//go:build feature\n\npackage w\n\nfunc (w *Worker) Wait() {}\n",
			},
			"function that another build declares as a value": {
				"w.go":       "package w\n\nfunc parent() {\n\tgo worker()\n}\n",
				"plain.go":   "//go:build !feature\n\npackage w\n\nvar worker = func() {}\n",
				"feature.go": "//go:build feature\n\npackage w\n\nfunc worker() {}\n",
			},
		} {
			for _, tags := range []string{"", "feature"} {
				modelcheck.BuildTagsForTest(t, tags)
				err := generate(t, files, modelcheck.Model{})
				if refused := errors.Is(err, modelcheck.ErrUnboundGo); refused != (tags == "feature") {
					t.Errorf("%s, tags %q: want refused %v, got %v", name, tags, tags == "feature", err)
				}
			}
		}
	})
	t.Run("a race build reads the files the race tag adds", func(t *testing.T) {
		err := generate(t, map[string]string{
			"w.go":    "package w\n\nfunc parent() {\n\tvar r interface{ Run() }\n\tgo r.Run()\n}\n",
			"race.go": "//go:build race\n\npackage w\n\ntype T struct{}\n\nfunc (T) Run() {}\n",
		}, modelcheck.Model{})
		if refused := errors.Is(err, modelcheck.ErrUnboundGo); refused != raceEnabled {
			t.Errorf("race %v: want refused %v, got %v", raceEnabled, raceEnabled, err)
		}
	})
	t.Run("a pointer method of the build the test runs takes the address", func(t *testing.T) {
		modelcheck.BuildTagsForTest(t, "feature")
		dir := writeFiles(t, map[string]string{
			"w.go":       "package w\n\ntype flags map[string]bool\n\nfunc mark(v flags) { v[\"x\"] = true }\n\nfunc parent() {\n\tcurrent := flags{}\n\tdefer mark(current)\n\tcurrent.Reset()\n}\n",
			"feature.go": "//go:build feature\n\npackage w\n\nfunc (f *flags) Reset() { *f = nil }\n",
		})
		model := modelcheck.Model{
			File: filepath.Join(dir, "w.go"), Function: "parent", Actors: []string{"Parent"},
			Follow: map[string]string{"mark": "mark"},
		}
		if keys := assignmentKeys(t, model, "mark"); !slices.Equal(keys, []string{`v["x"]`}) {
			t.Errorf("want mark's own v[\"x\"], got %v", keys)
		}
	})
	t.Run("a key of a named map literal is a read of the variable", func(t *testing.T) {
		code := "package w\n\ntype counter struct{}\n\ntype locks map[*counter]bool\n\nfunc parent(c *counter) {\n\thelper(c)\n}\n\nfunc helper(target *counter) {\n\tgo func() {\n\t\t_ = locks{target: true}\n\t}()\n}\n"
		err := generate(t, map[string]string{"w.go": code}, modelcheck.Model{
			Actors: []string{"Parent", "Spawned"},
			Follow: map[string]string{"helper": "helper"},
			Go:     map[string][]string{"func": {"Spawned"}},
		})
		if err == nil || !strings.Contains(err.Error(), "reads target") {
			t.Errorf("want the goroutine's read of target refused, got %v", err)
		}
	})
	t.Run("offers read the helper with names resolved", func(t *testing.T) {
		file := writeSource(t, "w.go", "package w\n\nfunc worker() {}\n\nfunc helper() {\n\t{\n\t\tf := func() {}\n\t\t_ = f\n\t}\n\tf := worker\n\tgo f()\n}\n\nfunc parent() {\n\thelper()\n}\n")
		wantOffer(t, file, "helper")
	})
}

func assignmentKeys(t testing.TB, model modelcheck.Model, call string) []string {
	t.Helper()
	var keys []string
	for _, o := range mustInspectModel(t, model) {
		if o.Call == call {
			for _, a := range o.Assigns {
				keys = append(keys, a.Key)
			}
		}
	}
	return keys
}

// The defer keeps a reference to the same storage only for an address
// of a local outside the loop, or a reference whose value cannot change.
func TestDeferredCallKeepsTheCallersNameOnlyWhenItLasts(t *testing.T) {
	file := writeSource(t, "w.go", `package w

type cell struct{ on bool }
type runner interface{ set() }
type flags map[string]bool
type state struct {
	child *cell
	values map[string]bool
}

var current map[string]bool

func set(p *bool) { *p = true }
func (c *cell) set() { c.on = true }
func mark(v map[string]bool) { v["x"] = true }
func (f flags) mark() { f["x"] = true }
func reset(p *map[string]bool) { *p = nil }
func repoint(pp **cell) { *pp = &cell{} }

func field(s *state) { defer set(&s.child.on); s.child = &cell{} }
func local() { var x bool; defer set(&x); x = true }
func initVar() { for x := true; x; x = false { defer set(&x) } }
func bodyVar() {
	for i := 0; i < 2; i++ {
		x := i == 0
		defer set(&x)
	}
}

func global() { defer mark(current) }
func captured() { current := map[string]bool{}; defer mark(current); reset(&current) }
func fromField(s *state) { save(s.values, s) }
func save(m map[string]bool, owner *state) { defer mark(m); owner.values = nil }
func fromPointer() { current := map[string]bool{}; forward(&current) }
func forward(p *map[string]bool) { replace(*p, p) }
func replace(saved map[string]bool, slot *map[string]bool) { defer mark(saved); *slot = nil }

func dynamic(r runner) { defer r.set(); r = &cell{} }
func redirected() { var x cell; helper(&x) }
func helper(p *cell) { repoint(&p); defer p.set() }
func throughPointer(p *flags) { defer p.mark(); *p = nil }
func throughAddress() { current := flags{}; defer (&current).mark(); current = nil }
`)
	for _, tc := range []struct {
		entry, call, target, want, condition string
		via                                  []string
	}{
		{"field", "set", "set", "*p", "", nil},
		{"local", "set", "set", "x", "", nil},
		{"initVar", "set", "set", "*p", "x", nil},
		{"bodyVar", "set", "set", "*p", "i < 2", nil},
		{"global", "mark", "mark", `v["x"]`, "", nil},
		{"captured", "mark", "mark", `v["x"]`, "", []string{"reset"}},
		{"fromField", "mark", "mark", `v["x"]`, "", []string{"save"}},
		{"fromPointer", "mark", "mark", `v["x"]`, "", []string{"forward", "replace"}},
		{"dynamic", "r.set", "cell.set", "c.on", "", nil},
		{"redirected", "p.set", "cell.set", "c.on", "", []string{"helper", "repoint"}},
		{"throughPointer", "p.mark", "flags.mark", `f["x"]`, "", nil},
		{"throughAddress", "(&current).mark", "flags.mark", `f["x"]`, "", nil},
	} {
		m := modelcheck.Model{File: file, Function: tc.entry, Actors: []string{"Parent"}, Follow: map[string]string{tc.call: tc.target}}
		for _, fn := range tc.via {
			m.Follow[fn] = fn
		}
		if tc.condition != "" {
			m.Conditions = map[string]string{tc.condition: "FALSE"}
		}
		if got := assignmentKeys(t, m, tc.call); !slices.Equal(got, []string{tc.want}) {
			t.Errorf("%s: assignments %v, want %s", tc.entry, got, tc.want)
		}
	}
	for depth := range 3 {
		checkDeferredReceiver(t, file, depth, depth == 0)
	}
}

// Calling a pointer method on x takes its address, even when x is
// overwritten. A helper's parameter can alias other arguments, so a
// deferred call there must retain its own receiver name.
func checkDeferredReceiver(t testing.TB, file string, depth int, overwrite bool) {
	t.Helper()
	m := modelcheck.Model{File: file, Function: "parent", Actors: []string{"Parent"}, Follow: map[string]string{"x.set": "cell.set"}}
	var code strings.Builder
	code.WriteString("package w\ntype cell struct{ on bool }\nfunc (c *cell) set(){ c.on = true }\n")
	call, want := "defer x.set()", "x.on"
	for i := range depth {
		fn := fmt.Sprintf("forward%d", i)
		m.Follow[fn] = fn
		body := "defer p.set()"
		if i > 0 {
			body = fmt.Sprintf("forward%d(p)", i-1)
		}
		fmt.Fprintf(&code, "func %s(p *cell){ %s }\n", fn, body)
		call, want = fn+"(&x)", "c.on"
	}
	if overwrite {
		call += "; x = cell{}"
	}
	fmt.Fprintf(&code, "func parent(){ var x cell; %s }", call)
	modelcheck.WriteTestFile(t, file, code.String(), 0o600)
	if got := assignmentKeys(t, m, "x.set"); !slices.Equal(got, []string{want}) {
		t.Errorf("assignments %v, want %s for %s", got, want, code.String())
	}
}

// A deferred call in a followed method reads its receiver in its own names,
// and a key limited to that function binds them.
func TestDeferredCallOfAFollowedMethodBindsByItsFunction(t *testing.T) {
	file := writeSource(t, "w.go", "package w\n\nimport \"sync\"\n\ntype server struct{ mu sync.Mutex }\n\nfunc (r *server) release() { r.mu.Unlock() }\n\nfunc (s *server) close() {\n\ts.mu.Lock()\n\tdefer s.release()\n}\n\nfunc parent(srv *server) {\n\tsrv.close()\n}\n")
	model := modelcheck.Model{
		File: file, Function: "parent", Actors: []string{"Parent"},
		Follow: map[string]string{"srv.close": "server.close", "srv.release": "server.release"},
		Calls:  map[string][]string{"srv.mu.Lock": {"Acquire"}, "server.release: r.mu.Unlock": {"Release"}},
	}
	mustGenerate(t, model, "Locks")
}

// A call that passes a variable and an address into it names one variable
// two ways in the function it runs, which could change one through the
// other, so following it is refused. A pointer sees what is written through
// the address, so a pointer beside an address into what it points at is
// followed.
func TestFollowingACallThatPassesAVariableAndItsAddressIsRefused(t *testing.T) {
	const decls = "type flags map[string]bool\n\ntype state struct {\n\tcurrent flags\n\tbuf     []byte\n}\n\nfunc helper(saved flags, slot *flags) {\n\t*slot = nil\n\tsaved[\"x\"] = true\n}\n\nfunc (saved flags) take(slot *flags) {\n\t*slot = nil\n\tsaved[\"x\"] = true\n}\n\nfunc (s *state) fill(buf *[]byte) {\n\t*buf = nil\n\ts.current = nil\n}\n\nfunc swap(st *state, slot *flags) {\n\t*slot = nil\n\tst.current[\"x\"] = true\n}\n\nfunc repoint(saved *state, slot **state) {\n\t*slot = nil\n\tsaved.current[\"x\"] = true\n}\n\nfunc wrapper(st *state, saved flags) {\n\thelper(saved, &st.current)\n}\n\nvar (\n\tglobal flags\n\tshared = &state{}\n)\n\n"
	dir := t.TempDir()
	file := filepath.Join(dir, "w.go")
	for _, tc := range []struct {
		body   string
		follow map[string]string
		refuse bool
	}{
		{"helper(current, &current)", map[string]string{"helper": "helper"}, true},
		{"helper(s.current, &s.current)", map[string]string{"helper": "helper"}, true},
		{"current.take(&current)", map[string]string{"current.take": "flags.take"}, true},
		{"p := &state{}; repoint(p, &p)", map[string]string{"repoint": "repoint"}, true},
		{"helper(global, &global)", map[string]string{"helper": "helper"}, true},
		{"wrapper(shared, shared.current)", map[string]string{"wrapper": "wrapper", "helper": "helper"}, true},
		{`func(saved flags, slot *flags) { *slot = nil; saved["x"] = true }(current, &current)`, nil, true},
		{"helper(current, &other)", map[string]string{"helper": "helper"}, false},
		{"s.fill(&s.buf)", map[string]string{"s.fill": "state.fill"}, false},
		{"swap(s, &s.current)", map[string]string{"swap": "swap"}, false},
	} {
		modelcheck.WriteTestFile(t, file, "package w\n"+decls+"func parent(s *state) {\ncurrent, other := flags{}, flags{}\n_, _ = current, other\n"+tc.body+"\n}\n", 0o600)
		model := modelcheck.Model{File: file, Function: "parent", Actors: []string{"Parent"}, Follow: tc.follow}
		_, err := modelcheck.Generate(model, "Hits")
		switch {
		case !tc.refuse && err != nil:
			t.Errorf("%s: want the call followed, got %v", tc.body, err)
		case tc.refuse && (err == nil || !strings.Contains(err.Error(), "passes both")):
			t.Errorf("%s: want the call refused, got %v", tc.body, err)
		case tc.refuse && tc.follow == nil && !strings.Contains(err.Error(), "move the function literal into a named function"):
			t.Errorf("%s: want the way out for a literal, got %v", tc.body, err)
		}
	}
	t.Run("imported variable through a followed function", func(t *testing.T) {
		dir := writeFiles(t, map[string]string{
			"go.mod":    "module example.com/w\n\ngo 1.24\n",
			"w.go":      "package w\n\ntype Flags map[string]bool\n\nvar Current Flags\n",
			"w_test.go": "package w_test\n\nimport \"example.com/w\"\n\nfunc helper(saved w.Flags, slot *w.Flags) {\n\t*slot = nil\n\tsaved[\"x\"] = true\n}\n\nfunc wrapper(saved w.Flags) {\n\thelper(saved, &w.Current)\n}\n\nfunc parent() {\n\twrapper(w.Current)\n}\n",
		})
		model := modelcheck.Model{File: filepath.Join(dir, "w_test.go"), Function: "parent", Actors: []string{"Parent"}, Follow: map[string]string{"wrapper": "wrapper", "helper": "helper"}}
		rejectedBy(t, model, "Hits", "passes both w.Current and &w.Current")
	})
}
