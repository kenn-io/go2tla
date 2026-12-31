package engine

import (
	"errors"
	"flag"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"go.kenn.io/go2tla/internal/record"
)

// The controls for Conform. Each takes a fixture under internal/conformance,
// whose own test holds the callers and passes with the model as generated.
// The control records that test's runs, checks they conform to the model
// here, and then breaks the model on purpose: it edits the text of the
// generated module, as a wrong translation would have written it. The same
// recording must then be refused, at the step that shows the fault.

const conformance = "../conformance/"

func counterModel() Model {
	return Model{
		File: conformance + "counter/counter.go", Function: "counter.add", Actors: []string{"First", "Second"},
		Assigns: map[string][]string{"n": {"Read"}, "c.n": {"Write"}},
		Sync:    map[string]Primitive{"c.mu": {Kind: Mutex}},
	}
}

func mustPrepare(t *testing.T, model Model, contract string) *prepared {
	t.Helper()
	p, err := prepare(model, contract)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// recordings prepares a model and records the runs of a fixture's test.
func recordings(t *testing.T, model Model, contract, test string) (*prepared, []record.Recording) {
	t.Helper()
	p := mustPrepare(t, model, contract)
	recs, err := p.recordRuns(t.Context(), filepath.Dir(contract), test)
	if err != nil {
		t.Fatal(err)
	}
	return p, recs
}

// A failed recording must explain why the test run cannot be used.
func recordingError(t *testing.T, p *prepared, dir, test string, want ...string) {
	t.Helper()
	_, err := p.recordRuns(t.Context(), dir, test)
	for _, part := range want {
		if err == nil || !strings.Contains(err.Error(), part) {
			t.Fatalf("%s: want a recording error containing %q, got %v", test, part, err)
		}
	}
}

// conforms requires every recording to be a run the module allows.
func conforms(t *testing.T, p *prepared, recs []record.Recording) {
	t.Helper()
	for _, rec := range recs {
		if err := p.judge(t.Context(), p.source, rec); err != nil {
			unchecked(t, err)
			t.Fatalf("the model as generated does not allow the run %q, so the control would prove nothing: %v", rec.Run, err)
		}
	}
}

// broken replaces old in the generated module and fails when it is not
// there, so a control cannot pass on a module nobody changed.
func broken(t *testing.T, source, old, new string) string {
	t.Helper()
	if !strings.Contains(source, old) {
		t.Fatalf("the generated module no longer has %q:\n%s", old, source)
	}
	return strings.ReplaceAll(source, old, new)
}

// refused requires the module to refuse a recording, and returns why.
func refused(t *testing.T, p *prepared, source string, rec record.Recording) *Mismatch {
	t.Helper()
	err := p.judge(t.Context(), source, rec)
	mismatch, ok := errors.AsType[*Mismatch](err)
	if !ok {
		if err != nil {
			unchecked(t, err)
		}
		t.Fatalf("want the run %q refused, got %v", rec.Run, err)
	}
	return mismatch
}

func TestCounterConformance(t *testing.T) {
	p, recs := recordings(t, counterModel(), conformance+"counter/StaleWrite.tla", "TestAddConforms")
	if len(recs) != 2 || recs[0].Run != "one at a time: First, then Second" || recs[1].Run != "one at a time: Second, then First" {
		t.Fatalf("want one run for each actor going first, got %+v", recs)
	}

	// A model that forgets what Unlock does leaves the mutex held, so the
	// second caller's Lock, which the code did take, is a step it cannot take.
	t.Run("forgets the unlock", func(t *testing.T) {
		conforms(t, p, recs)
		forgetful := broken(t, p.source, "  /\\ GoSyncOp2(self)\n  /\\ UNCHANGED goDeferred\n", "  /\\ UNCHANGED <<vars, goDeferred, goSync>>\n")
		mismatch := refused(t, p, forgetful, recs[0])
		if mismatch.Actor != "Second" || !strings.HasSuffix(mismatch.Step, "c.mu.Lock / Mutex.Lock") || !strings.HasSuffix(mismatch.Pos, "counter.go:15:2") {
			t.Errorf("want Second's Lock named, got %+v", mismatch)
		}
		// What First did is listed, down to the Unlock the model forgot.
		if len(mismatch.Steps) != 5 || !strings.Contains(mismatch.Steps[3], "First") || !strings.HasSuffix(mismatch.Steps[3], "c.mu.Unlock / Mutex.Unlock") {
			t.Errorf("want First's five steps before it, got %q", mismatch.Steps)
		}
		text := mismatch.Error()
		for _, want := range []string{`in the run "one at a time: First, then Second"`, "Second at ", "recorded before it:", "   4  First  "} {
			if !strings.Contains(text, want) {
				t.Errorf("want %q in the message:\n%s", want, text)
			}
		}
	})

	// A contract can fail before the run starts or break an invariant
	// during an allowed run. Neither is a mismatch with the recording.
	for _, tc := range []struct {
		name, module, init, rule, predicate, want string
	}{
		{"breaks an invariant", "Once", "version = 0", "WrittenOnce", "version < 2", "breaks the invariant WrittenOnce"},
		{"cannot start", "Never", `version = 0 /\ version = 1`, "Fine", "TRUE", "the model cannot start as the run"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := `EXTENDS Naturals
VARIABLES version
vars == <<version>>
Init == ` + tc.init + `
Read(self) == UNCHANGED version
Write(self) == version' = version + 1
` + tc.rule + " == " + tc.predicate + "\n"
			p := mustPrepare(t, counterModel(), ContractForTest(t, tc.module, body, tc.rule))
			err := p.judge(t.Context(), p.source, recs[0])
			if err != nil {
				unchecked(t, err)
			}
			if _, mismatch := errors.AsType[*Mismatch](err); err == nil || mismatch || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want a contract error containing %q, got %v", tc.want, err)
			}
		})
	}

	// The checker tests a rule about steps on a recorded run too.
	t.Run("a broken property", func(t *testing.T) {
		const body = "EXTENDS Naturals\nVARIABLES version\nvars == <<version>>\nInit == version = 0\n" +
			"Read(self) == UNCHANGED version\nWrite(self) == version' = version + 1\nNeverWritten == [][version' = version]_vars\n"
		contract := ContractForTest(t, "Steps", body, "NeverWritten")
		WriteTestFile(t, strings.TrimSuffix(contract, ".tla")+".cfg", "INIT GoInit\nNEXT GoNext\nPROPERTY NeverWritten\n", 0o600)
		p := mustPrepare(t, counterModel(), contract)
		err := p.judge(t.Context(), p.source, recs[0])
		if err != nil {
			unchecked(t, err)
		}
		if err == nil || !strings.Contains(err.Error(), "breaks the property NeverWritten") {
			t.Fatalf("want the property broken by name, got %v", err)
		}
	})

	// Anything but a verdict from the checker is an error, never a pass.
	t.Run("no verdict", func(t *testing.T) {
		for name, script := range map[string]string{
			"too many candidates": `echo '{"status":"limit","message":"more than 100000 spec states are consistent with the trace"}'; exit 22`,
			"an unknown exit":     `exit 3`,
			"an unknown status":   `echo '{"status":"sideways"}'; exit 0`,
			"a line off the end":  `echo '{"status":"mismatch","line":999}'; exit 20`,
		} {
			t.Run(name, func(t *testing.T) {
				fake := filepath.Join(t.TempDir(), "everystate")
				// It answers -help as the checker does, so it counts as one.
				WriteTestFile(t, fake, "#!/bin/sh\nif [ \"$1\" = -help ]; then echo 'everystate conform'; exit 0; fi\n"+script+"\n", 0o700)
				t.Setenv("EVERYSTATE_BIN", fake)
				err := p.judge(t.Context(), p.source, recs[0])
				if _, mismatch := errors.AsType[*Mismatch](err); err == nil || mismatch || errors.Is(err, ErrNoChecker) || !strings.Contains(err.Error(), "gave no verdict") {
					t.Fatalf("want an error that says nothing was checked, got %v", err)
				}
				// The files are kept for the message to be read against.
				_, kept, _ := strings.Cut(err.Error(), "its files are kept in ")
				if _, statErr := os.Stat(filepath.Join(kept, "trace.jsonl")); statErr != nil {
					t.Errorf("want the trace kept in %q: %v", kept, statErr)
				}
				os.RemoveAll(kept)
			})
		}
	})
}

