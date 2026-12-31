package go2tla

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"go.kenn.io/go2tla/internal/instrument"
	"go.kenn.io/go2tla/internal/record"
	// The rewritten copy of a package imports probe. This import makes it a
	// dependency of every module that uses Conform, so `go mod vendor`
	// there keeps it, and a vendored build of the copy can find it.
	_ "go.kenn.io/go2tla/probe"
)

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
	if dir := os.Getenv(recordDir); dir != "" {
		recordHere(t, dir, model, callers, runs)
		return
	}
	if earlier := claim(t); earlier != "" {
		t.Fatalf("go2tla: Conform was already called in %s. The recording run finds its callers by the test's name, so call Conform once in a test: give each call a subtest of its own with t.Run", earlier)
	}
	if err := conform(t.Context(), model, contract, ".", t.Name()); err != nil {
		unchecked(t, err)
		t.Fatal(err)
	}
}

// Run is one order in which Conform lets the actors run.
type Run struct{ order record.Order }

// OneAtATime is a run in which each actor finishes before the next starts,
// in the order given. Actors left out follow in the order of Model.Actors.
func OneAtATime(order ...string) Run {
	return Run{record.Order{Name: "one at a time: " + strings.Join(order, ", then "), Then: order}}
}

// Interleave is a run of turns. Each turn lets the named actor run from
// where it waits to its next call on a Model.Sync value, or to its end. An
// actor's first turn takes it to its first such call. Actors left
// unfinished then finish one at a time, in the order of Model.Actors.
//
// A turn the program cannot take, such as one for an actor about to lock a
// mutex another actor holds, fails the check: it is not a run of the code.
func Interleave(turns ...string) Run {
	return Run{record.Order{Name: "interleaved: " + strings.Join(turns, ", "), Turns: turns}}
}

// Mismatch is a recorded run of the code that the model does not allow.
type Mismatch struct {
	// Run names the order the actors ran in.
	Run string
	// Actor, Pos and Step say what the code did that the model cannot do:
	// who, where in the Go source, and which step. Actor and Pos are empty
	// when it is the end of the run that the model cannot reach: every
	// caller returned, and the model has no way to end there.
	Actor, Pos, Step string
	// Message is the checker's reason, or the recorder's.
	Message string
	// Steps lists what was recorded before it, one line for each step.
	Steps []string
}

func (m *Mismatch) Error() string {
	var b strings.Builder
	fmt.Fprintf(&b, "go2tla: the model does not allow what the code did in the run %q\n  ", m.Run)
	if m.Actor == "" {
		// The run's last line: every caller is done, and the model is not.
		fmt.Fprintf(&b, "at the end of the run, with every caller returned: %s", m.Message)
	} else {
		fmt.Fprintf(&b, "%s at %s (%s): %s", m.Actor, m.Pos, m.Step, m.Message)
	}
	if len(m.Steps) > 0 {
		b.WriteString("\nrecorded before it:")
	}
	for i, step := range m.Steps {
		fmt.Fprintf(&b, "\n%4d  %s", i+1, step)
	}
	return b.String()
}

// A recording run is told where to read its plan and leave its recording,
// which test is to record, and which of its runs.
const (
	recordDir  = "GO2TLA_RECORD"
	recordTest = "GO2TLA_RECORD_TEST"
	recordRun  = "GO2TLA_RECORD_RUN"
)

// probes is the import the rewritten source gets.
const (
	probeAlias = "go2tlaprobe"
	probePath  = "go.kenn.io/go2tla/probe"
)

var claimed struct {
	sync.Mutex
	tests map[string]bool
}

// claim records that t calls Conform, until t ends. It returns the name of
// t when t already has: the recording run could not tell the two calls
// apart.
func claim(t testing.TB) (earlier string) {
	claimed.Lock()
	defer claimed.Unlock()
	name := t.Name()
	if claimed.tests[name] {
		return name
	}
	if claimed.tests == nil {
		claimed.tests = map[string]bool{}
	}
	claimed.tests[name] = true
	t.Cleanup(func() {
		claimed.Lock()
		defer claimed.Unlock()
		delete(claimed.tests, name)
	})
	return ""
}

