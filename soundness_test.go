package modelcheck_test

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"go.kenn.io/go2tla"
)

const unlocked = "testdata/unlocked/unlocked.go"

// A range statement assigns its key and value once per element. A bound
// target there must run its action, or a write outside the lock goes unseen.
func TestRangeAssignsItsVariablesEachIteration(t *testing.T) {
	const writes = `VARIABLES lock, unlockedWrite
vars == <<lock, unlockedWrite>>
Init == lock = "" /\ unlockedWrite = FALSE
Acquire(self) == lock = "" /\ lock' = self /\ UNCHANGED unlockedWrite
Release(self) == lock = self /\ lock' = "" /\ UNCHANGED unlockedWrite
WriteCur(self) == unlockedWrite' = (unlockedWrite \/ lock # self) /\ UNCHANGED lock
AlwaysLockedWrite == ~unlockedWrite
`
	model := modelcheck.Model{
		File: unlocked, Function: "state.each", Actors: []string{"First", "Second"},
		Calls:   map[string][]string{"s.mu.Lock": {"Acquire"}, "s.mu.Unlock": {"Release"}},
		Assigns: map[string][]string{"s.cur": {"WriteCur"}},
	}
	failure := modelcheck.ExpectViolation(t, model, contract(t, "Writes", writes, "AlwaysLockedWrite"), "AlwaysLockedWrite")
	wantLastStep(t, failure, "the write in the range statement", "unlocked.go:19:")

	// No element, no write: with the loop bound to never run, only the
	// locked write is left.
	model.Conditions = map[string]string{"range items": "FALSE"}
	modelcheck.Verify(t, model, contract(t, "Writes", writes, "AlwaysLockedWrite"))
}

// A var declaration with a value assigns it. Here it is the read of shared
// state that the later branch acts on.
func TestVarDeclarationAssignsItsValue(t *testing.T) {
	const closing = `VARIABLES lock, closed, sawClosed, bad
vars == <<lock, closed, sawClosed, bad>>
Init == lock = "" /\ closed = FALSE /\ sawClosed = TRUE /\ bad = FALSE
Acquire(self) == lock = "" /\ lock' = self /\ UNCHANGED <<closed, sawClosed, bad>>
Release(self) == lock = self /\ lock' = "" /\ UNCHANGED <<closed, sawClosed, bad>>
Snap(self) == sawClosed' = closed /\ UNCHANGED <<lock, closed, bad>>
Close(self) == closed' = TRUE /\ UNCHANGED <<lock, sawClosed, bad>>
Work(self) == bad' = (bad \/ closed) /\ UNCHANGED <<lock, closed, sawClosed>>
NoWorkAfterClose == ~bad
`
	model := modelcheck.Model{
		Actors: []string{"User", "Closer"},
		Processes: map[string]modelcheck.Process{
			"User":   {File: unlocked, Function: "state.use"},
			"Closer": {File: unlocked, Function: "state.close"},
		},
		Calls:      map[string][]string{"s.mu.Lock": {"Acquire"}, "s.mu.Unlock": {"Release"}, "s.work": {"Work"}},
		Assigns:    map[string][]string{"closed": {"Snap"}, "s.closed": {"Close"}},
		Conditions: map[string]string{"retry": "FALSE", "closed": "sawClosed"},
	}
	modelcheck.ExpectViolation(t, model, contract(t, "Closing", closing, "NoWorkAfterClose"), "NoWorkAfterClose")
}