// A scripted run conforms too. Here Second waits before its Lock while
// First holds the mutex, so it takes no step until First is done, and the
// trace reads as one caller after the other.
func TestInterleavedRunConforms(t *testing.T) {
	ParallelGo(t)
	p, recs := recordings(t, counterModel(), conformance+"counter/StaleWrite.tla", "TestAddConformsInterleaved")
	if len(recs) != 1 || recs[0].Run != "interleaved: First, First, Second, First, Second, Second" {
		t.Fatalf("want the one scripted run, got %+v", recs)
	}
	conforms(t, p, recs)
	if got := turnsOf(recs[0]); got != "First Second" {
		t.Errorf("want First's steps then Second's, got %s", got)
	}
}

// turnsOf lists the actors of a recording's steps in order, each run of
// steps by one actor named once.
func turnsOf(rec record.Recording) string {
	var actors []string
	for _, line := range rec.Lines {
		// The first and the last line are no caller's step.
		if line.Actor == "" {
			continue
		}
		if len(actors) == 0 || actors[len(actors)-1] != line.Actor {
			actors = append(actors, line.Actor)
		}
	}
	return strings.Join(actors, " ")
}

// The script decides the order, and the trace shows it: Second's whole post
// lies between two entries of First. With the callers one at a time it
// could not, so this is the script's doing.
func TestInterleavedRunShowsTheSwitchInItsTrace(t *testing.T) {
	ParallelGo(t)
	p, recs := recordings(t, followedModel(), conformance+"followed/Posted.tla", "TestPostConformsInterleaved")
	if len(recs) != 1 {
		t.Fatalf("want the one scripted run, got %+v", recs)
	}
	conforms(t, p, recs)
	if got := turnsOf(recs[0]); got != "First Second First" {
		t.Errorf("want Second's steps between First's, got %s", got)
	}
	// Second locked while First was between its two entries.
	locks := ""
	for _, line := range recs[0].Lines {
		if strings.HasSuffix(line.Text, "Mutex.Lock") {
			locks += line.Actor[:1]
		}
	}
	if locks != "FSFF" {
		t.Errorf("want the Locks in the order First, Second, First, First, got %s", locks)
	}
}

// The recording run selects one subtest, whatever its name holds.
func TestRunPatternNamesOneSubtest(t *testing.T) {
	ParallelGo(t)
	p, recs := recordings(t, counterModel(), conformance+"counter/StaleWrite.tla", "TestSubtest/a.b_(c)")
	if len(recs) != 2 {
		t.Fatalf("want the two runs of the subtest, got %+v", recs)
	}
	conforms(t, p, recs)
}

// A recording run that cannot start is an error with what go printed.
func TestRecordingFailureShowsTheOutput(t *testing.T) {
	ParallelGo(t)
	p := mustPrepare(t, counterModel(), conformance+"counter/StaleWrite.tla")
	recordingError(t, p, t.TempDir(), "TestAddConforms", "left no recording", "go.mod")
	// And a test that never calls Conform records nothing.
	recordingError(t, p, conformance+"counter", "TestAddKeepsEveryUpdate", "left no recording")
}

func idleContract(t *testing.T) string {
	t.Helper()
	return ContractForTest(t, "Nothing", "VARIABLES idle\nvars == <<idle>>\nInit == idle = TRUE\nAlways == idle\n", "Always")
}

func TestModelWithGoActorsIsRefused(t *testing.T) {
	model := Model{
		File: "testdata/callees/spawn.go", Function: "pool.grow", Actors: []string{"First", "Filler"},
		Processes: map[string]Process{"Filler": {File: "testdata/callees/spawn.go", Function: "pool.fill"}},
		Go:        map[string][]string{"p.fill": {"Filler"}},
	}
	if _, err := model.project(forGeneration); err != nil {
		t.Fatalf("the model itself must be one the generator accepts: %v", err)
	}
	_, err := prepare(model, idleContract(t))
	if err == nil || !strings.Contains(err.Error(), "does not record a goroutine that a go statement starts yet") || !strings.Contains(err.Error(), "Filler") {
		t.Fatalf("want the model refused, naming the actor, got %v", err)
	}
}

// The recording run finds its callers by the test's name, so two calls
// under one name cannot be told apart. A test and its subtest have two
// names, and so have two subtests of which one's name goes on from the
// other's after a slash, also while both run.
func TestConformIsCalledOnceInATest(t *testing.T) {
	if earlier := claim(t); earlier != "" {
		t.Fatalf("the first call was refused, naming %s", earlier)
	}
	if earlier := claim(t); earlier != t.Name() {
		t.Errorf("want a second call refused, naming this test, got %q", earlier)
	}
	t.Run("inside", func(t *testing.T) {
		if earlier := claim(t); earlier != "" {
			t.Errorf("want a call in a subtest accepted, and it was refused, naming %q", earlier)
		}
	})
}

func TestSubtestsEachCallConform(t *testing.T) {
	for _, name := range []string{"one", "two"} {
		t.Run(name, func(t *testing.T) {
			if earlier := claim(t); earlier != "" {
				t.Errorf("want each subtest to have a call of its own, refused naming %s", earlier)
			}
		})
	}
	// A claim ends with its test, so that go test -count=2 can run the test
	// again. So the claims of the subtests above are gone by now, and this
	// test is refused nothing. That is what claim does, and not a shape
	// Conform allows: the test below shows what happens to it.
	if earlier := claim(t); earlier != "" {
		t.Errorf("want the claims of ended subtests released, refused naming %s", earlier)
	}
}

