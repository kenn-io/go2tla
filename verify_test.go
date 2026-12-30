package modelcheck_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"go.kenn.io/go2tla"
)

func mustInspect(t *testing.T, file, function string) modelcheck.Outline {
	t.Helper()
	o, err := modelcheck.Inspect(file, function)
	if err != nil {
		t.Fatal(err)
	}
	return o
}

func mustInspectModel(t testing.TB, model modelcheck.Model) []modelcheck.Outline {
	t.Helper()
	outlines, err := modelcheck.InspectModel(model)
	if err != nil {
		t.Fatal(err)
	}
	return outlines
}

func mustGenerate(t *testing.T, model modelcheck.Model, module string) string {
	t.Helper()
	generated, err := modelcheck.Generate(model, module)
	if err != nil {
		t.Fatal(err)
	}
	return generated
}

func wantLastStep(t *testing.T, failure *modelcheck.Violation, description string, want ...string) {
	t.Helper()
	if len(failure.Steps) == 0 {
		t.Fatalf("want %s as the last step, got no steps", description)
	}
	last := failure.Steps[len(failure.Steps)-1]
	for _, part := range want {
		if !strings.Contains(last, part) {
			t.Errorf("want %s as the last step, missing %q in %s", description, part, last)
		}
	}
}

func mustBeUnfinished(t *testing.T, err error) *modelcheck.Unfinished {
	t.Helper()
	stopped, ok := errors.AsType[*modelcheck.Unfinished](err)
	if !ok {
		t.Fatalf("want the search stopped at its limit, got %v", err)
	}
	return stopped
}

func TestQueuedWorker(t *testing.T) {
	const source = "testdata/merge/merge.go"
	const contract = "examples/forge/Queue.tla"
	model := modelcheck.Model{
		File: source, Actors: []string{"Deferred", "Immediate"},
		Calls: map[string][]string{
			"r.acquire": {"Acquire"}, "release": {"Release"},
			"p.enqueue": {"Submit", "Accept"}, "r.supersede": {"Supersede"},
		},
		Conditions: map[string]string{
			"deferred": `self = "Deferred"`, "r.superseded": "superseded",
			"queued": "TRUE",
		},
	}
	modelcheck.Verify(t, model, contract)

	src, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	const lock = "\trelease := r.acquire()\n\tdefer release()\n"
	const guard = "\tif deferred && r.superseded {\n\t\treturn\n\t}\n"
	if !strings.Contains(string(src), lock+guard) {
		t.Fatal("fixture has no locked guard")
	}
	// Keep the real guard but move it outside the lock. There must be an
	// interleaving between its successful check and the worker's enqueue.
	model.File = writeSource(t, "merge.go", strings.Replace(string(src), lock+guard, guard+lock, 1))
	var failure *modelcheck.Violation
	err = modelcheck.Check(t.Context(), model, contract)
	if !errors.As(err, &failure) || failure.Name != "NoStaleSubmission" || !strings.Contains(err.Error(), "p.enqueue") {
		t.Fatalf("want stale submission from checking outside the lock, got %v", err)
	}
}

func TestCheckRequiresGeneratedBehaviorAndProperty(t *testing.T) {
	path := contract(t, "Queue", "")
	configPath := filepath.Join(filepath.Dir(path), "Queue.cfg")
	model := modelcheck.Model{File: "testdata/merge/merge.go", Actors: []string{"Deferred"}}
	for _, config := range []string{
		"INIT GoInit\nNEXT GoNext",
		"INIT GoInit\nNEXT GoNext\nINVARIANT INVARIANT",
		"INIT GoInit\nNEXT Actor1Step1\nCHECK_DEADLOCK FALSE\nINVARIANT NoStaleSubmission",
	} {
		modelcheck.WriteTestFile(t, configPath, config, 0600)
		if err := modelcheck.Check(t.Context(), model, path); err == nil || !strings.Contains(err.Error(), configPath+":") {
			t.Errorf("expected config validation to reject %q, got %v", config, err)
		}
	}
}

func TestProcessesRunDifferentFunctions(t *testing.T) {
	const source = "testdata/teardown/teardown.go"
	const contract = "testdata/teardown/Teardown.tla"
	const refused = "err := a.claim(); err != nil"
	model := modelcheck.Model{
		Actors: []string{"Launcher", "Teardown"},
		Processes: map[string]modelcheck.Process{
			"Launcher": {File: source, Function: "launch"},
			"Teardown": {File: source, Function: "teardown"},
		},
		Calls: map[string][]string{
			"a.claim": {"Claim"}, "a.release": {"Release"}, "w.start": {"Start"},
			"a.stopLaunches": {"StopLaunches"}, "a.resume": {"Resume"},
			"w.stopAll": {"StopAll"}, "w.remove": {"Remove"},
		},
		Conditions: map[string]string{refused: "~inflight"},
	}
	modelcheck.Verify(t, model, contract)

	// A launch that ignores a refused claim can start after teardown stopped
	// everything, so the pass above depends on the admission check.
	model.Conditions = map[string]string{refused: "FALSE"}
	var failure *modelcheck.Violation
	err := modelcheck.Check(t.Context(), model, contract)
	if !errors.As(err, &failure) || failure.Name != "NothingRunsAfterRemoval" || !strings.Contains(err.Error(), "w.start") {
		t.Fatalf("want a launch running after removal, got %v", err)
	}

	model.Processes["Observer"] = modelcheck.Process{File: source, Function: "launch"}
	if err := modelcheck.Check(t.Context(), model, contract); err == nil || !strings.Contains(err.Error(), `unknown actor "Observer"`) {
		t.Fatalf("want an error for a process without an actor, got %v", err)
	}
}

func loadModel(actors ...string) modelcheck.Model {
	return modelcheck.Model{
		File: "testdata/cache/cache.go", Function: "cache.get", Actors: actors,
		Calls:      map[string][]string{"load": {"Load"}},
		Assigns:    map[string][]string{"c.loaded": {"MarkLoaded"}},
		Conditions: map[string]string{"c.loaded": "loaded"},
	}
}