// Go evaluates a && b and a || b one operand at a time, and another caller
// can run between the two reads.
func TestConditionOperandsAreReadOneAtATime(t *testing.T) {
	const flags = `VARIABLES a, b, reachedBad
vars == <<a, b, reachedBad>>
SetA(self) == a' = TRUE /\ UNCHANGED <<b, reachedBad>>
ClearA(self) == a' = FALSE /\ UNCHANGED <<b, reachedBad>>
SetB(self) == b' = TRUE /\ UNCHANGED <<a, reachedBad>>
ClearB(self) == b' = FALSE /\ UNCHANGED <<a, reachedBad>>
Bad(self) == reachedBad' = TRUE /\ UNCHANGED <<a, b>>
NeverBad == ~reachedBad
`
	bindings := func(reader, writer string, assigns map[string][]string) modelcheck.Model {
		return modelcheck.Model{
			Actors: []string{"Reader", "Writer"},
			Processes: map[string]modelcheck.Process{
				"Reader": {File: unlocked, Function: reader},
				"Writer": {File: unlocked, Function: writer},
			},
			Calls:      map[string][]string{"s.bad": {"Bad"}},
			Assigns:    assigns,
			Conditions: map[string]string{"s.a": "a", "s.b": "b"},
		}
	}
	// a and b are never true together, but the reader can see a before the
	// writer clears it and b after the writer sets it.
	and := bindings("state.reader", "state.writer", map[string][]string{"s.a": {"ClearA"}, "s.b": {"SetB"}})
	seen := modelcheck.ExpectViolation(t, and, contract(t, "Flags", "Init == a = TRUE /\\ b = FALSE /\\ reachedBad = FALSE\n"+flags, "NeverBad"), "NeverBad")
	trace := strings.Join(seen.Steps, "\n")
	if readA, clearA := strings.Index(trace, "Reader  testdata/unlocked/unlocked.go:49:5  s.a"), strings.Index(trace, "ClearA"); readA < 0 || clearA < readA {
		t.Errorf("want the reader's read of s.a before the writer clears it:\n%s", trace)
	}

	// One of a and b is always true, but the reader can see a false before
	// the writer sets it and b false after the writer clears it.
	or := bindings("state.either", "state.swap", map[string][]string{"s.a": {"SetA"}, "s.b": {"ClearB"}})
	modelcheck.ExpectViolation(t, or, contract(t, "Flags", "Init == a = FALSE /\\ b = TRUE /\\ reachedBad = FALSE\n"+flags, "NeverBad"), "NeverBad")

	// A key for the whole condition is the author saying it is one read.
	and.Conditions = map[string]string{"s.a && s.b": `a /\ b`}
	modelcheck.Verify(t, and, contract(t, "Flags", "Init == a = TRUE /\\ b = FALSE /\\ reachedBad = FALSE\n"+flags, "NeverBad"))
}

// A function literal called in place runs where it is called, in parentheses
// or not. Its body must not be dropped. Called inside a larger expression it
// has no place in the order of steps, and is rejected.
func TestParenthesizedCalledFunctionLiteralRunsItsBody(t *testing.T) {
	file := writeSource(t, "run.go", "package run\n\nfunc run(f func()) {\n\t(func() { f() })()\n}\n")
	model := modelcheck.Model{File: file, Function: "run", Actors: []string{"First"}, Calls: map[string][]string{"f": {"Run"}}}
	generated, err := modelcheck.Generate(model, "Run")
	if err != nil || !strings.Contains(generated, "run.go:4:12 f / Run") {
		t.Fatalf("want the call inside the literal as a step, got %v:\n%s", err, generated)
	}

	modelcheck.WriteTestFile(t, file, "package run\n\nfunc run(f func() bool) bool {\n\treturn !(func() bool { return f() })() || f()\n}\n", 0o600)
	rejectedBy(t, model, "Run", "run.go:4:10: a function literal called inside a larger expression is not supported")

	// What a called literal holds is checked like the rest of the function,
	// and so is the body of a literal a go statement starts. That literal is
	// not a literal called in place.
	modelcheck.WriteTestFile(t, file, "package run\n\nfunc run(f func()) {\n\tdefer func() {\n\t\tif r := recover(); r != nil {\n\t\t\tf()\n\t\t}\n\t}()\n\tgo func() { goto end\n\tend:\n\t}()\n}\n", 0o600)
	_, err = modelcheck.Generate(model, "Run")
	if err == nil || !strings.Contains(err.Error(), "run.go:5:11: call to recover is not supported") || !strings.Contains(err.Error(), "run.go:9:14: goto is not supported") || strings.Contains(err.Error(), "function literal") {
		t.Fatalf("want recover in the deferred literal and the goto in the goroutine reported, got %v", err)
	}
}