// conform records the runs of test, in the package at dir, and judges each.
func conform(ctx context.Context, model Model, contract, dir, test string) error {
	p, err := prepare(model, contract)
	if err != nil {
		return err
	}
	recordings, err := p.recordRuns(ctx, dir, test)
	if err != nil {
		return err
	}
	for _, rec := range recordings {
		if err := p.judge(ctx, p.source, rec); err != nil {
			return err
		}
	}
	return nil
}

// prepared is a model ready to be compared with runs of its code.
type prepared struct {
	contract string
	// plan tells the recording run what each probe means, and sites where
	// the probes go.
	plan  *record.Plan
	sites []instrument.Site
	// source, config and sync are what the checker reads: the generated
	// module, its config, and the state of the model's sync values.
	source string
	config []byte
	sync   *syncModel
}

// prepare generates the model as Check does and plans its recording.
func prepare(model Model, contract string) (*prepared, error) {
	projected, err := model.project(forConformance)
	if err != nil {
		return nil, err
	}
	programs := projected.programs
	var started []string
	for _, p := range programs {
		if p.idle() {
			started = append(started, p.actor)
		}
	}
	if len(started) > 0 {
		return nil, fmt.Errorf("go2tla: Conform does not record a goroutine that a go statement starts yet, and Model.Go names %s. It runs one actor at a time on a goroutine of its own, so it could not say which actor such a goroutine is", strings.Join(started, ", "))
	}
	source, config, err := projected.renderContract(contract)
	if err != nil {
		return nil, err
	}
	p := &prepared{contract: contract, source: source, config: config.data, sync: projected.sync}
	if err := p.planFor(programs); err != nil {
		return nil, err
	}
	return p, nil
}

// planFor turns the marks of each program into probe sites and the table
// the recording run follows.
func (p *prepared) planFor(programs []program) error {
	p.plan = &record.Plan{Actors: make([]record.Actor, len(programs)), Sites: map[int]record.Site{}}
	// The model stops a program that does what Go would stop it for, by
	// setting a flag. A run that was recorded did not stop, at any line.
	if p.sync != nil {
		p.plan.Observe = map[string]any{fatal: ""}
		// Where the model keeps what a Try call returned.
		p.plan.Results = results
	}
	type place struct {
		kind       instrument.Kind
		file       string
		start, end int
	}
	ids := map[place]int{}
	// site numbers the probe of one kind on one node. Two actors that run
	// one function share its probes.
	// kept is, for a case with several values, the site that keeps the
	// value of its switch.
	site := func(kind instrument.Kind, at extent, text string, several bool, kept int) int {
		key := place{kind, at.file, at.start, at.end}
		if id, ok := ids[key]; ok {
			return id
		}
		id := len(ids) + 1
		ids[key] = id
		p.sites = append(p.sites, instrument.Site{ID: id, Kind: kind, File: at.file, Start: at.start, End: at.end, Several: several, Switch: kept})
		p.plan.Sites[id] = record.Site{Pos: at.pos.String(), Text: text}
		return id
	}
	// The plan uses stable string names on the wire.
	kinds := [...]record.Kind{
		instrument.Call: record.Call, instrument.Sync: record.Sync, instrument.Run: record.Run,
		instrument.Cond: record.Cond, instrument.Turn: record.Turn, instrument.Ran: record.Ran,
	}
	// Repeated callers use the same probes and steps. Only their names
	// and the corresponding generated action names differ.
	first := map[*routineBody]int{}
	for i, program := range programs {
		name := program.actor
		if j, ok := first[program.routineBody]; ok {
			actor := p.plan.Actors[j]
			actor.Name = name
			actor.Steps = slices.Clone(actor.Steps)
			for step := range actor.Steps {
				actor.Steps[step].Action = actionName(i, step)
			}
			p.plan.Actors[i] = actor
			continue
		}
		first[program.routineBody] = i
		if at, ok := program.unmarkedCycle(); ok {
			return fmt.Errorf("go2tla: Conform cannot record %s: the steps at %s can repeat with nothing a probe could show, so no recording could say how often they ran", name, at)
		}
		function := program.process.Function
		actor := record.Actor{Name: name, Start: 1, Root: site(instrument.Func, program.probes.root, function, false, 0)}
		actor.Steps = slices.Grow(actor.Steps, len(program.edges))
		actor.Marks = slices.Grow(actor.Marks, len(program.probes.marks))
		for step, e := range program.edges {
			text := oneLine(e.description)
			if text == "" {
				text = "goes on"
			}
			actor.Steps = append(actor.Steps, record.Step{Action: actionName(i, step), From: e.from, To: e.to, Pos: e.pos.String(), Text: text})
		}
		for _, m := range program.probes.marks {
			if m.refuse != "" {
				return fmt.Errorf("go2tla: Conform cannot record %s: %s: %s", name, m.at.pos, m.refuse)
			}
			text := oneLine(program.edges[m.steps[0]].description)
			// The probe of a case with several values says which matched,
			// by comparing them with the value its switch keeps.
			kept := 0
			if m.values > 0 {
				kept = site(instrument.Kept, m.tag, "", false, 0)
			}
			mark := record.Mark{
				Site: site(m.kind, m.at, text, m.multi, kept), Kind: kinds[m.kind], Frame: m.frame,
				Steps: m.steps, Starts: m.starts, Optional: m.optional, Values: m.values, Result: m.result,
			}
			// An optional mark is the one deferred call of a function that
			// keeps a flag for it. The return's line says what its probe
			// showed.
			if m.optional {
				mark.Flag = "goDeferred"
			}
			if m.kind == instrument.Call {
				mark.Enter = site(instrument.Func, m.body, strings.TrimPrefix(strings.TrimPrefix(text, "run deferred "), "call "), false, 0)
				mark.Callee, mark.Done = m.callee, m.done
			}
			actor.Marks = append(actor.Marks, mark)
		}
		p.plan.Actors[i] = actor
	}
	return nil
}