// The recording run of one test can run other tests that call Conform: a
// subtest of it, or the test around it. Each call knows its own test's
// name, so only the one being recorded records, and the others end quietly.
func TestOnlyTheTestBeingRecordedRecords(t *testing.T) {
	ParallelGo(t)
	p := mustPrepare(t, counterModel(), conformance+"counter/StaleWrite.tla")
	// The test and its subtest each ask for a run of their own, so the
	// recording says which of them made it.
	const first, second = "one at a time: First, then Second", "one at a time: Second, then First"
	for test, want := range map[string]string{
		"TestAfterASubtest": first, "TestAfterASubtest/inner": second,
	} {
		recs, err := p.recordRuns(t.Context(), conformance+"counter", test)
		if err != nil {
			t.Errorf("%s: %v", test, err)
			continue
		}
		if len(recs) != 1 || recs[0].Run != want {
			t.Errorf("%s: want its own run, %q, got %+v", test, want, recs)
		}
		conforms(t, p, recs)
	}
}

// A call in a test that is not the one being recorded ends that test, so
// nothing after it runs in the recording run. A test that calls Conform
// before a subtest that calls it too therefore leaves the subtest
// unrecorded, and the error says what the cause may be.
func TestCallThatIsNotTheOneRecordedEndsItsTest(t *testing.T) {
	ParallelGo(t)
	p := mustPrepare(t, brokenModel(), brokenTests+"/Nothing.tla")
	recordingError(t, p, brokenTests, "TestBeforeASubtest/inner", "left no recording", "a call of Conform earlier in the test, as in a test that calls it before a subtest that calls it too")
}

// A coverage build compiles the files on disk, so the recording run
// must turn off coverage to see the probes in the rewritten copy.
// The trace must still expose a model that forgets the Unlock.
func TestCoverageBuildStillRecords(t *testing.T) {
	if _, err := checker(t.Context()); err != nil {
		unchecked(t, err)
		t.Fatal(err)
	}
	t.Setenv("GOFLAGS", "-cover")
	p, recs := recordings(t, counterModel(), conformance+"counter/StaleWrite.tla", "TestAddConforms")
	conforms(t, p, recs)
	forgetful := broken(t, p.source, "  /\\ GoSyncOp2(self)\n  /\\ UNCHANGED goDeferred\n", "  /\\ UNCHANGED <<vars, goDeferred, goSync>>\n")
	if mismatch := refused(t, p, forgetful, recs[0]); mismatch.Actor != "Second" {
		t.Errorf("want Second's Lock refused, got %+v", mismatch)
	}
}

func cacheModel() Model {
	return Model{
		File: conformance + "cache/cache.go", Function: "cache.get", Actors: []string{"First", "Second"},
		Calls:      map[string][]string{"load": {"Load"}},
		Assigns:    map[string][]string{"c.loaded": {"MarkLoaded"}},
		Conditions: map[string]string{"c.loaded": "loaded"},
		Sync:       map[string]Primitive{"c.mu": {Kind: Mutex}},
	}
}

func TestGetConformance(t *testing.T) {
	ParallelGo(t)
	p, recs := recordings(t, cacheModel(), conformance+"cache/LoadOnce.tla", "TestGetConforms")
	conforms(t, p, recs)

	// The roadmap's control: a translation that drops an assignment. The first
	// caller sets c.loaded, and the second finds it set and skips the load. A
	// model that forgot the assignment still has it unset, so it cannot take
	// the branch the second caller took.
	t.Run("forgets the assignment", func(t *testing.T) {
		forgetful := broken(t, p.source, "  /\\ MarkLoaded(self)\n  /\\ UNCHANGED <<goDeferred, goSync>>\n", "  /\\ UNCHANGED <<vars, goDeferred, goSync>>\n")
		for _, rec := range recs {
			_, second, _ := strings.Cut(rec.Run, ", then ")
			mismatch := refused(t, p, forgetful, rec)
			if mismatch.Actor != second || mismatch.Step != "c.loaded" || !strings.HasSuffix(mismatch.Pos, "cache.go:19:6") {
				t.Errorf("%s: want the branch of %s on c.loaded named, got %+v", rec.Run, second, mismatch)
			}
		}
		// The deferred Unlock ran at each caller's return, and the trace has it
		// there: the caller's last step.
		var last string
		for _, line := range recs[0].Lines {
			if line.Actor == "First" {
				last = line.Text
			}
		}
		if last != "return" {
			t.Errorf("want First to end with the return that runs the deferred Unlock, got %q", last)
		}
	})

	// With one deferred Unlock, the unlock runs inside the caller's last step,
	// its return. A model that has lost the Lock unlocks a free mutex there,
	// which stops the program in the model. No later step of that caller could
	// show it, so the trace says at every line that the program has not
	// stopped. Here Second is last, and its Lock is the one that does nothing.
	t.Run("forgets the lock before the deferred unlock", func(t *testing.T) {
		const lock = "Actor2Step1 == LET self == \"Second\" IN\n  /\\ goPC[self] = 1\n  /\\ goFatal = \"\"\n  /\\ GoSyncOp1(self)\n  /\\ UNCHANGED goDeferred\n"
		forgetful := broken(t, p.source, lock, strings.Replace(lock, "  /\\ GoSyncOp1(self)\n  /\\ UNCHANGED goDeferred\n", "  /\\ UNCHANGED <<vars, goDeferred, goSync>>\n", 1))
		mismatch := refused(t, p, forgetful, recs[0])
		if mismatch.Actor != "Second" || mismatch.Step != "return" || !strings.HasSuffix(mismatch.Pos, "cache.go:23:2") {
			t.Errorf("want Second's return, which runs the Unlock, named, got %+v", mismatch)
		}

		// The run's end is checked too, without that flag on the lines: the
		// model cannot end a run in which it stopped the program.
		plain := recs[0]
		plain.Lines = slices.Clone(plain.Lines)
		for i, line := range plain.Lines {
			plain.Lines[i].JSON = strings.Replace(line.JSON, `"goFatal":"",`, "", 1)
			if strings.Contains(plain.Lines[i].JSON, "goFatal") {
				t.Fatalf("the line still states the flag: %s", plain.Lines[i].JSON)
			}
		}
		if err := p.judge(t.Context(), p.source, plain); err != nil {
			t.Fatalf("the model as generated must allow the run without the flag: %v", err)
		}
		mismatch = refused(t, p, forgetful, plain)
		if mismatch.Actor != "" || mismatch.Step != "the run ends" || !strings.Contains(mismatch.Error(), "at the end of the run, with every caller returned") {
			t.Errorf("want the run's end named, got %+v\n%s", mismatch, mismatch)
		}
	})
}