// The check modelcheck init starts for a mutex-guarded function, finished:
// two callers of a cache's get must load its value once.
func TestLoadOnce(t *testing.T) {
	const contract = "testdata/cache/LoadOnce.tla"
	model := loadModel("First", "Second")
	model.Sync = map[string]modelcheck.Primitive{"c.mu": {Kind: modelcheck.Mutex}}
	modelcheck.Verify(t, model, contract)

	// Control: without the lock both callers pass the check before either
	// loads, so the pass above depends on the lock.
	model.Sync = nil
	failure := modelcheck.ExpectViolation(t, model, contract, "AtMostOneLoad")
	wantLastStep(t, failure, "the second load", "load / Load", "loads: 1 -> 2")
}

func TestFunctionNamesAMethodByItsReceiver(t *testing.T) {
	model := modelcheck.Model{File: "testdata/cache/cache.go", Function: "get", Actors: []string{"First"}}
	rejectedBy(t, model, "LoadOnce", `"cache.get", "store.get"`)
	for _, selector := range []string{"cache.get", "(*cache).get"} {
		model.Function = selector
		if _, err := modelcheck.Generate(model, "LoadOnce"); err != nil {
			t.Errorf("Function %q: %v", selector, err)
		}
	}
}

func TestUnsupportedSyntaxIsReportedTogether(t *testing.T) {
	const code = "package worker\n\nfunc run(job any) {\n\tswitch job.(type) {\n\tcase func():\n\t}\n\tpanic(job)\n\tgoto end\nend:\n}\n"
	source := writeSource(t, "worker.go", code)
	_, err := modelcheck.Generate(modelcheck.Model{File: source, Function: "run", Actors: []string{"Worker"}}, "Jobs")
	if err == nil {
		t.Fatal("accepted a function with a type switch, a panic and a goto")
	}
	for _, want := range []string{"worker.go:4:2: type switch", "worker.go:7:2: call to panic", "worker.go:8:2: goto"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error does not report %q:\n%v", want, err)
		}
	}
}

func TestMistypedCallNamesTheCallInTheCode(t *testing.T) {
	model := modelcheck.Model{
		File: "testdata/merge/merge.go", Actors: []string{"Deferred"},
		Calls: map[string][]string{"request.Acquire": {"Acquire"}},
	}
	rejectedBy(t, model, "Queue", "the code calls r.acquire")
}

// outcome records how a test helper ended without ending this test.
type outcome struct {
	testing.TB
	ctx             context.Context
	skipped, failed bool
	message         string
	cleanups        []func()
}

type ended struct{}

func (o *outcome) Helper()      {}
func (o *outcome) Name() string { return "outcome" }

// Cleanup keeps f for run to call when the helper ends, as a test does.
func (o *outcome) Cleanup(f func()) { o.cleanups = append(o.cleanups, f) }
func (o *outcome) Context() context.Context {
	if o.ctx != nil {
		return o.ctx
	}
	return context.Background()
}
func (o *outcome) Skip(...any) { o.skipped = true; panic(ended{}) }
func (o *outcome) Fatal(args ...any) {
	o.failed, o.message = true, fmt.Sprint(args...)
	panic(ended{})
}
func (o *outcome) Fatalf(format string, args ...any) {
	o.failed, o.message = true, fmt.Sprintf(format, args...)
	panic(ended{})
}

func (o *outcome) run(f func(testing.TB)) {
	defer func() {
		for _, c := range slices.Backward(o.cleanups) {
			c()
		}
	}()
	defer func() {
		if r := recover(); r != nil {
			if _, ok := r.(ended); !ok {
				panic(r)
			}
		}
	}()
	f(o)
}

// A missing checker verifies nothing. That may skip on a developer's machine
// but must fail where the result gates a merge.
func TestMissingCheckerSkipsLocallyAndFailsInCI(t *testing.T) {
	model := modelcheck.Model{
		File: "testdata/cache/cache.go", Function: "cache.get", Actors: []string{"First"},
		Calls: map[string][]string{"load": {"Load"}},
	}
	const contract = "testdata/cache/LoadOnce.tla"
	t.Setenv("EVERYSTATE_BIN", filepath.Join(t.TempDir(), "everystate"))
	t.Setenv("CI", "")
	t.Setenv("MODELCHECK_REQUIRE_EVERYSTATE", "")

	if err := modelcheck.Check(t.Context(), model, contract); !errors.Is(err, modelcheck.ErrNoChecker) || !strings.Contains(err.Error(), "mise install") {
		t.Fatalf("want ErrNoChecker with the install step, got %v", err)
	}
	helpers := map[string]func(testing.TB){
		"Verify":          func(tb testing.TB) { modelcheck.Verify(tb, model, contract) },
		"ExpectViolation": func(tb testing.TB) { modelcheck.ExpectViolation(tb, model, contract, "AtMostOneLoad") },
	}
	for name, helper := range helpers {
		var local outcome
		local.run(helper)
		if !local.skipped || local.failed {
			t.Errorf("%s on a developer machine: skipped=%v failed=%v, want a skip", name, local.skipped, local.failed)
		}
		for _, required := range []string{"CI", "MODELCHECK_REQUIRE_EVERYSTATE"} {
			t.Setenv(required, "1")
			var gated outcome
			gated.run(helper)
			if gated.skipped || !gated.failed {
				t.Errorf("%s with %s set: skipped=%v failed=%v, want a failure", name, required, gated.skipped, gated.failed)
			}
			t.Setenv(required, "")
		}
	}
}

// flat lists the outline of a function and of every function literal its go
// statements start.
func flat(o modelcheck.Outline) []modelcheck.Outline {
	all := []modelcheck.Outline{o}
	for _, start := range o.Goroutines {
		if start.Body != nil {
			all = append(all, flat(*start.Body)...)
		}
	}
	return all
}