// A function and a method can share a name. The bare name is the function.
func TestBareNameSelectsTheFunctionOverAMethod(t *testing.T) {
	outline := mustInspect(t, unlocked, "get")
	if outline.Function != "get" || outline.Pos.Line != 72 {
		t.Errorf("want the package-level get at line 72, got %s at line %d", outline.Function, outline.Pos.Line)
	}
	if method, err := modelcheck.Inspect(unlocked, "state.get"); err != nil || method.Pos.Line != 74 {
		t.Errorf("want the method at line 74, got line %d, %v", method.Pos.Line, err)
	}
}

// An empty key matched every branch that has no initializer, so one stray
// entry could close off most of a function.
func TestEmptyBindingKeyIsRejected(t *testing.T) {
	for name, model := range map[string]modelcheck.Model{
		"Conditions": {Conditions: map[string]string{"": "FALSE"}},
		"Calls":      {Calls: map[string][]string{"": {"Bad"}}},
		"Assigns":    {Assigns: map[string][]string{"": {"Bad"}}},
	} {
		model.File, model.Function, model.Actors = unlocked, "state.reader", []string{"Reader"}
		if _, err := modelcheck.Generate(model, "Flags"); err == nil || !strings.Contains(err.Error(), "empty key in "+name) {
			t.Errorf("%s: want an empty key rejected, got %v", name, err)
		}
	}
}

// Labeled break and continue, fallthrough, and a default case that is not
// last each reach the statements Go would run.
func TestLabeledBranchesAndFallthrough(t *testing.T) {
	const code = `package steps

func walk(s *steps) {
outer:
	for range s.rows() {
		for range s.cols() {
			switch s.kind() {
			default:
				s.other()
			case 1:
				s.one()
				fallthrough
			case 2:
				s.two()
				continue outer
			case 3:
				break outer
			}
			s.afterSwitch()
		}
		s.afterCols()
	}
	s.done()
}
`
	source := writeSource(t, "steps.go", code)
	// ran records the calls in order. It stops growing at three so the
	// unbound loops leave finitely many states.
	const steps = `EXTENDS Sequences, Naturals
VARIABLES ran
vars == <<ran>>
Init == ran = <<>>
Note(name) == ran' = (IF Len(ran) < 3 THEN Append(ran, name) ELSE ran)
One(self) == Note("one")
Two(self) == Note("two")
Other(self) == Note("other")
AfterSwitch(self) == Note("afterSwitch")
AfterCols(self) == Note("afterCols")
Done(self) == Note("done")
\* case 1 falls through to case 2.
OneThenTwo == \A i \in 1..Len(ran) - 1 : ran[i] = "one" => ran[i + 1] = "two"
\* default does not fall into case 1, and only default reaches the statement
\* after the switch: cases 2 and 3 leave the inner loop.
OtherThenAfterSwitch == \A i \in 1..Len(ran) - 1 : ran[i] = "other" => ran[i + 1] = "afterSwitch"
AfterSwitchOnlyAfterOther == \A i \in 1..Len(ran) : ran[i] = "afterSwitch" => (i > 1 /\ ran[i - 1] = "other")
NeverAfterCols == \A i \in 1..Len(ran) : ran[i] # "afterCols"
NeverDone == \A i \in 1..Len(ran) : ran[i] # "done"
`
	model := modelcheck.Model{
		File: source, Function: "walk", Actors: []string{"Walker"},
		Calls: map[string][]string{
			"s.one": {"One"}, "s.two": {"Two"}, "s.other": {"Other"},
			"s.afterSwitch": {"AfterSwitch"}, "s.afterCols": {"AfterCols"}, "s.done": {"Done"},
		},
	}
	modelcheck.Verify(t, model, contract(t, "Steps", steps, "OneThenTwo", "OtherThenAfterSwitch", "AfterSwitchOnlyAfterOther"))

	// With an inner loop that never runs out, the statement after it is
	// reached by no path: continue outer and break outer both jump past it.
	model.Conditions = map[string]string{"range s.cols()": "TRUE"}
	modelcheck.Verify(t, model, contract(t, "Steps", steps, "NeverAfterCols"))

	// With neither loop running out, only break outer reaches the end.
	model.Conditions["range s.rows()"] = "TRUE"
	left := modelcheck.ExpectViolation(t, model, contract(t, "Steps", steps, "NeverDone"), "NeverDone")
	if trace := strings.Join(left.Steps, "\n"); !strings.Contains(trace, "s.kind() == 3") {
		t.Errorf("want case 3 on the way to done:\n%s", trace)
	}
	// Control: take case 3 away and the end is out of reach.
	model.Conditions["s.kind() == 3"] = "FALSE"
	modelcheck.Verify(t, model, contract(t, "Steps", steps, "NeverDone"))
}