type recordedRun struct {
	Runs      int
	Recording record.Recording
	// When the first run kept the binary, these are the arguments go test
	// gave it, including the test selection, timeout and flags from GOFLAGS.
	Args []string
}

// recordRuns builds the package at dir with the probes in place and runs
// test there, which records each of its runs. It returns the recordings.
func (p *prepared) recordRuns(ctx context.Context, dir, test string) ([]record.Recording, error) {
	scratch, err := os.MkdirTemp("", "go2tla-record-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(scratch)
	files, err := instrument.Rewrite(p.sites, probeAlias, probePath)
	if err != nil {
		return nil, fmt.Errorf("go2tla: Conform cannot record this model: %w", err)
	}
	overlay, err := instrument.Overlay(scratch, files)
	if err != nil {
		return nil, err
	}
	plan, err := json.Marshal(p.plan)
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(scratch, planFile), plan, 0o600); err != nil {
		return nil, err
	}
	// Each part of a subtest's name selects one level.
	var pattern []string
	for part := range strings.SplitSeq(test, "/") {
		pattern = append(pattern, "^"+regexp.QuoteMeta(part)+"$")
	}
	// The second run is built as this one was, or it could run files the
	// model was not read from.
	b := building()
	// It does not vet. The first run did, or was told not to, and the
	// copy is not source anyone wrote for vet to read.
	// It is verbose, so that what it printed has what a test logged before
	// it skipped.
	program := "go"
	args := append([]string{"test", "-count=1", "-vet=off", "-v", "-overlay", overlay}, b.flags...)
	args = append(args, "-run", strings.Join(pattern, "/"))
	// A test may choose its runs, or what its callers build, by -short.
	// The second run is told it either way: it reads the GOFLAGS the first
	// run may have overridden. No other flag of the first run is passed
	// on. Its arguments do not say which words are flags of the test's own
	// and which are go test's.
	args = append(args, fmt.Sprintf("-short=%t", testing.Short()), ".")
	// Each run is a process of its own, so that it starts from the state
	// the program starts in: what callers builds, and the package's own
	// variables too. The first run says how many there are.
	var recordings []record.Recording
	for run, total := 0, 1; run < total; run++ {
		cmd := exec.CommandContext(ctx, program, args...)
		cmd.Dir = dir
		// Environ sets PWD to dir. With this process's PWD the go command
		// would name dir by its real path where a symbolic link leads to
		// it, and the overlay, which names the files as this process does,
		// would not apply.
		cmd.Env = append(append(cmd.Environ(), b.env...), recordDir+"="+scratch, recordTest+"="+test, fmt.Sprintf("%s=%d", recordRun, run))
		recorded := filepath.Join(scratch, recordingFile)
		os.Remove(recorded)
		out, runErr := cmd.CombinedOutput()
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		data, err := os.ReadFile(recorded)
		if err != nil {
			// A run that passed never got to this test's call.
			hint := ""
			if runErr == nil {
				hint = " The cause may be a call of Conform earlier in the test, as in a test that calls it before a subtest that calls it too: a call that is not the one being recorded ends its test."
			}
			return nil, fmt.Errorf("go2tla: the recording run of %s in %s left no recording (%v).%s It is `go test -overlay` of the same test, with the probes in place, and it printed:\n%s", test, dir, runErr, hint, out)
		}
		var one recordedRun
		if err := json.Unmarshal(data, &one); err != nil {
			return nil, fmt.Errorf("go2tla: the recording of %s cannot be read: %w", test, err)
		}
		// The recording run ends its test once it has recorded. A failure
		// is then something else going wrong in it, such as a race the
		// detector found or a cleanup that failed, and its recording is not
		// to be trusted. A run the recorder itself gave up on says why, and
		// is reported for that: it leaves a caller waiting for ever, which
		// alone fails a test that looks for goroutines left behind.
		if runErr != nil && one.Recording.Failure == nil {
			return nil, fmt.Errorf("go2tla: the recording run of %s in %s failed after it recorded (%v), so nothing was checked. It is `go test -overlay` of the same test, with the probes in place, and it printed:\n%s", test, dir, runErr, out)
		}
		// A caller that t.Fatal ended said why in what the run printed.
		if f := one.Recording.Failure; f != nil && f.Kind == "exited" {
			f.Message += fmt.Sprintf(". The recording run printed:\n%s", out)
		}
		recordings, total = append(recordings, one.Recording), one.Runs
		if run == 0 && one.Args != nil {
			program, args = filepath.Join(scratch, recordingBinary), one.Args
		}
	}
	return recordings, nil
}