// Inspect tells an author what to type. Every key it lists must be one the
// generator matches, or the listing sends them to a binding that fails.
// guardsOnResult matches a branch guard on the result of a built-in call or
// on the state of a declared value.
var guardsOnResult = regexp.MustCompile(`\n  /\\ \(~?\(?(goResult\[self\]|\(?CASE self|goSync[0-9])`)

type inspectionTarget struct {
	file, function string
	follow         map[string]string
}

// Both inspection APIs list these functions without following any calls.
func plainTargets() []inspectionTarget {
	return []inspectionTarget{
		{"testdata/merge/merge.go", "merge", nil},
		{"testdata/teardown/teardown.go", "launch", nil},
		{"testdata/teardown/teardown.go", "teardown", nil},
		{"testdata/cache/cache.go", "cache.get", nil},
		{"testdata/loops/loops.go", "client.send", nil},
		{"testdata/loops/loops.go", "pool.closeAll", nil},
		{"testdata/loops/loops.go", "worker.handle", nil},
		{"testdata/loops/loops.go", "lockEach", nil},
		{unlocked, "state.each", nil},
		{unlocked, "state.use", nil},
		{unlocked, "state.reader", nil},
		{"testdata/callees/defers.go", "transfer", nil},
		{"testdata/callees/defers.go", "lockAll", nil},
		{"testdata/callees/literals.go", "counter.add", nil},
		{"testdata/callees/literals.go", "counter.drain", nil},
		{"testdata/callees/literals.go", "counter.reset", nil},
		{"testdata/callees/literals.go", "counter.seal", nil},
		{"testdata/callees/literals.go", "counter.check", nil},
		{"testdata/callees/values.go", "snap", nil},
	}
}

// Keep expectations independent of the maps handed to the generator.
type listedKey struct{ kind, key string }
type listedKeys map[listedKey]string

// The suffix prevents Call1 from matching the registration of Call10.
func (keys listedKeys) name(kind, key string) string {
	id := listedKey{kind, key}
	if keys[id] == "" {
		keys[id] = kind + strconv.Itoa(len(keys)) + "x"
	}
	return keys[id]
}

func (keys listedKeys) check(t *testing.T, function, generated string) {
	t.Helper()
	for id, action := range keys {
		used := strings.Contains(generated, action+"(self)")
		switch id.kind {
		case "whole":
			used = strings.Contains(generated, "("+action+")")
		case "Call":
			used = used || strings.Contains(generated, "register "+action)
		}
		if !used {
			t.Errorf("%s: %s key %q bound nothing", function, id.kind, id.key)
		}
	}
}

// Binding the parts of a condition instead must reach the same branch.
func checkConditionTerms(t *testing.T, base func() modelcheck.Model, outlines []modelcheck.Outline) {
	t.Helper()
	for _, o := range outlines {
		for _, condition := range o.Conditions {
			if len(condition.Terms) == 0 {
				continue
			}
			parts := base()
			if parts.Conditions == nil {
				parts.Conditions = map[string]string{}
			}
			for j, term := range condition.Terms {
				parts.Conditions[term] = "part" + strconv.Itoa(j)
			}
			generated := mustGenerate(t, parts, "Contract")
			for j, term := range condition.Terms {
				if !strings.Contains(generated, "part"+strconv.Itoa(j)) {
					t.Errorf("%s: term %q of %q bound nothing", o.Function, term, condition.Key)
				}
			}
		}
	}
}

func TestInspectListsKeysTheGeneratorAccepts(t *testing.T) {
	// Count the keys Inspect marks as impossible to bind.
	nested := map[string]int{
		"gate.wait":      1, // ctx.Done, called inside a case
		"server.relay":   1, // the receive inside the value sent
		"server.offer":   1, // s.next, called inside a case
		"server.forward": 1, // the receive a case sends
	}
	run := func(file string, functions ...string) {
		for _, function := range functions {
			t.Run(file+"/"+function, func(t *testing.T) {
				modelcheck.ParallelGo(t)
				checkInspection(t, file, mustInspect(t, file, function), nested[function])
			})
		}
	}
	for _, target := range plainTargets() {
		run(target.file, target.function)
	}
	run(channels, "queue.kick", "gate.wait", "gate.open", "limiter.run", "consumer.drain",
		"consumer.produce", "reader.current", "manager.begin", "manager.cancel", "server.loop",
		"server.submit", "server.relay", "pair.startLeft", "server.offer", "server.forward",
		"nest.spawn", "forms.each", "pair.both", "group.fanOut", "front.start",
		"relay.pump", "take", "batch.run", "batch.twice")
	run("testdata/callees/spawn.go", "pool.grow")
	// TestInspectRecognizesSyncTypes binds the other sync fixtures.
	run(guarded, "counter.addLater", "table.set", "table.lookup", "table.peek", "table.replace", "job.runLocal",
		"conn.sendHasty", "stream.closeSwap", "stream.closeRacy", "session.useStale", "session.useChecked", "session.release")
	run(lookalike, "vault.deposit")
}