// Inspect lists the assignments a var declaration and a range statement make,
// and leaves out a const declaration, which runs nothing.
func TestInspectListsDeclaredAndRangedAssignments(t *testing.T) {
	const code = "package sizes\n\nimport \"unsafe\"\n\nfunc size(s *state, dst, src []byte) int {\n\tconst word = unsafe.Sizeof(0)\n\tvar seen = s.count\n\tfor s.i, s.v = range src {\n\t}\n\tcopy(dst, src)\n\treturn seen + int(word)\n}\n"
	file := writeSource(t, "sizes.go", code)
	outline := mustInspect(t, file, "size")
	var assigns, calls []string
	for _, a := range outline.Assigns {
		assigns = append(assigns, a.Key)
	}
	for _, c := range outline.Calls {
		calls = append(calls, c.Key)
	}
	if got := strings.Join(assigns, " "); got != "seen s.i s.v" {
		t.Errorf("assignments: got %q, want the var and both range variables", got)
	}
	if got := strings.Join(calls, " "); got != "copy int" {
		t.Errorf("calls: got %q, want copy and int, without the call in the const declaration", got)
	}
}

func TestUnreachableCodeOffersNothingToBind(t *testing.T) {
	const code = `package dead

func f(s *state, a, b func()) {
	a()
	return
	b()
	s.count = 1
	if s.ready {
		b()
	}
	for range s.items {
	}
}
`
	file := writeSource(t, "dead.go", code)
	outline := mustInspect(t, file, "f")
	if len(outline.Calls) != 1 || outline.Calls[0].Key != "a" || len(outline.Assigns) != 0 || len(outline.Conditions) != 0 {
		t.Errorf("want only the call to a listed, got calls %v, assignments %v, conditions %v", outline.Calls, outline.Assigns, outline.Conditions)
	}
	model := modelcheck.Model{File: file, Function: "f", Actors: []string{"First"}, Calls: map[string][]string{"b": {"B"}}}
	rejectedBy(t, model, "Dead", `"b" is only in code that never runs`)
}

// A function can be named like a built-in. A call to it is a call to bind.
func TestCallToAFunctionNamedLikeABuiltinIsListed(t *testing.T) {
	const code = "package names\n\nfunc min(s *state) { s.low++ }\n\nfunc f(s *state, values []int) int {\n\tmin(s)\n\treturn len(values)\n}\n"
	file := writeSource(t, "names.go", code)
	outline := mustInspect(t, file, "f")
	if len(outline.Calls) != 1 || outline.Calls[0].Key != "min" {
		t.Errorf("want the call to the declared min listed and the built-in len left out, got %v", outline.Calls)
	}
}