func followedModel() Model {
	return Model{
		File: conformance + "followed/ledger.go", Function: "ledger.post", Actors: []string{"First", "Second"},
		Follow:  map[string]string{"l.add": "ledger.add"},
		Assigns: map[string][]string{"l.total": {"Add"}},
		Sync:    map[string]Primitive{"l.mu": {Kind: Mutex}},
	}
}

// add is followed from two calls in post, and runs three times for First
// and once for Second. Every run is on the trace, each in its own place.
func TestFollowedFunctionIsRecordedAtEachCall(t *testing.T) {
	ParallelGo(t)
	p, recs := recordings(t, followedModel(), conformance+"followed/Posted.tla", "TestPostConforms")
	conforms(t, p, recs)
	locks := map[string]int{}
	for _, line := range recs[0].Lines {
		if strings.HasSuffix(line.Text, "Mutex.Lock") {
			locks[line.Actor]++
		}
	}
	if locks["First"] != 3 || locks["Second"] != 1 {
		t.Errorf("want three runs of add for First and one for Second, got %v", locks)
	}
}

// A model that follows the spare's add where the code calls the ledger's
// describes other code. The types say which function the call runs, so the
// model is refused before anything is recorded.
func TestModelThatFollowsAnotherFunctionIsRefused(t *testing.T) {
	model := followedModel()
	model.Follow = map[string]string{"l.add": "spare.add"}
	_, err := prepare(model, conformance+"followed/Posted.tla")
	if err == nil || !strings.Contains(err.Error(), "ledger.go:16:3: the model follows the call l.add into spare.add, and the types say the call runs (*followed.ledger).add") {
		t.Fatalf("want the Follow refused, naming both functions, got %v", err)
	}
}

// A probe can fire where the model has no step: in a function entered from
// code the model does not read, in a function that calls itself, and at a
// mutex the model knows under another name. None of it is a step, and none
// of it fails the check.
func TestIgnoredEventsAreNotSteps(t *testing.T) {
	ParallelGo(t)
	model := Model{
		File: conformance + "ignored/box.go", Function: "box.run", Actors: []string{"Runner", "Watcher"},
		Processes: map[string]Process{"Watcher": {File: conformance + "ignored/box.go", Function: "box.watch"}},
		Follow: map[string]string{
			"c.step": "box.step", "c.lock": "box.lock", "k.lock": "box.lock",
			"box.run: c.retry": "box.retry",
		},
		Sync: map[string]Primitive{"c.mu": {Kind: Mutex}},
	}
	p, recs := recordings(t, model, conformance+"ignored/Nothing.tla", "TestRunConforms")
	conforms(t, p, recs)
	sync := map[string]int{}
	for _, line := range recs[0].Lines {
		if strings.Contains(line.Text, "Mutex.") {
			sync[line.Actor]++
		}
	}
	// The runner locks and unlocks in the step it follows and in the one
	// run of retry it follows. The step inside audit and the run of retry
	// inside retry are real, and are not the model's.
	if sync["Runner"] != 4 {
		t.Errorf("want the four sync steps the model has for the runner, got %d", sync["Runner"])
	}
	// The watcher's mutex has no meaning in the model, so it has no sync
	// step at all, though it ran the same lock function.
	if sync["Watcher"] != 0 {
		t.Errorf("want no sync step for the watcher, got %d", sync["Watcher"])
	}
}

func onceModel() Model {
	return Model{
		File: conformance + "once/service.go", Function: "service.use", Actors: []string{"First", "Second", "Reader"},
		Processes:  map[string]Process{"Reader": {File: conformance + "once/service.go", Function: "service.peek"}},
		Calls:      map[string][]string{"s.once.Do": {"Setup"}},
		Conditions: map[string]string{"s.inits > 1": "inits > 1"},
		Sync:       map[string]Primitive{"s.once": {Kind: Once}, "s.rw": {Kind: RWMutex}},
	}
}

// First's Do runs the setup and Second's finds it done, and the probe
// around the function tells the recording which is which. A model that
// forgets the Once is done has no such step for Second: there the function
// would run again.
func TestModelThatForgetsOnceIsDoneDoesNotConform(t *testing.T) {
	ParallelGo(t)
	p, recs := recordings(t, onceModel(), conformance+"once/Setup.tla", "TestUseConforms")
	// Each actor goes first once, and the others keep the model's order.
	if len(recs) != 3 {
		t.Fatalf("want three runs, got %+v", recs)
	}
	for i, want := range []string{"First, then Second, then Reader", "Second, then First, then Reader", "Reader, then First, then Second"} {
		if got := strings.TrimPrefix(recs[i].Run, "one at a time: "); got != want {
			t.Errorf("run %d: want %s, got %s", i+1, want, got)
		}
	}
	conforms(t, p, recs)
	ways := map[string]string{}
	for _, line := range recs[0].Lines {
		if _, how, ok := strings.Cut(line.Text, "Once.Do "); ok {
			ways[line.Actor] += how
		}
	}
	if ways["First"] != "(runs the function)(the function returned)" || ways["Second"] != "(already done)" {
		t.Errorf("want First to run the function and Second to find it done, got %v", ways)
	}

	forgetful := broken(t, p.source, `done |-> TRUE`, `done |-> FALSE`)
	mismatch := refused(t, p, forgetful, recs[0])
	if mismatch.Actor != "Second" || !strings.HasSuffix(mismatch.Step, "Once.Do (already done)") {
		t.Errorf("want Second's Do, which found the function done, named, got %+v", mismatch)
	}
}

const brokenTests = conformance + "testdata/broken"

func brokenModel() Model {
	return Model{
		File: brokenTests + "/broken.go", Function: "counter.add", Actors: []string{"First", "Second"},
		Sync: map[string]Primitive{"c.mu": {Kind: Mutex}},
	}
}

// A recording failure is distinct from a model that disagrees with a run.
func failedRecording(t *testing.T, function, test string, want ...string) record.Recording {
	t.Helper()
	model := brokenModel()
	model.Function = function
	p, recs := recordings(t, model, brokenTests+"/Nothing.tla", test)
	err := p.judge(t.Context(), p.source, recs[0])
	if _, mismatch := errors.AsType[*Mismatch](err); err == nil || mismatch {
		t.Fatalf("%s: want a recording error, got %v", test, err)
	}
	for _, part := range want {
		if !strings.Contains(err.Error(), part) {
			t.Errorf("%s: want %q in the error: %v", test, part, err)
		}
	}
	return recs[0]
}

// A turn the program cannot take is an error, and no verdict on the model.
func TestBlockedTurnIsAnError(t *testing.T) {
	failedRecording(t, "counter.add", "TestBlockedTurn",
		`the run "interleaved: First, Second, First, Second" was not recorded`, "Second at ",
		"broken.go:14:2 (c.mu.Lock / Mutex.Lock)", "did not reach its next synchronization point")
}