func checkInspection(t *testing.T, file string, outline modelcheck.Outline, wantNested int) {
	t.Helper()
	function := outline.Function
	if len(outline.Calls)+len(outline.Channels)+len(outline.Goroutines) == 0 || len(outline.Unsupported) != 0 {
		t.Fatalf("%s: unexpected outline %+v", function, outline)
	}
	all := flat(outline)
	// Every go statement starts an actor, so the keys listed for a
	// function literal are reached too.
	base := func() modelcheck.Model {
		m := modelcheck.Model{
			File: file, Function: outline.Function, Actors: []string{"First"},
			Processes: map[string]modelcheck.Process{}, Go: map[string][]string{},
		}
		for _, o := range all {
			for _, start := range o.Goroutines {
				actor := "Started" + strconv.Itoa(len(m.Actors))
				m.Actors = append(m.Actors, actor)
				m.Go[start.Key] = []string{actor}
				// A named callee needs its function. Any function will do here.
				if !start.Literal {
					m.Processes[actor] = modelcheck.Process{File: file, Function: outline.Function}
				}
			}
		}
		return m
	}
	keys := listedKeys{}
	model := base()
	model.Calls, model.Assigns, model.Conditions = map[string][]string{}, map[string][]string{}, map[string]string{}
	// A sync type Inspect recognized gets its meaning from the Sync entry
	// Inspect names for it. Its calls and the branches on their results
	// are then not bound by hand.
	builtin := map[string]string{}
	for _, o := range all {
		for _, site := range o.Sync {
			if site.Kind == "" {
				continue
			}
			if model.Sync == nil {
				model.Sync = map[string]modelcheck.Primitive{}
			}
			model.Sync[site.Key] = modelcheck.Primitive{Kind: site.Kind}
		}
	}
	readsResult := false
	model.Sends, model.Receives, model.Closes = map[string][]string{}, map[string][]string{}, map[string][]string{}
	fields := map[string]map[string][]string{"send": model.Sends, "receive": model.Receives, "close": model.Closes}
	// A key marked as nested must be refused when bound, and is left out
	// of the model that binds every other key.
	nested := 0
	refused := func(key string, change func(*modelcheck.Model)) {
		nested++
		wrong := base()
		change(&wrong)
		if _, err := modelcheck.Generate(wrong, "Contract"); err == nil {
			t.Errorf("%s: %s is reported as nested but can be bound", function, key)
		}
	}
	for _, o := range all {
		for _, call := range o.Calls {
			if call.Nested {
				refused(call.Key, func(m *modelcheck.Model) { m.Calls = map[string][]string{call.Key: {"Call"}} })
				continue
			}
			if _, declared := model.Sync[call.Sync]; declared {
				builtin[call.Key] = call.Sync
				continue
			}
			if call.Sync != "" {
				t.Errorf("%s: call %s names the Sync entry %q, which Inspect does not list", function, call.Key, call.Sync)
			}
			// A close is offered twice, as the call "close" and by its
			// channel. One close cannot be bound both ways, so the call
			// is bound on its own.
			if call.Key == "close" {
				alone := base()
				alone.Calls = map[string][]string{"close": {"CloseCall"}}
				if generated, err := modelcheck.Generate(alone, "Contract"); err != nil || !strings.Contains(generated, "CloseCall") {
					t.Errorf("%s: call key \"close\" bound nothing: %v", function, err)
				}
				continue
			}
			model.Calls[call.Key] = []string{keys.name("Call", call.Key)}
		}
		for _, site := range o.Channels {
			if site.Nested {
				refused(site.Key, func(m *modelcheck.Model) { m.Receives = map[string][]string{site.Key: {"Receive"}} })
				continue
			}
			fields[site.Op][site.Key] = []string{keys.name(site.Op, site.Key)}
		}
		for _, assign := range o.Assigns {
			model.Assigns[assign.Key] = []string{keys.name("Assign", assign.Key)}
		}
		for _, condition := range o.Conditions {
			// A branch on the result of a built-in call follows that result.
			if _, declared := model.Sync[condition.Sync]; declared {
				readsResult = true
				continue
			}
			model.Conditions[condition.Key] = keys.name("whole", condition.Key)
		}
	}
	if nested != wantNested {
		t.Errorf("%s: %d keys are reported as nested, want %d", function, nested, wantNested)
	}
	generated, err := modelcheck.Generate(model, "Contract")
	if err != nil {
		t.Fatalf("%s: binding every listed key: %v", function, err)
	}
	keys.check(t, function, generated)
	for key, entry := range builtin {
		// The step is named by the Go call and the operation it is.
		if !strings.Contains(generated, " "+key+" / ") && !strings.Contains(generated, " "+key+"(") && !strings.Contains(generated, "defer "+key) {
			t.Errorf("%s: Sync entry %q gave %s no step", function, entry, key)
		}
	}
	// A branch is a guard line. The step that stores a result also
	// mentions goResult, so look for the guard itself.
	if readsResult && !guardsOnResult.MatchString(generated) {
		t.Errorf("%s: no branch reads the result Sync gives it", function)
	}
	for key, actors := range model.Go {
		if !strings.Contains(generated, "go "+key+" (starts "+actors[0]+")") {
			t.Errorf("%s: go key %q started nothing", function, key)
		}
	}
	// The key that names a literal's function must start the same actor.
	named := base()
	for _, o := range all {
		for _, start := range o.Goroutines {
			if start.Qualified != "" {
				named.Go[start.Qualified] = named.Go[start.Key]
				delete(named.Go, start.Key)
			}
		}
	}
	generated, err = modelcheck.Generate(named, "Contract")
	if err != nil {
		t.Fatalf("%s: naming every literal by its function: %v", function, err)
	}
	for key, actors := range named.Go {
		if !strings.Contains(generated, "go "+key[strings.LastIndexByte(key, ' ')+1:]+" (starts "+actors[0]+")") {
			t.Errorf("%s: go key %q started nothing", function, key)
		}
	}
	checkConditionTerms(t, base, all)
}

// An assignment is how code under a lock changes shared state. Bound, it is a
// step of its own, after the call on its right side.
func TestAssignmentRunsItsActionAfterTheCallItStores(t *testing.T) {
	const stored = `VARIABLES loads, value, loaded
vars == <<loads, value, loaded>>
Init == loads = 0 /\ value = "none" /\ loaded = FALSE
Load(self) == loads' = 1 /\ UNCHANGED <<value, loaded>>
Store(self) == value' = (IF loads = 1 THEN "loaded" ELSE "early") /\ UNCHANGED <<loads, loaded>>
MarkLoaded(self) == loaded' = TRUE /\ UNCHANGED <<loads, value>>
StoresWhatWasLoaded == value # "early"
MarkedOnlyOnceStored == loaded => value = "loaded"
`
	model := loadModel("First")
	model.Assigns["c.value"] = []string{"Store"}
	modelcheck.Verify(t, model, contract(t, "Stored", stored, "StoresWhatWasLoaded", "MarkedOnlyOnceStored"))

	model.Assigns["c.missing"] = []string{"Store"}
	rejectedBy(t, model, "Stored", `assignment to "c.missing" not found`)
}