// Two variables can have one name. An action bound to the name would run for
// both, and here the second lookup would refresh what the first one saw.
func TestAssignmentKeyThatNamesTwoVariablesIsRejected(t *testing.T) {
	const leases = `VARIABLES lock, revoked, saw, stale
vars == <<lock, revoked, saw, stale>>
Init == lock = "" /\ revoked = FALSE /\ stale = FALSE /\ saw = [caller \in {"Opener", "Revoker"} |-> FALSE]
Acquire(self) == lock = "" /\ lock' = self /\ UNCHANGED <<revoked, saw, stale>>
Release(self) == lock = self /\ lock' = "" /\ UNCHANGED <<revoked, saw, stale>>
Lookup(self) == saw' = [saw EXCEPT ![self] = ~revoked] /\ UNCHANGED <<lock, revoked, stale>>
Revoke(self) == revoked' = TRUE /\ UNCHANGED <<lock, saw, stale>>
Count(self) == stale' = (stale \/ revoked) /\ UNCHANGED <<lock, revoked, saw>>
NoStaleConnection == ~stale
`
	model := modelcheck.Model{
		Actors: []string{"Opener", "Revoker"},
		Processes: map[string]modelcheck.Process{
			"Opener":  {File: unlocked, Function: "proxy.open"},
			"Revoker": {File: unlocked, Function: "proxy.revoke"},
		},
		Calls:      map[string][]string{"p.mu.Lock": {"Acquire"}, "p.mu.Unlock": {"Release"}, "delete": {"Revoke"}},
		Assigns:    map[string][]string{"ok": {"Lookup"}, "l.tunnels": {"Count"}},
		Conditions: map[string]string{"!ok": "~saw[self]", "_, ok := p.labels[id]; ok": "FALSE"},
	}
	path := contract(t, "Leases", leases, "NoStaleConnection")
	err := modelcheck.Check(t.Context(), model, path)
	if err == nil || !strings.Contains(err.Error(), `"ok" names 2 variables`) || !strings.Contains(err.Error(), `"l, ok := p.leases[id]"`) {
		t.Fatalf("want the shared name rejected with the statement to bind instead, got %v", err)
	}

	// Bound by its whole statement, only the first lookup is recorded, and
	// the count on a lease revoked in between is found.
	delete(model.Assigns, "ok")
	model.Assigns["l, ok := p.leases[id]"] = []string{"Lookup"}
	failure := modelcheck.ExpectViolation(t, model, path, "NoStaleConnection")
	wantLastStep(t, failure, "the count", "l.tunnels = ... / Count")
}