// Each run is recorded by a process of its own, which builds the runs
// again. A test may build them in another order each time. Every run is
// still recorded, and none twice: the first process's list is the list.
func TestEveryRunIsRecordedOnceHoweverTheRunsAreBuilt(t *testing.T) {
	ParallelGo(t)
	_, recs := recordings(t, brokenModel(), brokenTests+"/Nothing.tla", "TestRunsBuiltInAnotherOrder")
	if len(recs) != 2 || recs[0].Run == recs[1].Run || recs[0].Failure != nil || recs[1].Failure != nil {
		t.Fatalf("want the two runs recorded once each, got %+v", recs)
	}
}

func TestRecordingUsesTheExecutionWrapperForEveryOrder(t *testing.T) {
	wrapper := filepath.Join(t.TempDir(), "wrapper")
	WriteTestFile(t, wrapper, "#!/bin/sh\necho \"$GO2TLA_RECORD_RUN\" >> \"$0.log\"\nexec \"$@\"\n", 0o700)
	t.Setenv("GOFLAGS", "-exec="+wrapper)
	recordings(t, counterModel(), conformance+"counter/StaleWrite.tla", "TestAddConforms")
	if got, err := os.ReadFile(wrapper + ".log"); err != nil || string(got) != "0\n1\n" {
		t.Fatalf("want the wrapper to run both orders, got %q, %v", got, err)
	}
}

// A test may choose its runs, or what its callers build, by -short. The
// recording run is started with the -short of the first, or it would
// record something the test did not ask for. A flag of the test's own is
// not passed on, which the reference says.
func TestRecordingRunIsStartedWithTheShortOfTheFirst(t *testing.T) {
	// Both orders get the timeout that go test reads from GOFLAGS.
	t.Setenv("GOFLAGS", "-timeout=2m")
	short := flag.Lookup("test.short").Value.String()
	t.Cleanup(func() { _ = flag.Set("test.short", short) })
	for value, want := range map[string]string{"false": "one at a time: First, then Second", "true": "one at a time: Second, then First"} {
		if err := flag.Set("test.short", value); err != nil {
			t.Fatal(err)
		}
		_, recs := recordings(t, brokenModel(), brokenTests+"/Nothing.tla", "TestRunDependsOnTheFlags")
		if len(recs) != 2 {
			t.Fatalf("want both orders recorded, got %d", len(recs))
		}
		if got := recs[0].Run; got != want {
			t.Errorf("with -short=%s, want the run %q, got %q", value, want, got)
		}
	}
}

// A caller that never runs the function the model reads checks nothing,
// and a check that checks nothing must not pass.
func TestCallerThatRunsSomethingElseFailsTheCheck(t *testing.T) {
	ParallelGo(t)
	failedRecording(t, "counter.add", "TestNothingRan", "First at ", "(counter.add): its call returned without running the function the model reads for it, so nothing was checked")
}

func TestCallerThatPanicsFailsTheCheck(t *testing.T) {
	ParallelGo(t)
	p := mustPrepare(t, brokenModel(), brokenTests+"/Nothing.tla")
	recordingError(t, p, brokenTests, "TestPanics", "left no recording", "panic: the caller gave up")
}

// A recording run that fails after it recorded did something the check did
// not see, so its recording is refused.
func TestRecordingRunThatFailsIsRefused(t *testing.T) {
	ParallelGo(t)
	p := mustPrepare(t, brokenModel(), brokenTests+"/Nothing.tla")
	recordingError(t, p, brokenTests, "TestFailsAfterRecording", "failed after it recorded", "the cleanup found a problem")
}

// refusedSource is code Conform cannot record.
const refusedSource = `package refused

import "sync"

type box struct {
	mu sync.Mutex
	n  int
}

func (b *box) nested() {
	b.use(b.index())
}

func (b *box) index() int { return 0 }
func (b *box) use(int)    {}

func (b *box) post() {
	for b.mu.Lock(); b.n < 3; b.mu.Unlock() {
		b.n++
	}
}
`

func TestFollowedCallWithACallInItsArgumentsIsRefused(t *testing.T) {
	file := filepath.Join(t.TempDir(), "refused.go")
	WriteTestFile(t, file, refusedSource, 0o600)
	model := Model{File: file, Function: "box.nested", Actors: []string{"Only"}, Follow: map[string]string{"b.use": "box.use"}}
	nothing := idleContract(t)
	// The generator accepts the model. Only a recording cannot rely on it.
	if _, err := Generate(model, "Nothing"); err != nil {
		t.Fatal(err)
	}
	_, err := prepare(model, nothing)
	if err == nil || !strings.Contains(err.Error(), "Conform cannot record Only") || !strings.Contains(err.Error(), "refused.go:11:2: the followed call b.use runs b.index() first") {
		t.Fatalf("want the call refused with its position and the call in its way, got %v", err)
	}
}

func TestSiteTheRewriteCannotReachIsRefused(t *testing.T) {
	file := filepath.Join(t.TempDir(), "refused.go")
	WriteTestFile(t, file, refusedSource, 0o600)
	model := Model{File: file, Function: "box.post", Actors: []string{"Only"}, Sync: map[string]Primitive{"b.mu": {Kind: Mutex}}}
	p := mustPrepare(t, model, idleContract(t))
	recordingError(t, p, ".", "TestNoSuchTest", "Conform cannot record this model", "refused.go:18:6: cannot put a probe on this call")
}

func tallyModel() Model {
	return Model{
		File: conformance + "tally/tally.go", Function: "tally.count", Actors: []string{"Only"},
		Assigns:    map[string][]string{"s.n++": {"First"}, "s.n += 1": {"Second"}},
		Conditions: map[string]string{"s.n > 1": "n > 1"},
		Sync:       map[string]Primitive{"s.once": {Kind: Once}, "s.mu": {Kind: Mutex}},
	}
}

// A Do in front of a loop leaves nothing open. A model that forgets the
// first assignment in the loop has the tally at one where the code had two,
// and is refused at the branch on it. When the checker was left to fill in
// steps for the Do, it could fill them in anywhere in the run: it made up a
// second trip of the loop and let this model pass.
func TestModelThatForgetsAnAssignmentBehindADoDoesNotConform(t *testing.T) {
	ParallelGo(t)
	p, recs := recordings(t, tallyModel(), conformance+"tally/Tally.tla", "TestCountConforms")
	if len(recs) != 1 {
		t.Fatalf("want one run, got %+v", recs)
	}
	conforms(t, p, recs)

	forgetful := broken(t, p.source, "  /\\ First(self)\n  /\\ UNCHANGED <<goDeferred, goSync>>\n", "  /\\ UNCHANGED <<vars, goDeferred, goSync>>\n")
	mismatch := refused(t, p, forgetful, recs[0])
	if mismatch.Actor != "Only" || mismatch.Step != "s.n > 1" {
		t.Errorf("want the branch on the tally named, got %+v", mismatch)
	}
}