// check runs Check and treats a missing checker as Verify does: it skips the
// test on a developer machine, and in CI the test goes on to fail.
func check(t *testing.T, ctx context.Context, model modelcheck.Model, contract string, opts ...modelcheck.Option) error {
	t.Helper()
	err := modelcheck.Check(ctx, model, contract, opts...)
	if errors.Is(err, modelcheck.ErrNoChecker) && os.Getenv("CI") == "" && os.Getenv("MODELCHECK_REQUIRE_EVERYSTATE") == "" {
		t.Skip(err)
	}
	return err
}

// counting is a contract whose only action counts upward for ever, so any
// loop the model leaves unbound gives the checker a search with no end.
const counting = `EXTENDS Naturals
VARIABLES count
vars == <<count>>
Init == count = 0
Count(self) == count' = count + 1
NeverNegative == count >= 0
`

func checkCounting(t *testing.T, ctx context.Context, model modelcheck.Model) error {
	t.Helper()
	return check(t, ctx, model, contract(t, "Counting", counting, "NeverNegative"), modelcheck.MaxStates(1000))
}

func unboundedCloseModel() modelcheck.Model {
	return modelcheck.Model{
		File: "testdata/loops/loops.go", Function: "pool.closeAll", Actors: []string{"Closer"},
		Calls: map[string][]string{"c.close": {"Count"}},
	}
}

// A search with no end stops by itself at the default limit, and the error
// names the loop to bind. Without the limit this check runs until its context
// is cancelled.
func TestSearchWithNoEndStopsAtTheDefaultLimit(t *testing.T) {
	path := contract(t, "Counting", counting, "NeverNegative")
	model := unboundedCloseModel()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	err := check(t, ctx, model, path)
	stopped := mustBeUnfinished(t, err)
	if _, violation := errors.AsType[*modelcheck.Violation](err); violation || errors.Is(err, modelcheck.ErrNoChecker) {
		t.Errorf("a stopped search is neither a counterexample nor a missing checker: %v", err)
	}
	if stopped.Limit != 100_000 || stopped.States <= 100_000 {
		t.Errorf("want more than the default limit of 100000 states, got limit %d and %d states", stopped.Limit, stopped.States)
	}
	// docs/reference.md shows this error. If the generator adds or drops a
	// step for a range loop, these numbers move and so must the reference.
	if stopped.States != 100_001 || stopped.Depth != 62_500 {
		t.Errorf("want 100001 states 62500 steps deep, as docs/reference.md shows, got %d states %d steps deep", stopped.States, stopped.Depth)
	}
	for _, want := range []string{
		fmt.Sprintf("was stopped after %d distinct states, %d steps from the initial state", stopped.States, stopped.Depth),
		"The limit is 100000 states.",
		"These loops have a condition the contract does not bind.",
		"\n  testdata/loops/loops.go:30:2  pool.closeAll  range conns\n",
		"modelcheck.MaxStates",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("want %q in the error:\n%v", want, err)
		}
	}

	// Both helpers fail the test with that message. Neither skips it.
	for name, helper := range map[string]func(testing.TB){
		"Verify":          func(tb testing.TB) { modelcheck.Verify(tb, model, path) },
		"ExpectViolation": func(tb testing.TB) { modelcheck.ExpectViolation(tb, model, path, "NeverNegative") },
	} {
		got := outcome{ctx: ctx}
		got.run(helper)
		if !got.failed || got.skipped || got.message != err.Error() {
			t.Errorf("%s: failed=%v skipped=%v, want a failure with Check's message, got:\n%s", name, got.failed, got.skipped, got.message)
		}
	}
}

// The error lists the loops of every selected function with what the model
// says about each, and leaves out a loop in a closure.
func TestStoppedSearchListsEveryLoopWithItsBinding(t *testing.T) {
	const file = "testdata/loops/loops.go"
	model := modelcheck.Model{
		File: file, Function: "client.send", Actors: []string{"Sender", "Closer", "Drainer"},
		Processes: map[string]modelcheck.Process{
			"Closer":  {File: file, Function: "pool.closeAll"},
			"Drainer": {File: file, Function: "queue.drain"},
		},
		Calls:      map[string][]string{"c.try": {"Count"}, "c.close": {"Count"}, "q.handle": {"Count"}},
		Conditions: map[string]string{"range conns": "count < 1"},
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	err := checkCounting(t, ctx, model)
	stopped := mustBeUnfinished(t, err)
	var loops []string
	for _, l := range stopped.Loops {
		loops = append(loops, fmt.Sprintf("%s %d:%d %q %q", l.Function, l.Pos.Line, l.Pos.Column, l.Key, l.Bound))
	}
	want := []string{`client.send 11:14 "i < attempts" ""`, `pool.closeAll 30:2 "range conns" "count < 1"`, `queue.drain 82:2 "" ""`}
	if !slices.Equal(loops, want) {
		t.Errorf("want %q, got %q", want, loops)
	}
	for _, want := range []string{
		"These loops have a condition the contract does not bind. If the search should end, bind the key in Model.Conditions, so the contract says when the loop ends:\n  testdata/loops/loops.go:11:14  client.send  i < attempts\n",
		"These loops have no condition to bind. Each ends only at a return, a break, or a continue to an outer loop inside it, so check that Model.Conditions binds the condition around it. A loop with none of these never ends, and the contract must stop what it changes:\n  testdata/loops/loops.go:82:2  queue.drain  for\n",
		"These loops are bound, so the contract decides when each ends, through what the model reads or through a branch inside the loop:\n  testdata/loops/loops.go:30:2  pool.closeAll  range conns  bound to  count < 1\n",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("want %q in the error:\n%v", want, err)
		}
	}
}