// A rule under PROPERTY that is a plain state predicate is checked in the
// first state only. It must not stand in for an invariant.
func TestPropertyWithoutATemporalOperatorIsRejected(t *testing.T) {
	real := needChecker(t)
	const body = `EXTENDS Naturals
VARIABLES loaded, loads
vars == <<loaded, loads>>
Init == loaded = FALSE /\ loads = 0
Load(self) == loads' = loads + 1 /\ UNCHANGED loaded
MarkLoaded(self) == loaded' = TRUE /\ UNCHANGED loads
AtMostOneLoad == loads <= 1
AlwaysAtMostOneLoad == [](loads <= 1)
\* A property can get its temporal operator from another definition.
Named == AlwaysAtMostOneLoad
`
	model := loadModel("First", "Second")
	write := func(config string) string {
		path := contract(t, "Loads", body, "AtMostOneLoad")
		modelcheck.WriteTestFile(t, strings.TrimSuffix(path, ".tla")+".cfg", config, 0o600)
		return path
	}
	err := modelcheck.Check(t.Context(), model, write("INIT GoInit\nNEXT GoNext\nPROPERTY AtMostOneLoad\n"))
	if err == nil || !strings.Contains(err.Error(), "PROPERTY AtMostOneLoad is a state predicate") {
		t.Fatalf("want the state predicate under PROPERTY rejected, got %v", err)
	}
	// The same rule with a temporal operator is a real property, and fails
	// because nothing locks the load.
	// A property can also take its temporal operator from a module beside
	// the contract.
	extended := strings.Replace(body, "EXTENDS Naturals", "EXTENDS Naturals, Always", 1) + "FromModule == AlwaysUnderTwo(loads)\n"
	path := contract(t, "Loads", extended, "AtMostOneLoad")
	for name, content := range map[string]string{
		"Always.tla": "---- MODULE Always ----\nEXTENDS Naturals\nAlwaysUnderTwo(n) == [](n <= 1)\n====\n",
		"Loads.cfg":  "INIT GoInit\nNEXT GoNext\nPROPERTY FromModule\n",
	} {
		modelcheck.WriteTestFile(t, filepath.Join(filepath.Dir(path), name), content, 0o600)
	}
	var fromModule *modelcheck.Violation
	if err := modelcheck.Check(t.Context(), model, path); !errors.As(err, &fromModule) {
		t.Fatalf("want a counterexample for a property defined through another module, got %v", err)
	}

	// A module beside the contract that the contract does not use, and that
	// defines the same name as a temporal formula, changes nothing.
	unrelated := contract(t, "Loads", body, "AtMostOneLoad")
	for name, content := range map[string]string{
		"Other.tla": "---- MODULE Other ----\nAtMostOneLoad == []TRUE\n====\n",
		"Loads.cfg": "INIT GoInit\nNEXT GoNext\nPROPERTY AtMostOneLoad\n",
	} {
		modelcheck.WriteTestFile(t, filepath.Join(filepath.Dir(unrelated), name), content, 0o600)
	}
	if err := modelcheck.Check(t.Context(), model, unrelated); err == nil || !strings.Contains(err.Error(), "is a state predicate") {
		t.Fatalf("want the state predicate rejected despite an unrelated module, got %v", err)
	}

	// A directory whose name looks like a pattern is an ordinary directory.
	odd := filepath.Join(t.TempDir(), "contracts[1]")
	if err := os.Mkdir(odd, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{
		"Loads.tla": "---- MODULE Loads ----\n" + body + "====\n",
		"Loads.cfg": "INIT GoInit\nNEXT GoNext\nPROPERTY AtMostOneLoad\n",
	} {
		modelcheck.WriteTestFile(t, filepath.Join(odd, name), content, 0o600)
	}
	if err := modelcheck.Check(t.Context(), model, filepath.Join(odd, "Loads.tla")); err == nil || !strings.Contains(err.Error(), "is a state predicate") {
		t.Fatalf("want the state predicate rejected in a directory named like a pattern, got %v", err)
	}

	// The probe's answer decides. Stand in for the checker on the probe run
	// only, and run the real checker otherwise.
	probeAnswers := func(answer string) {
		fake := filepath.Join(t.TempDir(), "everystate")
		script := "#!/bin/sh\ncase \"$*\" in *-simulate*) " + answer + ";; esac\nexec " + real + " \"$@\"\n"
		modelcheck.WriteTestFile(t, fake, script, 0o700)
		t.Setenv("EVERYSTATE_BIN", fake)
	}
	stateOnly := write("INIT GoInit\nNEXT GoNext\nPROPERTY AtMostOneLoad\n")
	// An evaluation error means the checker read the property as a state
	// predicate, as for `1 \div x = 1` once x is 0.
	probeAnswers(`echo '{"status":"error","message":"Evaluating invariant AtMostOneLoad failed."}'; exit 0`)
	if err := modelcheck.Check(t.Context(), model, stateOnly); err == nil || !strings.Contains(err.Error(), "PROPERTY AtMostOneLoad is a state predicate") {
		t.Fatalf("want a probe evaluation error to mark a state predicate, got %v", err)
	}
	// A probe with no verdict leaves the property unclassified. The check
	// must fail, not go on.
	probeAnswers("exit 1")
	if err := modelcheck.Check(t.Context(), model, stateOnly); err == nil || !strings.Contains(err.Error(), "could not tell whether PROPERTY AtMostOneLoad is temporal") {
		t.Fatalf("want an unclassified property to fail the check, got %v", err)
	}
	t.Setenv("EVERYSTATE_BIN", real)

	for _, property := range []string{"AlwaysAtMostOneLoad", "Named"} {
		var failure *modelcheck.Violation
		if err := modelcheck.Check(t.Context(), model, write("INIT GoInit\nNEXT GoNext\nPROPERTY "+property+"\n")); !errors.As(err, &failure) {
			t.Fatalf("want a counterexample for the temporal property %s, got %v", property, err)
		}
	}
}

// An executable named everystate that cannot run the checker, such as a
// version manager's shim with no version chosen, is a missing checker.
func TestExecutableThatIsNotTheCheckerCountsAsMissing(t *testing.T) {
	shim := filepath.Join(t.TempDir(), "everystate")
	modelcheck.WriteTestFile(t, shim, "#!/bin/sh\necho 'shim ERROR no version is set' >&2\nexit 1\n", 0o700)
	t.Setenv("EVERYSTATE_BIN", shim)
	model := modelcheck.Model{
		File: "testdata/cache/cache.go", Function: "cache.get", Actors: []string{"First"},
		Calls: map[string][]string{"load": {"Load"}},
	}
	err := modelcheck.Check(t.Context(), model, "testdata/cache/LoadOnce.tla")
	if !errors.Is(err, modelcheck.ErrNoChecker) || !strings.Contains(err.Error(), "no version is set") {
		t.Fatalf("want ErrNoChecker with the shim's message, got %v", err)
	}
	// A config with a PROPERTY asks the checker about it first. That run
	// meets the same shim and must say the same thing.
	body, err := os.ReadFile("testdata/cache/LoadOnce.tla")
	if err != nil {
		t.Fatal(err)
	}
	module := strings.TrimSuffix(strings.TrimPrefix(string(body), "---- MODULE LoadOnce ----\n"), "====\n") + "Always == [](loads <= 1)\n"
	path := contract(t, "LoadOnce", module, "AtMostOneLoad")
	modelcheck.WriteTestFile(t, strings.TrimSuffix(path, ".tla")+".cfg", "INIT GoInit\nNEXT GoNext\nPROPERTY Always\n", 0o600)
	if err := modelcheck.Check(t.Context(), model, path); !errors.Is(err, modelcheck.ErrNoChecker) || !strings.Contains(err.Error(), "no version is set") {
		t.Fatalf("want ErrNoChecker with the shim's message for a PROPERTY, got %v", err)
	}
}

// continue goes back for the next element, and skips the rest of the body.
func TestContinueSkipsTheRestOfTheBody(t *testing.T) {
	const closing = `VARIABLES busy, wasBusy, closedWhileBusy, closedAfterBusy
vars == <<busy, wasBusy, closedWhileBusy, closedAfterBusy>>
Init == busy = FALSE /\ wasBusy = FALSE /\ closedWhileBusy = FALSE /\ closedAfterBusy = FALSE
\* Each connection is busy or not.
Probe(self) == /\ busy' \in BOOLEAN
               /\ wasBusy' = (wasBusy \/ busy')
               /\ UNCHANGED <<closedWhileBusy, closedAfterBusy>>
Close(self) == /\ closedWhileBusy' = (closedWhileBusy \/ busy)
               /\ closedAfterBusy' = (closedAfterBusy \/ wasBusy)
               /\ UNCHANGED <<busy, wasBusy>>
NeverClosesABusyOne == ~closedWhileBusy
NeverClosesAfterABusyOne == ~closedAfterBusy
`
	model := modelcheck.Model{
		File: "testdata/loops/loops.go", Function: "pool.closeAll", Actors: []string{"Closer"},
		Calls:      map[string][]string{"c.busy": {"Probe"}, "c.close": {"Close"}},
		Conditions: map[string]string{"c.busy()": "busy"},
	}
	// Without the continue, a busy connection would be closed.
	modelcheck.Verify(t, model, contract(t, "Closing", closing, "NeverClosesABusyOne"))
	// With a break in its place, nothing would be closed after a busy one.
	modelcheck.ExpectViolation(t, model, contract(t, "Closing", closing, "NeverClosesAfterABusyOne"), "NeverClosesAfterABusyOne")
}

// true and false are read as themselves. Inspect must not offer them as keys,
// because a binding for them would change nothing.
func TestInspectOffersNoKeyForAConstant(t *testing.T) {
	const code = "package spin\n\nfunc spin(s *state) {\n\tfor true {\n\t\tif s.ready && true {\n\t\t\treturn\n\t\t}\n\t}\n}\n"
	file := writeSource(t, "spin.go", code)
	outline := mustInspect(t, file, "spin")
	var keys []string
	for _, c := range outline.Conditions {
		keys = append(keys, c.Key+fmt.Sprint(c.Terms))
	}
	if got := strings.Join(keys, " "); got != "s.ready && true[s.ready]" {
		t.Errorf("conditions: got %q, want only the one with a real operand, offering just that operand", got)
	}
}

// The PROPERTY probe must answer without building the contract's initial
// states. With 64 million of them it took seconds before.
func TestPropertyProbeIgnoresTheSizeOfInit(t *testing.T) {
	needChecker(t)
	const body = `EXTENDS Integers
VARIABLES loaded, loads, a, b, c
vars == <<loaded, loads, a, b, c>>
Init == loaded = FALSE /\ loads = 0 /\ a \in 1..400 /\ b \in 1..400 /\ c \in 1..400
Load(self) == loads' = loads + 1 /\ UNCHANGED <<loaded, a, b, c>>
MarkLoaded(self) == loaded' = TRUE /\ UNCHANGED <<loads, a, b, c>>
AtMostOneLoad == loads <= 1
`
	model := loadModel("First")
	path := contract(t, "Huge", body, "AtMostOneLoad")
	modelcheck.WriteTestFile(t, strings.TrimSuffix(path, ".tla")+".cfg", "INIT GoInit\nNEXT GoNext\nPROPERTY AtMostOneLoad\n", 0o600)
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	if err := modelcheck.Check(ctx, model, path); err == nil || !strings.Contains(err.Error(), "PROPERTY AtMostOneLoad is a state predicate") {
		t.Fatalf("want the state predicate rejected quickly, got %v", err)
	}
}

// needChecker returns the checker for a test that calls Check and reads its
// error. Without one it skips, as Verify does, or fails where CI or
// MODELCHECK_REQUIRE_EVERYSTATE is set.
func needChecker(t *testing.T) string {
	t.Helper()
	path, err := exec.LookPath(cmp.Or(os.Getenv("EVERYSTATE_BIN"), "everystate"))
	if err == nil {
		// The same test Check uses: a version manager's shim with no
		// version chosen is found on PATH but prints no version.
		if help, _ := exec.CommandContext(t.Context(), path, "-help").Output(); !bytes.HasPrefix(help, []byte("everystate ")) {
			err = fmt.Errorf("%s is not a working checker", path)
		}
	}
	if err != nil {
		if os.Getenv("CI") != "" || os.Getenv("MODELCHECK_REQUIRE_EVERYSTATE") != "" {
			t.Fatal(err)
		}
		t.Skipf("everystate is not installed (%v); run mise install", err)
	}
	return path
}