// The rewritten copy of a package imports probe. A module that vendors its
// dependencies keeps only the packages its own packages import, so this
// package must import probe for that copy to build there.
func TestProbeIsADependencyOfThePackage(t *testing.T) {
	out, err := exec.CommandContext(t.Context(), "go", "list", "-deps", ".").Output()
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(strings.Fields(string(out)), probePath) {
		t.Errorf("%s is not among the packages this one depends on, so `go mod vendor` in a module that uses Conform would leave it out", probePath)
	}
}

// A run the recorder gave up on can also fail its test for another reason.
// What the recorder found is still the answer, and it is not lost behind
// the failed run.
func TestRecordersFindingIsReportedThoughTheRecordingRunFailed(t *testing.T) {
	ParallelGo(t)
	failedRecording(t, "counter.add", "TestNothingRanAndFailingCleanup", "its call returned without running the function the model reads for it")
}

// A checkout can be reached through a symbolic link. This process names
// its files by the link, and the recording run must too, or the overlay
// would name files the go command does not think it is building.
func TestRecordingRunSeesTheFilesAsThisProcessNamesThem(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "checkout")
	if err := os.Symlink(root, link); err != nil {
		t.Skipf("no symbolic links here: %v", err)
	}
	t.Chdir(filepath.Join(link, "internal", "engine"))
	// Go still resolves the overlay through the link. Keep the temporary
	// checkout path out of build products so dependencies stay cacheable.
	t.Setenv("GOFLAGS", os.Getenv("GOFLAGS")+" -trimpath")
	p, recs := recordings(t, counterModel(), conformance+"counter/StaleWrite.tla", "TestAddConforms")
	conforms(t, p, recs)
}

func TestSwitchConformance(t *testing.T) {
	ParallelGo(t)
	model := Model{
		File: conformance + "choices/machine.go", Function: "machine.apply", Actors: []string{"Only"},
		Assigns: map[string][]string{"m.n++": {"Up"}, "m.n--": {"Down"}},
		Sync:    map[string]Primitive{"m.mu": {Kind: Mutex}},
	}
	p, recs := recordings(t, model, conformance+"choices/Count.tla", "TestSwitchInALoopConforms")
	conforms(t, p, recs)

	// Which case of a switch or a select the code took is the body it entered,
	// and each body has a probe. So four trips of a loop with both in it are
	// one trace, with each trip's case named.
	t.Run("each case on the trace", func(t *testing.T) {
		var took []string
		for _, line := range recs[0].Lines {
			switch {
			case strings.HasSuffix(line.Text, "/ Up"), strings.HasSuffix(line.Text, "/ Down"):
				took = append(took, line.Text[strings.LastIndex(line.Text, "/ ")+2:])
			case line.Text == "select default":
				took = append(took, "default")
			}
		}
		// The commands were 1, 2, 9 and 3: up, down, neither, down.
		if got := strings.Join(took, " "); got != "Up default Down default default Down default" {
			t.Errorf("want each trip's case and the select's default, got %s", got)
		}
	})

	// Binding a case changes what the model permits, not the recorded
	// choice. Check that the same probes and plan describe both runs.
	t.Run("first case disabled", func(t *testing.T) {
		model.Conditions = map[string]string{"command == 1": "FALSE"}
		wrong := mustPrepare(t, model, p.contract)
		if !slices.Equal(p.sites, wrong.sites) || !reflect.DeepEqual(p.plan, wrong.plan) {
			t.Fatal("binding the first case changed the recording plan")
		}
		mismatch := refused(t, wrong, wrong.source, recs[0])
		if mismatch.Actor != "Only" || mismatch.Step != "command == 1" || !strings.HasSuffix(mismatch.Pos, "machine.go:20:8") {
			t.Errorf("want the case the code took named, got %+v", mismatch)
		}
	})

	// The second case has two values, and the last trip took it by its second.
	// The trace has that value's own step, so a model in which that step can
	// never happen is refused there. Taking the first value's step for it,
	// because the two look alike, let such a model pass.
	t.Run("cannot take the second value", func(t *testing.T) {
		// The step that takes the case comes before the one that passes it by.
		at := strings.Index(p.source, " command == 3\n")
		if at < 0 {
			t.Fatalf("the generated module has no step for command == 3:\n%s", p.source)
		}
		const counter = "  /\\ goPC[self] = "
		line := at + strings.Index(p.source[at:], counter)
		end := line + strings.Index(p.source[line:], "\n") + 1
		never := p.source[:end] + "  /\\ FALSE\n" + p.source[end:]
		mismatch := refused(t, p, never, recs[0])
		if mismatch.Actor != "Only" || mismatch.Step != "command == 3" || !strings.HasSuffix(mismatch.Pos, "machine.go:24:4") {
			t.Errorf("want the second value's step named, got %+v", mismatch)
		}
	})
}

// A case can be entered by its value or from a default that falls through
// into it. The probe in the default's body tells the two apart.
func TestCaseEnteredFromItsDefaultIsOnTheTrace(t *testing.T) {
	ParallelGo(t)
	model := Model{
		File: conformance + "choices/machine.go", Function: "machine.route", Actors: []string{"Direct", "Through"},
		Assigns: map[string][]string{"m.n++": {"Up"}, "m.n--": {"Down"}},
	}
	p, recs := recordings(t, model, conformance+"choices/Count.tla", "TestDefaultThatFallsThroughConforms")
	conforms(t, p, recs)
	did := map[string]string{}
	for _, line := range recs[0].Lines {
		if i := strings.LastIndex(line.Text, "/ "); i >= 0 {
			did[line.Actor] += line.Text[i+2:] + " "
		}
	}
	if did["Direct"] != "Up " || did["Through"] != "Down Up " {
		t.Errorf("want Direct to count up, and Through down and then up, got %v", did)
	}
}

// Many calls of Do in one run are still one trace: each either ran the
// function or found it done, and the probe around the function says which.
func TestManyCallsOfDoAreOneTrace(t *testing.T) {
	ParallelGo(t)
	warm := Model{
		File: conformance + "choices/machine.go", Function: "machine.warm", Actors: []string{"Only"},
		Sync: map[string]Primitive{"m.once": {Kind: Once}},
	}
	p, recs := recordings(t, warm, conformance+"choices/Count.tla", "TestSevenCallsOfDoConform")
	conforms(t, p, recs)
	ran, found := 0, 0
	for _, line := range recs[0].Lines {
		switch {
		case strings.HasSuffix(line.Text, "(runs the function)"):
			ran++
		case strings.HasSuffix(line.Text, "(already done)"):
			found++
		}
	}
	if ran != 1 || found != 6 {
		t.Errorf("want one Do that ran the function and six that found it done, got %d and %d", ran, found)
	}

	both := Model{
		File: conformance + "choices/machine.go", Function: "machine.both", Actors: []string{"First", "Second", "Third", "Fourth"},
		Sync: map[string]Primitive{"m.a": {Kind: Once}, "m.b": {Kind: Once}},
	}
	p, recs = recordings(t, both, conformance+"choices/Count.tla", "TestFourCallersWithTwoCallsOfDoConform")
	if len(recs) != 4 {
		t.Fatalf("want a run for each of the four callers going first, got %d", len(recs))
	}
	conforms(t, p, recs)
}