// The generator reads && one operand at a time once any of them is bound,
// so binding q.next() limits a loop on q.next() && !stop. The error lists
// that loop as bound, with the one binding that limits it.
func TestStoppedSearchShowsAPartlyBoundLoopAsBound(t *testing.T) {
	const file = "testdata/loops/loops.go"
	model := modelcheck.Model{
		File: file, Function: "pool.closeAll", Actors: []string{"Closer", "Drainer"},
		Processes:  map[string]modelcheck.Process{"Drainer": {File: file, Function: "queue.drainUntil"}},
		Calls:      map[string][]string{"c.close": {"Count"}, "q.handle": {"Count"}},
		Conditions: map[string]string{"q.next()": "count < 3"},
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	err := checkCounting(t, ctx, model)
	if want := "\n  testdata/loops/loops.go:113:6  queue.drainUntil  q.next() && !stop  bound to  q.next(): count < 3\n"; err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("want %q in the error, got %v", want, err)
	}

	// With both operands bound, the model reads them in two steps, and the
	// error lists them that way: the two expressions are never one formula.
	model.Conditions["stop"] = "count >= 3"
	err = checkCounting(t, ctx, model)
	if want := "  q.next() && !stop  bound to  q.next(): count < 3, then stop: count >= 3\n"; err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("want %q in the error, got %v", want, err)
	}
	delete(model.Conditions, "stop")

	// Alone, the drainer's loop ends, so its search does too.
	model.Actors, model.File, model.Function = []string{"Drainer"}, file, "queue.drainUntil"
	delete(model.Calls, "c.close")
	modelcheck.Verify(t, model, contract(t, "Counting", counting, "NeverNegative"), modelcheck.MaxStates(1000))
}

// A loop bound to an expression that stays true runs for ever. The error
// shows the expression, because nothing else in it points at that loop.
func TestStoppedSearchShowsABindingThatNeverEnds(t *testing.T) {
	model := unboundedCloseModel()
	model.Conditions = map[string]string{"range conns": "count >= 0"}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	err := checkCounting(t, ctx, model)
	if want := "\n  testdata/loops/loops.go:30:2  pool.closeAll  range conns  bound to  count >= 0\n"; err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("want %q in the error, got %v", want, err)
	}
	if err != nil && strings.Contains(err.Error(), "does not bind") {
		t.Errorf("no loop here is unbound:\n%v", err)
	}
}

// Without a loop every actor stops, so a search over the limit is a large
// model, not an endless one. The error must not send the author to a loop.
func TestStoppedSearchWithoutALoopIsALargeModel(t *testing.T) {
	model := modelcheck.Model{
		File: "testdata/loops/loops.go", Function: "worker.handle", Actors: []string{"First", "Second", "Third"},
		Calls: map[string][]string{"w.log": {"Count"}},
	}
	err := check(t, t.Context(), model, contract(t, "Counting", counting, "NeverNegative"), modelcheck.MaxStates(50))
	stopped, ok := errors.AsType[*modelcheck.Unfinished](err)
	if !ok || len(stopped.Loops) != 0 || !strings.Contains(err.Error(), "The selected functions have no loop") || strings.Contains(err.Error(), "These loops") {
		t.Errorf("want a stop that blames the size of a model with no loop, got %v", err)
	}
	if err := check(t, t.Context(), model, contract(t, "Counting", counting, "NeverNegative")); err != nil {
		t.Errorf("want the same model to pass under the default limit, got %v", err)
	}

	// A search stopped while the initial states are built blames Init.
	const wide = `EXTENDS Naturals
VARIABLES count
vars == <<count>>
Init == count \in 0..500
Count(self) == count' = count
NeverNegative == count >= 0
`
	err = check(t, t.Context(), model, contract(t, "Wide", wide, "NeverNegative"), modelcheck.MaxStates(100))
	if want := "The limit is 100 states. Init alone allows more states than that."; err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("want %q in the error, got %v", want, err)
	}

	// The search stops while it builds the initial states, not after: a
	// million of them stop at the eleventh under a limit of ten.
	const million = `EXTENDS Naturals
VARIABLES a, b, c
vars == <<a, b, c>>
Init == a \in 1..100 /\ b \in 1..100 /\ c \in 1..100
Count(self) == UNCHANGED vars
NeverNegative == a >= 0
`
	err = check(t, t.Context(), model, contract(t, "Million", million, "NeverNegative"), modelcheck.MaxStates(10))
	if stopped, ok := errors.AsType[*modelcheck.Unfinished](err); !ok || stopped.States != 11 || stopped.Depth != 0 {
		t.Errorf("want the search stopped at the eleventh initial state, got %v", err)
	}
	// A contract's rule broken in an initial state before the limit is
	// reached is reported, though Init has more states than the limit. A
	// limit that stops the search before such a state hides it, and the
	// search is unfinished.
	err = check(t, t.Context(), model, contract(t, "Million", million+"Never == a > 100\n", "Never"), modelcheck.MaxStates(10))
	if v, ok := errors.AsType[*modelcheck.Violation](err); !ok || v.Name != "Never" || v.Status != "invariant-init" {
		t.Errorf("want the contract's rule Never broken in the first initial state, got %v", err)
	}
	err = check(t, t.Context(), model, contract(t, "Million", million+"Small == a < 50\n", "Small"), modelcheck.MaxStates(10))
	if _, ok := errors.AsType[*modelcheck.Unfinished](err); !ok {
		t.Errorf("want the search stopped before it reaches a state that breaks Small, got %v", err)
	}
}