const (
	planFile        = "plan.json"
	ordersFile      = "orders.json"
	recordingFile   = "recording.json"
	recordingBinary = "record.test.exe"
)

// recordHere is Conform in the recording run: it runs the callers as the
// plan in dir says and leaves the recording there.
func recordHere(t testing.TB, dir string, model Model, callers func() map[string]func(), runs []Run) {
	t.Helper()
	// The recording run of one test can run others that call Conform: a
	// subtest of it, the test around it, or a sibling whose name go test
	// reads as a level below. Each call knows its own test by name, so the
	// others end here and leave the recording to the one it is for.
	// Nothing after such a call runs: it would run before the recording,
	// on the state the recording is to start from.
	if os.Getenv(recordTest) != t.Name() {
		t.SkipNow()
	}
	data, err := os.ReadFile(filepath.Join(dir, planFile))
	if err != nil {
		t.Fatal(err)
	}
	var plan record.Plan
	if err := json.Unmarshal(data, &plan); err != nil {
		t.Fatal(err)
	}
	var orders []record.Order
	for _, run := range runs {
		orders = append(orders, run.order)
	}
	if len(orders) == 0 {
		// One run for each actor going first. The others keep their order.
		for i, first := range model.Actors {
			order := append([]string{first}, model.Actors[:i]...)
			orders = append(orders, OneAtATime(append(order, model.Actors[i+1:]...)...).order)
		}
	}
	// The first process's runs are the runs. Each process builds them
	// again, and a test that ranges over a map builds them in another order
	// each time: a run would be recorded twice, and another not at all.
	listed := filepath.Join(dir, ordersFile)
	if data, err := os.ReadFile(listed); err == nil {
		orders = nil
		if err := json.Unmarshal(data, &orders); err != nil {
			t.Fatal(err)
		}
	} else if data, err = json.Marshal(orders); err != nil {
		t.Fatal(err)
	} else if err := os.WriteFile(listed, data, 0o600); err != nil {
		t.Fatal(err)
	}
	// This process records one of the runs, and says how many there are.
	run, err := strconv.Atoi(os.Getenv(recordRun))
	if err != nil || run < 0 || run >= len(orders) {
		t.Fatalf("go2tla: the recording run was asked for run %q of %d", os.Getenv(recordRun), len(orders))
	}
	one := recordedRun{Runs: len(orders)}
	// With -exec, go test must start the wrapper for every order.
	if run == 0 && len(orders) > 1 && !strings.Contains(os.Getenv("GOFLAGS"), "-exec") {
		// Keep the binary before go test removes its work directory.
		// Asking go test for -o would link debug information even for a
		// single order. If the directories are on different filesystems,
		// the parent can still use go test for each remaining order.
		if exe, err := os.Executable(); err == nil && os.Link(exe, filepath.Join(dir, recordingBinary)) == nil {
			one.Args = os.Args[1:]
		}
	}
	one.Recording = record.Runs(&plan, orders[run:run+1], callers)[0]
	data, err = json.Marshal(one)
	if err != nil {
		t.Fatal(err)
	}
	// The file appears whole or not at all.
	part := filepath.Join(dir, recordingFile+".part")
	if err := os.WriteFile(part, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(part, filepath.Join(dir, recordingFile)); err != nil {
		t.Fatal(err)
	}
	t.SkipNow()
}

// judge asks the checker whether the module in source allows one recorded
// run. source is the generated module, or a copy a test has changed. It
// returns a *Mismatch when the model does not allow the run, and another
// error when there is no verdict. The trace names every step of the run,
// so the checker is given no hidden steps to fill in.
func (p *prepared) judge(ctx context.Context, source string, rec record.Recording) error {
	steps := func(lines []record.Line) []string {
		var shown []string
		for _, line := range lines {
			if line.Actor != "" {
				shown = append(shown, fmt.Sprintf("%s  %s  %s", line.Actor, line.Pos, line.Text))
			}
		}
		return shown
	}
	if f := rec.Failure; f != nil {
		if f.Kind == "mismatch" {
			return &Mismatch{Run: rec.Run, Actor: f.Actor, Pos: f.Pos, Step: f.Text, Message: f.Message, Steps: steps(rec.Lines)}
		}
		return fmt.Errorf("go2tla: the run %q was not recorded: %w", rec.Run, f)
	}
	if len(rec.Lines) == 0 {
		return fmt.Errorf("go2tla: the recording of the run %q has no trace, so nothing was checked", rec.Run)
	}
	bin, err := checker(ctx)
	if err != nil {
		return err
	}
	var files modelFiles
	defer files.remove()
	if err := files.create("go2tla-conform-", p.contract, p.sync.companion()); err != nil {
		return err
	}
	root, cfg, err := files.writeFlow(source, p.config)
	if err != nil {
		return err
	}
	var trace strings.Builder
	for _, line := range rec.Lines {
		trace.WriteString(line.JSON + "\n")
	}
	traced := filepath.Join(files.dir, "trace.jsonl")
	if err := os.WriteFile(traced, []byte(trace.String()), 0o600); err != nil {
		return err
	}
	out := invokeChecker(ctx, bin, "conform", "-json", "-trace", traced, "-config", cfg, root)
	if err := out.runError(ctx); err != nil {
		return err
	}
	code := out.code
	var report struct {
		Status, Name, Message string
		Line                  int
	}
	if err := out.decode(ctx, &report); err != nil {
		if errors.Is(err, ErrNoChecker) {
			return err
		}
		files.keep = true
		return fmt.Errorf("go2tla: everystate gave no verdict on the run %q (exit %d), so nothing was checked: %s%s\nits files are kept in %s", rec.Run, code, out.stdout, out.stderr, files.dir)
	}
	switch {
	case code == 0 && report.Status == "conforms":
		return nil
	case code == 20 && report.Line == 1:
		// The first line is the state before any step. No caller did
		// anything the model could refuse, so this is no mismatch.
		return fmt.Errorf("go2tla: the model cannot start as the run %q did, with every caller before its first step: %s", rec.Run, report.Message)
	case code == 20 && report.Line > 1 && report.Line <= len(rec.Lines):
		at := rec.Lines[report.Line-1]
		return &Mismatch{Run: rec.Run, Actor: at.Actor, Pos: at.Pos, Step: at.Text, Message: report.Message, Steps: steps(rec.Lines[:report.Line-1])}
	case code == 12:
		// Only the counters are observed, so this does not say which is
		// wrong: the code, a binding, or the translation.
		return fmt.Errorf("go2tla: the model's account of the run %q breaks the invariant %s: %s", rec.Run, report.Name, report.Message)
	case code == 13:
		return fmt.Errorf("go2tla: the model's account of the run %q breaks the property %s: %s", rec.Run, report.Name, report.Message)
	}
	files.keep = true
	return fmt.Errorf("go2tla: everystate gave no verdict on the run %q (exit %d, %s), so nothing was checked: %s\nits files are kept in %s", rec.Run, code, report.Status, report.Message, files.dir)
}