// unseen is code with a choice no probe can show.
const unseen = `package unseen

import "sync"

var load = sync.OnceValue(func() int { return 1 })

type box struct {
	n  int
	fn func()
}

func (b *box) read() {
	b.n = load()
}

func (b *box) pick(kind string) {
	switch kind {
	case "start", "restart":
		b.n++
	}
}

func (b *box) weigh(n int) {
	switch n {
	case 0, b.limit():
		b.n++
	}
}

func (b *box) limit() int { return 1 }

func (b *box) each(yield func(int) bool) {
	yield(1)
}

func (b *box) through() { b.wrapper() }

// wrapper does more than call target.
func (b *box) wrapper() {
	b.target()
	b.target()
}

func (b *box) held() { b.fn() }

func (b *box) target() { b.n++ }

func (b *box) sum() {
	for range b.each {
		b.n++
	}
}
`

// What no probe can show is refused when the model is prepared, naming the
// code. The generator accepts both models: only a recording cannot rely on
// them.
func TestChoiceNoProbeCanShowIsRefused(t *testing.T) {
	file := filepath.Join(t.TempDir(), "unseen.go")
	WriteTestFile(t, file, unseen, 0o600)
	nothing := ContractForTest(t, "Nothing", "VARIABLES idle\nvars == <<idle>>\nInit == idle = TRUE\nIdle(self) == UNCHANGED idle\nAlways == idle\n", "Always")
	for name, test := range map[string]struct {
		model Model
		want  string
	}{
		"a function made by OnceValue": {
			Model{File: file, Function: "box.read", Actors: []string{"Only"}, Sync: map[string]Primitive{"load": {Kind: Once}}},
			"unseen.go:13:8: a recording cannot tell whether the call load ran its function or found it done",
		},
		"a function that calls the one followed": {
			Model{File: file, Function: "box.through", Actors: []string{"Only"}, Follow: map[string]string{"b.wrapper": "box.target"}},
			"the model follows the call b.wrapper into box.target, and the types say the call runs (*unseen.box).wrapper",
		},
		"a followed call of a function held in a field": {
			Model{File: file, Function: "box.held", Actors: []string{"Only"}, Follow: map[string]string{"b.fn": "box.target"}},
			"the followed call b.fn calls a function held in b.fn",
		},
		"a range over a function": {
			Model{File: file, Function: "box.sum", Actors: []string{"Only"}},
			"unseen.go:49:19: range b.each ranges over a function, and Go runs the loop body inside that function, where a recording does not look",
		},
		"a value that takes steps to read": {
			Model{File: file, Function: "box.weigh", Actors: []string{"Only"}, Calls: map[string][]string{"b.limit": {"Idle"}}},
			"unseen.go:25:2: a recording cannot tell which value of this case matched: the probe would have to read b.limit() a second time",
		},
	} {
		if _, err := Generate(test.model, "Nothing"); err != nil {
			t.Fatalf("%s: the generator must accept the model: %v", name, err)
		}
		_, err := prepare(test.model, nothing)
		if err == nil || !strings.Contains(err.Error(), "Conform cannot record Only") || !strings.Contains(err.Error(), test.want) {
			t.Errorf("%s: want it refused with %q, got %v", name, test.want, err)
		}
	}
	// A case with two plain values is recorded, bound or not: the probe in
	// its body says which matched. And a call the types back is followed.
	for name, model := range map[string]Model{
		"two unbound values":              {File: file, Function: "box.pick", Actors: []string{"Only"}},
		"a bound value":                   {File: file, Function: "box.pick", Actors: []string{"Only"}, Conditions: map[string]string{`kind == "restart"`: "idle"}},
		"a call of the function followed": {File: file, Function: "box.wrapper", Actors: []string{"Only"}, Follow: map[string]string{"b.target": "box.target"}},
	} {
		if _, err := prepare(model, nothing); err != nil {
			t.Errorf("%s: want it accepted, got %v", name, err)
		}
	}
}

func TestEarlyReturnBeforeDefer(t *testing.T) {
	ParallelGo(t)
	model := Model{
		File: conformance + "cache/cache.go", Function: "cache.has", Actors: []string{"Only"},
		Sync: map[string]Primitive{"c.mu": {Kind: Mutex}},
	}
	p, recs := recordings(t, model, conformance+"cache/LoadOnce.tla", "TestHasConforms")
	conforms(t, p, recs)

	// A return before the defer statement must not run the deferred Unlock. A
	// model that runs it whether or not it was registered unlocks a free mutex
	// on that return, which is the caller's last step.
	t.Run("always runs the deferred unlock", func(t *testing.T) {
		always := broken(t, p.source, "(IF goDeferred[self] THEN GoSyncOp2(self) ELSE UNCHANGED <<vars, goSync>>)", "GoSyncOp2(self)")
		mismatch := refused(t, p, always, recs[0])
		if mismatch.Actor != "Only" || mismatch.Step != "return" || !strings.HasSuffix(mismatch.Pos, "cache.go:30:3") {
			t.Errorf("want the early return named, got %+v", mismatch)
		}
	})

	// On the early return the probe did not fire. The trace records that too.
	t.Run("already registered the deferred unlock", func(t *testing.T) {
		eager := broken(t, p.source, "goDeferred = [goActor \\in GoActors |-> FALSE]", "goDeferred = [goActor \\in GoActors |-> TRUE]")
		if mismatch := refused(t, p, eager, recs[0]); mismatch.Actor != "Only" {
			t.Errorf("want the caller named, got %+v", mismatch)
		}
	})
}

// The defer statement registers the Unlock, and the return runs it. A model
// that never registers it returns with the mutex held, and nothing after a
// single caller's return shows that. But the run did show the deferred
// Unlock running: its probe fired. The return's line says so, as the flag
// the model keeps for it.
func TestModelThatNeverRegistersItsDeferredUnlockDoesNotConform(t *testing.T) {
	ParallelGo(t)
	model := Model{
		File: conformance + "cache/cache.go", Function: "cache.has", Actors: []string{"Only"},
		Sync: map[string]Primitive{"c.mu": {Kind: Mutex}},
	}
	p, recs := recordings(t, model, conformance+"cache/LoadOnce.tla", "TestHasLooksConforms")
	conforms(t, p, recs)
	forgetful := broken(t, p.source, "  /\\ goDeferred' = [goDeferred EXCEPT ![self] = TRUE]\n  /\\ UNCHANGED <<vars, goSync>>\n", "  /\\ UNCHANGED <<vars, goDeferred, goSync>>\n")
	mismatch := refused(t, p, forgetful, recs[0])
	if mismatch.Actor != "Only" || mismatch.Step != "return" || !strings.HasSuffix(mismatch.Pos, "cache.go:34:2") {
		t.Errorf("want the return that ran the deferred Unlock named, got %+v", mismatch)
	}
}