// The generator leaves out a loop it cannot reach, so the error does too.
func TestStoppedSearchLeavesOutALoopThatCannotRun(t *testing.T) {
	model := modelcheck.Model{
		File: "testdata/loops/loops.go", Function: "queue.stopEarly", Actors: []string{"Stopper"},
		Calls: map[string][]string{"q.handle": {"Count"}},
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	err := checkCounting(t, ctx, model)
	stopped := mustBeUnfinished(t, err)
	if len(stopped.Loops) != 1 || stopped.Loops[0].Key != "range items" || strings.Contains(err.Error(), "q.next()") {
		t.Errorf("want only the loop that can run, got %+v", stopped.Loops)
	}

	// Actors that name the same function another way add no loop.
	absolute, err := filepath.Abs(model.File)
	if err != nil {
		t.Fatal(err)
	}
	model.Actors = append(model.Actors, "Other", "Dotted", "Abs")
	model.Processes = map[string]modelcheck.Process{
		"Other":  {File: model.File, Function: "(*queue).stopEarly"},
		"Dotted": {File: "./" + model.File, Function: "queue.stopEarly"},
		"Abs":    {File: absolute, Function: "queue.stopEarly"},
	}
	err = checkCounting(t, ctx, model)
	if stopped, ok := errors.AsType[*modelcheck.Unfinished](err); !ok || len(stopped.Loops) != 1 {
		t.Errorf("want the loop listed once, got %v", err)
	}
}

// A loop with no condition and nothing inside that leaves it runs for ever.
// The error does not invent a branch to bind: it says the contract must stop
// what the loop changes.
func TestStoppedSearchExplainsALoopThatNeverLeaves(t *testing.T) {
	model := modelcheck.Model{
		File: "testdata/loops/loops.go", Function: "queue.pump", Actors: []string{"Pumper"},
		Calls: map[string][]string{"q.handle": {"Count"}},
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	err := checkCounting(t, ctx, model)
	for _, want := range []string{
		"A loop with none of these never ends, and the contract must stop what it changes:\n  testdata/loops/loops.go:",
		"  queue.pump  for\n",
	} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want %q in the error, got %v", want, err)
		}
	}
}

// A loop on the condition true has nothing to bind, though that condition
// resolves. It is listed like a for with no condition.
func TestStoppedSearchListsALoopOnTrue(t *testing.T) {
	model := modelcheck.Model{
		File: "testdata/loops/loops.go", Function: "queue.spin", Actors: []string{"Spinner"},
		Calls: map[string][]string{"q.handle": {"Count"}},
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	err := checkCounting(t, ctx, model)
	if want := "\n  testdata/loops/loops.go:92:2  queue.spin  for\n"; err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("want %q in the error, got %v", want, err)
	}
}

// A search that ends is not affected by a limit it stays within. The model
// below has 27 states, a count that changes when the generator adds or drops a
// step.
func TestSearchThatEndsWithinTheLimitIsUnaffected(t *testing.T) {
	const closing = closingSteps + `AtMostTwo == closed <= 2
AtMostOne == closed <= 1
`
	path := contract(t, "Closing", closing, "AtMostTwo")
	model := closingModel()
	if err := check(t, t.Context(), model, path, modelcheck.MaxStates(27)); err != nil {
		t.Errorf("want a pass with a limit equal to the number of states, got %v", err)
	}
	err := check(t, t.Context(), model, path, modelcheck.MaxStates(26))
	if stopped, ok := errors.AsType[*modelcheck.Unfinished](err); !ok || stopped.Limit != 26 || stopped.States != 27 {
		t.Errorf("want the search stopped at its 27th state by a limit of 26, got %v", err)
	}
	// Both helpers pass the limit on to Check.
	for name, helper := range map[string]func(testing.TB){
		"Verify": func(tb testing.TB) { modelcheck.Verify(tb, model, path, modelcheck.MaxStates(26)) },
		"ExpectViolation": func(tb testing.TB) {
			modelcheck.ExpectViolation(tb, model, contract(t, "Closing", closing, "AtMostOne"), "AtMostOne", modelcheck.MaxStates(2))
		},
	} {
		var got outcome
		got.run(helper)
		if !got.failed || !strings.Contains(got.message, "was stopped after") {
			t.Errorf("%s with a low limit: want the search stopped, got failed=%v %q", name, got.failed, got.message)
		}
	}

	// A counterexample found inside the limit is still the result.
	failure := modelcheck.ExpectViolation(t, model, contract(t, "Closing", closing, "AtMostOne"), "AtMostOne", modelcheck.MaxStates(27))
	if closes := strings.Count(strings.Join(failure.Steps, "\n"), "c.close / Close"); closes != 2 {
		t.Errorf("want two closes in the counterexample, got %d:\n%v", closes, failure)
	}
}

// A model that ends but has more states than the default limit needs
// MaxStates. This one has 180,009 states, the number docs/reference.md gives.
func TestMaxStatesRaisesOrRemovesTheLimit(t *testing.T) {
	const closing = `EXTENDS Naturals
VARIABLES closed, finished
vars == <<closed, finished>>
Init == closed = 0 /\ finished = FALSE
Close(self) == closed' = (IF closed < 20000 THEN closed + 1 ELSE closed) /\ UNCHANGED finished
Done(self) == finished' = TRUE /\ UNCHANGED closed
NeverNegative == closed >= 0
`
	path := contract(t, "Closing", closing, "NeverNegative")
	model := closingModel()
	if _, stopped := errors.AsType[*modelcheck.Unfinished](check(t, t.Context(), model, path)); !stopped {
		t.Fatal("want a model of 180,009 states stopped by the default limit")
	}
	if _, stopped := errors.AsType[*modelcheck.Unfinished](check(t, t.Context(), model, path, modelcheck.MaxStates(180_008))); !stopped {
		t.Error("want a model of 180,009 states stopped by a limit of 180,008")
	}
	for name, option := range map[string]modelcheck.Option{"MaxStates(0)": modelcheck.MaxStates(0), "MaxStates(180_009)": modelcheck.MaxStates(180_009)} {
		if err := check(t, t.Context(), model, path, option); err != nil {
			t.Errorf("%s: want a pass, got %v", name, err)
		}
	}
	if err := check(t, t.Context(), model, path, modelcheck.MaxStates(-1)); err == nil || !strings.Contains(err.Error(), "MaxStates(-1)") {
		t.Errorf("want a negative limit rejected, got %v", err)
	}
}