func tryModel() Model {
	return Model{
		File: conformance + "try/gate.go", Function: "gate.put", Actors: []string{"Putter", "Claimer"},
		Processes: map[string]Process{"Claimer": {File: conformance + "try/gate.go", Function: "gate.claim"}},
		Assigns:   map[string][]string{"g.n++": {"Inc"}},
		Sync:      map[string]Primitive{"g.mu": {Kind: Mutex}},
	}
}

// What TryLock returns depends on who holds the lock, and the run shows
// it. The putter has unlocked when the claimer tries, so the try succeeds.
// A model whose Unlock frees nothing believes the lock still held and the
// try failed. The line of the try states what it really returned.
func TestModelThatForgetsAnUnlockBeforeATryDoesNotConform(t *testing.T) {
	ParallelGo(t)
	p, recs := recordings(t, tryModel(), conformance+"try/Count.tla", "TestClaimConforms")
	conforms(t, p, recs)
	if recs[0].Run != "one at a time: Putter, then Claimer" {
		t.Fatalf("want the run with the putter first, got %q", recs[0].Run)
	}
	forgetful := broken(t, p.source, `goSync1 /= "" /\ goSync1' = ""`, `goSync1 /= "" /\ goSync1' = goSync1`)
	mismatch := refused(t, p, forgetful, recs[0])
	if mismatch.Actor != "Claimer" || !strings.HasSuffix(mismatch.Step, "g.mu.TryLock / Mutex.TryLock") {
		t.Errorf("want the claimer's try named, got %+v", mismatch)
	}
}

// Here the putter holds the lock when the claimer tries, and the try
// fails. A model whose Lock takes nothing believes the lock free and the
// try a success.
func TestModelThatForgetsALockBeforeATryDoesNotConform(t *testing.T) {
	ParallelGo(t)
	p, recs := recordings(t, tryModel(), conformance+"try/Count.tla", "TestClaimConformsWhileTheLockIsHeld")
	conforms(t, p, recs)
	forgetful := broken(t, p.source, `goSync1 = "" /\ goSync1' = self`, `goSync1 = "" /\ goSync1' = goSync1`)
	mismatch := refused(t, p, forgetful, recs[0])
	if mismatch.Actor != "Claimer" || !strings.HasSuffix(mismatch.Step, "g.mu.TryLock / Mutex.TryLock") {
		t.Errorf("want the claimer's try named, got %+v", mismatch)
	}
}

// Where nothing in the function reads what a try returned, the model keeps
// no result, and a recording has nothing to state. The model is refused.
func TestTryWhoseResultTheModelDoesNotKeepIsRefused(t *testing.T) {
	model := tryModel()
	model.Processes = map[string]Process{"Claimer": {File: conformance + "try/gate.go", Function: "gate.peek"}}
	if _, err := Generate(model, "Count"); err != nil {
		t.Fatalf("the generator must accept the model: %v", err)
	}
	_, err := prepare(model, conformance+"try/Count.tla")
	if err == nil || !strings.Contains(err.Error(), "Conform cannot record Claimer") || !strings.Contains(err.Error(), "gate.go:33:9: a recording cannot check what g.mu.TryLock returned") {
		t.Fatalf("want the try refused, naming the call, got %v", err)
	}
	model.Processes = map[string]Process{"Claimer": {File: conformance + "try/gate.go", Function: "gate.last"}}
	if _, err := prepare(model, conformance+"try/Count.tla"); err == nil || !strings.Contains(err.Error(), "gate.go:38:8: a recording cannot check what g.mu.TryLock returned") {
		t.Fatalf("want the deferred try refused, naming the call, got %v", err)
	}
}

// A panic that leaves a function the model reads fails the run there. The
// steps down to the function's return did not run, and are not written.
func TestPanicOutOfAModeledFunctionIsNoRecording(t *testing.T) {
	ParallelGo(t)
	rec := failedRecording(t, "counter.fill", "TestPanicLeavesTheFunction",
		"First at ", "(counter.fill): this function was left by a panic, which a recording cannot follow")
	// The Lock ran, and nothing after it is on the trace.
	if last := rec.Lines[len(rec.Lines)-1]; !strings.HasSuffix(last.Text, "Mutex.Lock") {
		t.Errorf("want the trace to end at the Lock, got %q", last.Text)
	}
}

// A deferred call of the function can recover the panic, and the function
// then returns like any other. The run still fails, where the panic reached
// the deferred call, and says that recovering is what is not supported.
// The same function conforms when nothing panics.
func TestPanicRecoveredInAModeledFunctionIsNoRecording(t *testing.T) {
	ParallelGo(t)
	failedRecording(t, "counter.guard", "TestPanicIsRecoveredInTheFunction",
		"(counter.guard): a panic reached a deferred call of this function, which a recording cannot follow: the call may recover it, and recovering from a panic in a function the model reads is not supported")
	guarding := brokenModel()
	guarding.Function = "counter.guard"
	p, recs := recordings(t, guarding, brokenTests+"/Nothing.tla", "TestGuardConforms")
	conforms(t, p, recs)
	// A callback handed to a function the model does not read may panic
	// and recover by itself: no step of the model is skipped.
	guarding.Function = "counter.shielded"
	p, recs = recordings(t, guarding, brokenTests+"/Nothing.tla", "TestCallbackRecoversItsOwnPanic")
	conforms(t, p, recs)
}

// runtime.Goexit ends a goroutine, and t.Fatal calls it. A caller it ends
// inside a function the model reads is no mismatch: the model is right and
// the function never got to its return. One it ends after the function has
// returned fails the run at once, with what the test printed.
func TestCallerEndedByGoexitIsNoRecording(t *testing.T) {
	ParallelGo(t)
	failedRecording(t, "counter.held", "TestGoexitInsideTheFunction",
		"(counter.held): this function was left because runtime.Goexit ended the goroutine")
	failedRecording(t, "counter.add", "TestCallerFailsNow",
		"First: its goroutine was ended by runtime.Goexit before its call returned", "report with t.Error there", "want 2, got 1")
	// A test that skips passes, and go test prints what a passing test
	// logged only when it is verbose.
	failedRecording(t, "counter.add", "TestCallerSkips", "ended by runtime.Goexit", "nothing to check today")
}