// A property is still checked on a search the limit stopped. Without fairness
// a behaviour may stop at any state, so a liveness rule that needs more than
// the limit allows fails as it would in the whole model. With fairness that
// forces the count to grow, the part searched holds no counterexample, and the
// result is the stopped search.
func TestPropertiesOnAStoppedSearch(t *testing.T) {
	const live = counting + `EventuallyHuge == <>(count > 100000000)
FairlyHuge == WF_vars(count' = count + 1) => <>(count > 100000000)
`
	model := unboundedCloseModel()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	cfg := func(property string) string {
		path := contract(t, "Live", live)
		modelcheck.WriteTestFile(t, strings.TrimSuffix(path, ".tla")+".cfg", "INIT GoInit\nNEXT GoNext\nINVARIANT NeverNegative\nPROPERTY "+property+"\n", 0o600)
		return path
	}
	err := check(t, ctx, model, cfg("EventuallyHuge"), modelcheck.MaxStates(1000))
	if v, ok := errors.AsType[*modelcheck.Violation](err); !ok || v.Status != "liveness" || v.Name != "EventuallyHuge" {
		t.Errorf("want a liveness counterexample for EventuallyHuge, got %v", err)
	}
	err = check(t, ctx, model, cfg("FairlyHuge"), modelcheck.MaxStates(1000))
	if _, ok := errors.AsType[*modelcheck.Unfinished](err); !ok {
		t.Errorf("want FairlyHuge reported as a stopped search, got %v", err)
	}
}

// A stopped search is told from a finished one by the states left on the
// checker's queue. A checker whose verdict lacks that count must fail the
// check, not pass it.
func TestVerdictWithoutAQueueCountIsAnError(t *testing.T) {
	fake := filepath.Join(t.TempDir(), "everystate")
	script := "#!/bin/sh\necho '{\"status\":\"ok\",\"distinct\":5,\"depth\":3}'\n"
	modelcheck.WriteTestFile(t, fake, script, 0o700)
	t.Setenv("EVERYSTATE_BIN", fake)
	model := unboundedCloseModel()
	path := contract(t, "Counting", counting, "NeverNegative")
	if err := modelcheck.Check(t.Context(), model, path); err == nil || !strings.Contains(err.Error(), "has no queue count") {
		t.Errorf("want a verdict with no queue count refused, got %v", err)
	}
	// With no limit in force the count decides nothing.
	if err := modelcheck.Check(t.Context(), model, path, modelcheck.MaxStates(0)); err != nil {
		t.Errorf("want the same verdict accepted with no limit, got %v", err)
	}
}

// InspectModel lists the functions a model follows. Every key it lists must
// be one the generator matches: in a followed function, whose keys are
// spelled as the caller spells them, and as a key limited to one function.
func TestInspectModelListsKeysTheGeneratorAccepts(t *testing.T) {
	bump := map[string]string{"c.bump": "counter.bump"}
	helpers := map[string]string{"st.lookup": "issuer.lookup", "r.reserve": "resolver.reserve", "r.publish": "resolver.publish"}
	followedTargets := []inspectionTarget{
		{"testdata/callees/resolver.go", "resolver.get", helpers},
		{"testdata/callees/resolver.go", "resolver.refresh", map[string]string{"r.reserve": "reserve", "resolver.refresh: r.publish": "resolver.publish"}},
		{"testdata/callees/values.go", "peek", map[string]string{"late": "late"}},
		{"testdata/callees/values.go", "keep", map[string]string{"reset": "reset"}},
		{"testdata/callees/values.go", "through", map[string]string{"(*flags).test": "flags.test"}},
		{"testdata/callees/twice.go", "counter.bumpTwice", bump},
		{"testdata/callees/twice.go", "start", map[string]string{"start: c.retry": "counter.retry", "c.bump": "counter.bump"}},
	}
	for _, target := range append(plainTargets(), followedTargets...) {
		model := func() modelcheck.Model {
			return modelcheck.Model{
				File: target.file, Function: target.function, Actors: []string{"First"}, Follow: target.follow,
				Calls: map[string][]string{}, Assigns: map[string][]string{}, Conditions: map[string]string{},
			}
		}
		outlines := mustInspectModel(t, model())
		if outlines[0].Function != target.function || len(outlines[0].Calls) == 0 {
			t.Fatalf("%s: unexpected outline %+v", target.function, outlines[0])
		}
		followed := map[string]bool{}
		for _, o := range outlines[1:] {
			followed[o.Call] = true
		}
		if len(followed) != len(target.follow) {
			t.Errorf("%s: follows %v, but the outlines are for %v", target.function, target.follow, followed)
		}
		for _, scoped := range []bool{false, true} {
			bound := model()
			keys := listedKeys{}
			for _, o := range outlines {
				if len(o.Unsupported) != 0 {
					t.Fatalf("%s: unexpected outline %+v", o.Function, o)
				}
				key := func(name string, ambiguous bool) string {
					if scoped || ambiguous {
						return o.Function + ": " + name
					}
					return name
				}
				for _, call := range o.Calls {
					want, follows := target.follow[o.Function+": "+call.Key]
					if !follows {
						want, follows = target.follow[call.Key]
					}
					switch {
					case call.Nested:
						t.Errorf("%s: %s is reported as nested", o.Function, call.Key)
					case follows:
						// A followed call is offered the function it follows.
						if !slices.ContainsFunc(call.Follow, func(offer string) bool { return strings.HasSuffix(offer, want) }) {
							t.Errorf("%s: %s follows %s, but Inspect offers %v", o.Function, call.Key, want, call.Follow)
						}
					default:
						name := key(call.Key, call.Ambiguous)
						bound.Calls[name] = []string{keys.name("Call", name)}
					}
				}
				for _, assign := range o.Assigns {
					if assign.Variables > 1 {
						t.Errorf("%s: %s names %d variables", o.Function, assign.Key, assign.Variables)
					}
					name := key(assign.Key, assign.Ambiguous)
					bound.Assigns[name] = []string{keys.name("Assign", name)}
				}
				for _, condition := range o.Conditions {
					name := key(condition.Key, false)
					bound.Conditions[name] = keys.name("whole", name)
				}
			}
			generated, err := modelcheck.Generate(bound, "Contract")
			if err != nil {
				t.Fatalf("%s: binding every listed key (limited to its function: %v): %v", target.function, scoped, err)
			}
			keys.check(t, target.function, generated)
		}
		checkConditionTerms(t, model, outlines)
	}
}
