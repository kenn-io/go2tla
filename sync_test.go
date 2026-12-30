package modelcheck_test

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.kenn.io/go2tla"
)

const guarded = "testdata/guarded/guarded.go"

// A caller reads the shared version, then writes. A write over a version that
// moved since the read loses the other caller's update. The contract has no
// lock: Model.Sync supplies it.
const staleWrite = `EXTENDS Naturals
VARIABLES version, saw, lost
vars == <<version, saw, lost>>
Init == version = 0 /\ lost = FALSE /\ saw = [a \in {"First", "Second"} |-> 0]
Read(self) == saw' = [saw EXCEPT ![self] = version] /\ UNCHANGED <<version, lost>>
Write(self) == version' = version + 1 /\ lost' = (lost \/ version # saw[self]) /\ UNCHANGED saw
NoLostUpdate == ~lost
`

// Work that must not overlap: each caller starts and ends it.
const oneAtATime = `VARIABLES running, overlapped
vars == <<running, overlapped>>
Init == running = {} /\ overlapped = FALSE
Start(self) == running' = running \cup {self} /\ overlapped' = (overlapped \/ running # {})
End(self) == running' = running \ {self} /\ UNCHANGED overlapped
OneAtATime == ~overlapped
`

func without(m modelcheck.Model, keys ...string) modelcheck.Model {
	m.Sync = maps.Clone(m.Sync)
	for _, key := range keys {
		delete(m.Sync, key)
	}
	return m
}

// The mutex comes from Model.Sync, not from the contract. Each way of taking
// one passes with it and loses an update without it.
func TestMutexKeepsCallersApart(t *testing.T) {
	path := contract(t, "StaleWrite", staleWrite, "NoLostUpdate")
	for _, test := range []struct {
		function, receiver string
		assigns            map[string][]string
	}{
		{"counter.add", "c.mu", map[string][]string{"n": {"Read"}, "c.n": {"Write"}}},
		{"counter.addLater", "c.mu", map[string][]string{"n": {"Read"}, "c.n": {"Write"}}},
		{"embedded.add", "e", map[string][]string{"n": {"Read"}, "e.n": {"Write"}}},
	} {
		t.Run(test.function, func(t *testing.T) {
			model := modelcheck.Model{
				File: guarded, Function: test.function, Actors: []string{"First", "Second"},
				Assigns: test.assigns,
				Sync:    map[string]modelcheck.Primitive{test.receiver: {Kind: modelcheck.Mutex}},
			}
			modelcheck.Verify(t, model, path)

			failure := modelcheck.ExpectViolation(t, without(model, test.receiver), path, "NoLostUpdate")
			wantLastStep(t, failure, "the stale write", "/ Write")
		})
	}
}

// A second Lock by the caller that holds the mutex never returns, and the
// checker says so. The counterexample names the mutex as the test does.
func TestLockingAHeldMutexIsADeadlock(t *testing.T) {
	const code = "package twice\n\nimport \"sync\"\n\ntype box struct{ mu sync.Mutex }\n\nfunc (b *box) twice() {\n\tb.mu.Lock()\n\tb.mu.Lock()\n\tb.mu.Unlock()\n}\n"
	source := writeSource(t, "twice.go", code)
	model := modelcheck.Model{
		File: source, Function: "box.twice", Actors: []string{"Only"},
		Sync: map[string]modelcheck.Primitive{"b.mu": {Kind: modelcheck.Mutex}},
	}
	const nothing = "VARIABLES idle\nvars == <<idle>>\nInit == idle = TRUE\nAlways == idle\n"
	var failure *modelcheck.Violation
	err := modelcheck.Check(t.Context(), model, contract(t, "Nothing", nothing, "Always"))
	if !errors.As(err, &failure) || failure.Status != "deadlock" {
		t.Fatalf("want a deadlock, got %v", err)
	}
	if failure.State["b.mu"] != `"Only"` {
		t.Errorf("want the final state to show b.mu held by Only, got %v", failure.State)
	}
	if text := failure.Error(); !strings.Contains(text, "twice.go:8:2  b.mu.Lock / Mutex.Lock") || strings.Contains(text, "goSync") {
		t.Errorf("want the Lock named by its Go call and no generated variable name:\n%s", text)
	}
}

// Go stops the program when it unlocks a mutex nobody holds. The model stops
// too: no step follows, and the checker reports a deadlock whose last step is
// the unlock, with Go's message in the final state.
func TestUnlockingAFreeMutexStopsTheProgram(t *testing.T) {
	const code = "package free\n\nimport \"sync\"\n\ntype box struct {\n\tmu sync.Mutex\n\trw sync.RWMutex\n}\n\nfunc (b *box) unlock() {\n\tb.mu.Unlock()\n}\n\nfunc (b *box) runlock() {\n\tb.rw.RUnlock()\n}\n\nfunc (b *box) wunlock() {\n\tb.rw.Unlock()\n}\n\nfunc (b *box) later() {\n\tdefer b.mu.Unlock()\n}\n"
	source := writeSource(t, "free.go", code)
	// The contract already extends Naturals, which an RWMutex's reader count
	// makes the generated module extend as well.
	const nothing = "EXTENDS Naturals\nVARIABLES idle\nvars == <<idle>>\nInit == idle = 0\nAlways == idle = 0\n"
	for _, test := range []struct {
		function, key string
		kind          modelcheck.Kind
		message       string
	}{
		{"box.unlock", "b.mu", modelcheck.Mutex, `"sync: unlock of unlocked mutex"`},
		{"box.runlock", "b.rw", modelcheck.RWMutex, `"sync: RUnlock of unlocked RWMutex"`},
		{"box.wunlock", "b.rw", modelcheck.RWMutex, `"sync: Unlock of unlocked RWMutex"`},
		// The deferred unlock runs as the caller returns, its last step.
		{"box.later", "b.mu", modelcheck.Mutex, `"sync: unlock of unlocked mutex"`},
	} {
		model := modelcheck.Model{File: source, Function: test.function, Actors: []string{"Only"}, Sync: map[string]modelcheck.Primitive{test.key: {Kind: test.kind}}}
		var failure *modelcheck.Violation
		err := modelcheck.Check(t.Context(), model, contract(t, "Nothing", nothing, "Always"))
		if !errors.As(err, &failure) || failure.Status != "deadlock" || failure.State["fatal error"] != test.message {
			t.Errorf("%s: want a deadlock with %s, got %v", test.function, test.message, err)
		}
	}
}

// Go lets one goroutine lock a mutex and another unlock it. Without anything
// that orders the two, the unlock can come first, and Go stops the program.
func TestOneCallerLocksAndAnotherUnlocks(t *testing.T) {
	const code = "package baton\n\nimport \"sync\"\n\ntype baton struct {\n\tmu    sync.Mutex\n\ttaken bool\n}\n\nfunc (b *baton) hold() {}\n\nfunc (b *baton) take() {\n\tb.mu.Lock()\n\tb.hold()\n}\n\nfunc (b *baton) give() {\n\tif b.taken {\n\t\tb.mu.Unlock()\n\t}\n}\n"
	source := writeSource(t, "baton.go", code)
	const passing = "VARIABLES held\nvars == <<held>>\nInit == held = FALSE\nHold(self) == held' = TRUE\nAlways == held \\in BOOLEAN\n"
	path := contract(t, "Passing", passing, "Always")
	model := modelcheck.Model{
		Actors: []string{"Taker", "Giver"},
		Processes: map[string]modelcheck.Process{
			"Taker": {File: source, Function: "baton.take"},
			"Giver": {File: source, Function: "baton.give"},
		},
		Calls: map[string][]string{"b.hold": {"Hold"}},
		Sync:  map[string]modelcheck.Primitive{"b.mu": {Kind: modelcheck.Mutex}},
	}
	// The giver checks a flag the model does not follow, so it may unlock
	// before the taker locks.
	var failure *modelcheck.Violation
	err := modelcheck.Check(t.Context(), model, path)
	if !errors.As(err, &failure) || failure.Status != "deadlock" || failure.State["fatal error"] != `"sync: unlock of unlocked mutex"` {
		t.Fatalf("want the early unlock to stop the program, got %v", err)
	}
	wantLastStep(t, failure, "the giver's unlock", "Giver", "b.mu.Unlock / Mutex.Unlock")
	// The flag set once the taker holds the lock orders them, and the
	// giver's unlock of the taker's lock is allowed.
	model.Conditions = map[string]string{"b.taken": "held"}
	modelcheck.Verify(t, model, path)
}

// A contract that extends GoSync can read the state of a declared value.
// Here an action asks who holds the mutex when a write happens.
func TestContractReadsTheStateOfASyncValue(t *testing.T) {
	const writes = `EXTENDS GoSync
VARIABLES unlockedWrite
vars == <<unlockedWrite>>
Init == unlockedWrite = FALSE
WriteCur(self) == unlockedWrite' = (unlockedWrite \/ GoSyncState("s.mu") # self)
AlwaysLockedWrite == ~unlockedWrite
`
	path := contract(t, "Writes", writes, "AlwaysLockedWrite")
	model := modelcheck.Model{
		File: unlocked, Function: "state.each", Actors: []string{"First", "Second"},
		Assigns: map[string][]string{"s.cur": {"WriteCur"}},
		Sync:    map[string]modelcheck.Primitive{"s.mu": {Kind: modelcheck.Mutex}},
	}
	// The range statement assigns s.cur before the lock is taken.
	failure := modelcheck.ExpectViolation(t, model, path, "AlwaysLockedWrite")
	wantLastStep(t, failure, "the write in the range statement", "unlocked.go:19:")
	model.Conditions = map[string]string{"range items": "FALSE"}
	modelcheck.Verify(t, model, path)

	module, err := modelcheck.GenerateSync(model)
	if err != nil || !strings.Contains(module, `name = "s.mu" -> goSync1`) {
		t.Errorf("want GoSync to map the test's name to the mutex's variable, got %v:\n%s", err, module)
	}
	// A name the model does not declare stops the check. Check keeps the
	// model it could not load, so keep it in this test's directory.
	t.Setenv("TMPDIR", t.TempDir())
	const misnamed = "EXTENDS GoSync\nVARIABLES idle\nvars == <<idle>>\nInit == idle = TRUE\nWriteCur(self) == UNCHANGED idle\nFree == GoSyncState(\"s.lock\") = \"\"\n"
	if err := modelcheck.Check(t.Context(), model, contract(t, "Misnamed", misnamed, "Free")); err == nil || !strings.Contains(err.Error(), "none of the conditions were true") {
		t.Errorf("want a name GoSync does not have refused, got %v", err)
	}
	// The module name belongs to the generator while Sync is in use.
	modelcheck.WriteTestFile(t, filepath.Join(filepath.Dir(path), "GoSync.tla"), "---- MODULE GoSync ----\n====\n", 0o600)
	if err := modelcheck.Check(t.Context(), model, path); err == nil || !strings.Contains(err.Error(), "GoSync.tla is reserved") {
		t.Errorf("want a GoSync.tla beside the contract refused, got %v", err)
	}
}

func counterLocks(first, second string) modelcheck.Model {
	return modelcheck.Model{
		Actors: []string{"First", "Second"},
		Processes: map[string]modelcheck.Process{
			"First":  {File: guarded, Function: "counter.add"},
			"Second": {File: guarded, Function: "drain"},
		},
		Assigns: map[string][]string{"n": {"Read"}, "c.n": {"Write"}, "st.n": {"Write"}},
		Sync: map[string]modelcheck.Primitive{
			"c.mu":  {Kind: modelcheck.Mutex, Name: first},
			"st.mu": {Kind: modelcheck.Mutex, Name: second},
		},
	}
}

// Two expressions can name one mutex. Name says so. Without it each spelling
// is a mutex of its own and keeps nobody out.
func TestTwoExpressionsNameOneMutex(t *testing.T) {
	path := contract(t, "StaleWrite", staleWrite, "NoLostUpdate")
	modelcheck.Verify(t, counterLocks("counter.mu", "counter.mu"), path)
	modelcheck.ExpectViolation(t, counterLocks("", ""), path, "NoLostUpdate")
}

// One expression can name a different mutex for each caller. Server.open and
// Session.close both lock s.mu, and those are two locks, so the code loses an
// update. The types see two places and ask; ByActor says they are two.
func TestOneExpressionNamesAMutexPerCaller(t *testing.T) {
	path := contract(t, "StaleWrite", staleWrite, "NoLostUpdate")
	model := modelcheck.Model{
		Actors: []string{"First", "Second"},
		Processes: map[string]modelcheck.Process{
			"First":  {File: guarded, Function: "Server.open"},
			"Second": {File: guarded, Function: "Session.close"},
		},
		Assigns: map[string][]string{"n": {"Read"}, "s.conns": {"Write"}, "s.srv.conns": {"Write"}},
		Sync:    map[string]modelcheck.Primitive{"s.mu": {Kind: modelcheck.Mutex}},
	}
	// The types put s.mu on two types, so the check asks which it is. One
	// mutex would keep the callers apart, which the code does not.
	shared, apart := choice(t, model, "s.mu", path)
	var lost *modelcheck.Violation
	if shared != nil || !errors.As(apart, &lost) || lost.Name != "NoLostUpdate" {
		t.Errorf("want one mutex to pass and a mutex each to lose an update, got %v and %v", shared, apart)
	}

	model.Sync = map[string]modelcheck.Primitive{"s.mu": {
		Kind: modelcheck.Mutex, ByActor: map[string]string{"First": "Server.mu", "Second": "Session.mu"},
	}}
	failure := modelcheck.ExpectViolation(t, model, path, "NoLostUpdate")
	if failure.State["Server.mu"] == "" || failure.State["Session.mu"] == "" {
		t.Errorf("want both mutexes in the final state under their names, got %v", failure.State)
	}

	// The close that takes the Server's lock reaches it through the
	// pointer s.srv, which can point elsewhere, so the mutex is not at a
	// fixed place and is refused, with a Name too.
	model.Processes["Second"] = modelcheck.Process{File: guarded, Function: "Session.closeGuarded"}
	model.Sync = map[string]modelcheck.Primitive{
		"s.mu":     {Kind: modelcheck.Mutex, Name: "Server.mu"},
		"s.srv.mu": {Kind: modelcheck.Mutex, Name: "Server.mu"},
	}
	rejectedBy(t, model, "StaleWrite", "s.srv.mu is declared Mutex in Sync, but s.srv is a pointer, so what it points to can change")
}

// Readers share an RWMutex and a writer has it alone.
func TestRWMutexAdmitsReadersTogetherAndWritersAlone(t *testing.T) {
	const access = `VARIABLES reading, writing, overlapped, torn
vars == <<reading, writing, overlapped, torn>>
Init == reading = {} /\ writing = {} /\ overlapped = FALSE /\ torn = FALSE
StartRead(self) == /\ reading' = reading \cup {self}
                   /\ overlapped' = (overlapped \/ reading # {})
                   /\ torn' = (torn \/ writing # {})
                   /\ UNCHANGED writing
EndRead(self) == reading' = reading \ {self} /\ UNCHANGED <<writing, overlapped, torn>>
StartWrite(self) == /\ writing' = writing \cup {self}
                    /\ torn' = (torn \/ writing # {} \/ reading # {})
                    /\ UNCHANGED <<reading, overlapped>>
EndWrite(self) == writing' = writing \ {self} /\ UNCHANGED <<reading, overlapped, torn>>
WritersAreAlone == ~torn
ReadersNeverOverlap == ~overlapped
`
	alone := contract(t, "Access", access, "WritersAreAlone")
	together := contract(t, "Access", access, "ReadersNeverOverlap")
	model := func(read, write string, actors ...string) modelcheck.Model {
		m := modelcheck.Model{
			Actors: actors, Processes: map[string]modelcheck.Process{},
			Calls:   map[string][]string{},
			Assigns: map[string][]string{},
			Sync:    map[string]modelcheck.Primitive{"t.mu": {Kind: modelcheck.RWMutex}},
		}
		for _, actor := range actors {
			function := write
			if strings.HasPrefix(actor, "Reader") {
				function = read
			}
			m.Processes[actor] = modelcheck.Process{File: guarded, Function: function}
			if function == read {
				m.Assigns["value"], m.Calls["t.metrics.observe"] = []string{"StartRead"}, []string{"EndRead"}
			} else {
				m.Assigns["t.rows[key]"], m.Assigns["t.version"] = []string{"StartWrite"}, []string{"EndWrite"}
			}
		}
		return m
	}

	// RLock and Lock.
	shared := model("table.get", "table.set", "Reader1", "Reader2", "Writer")
	modelcheck.Verify(t, shared, alone)
	overlap := modelcheck.ExpectViolation(t, shared, together, "ReadersNeverOverlap")
	wantLastStep(t, overlap, "a second reader inside the read lock", "value = ... / StartRead")
	modelcheck.ExpectViolation(t, without(shared, "t.mu"), alone, "WritersAreAlone")

	writers := model("", "table.set", "Writer1", "Writer2")
	modelcheck.Verify(t, writers, alone)
	modelcheck.ExpectViolation(t, without(writers, "t.mu"), alone, "WritersAreAlone")

	// TryRLock against Lock, and TryLock against RLock.
	for _, pair := range [][2]string{{"table.peek", "table.set"}, {"table.get", "table.replace"}} {
		tried := model(pair[0], pair[1], "Reader1", "Reader2", "Writer")
		modelcheck.Verify(t, tried, alone)
		modelcheck.ExpectViolation(t, tried, together, "ReadersNeverOverlap")
		modelcheck.ExpectViolation(t, without(tried, "t.mu"), alone, "WritersAreAlone")
	}

	// A sync.Mutex has no read lock, so this declaration cannot be right.
	shared.Sync = map[string]modelcheck.Primitive{"t.mu": {Kind: modelcheck.Mutex}}
	rejectedBy(t, shared, "Access", "a sync.Mutex has no RLock")
}

// Go holds back new readers once a writer waits. A caller that takes the read
// lock twice can therefore block for good: the writer waits for the first
// read lock, and the second waits for the writer.
func TestReaderThatLocksAgainDeadlocksBehindAWaitingWriter(t *testing.T) {
	const nothing = "VARIABLES idle\nvars == <<idle>>\nInit == idle = TRUE\nAlways == idle\n"
	path := contract(t, "Nothing", nothing, "Always")
	model := modelcheck.Model{
		Actors: []string{"Reader", "Writer"},
		Processes: map[string]modelcheck.Process{
			"Reader": {File: guarded, Function: "table.lookup"},
			"Writer": {File: guarded, Function: "table.set"},
		},
		Sync: map[string]modelcheck.Primitive{"t.mu": {Kind: modelcheck.RWMutex}},
	}
	var failure *modelcheck.Violation
	if err := modelcheck.Check(t.Context(), model, path); !errors.As(err, &failure) || failure.Status != "deadlock" {
		t.Fatalf("want a deadlock, got %v", err)
	}
	if got := failure.State["t.mu"]; got != `[writer |-> "Writer", waiting |-> TRUE, readers |-> 1]` {
		t.Errorf("want the writer waiting behind one reader, got %s", got)
	}

	// Two readers that lock twice never wait for each other.
	model.Actors = []string{"Reader", "Other"}
	model.Processes = map[string]modelcheck.Process{"Other": {File: guarded, Function: "table.lookup"}, "Reader": model.Processes["Reader"]}
	modelcheck.Verify(t, model, path)
}

// TryLock returns whether it took the lock, and the branch on that result is
// what keeps a second cycle out.
func TestTryLockResultDecidesTheBranch(t *testing.T) {
	path := contract(t, "Cycles", oneAtATime, "OneAtATime")
	model := func(function string) modelcheck.Model {
		return modelcheck.Model{
			File: guarded, Function: function, Actors: []string{"First", "Second"},
			Calls: map[string][]string{"j.cycle": {"Start", "End"}},
			Sync:  map[string]modelcheck.Primitive{"j.mu": {Kind: modelcheck.Mutex}},
		}
	}
	modelcheck.Verify(t, model("job.runOnce"), path)
	modelcheck.ExpectViolation(t, without(model("job.runOnce"), "j.mu"), path, "OneAtATime")

	// The lock is taken but its result is dropped, so both callers go on.
	modelcheck.ExpectViolation(t, model("job.runIgnoring"), path, "OneAtATime")

	// A local that holds the result and nothing else carries it to the branch.
	modelcheck.Verify(t, model("job.runLocal"), path)
	// A local that is also assigned something else is explored both ways.
	modelcheck.ExpectViolation(t, model("job.runForced"), path, "OneAtATime")
}

// A lock attempt inside a larger condition has no step of its own.
func TestLockAttemptInsideALargerConditionIsRejected(t *testing.T) {
	const code = "package job\n\nimport (\n\t\"sync\"\n\t\"sync/atomic\"\n)\n\ntype job struct {\n\tmu    sync.Mutex\n\tbusy  atomic.Bool\n\tready bool\n}\n\nfunc (j *job) cycle() {}\n\nfunc (j *job) run() {\n\tif j.ready && j.mu.TryLock() {\n\t\tj.cycle()\n\t}\n}\n\nfunc (j *job) idle() {\n\tif j.ready && !j.busy.Load() {\n\t\tj.cycle()\n\t}\n}\n"
	source := writeSource(t, "job.go", code)
	model := modelcheck.Model{
		File: source, Function: "job.run", Actors: []string{"First"},
		Sync: map[string]modelcheck.Primitive{"j.mu": {Kind: modelcheck.Mutex}},
	}
	rejectedBy(t, model, "Cycles", "job.go:17:5: j.mu.TryLock (Mutex.TryLock) must be a whole statement")

}

// Once.Do runs the function for the first caller, and every caller goes on
// only after it returned.
func TestOnceRunsTheFunctionOnceAndEveryCallerWaitsForIt(t *testing.T) {
	const dialing = `EXTENDS Naturals
VARIABLES dials, dialing, early
vars == <<dials, dialing, early>>
Init == dials = 0 /\ dialing = FALSE /\ early = FALSE
BeginDial(self) == dials' = dials + 1 /\ dialing' = TRUE /\ UNCHANGED early
EndDial(self) == dialing' = FALSE /\ UNCHANGED <<dials, early>>
Transmit(self) == early' = (early \/ dials = 0 \/ dialing) /\ UNCHANGED <<dials, dialing>>
DialedOnce == dials <= 1
TransmitsAfterTheDial == ~early
`
	both := contract(t, "Dialing", dialing, "DialedOnce", "TransmitsAfterTheDial")
	model := modelcheck.Model{
		File: guarded, Function: "conn.send", Actors: []string{"First", "Second", "Third"},
		Calls: map[string][]string{"c.once.Do": {"BeginDial", "EndDial"}, "c.transmit": {"Transmit"}},
		Sync:  map[string]modelcheck.Primitive{"c.once": {Kind: modelcheck.Once}},
	}
	modelcheck.Verify(t, model, both)
	modelcheck.ExpectViolation(t, without(model, "c.once"), both, "DialedOnce")

}

// A declaration is checked against the Go types when the file's package can
// be loaded. A type that only looks like a mutex is not one.
func TestSyncDeclarationMustMatchTheGoType(t *testing.T) {
	path := contract(t, "StaleWrite", staleWrite, "NoLostUpdate")
	model := func(function, receiver, field string, kind modelcheck.Kind) modelcheck.Model {
		return modelcheck.Model{
			File: lookalike, Function: function, Actors: []string{"First", "Second"},
			Assigns: map[string][]string{"balance": {"Read"}, field: {"Write"}},
			Sync:    map[string]modelcheck.Primitive{receiver: {Kind: kind}},
		}
	}
	for _, test := range []struct {
		model modelcheck.Model
		want  string
	}{
		{model("ledger.deposit", "l.mu", "l.balance", modelcheck.Mutex), "l.mu is declared Mutex in Sync, but l.mu.Lock is a method of lookalike.gate, not sync.Mutex"},
		{model("vault.deposit", "v.mu", "v.balance", modelcheck.Mutex), "v.mu is declared Mutex in Sync, but v.mu.Lock is a method of sync.RWMutex, not sync.Mutex"},
	} {
		if err := modelcheck.Check(t.Context(), test.model, path); err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("want %q, got %v", test.want, err)
		}
	}
	// The look-alike keeps nobody out, which a hand-written binding of its
	// calls would have hidden.
	modelcheck.ExpectViolation(t, without(model("ledger.deposit", "l.mu", "l.balance", modelcheck.Mutex), "l.mu"), path, "NoLostUpdate")
	modelcheck.Verify(t, model("vault.deposit", "v.mu", "v.balance", modelcheck.RWMutex), path)

	// A file copied out of its package without the type it needs gives the
	// check nothing to confirm the declaration against. Taking it as
	// declared would let the look-alike pass, so the check refuses it.
	source, err := os.ReadFile(lookalike)
	if err != nil {
		t.Fatal(err)
	}
	const declaration = "// gate has a Lock and an Unlock that keep nobody out.\ntype gate struct{ entered int }\n"
	if strings.Count(string(source), declaration) != 1 {
		t.Fatal("fixture does not declare gate where expected")
	}
	alone := writeSource(t, "ledger.go", strings.Replace(string(source), declaration, "", 1))
	copied := model("ledger.deposit", "l.mu", "l.balance", modelcheck.Mutex)
	copied.File = alone
	if err := modelcheck.Check(t.Context(), copied, path); err == nil || !strings.Contains(err.Error(), "but the Go types do not resolve l.mu.Lock to a method, and Sync needs them to") {
		t.Errorf("want a declaration the types cannot confirm refused, got %v", err)
	}
}

// A lock that is not a sync type has no built-in meaning, even with a Lock
// method: the keyed lock's Lock takes a key, so it is not a sync.Mutex.
func TestKeyedLockIsNotAMutex(t *testing.T) {
	model := modelcheck.Model{
		File: lookalike, Function: "merges.merge", Actors: []string{"First", "Second"},
		Sync: map[string]modelcheck.Primitive{"m.locks": {Kind: modelcheck.Mutex}},
	}
	rejectedBy(t, model, "StaleWrite", "m.locks.Lock is called with 1 arguments, but Mutex.Lock takes 0, so m.locks is not a Mutex")
}

// Once.Do and a writer's Lock take more than one step,
// and the generator gives a deferred built-in call one effect. Some
// methods of a declared value have no meaning to give at all.
func TestCallWithoutABuiltInMeaningIsRejected(t *testing.T) {
	const source = "testdata/deferred/deferred.go"
	for _, test := range []struct {
		function, key string
		kind          modelcheck.Kind
		want          string
	}{
		{"conn.later", "c.once", modelcheck.Once, "deferred.go:21:2: a deferred Once.Do is not supported"},
		{"conn.writeLater", "c.rw", modelcheck.RWMutex, "deferred.go:25:2: a deferred RWMutex.Lock is not supported"},
		{"conn.readLocker", "c.rw", modelcheck.RWMutex, "c.rw is declared RWMutex in Sync, and RLocker returns the read lock as a value"},
	} {
		model := modelcheck.Model{
			File: source, Function: test.function, Actors: []string{"First"},
			Sync: map[string]modelcheck.Primitive{test.key: {Kind: test.kind}},
		}
		if _, err := modelcheck.Generate(model, "Dialing"); err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("%s: want %q, got %v", test.function, test.want, err)
		}
	}
}

func TestSyncEntryThatCannotBeRightIsRejected(t *testing.T) {
	base := modelcheck.Model{File: guarded, Function: "counter.add", Actors: []string{"First", "Second"}}
	for _, test := range []struct {
		name  string
		sync  map[string]modelcheck.Primitive
		calls map[string][]string
		want  string
	}{
		{"a renamed receiver", map[string]modelcheck.Primitive{"c.lock": {Kind: modelcheck.Mutex}}, nil,
			`Sync entry "c.lock" matches nothing: no selected function calls a Mutex method on c.lock`},
		{"a mutex declared a Once", map[string]modelcheck.Primitive{"c.mu": {Kind: modelcheck.Once}}, nil,
			"c.mu is declared Once in Sync, but c.mu.Lock is a method of sync.Mutex, not sync.Once"},
		{"an unknown kind", map[string]modelcheck.Primitive{"c.mu": {Kind: "Semaphore"}}, nil, `unknown Kind "Semaphore"`},
		{"an unknown actor", map[string]modelcheck.Primitive{"c.mu": {Kind: modelcheck.Mutex, ByActor: map[string]string{"Third": "other"}}}, nil,
			`ByActor names unknown actor "Third"`},
		{"one name for two kinds", map[string]modelcheck.Primitive{
			"c.mu": {Kind: modelcheck.Mutex, Name: "guard"}, "c.n": {Kind: modelcheck.RWMutex, Name: "guard"}}, nil,
			`"guard" is declared both`},
		{"a call bound twice", map[string]modelcheck.Primitive{"c.mu": {Kind: modelcheck.Mutex}}, map[string][]string{"c.mu.Lock": {"Acquire"}},
			"c.mu.Lock has the meaning of Mutex.Lock from Sync and is also bound in Calls"},
	} {
		model := base
		model.Sync, model.Calls = test.sync, test.calls
		if _, err := modelcheck.Generate(model, "StaleWrite"); err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("%s: want %q, got %v", test.name, test.want, err)
		}
	}
}

// Inspect reports the sync types a function uses as the Go types name them,
// with the Sync entry that models each, or the reason there is none.
func TestInspectRecognizesSyncTypes(t *testing.T) {
	type entry struct {
		key, goType string
		kind        modelcheck.Kind
		object, why string
	}
	for _, test := range []struct {
		file, function string
		want           []entry
	}{
		{guarded, "counter.add", []entry{{"c.mu", "sync.Mutex", modelcheck.Mutex, "counter.mu", ""}}},
		{guarded, "drain", []entry{{"st.mu", "sync.Mutex", modelcheck.Mutex, "counter.mu", ""}}},
		{guarded, "embedded.add", []entry{{"e", "sync.Mutex", modelcheck.Mutex, "embedded.Mutex", ""}}},
		{guarded, "table.get", []entry{{"t.mu", "sync.RWMutex", modelcheck.RWMutex, "table.mu", ""}}},
		{guarded, "job.runOnce", []entry{{"j.mu", "sync.Mutex", modelcheck.Mutex, "job.mu", ""}}},
		{guarded, "conn.send", []entry{{"c.once", "sync.Once", modelcheck.Once, "conn.once", ""}}},
		// A function made by sync.OnceFunc in a struct field can be replaced
		// through any value that holds it. One in a package variable that is
		// only called is a Once.
		{guarded, "server.stop", []entry{{"s.release", "function made by sync.OnceFunc", "", "", ""}}},
		{guarded, "current", []entry{{"loadSettings", "sync.OnceValue", modelcheck.Once, "loadSettings", ""}}},
		{guarded, "stream.close", []entry{{"s.closed", "atomic.Bool", "", "stream.closed", ""}}},
		{guarded, "reports.report", []entry{
			{"r.flights", "singleflight.Group", "", "reports.flights", "only a mutex or a Once has a built-in meaning"},
			{"r.served", "atomic.Int64", "", "reports.served", ""},
		}},
		// A group has no built-in meaning. A mutex declared in the function
		// is not at a fixed place.
		{guarded, "reports.reportLater", []entry{{"r.flights", "singleflight.Group", "", "reports.flights", "only a mutex or a Once has a built-in meaning"}}},
		{guarded, "tally", []entry{{"mu", "sync.Mutex", "", "local mu", "mu is a local variable, which a call can make anew"}}},
		{guarded, "Server.open", []entry{{"s.mu", "sync.Mutex", modelcheck.Mutex, "Server.mu", ""}}},
		{guarded, "Session.close", []entry{{"s.mu", "sync.Mutex", modelcheck.Mutex, "Session.mu", ""}}},
		{guarded, "Session.closeGuarded", []entry{{"s.srv.mu", "sync.Mutex", "", "Session.srv.mu", "s.srv is a pointer, so what it points to can change"}}},
		{guarded, "workers.finish", []entry{
			{"w.seen", "sync.Map", "", "workers.seen", "the keys and values of a map are not modeled"},
			{"w.count", "atomic.Int64", "", "workers.count", "the value of a counter is not modeled"},
			{"atomic.AddInt64", "atomic function", "", "", "the value behind the pointer is not modeled"},
			{"w.wg", "sync.WaitGroup", "", "workers.wg", "bind Add, Done and Wait to actions, and Wait then waits until its action can happen"},
		}},
		{guarded, "pool.run", []entry{
			{"p.guard", "sync.Locker", "", "pool.guard", "an interface, so the type behind it decides what Lock means"},
			{"p.ready", "sync.Cond", "", "pool.ready", "Wait blocks until another goroutine signals"},
			{"p.buffers", "sync.Pool", "", "pool.buffers", "what a pool holds is not modeled"},
			{"p.latest", "atomic.Pointer", "", "pool.latest", "the value of a pointer is not modeled"},
			{"p.config", "atomic.Value", "", "pool.config", "the stored value is not modeled"},
			{"p.tasks", "errgroup.Group", "", "pool.tasks", "its Go method starts a goroutine inside the errgroup package"},
		}},
		// A type with a Lock method is not a mutex, and a mutex reached
		// through a pointer the function looked up is not known to be shared.
		{lookalike, "ledger.deposit", nil},
		{lookalike, "merges.merge", nil},
		{lookalike, "keyed.Lock", []entry{
			{"k.mu", "sync.Mutex", modelcheck.Mutex, "keyed.mu", ""},
			{"lock", "sync.Mutex", "", "local lock", "lock is a pointer to a sync.Mutex, so the sync.Mutex it reaches can change"},
		}},
	} {
		t.Run(test.file+"/"+test.function, func(t *testing.T) {
			modelcheck.ParallelGo(t)
			o := mustInspect(t, test.file, test.function)
			if o.Untyped != "" {
				t.Fatalf("types not loaded: %s", o.Untyped)
			}
			if len(o.Sync) != len(test.want) {
				t.Fatalf("got %+v, want %+v", o.Sync, test.want)
			}
			for i, want := range test.want {
				site := o.Sync[i]
				if site.Key != want.key || site.Type != want.goType || site.Kind != want.kind || site.Object != want.object ||
					(site.Kind == "") == (site.Unmodeled == "") || !strings.Contains(site.Unmodeled, want.why) {
					t.Errorf("site %d: got %+v, want %+v", i, site, want)
				}
			}
			switch test.function {
			case "keyed.Lock":
				// Reassigning lock rules out the built-in model even for k.mu.
				m := modelcheck.Model{File: test.file, Function: o.Function, Actors: []string{"First"},
					Sync: map[string]modelcheck.Primitive{"k.mu": {Kind: modelcheck.Mutex}}}
				if _, err := modelcheck.Generate(m, "Contract"); err == nil || !strings.Contains(err.Error(), "lock is assigned while the function runs") {
					t.Errorf("want reassigned lock refused, got %v", err)
				}
			case "pool.run":
				checkInspection(t, test.file, o, 3) // Get and both Loads are nested calls.
			default:
				checkInspection(t, test.file, o, 0)
			}
		})
	}
}

func checkUnmodeledSync(t *testing.T, file, function, key, why string) {
	t.Helper()
	outline := mustInspect(t, file, function)
	found := false
	for _, site := range outline.Sync {
		if site.Key != key {
			continue
		}
		found = true
		if site.Kind != "" || !strings.Contains(site.Unmodeled, why) {
			t.Errorf("%s: %s has Kind %q and the reason %q, want no Kind and %q", function, key, site.Kind, site.Unmodeled, why)
		}
	}
	if !found {
		t.Errorf("%s: %s is not listed: %+v", function, key, outline.Sync)
	}
}

// Without the package's types nothing is recognized, and Inspect says why. In
// a package that has errors elsewhere, a field whose type did resolve is.
func TestInspectWithoutTypesRecognizesNothing(t *testing.T) {
	untyped := writeSource(t, "store.go", "package store\n\nfunc (s *store) put() {\n\ts.mu.Lock()\n\tdefer s.mu.Unlock()\n}\n")
	outline := mustInspect(t, untyped, "store.put")
	if len(outline.Sync) != 0 || !strings.Contains(outline.Untyped, "does not type-check") || !strings.Contains(outline.Untyped, "undefined: store") {
		t.Errorf("want nothing recognized and the type error named, got Sync %+v, Untyped %q", outline.Sync, outline.Untyped)
	}
	if len(outline.Calls) != 2 {
		t.Errorf("want the calls still listed from syntax, got %+v", outline.Calls)
	}

	const code = "package box\n\nimport \"sync\"\n\ntype box struct {\n\tmu sync.Mutex\n\tn  missing\n}\n\nfunc (b *box) add() {\n\tb.mu.Lock()\n\tb.mu.Unlock()\n}\n"
	broken := writeSource(t, "box.go", code)
	outline = mustInspect(t, broken, "box.add")
	if len(outline.Sync) != 1 || outline.Sync[0].Kind != modelcheck.Mutex || !strings.Contains(outline.Untyped, "undefined: missing") {
		t.Errorf("want b.mu recognized beside the reported error, got Sync %+v, Untyped %q", outline.Sync, outline.Untyped)
	}
}

const lookalike = "testdata/lookalike/lookalike.go"

// A result reaches a branch only through a local that holds it for this
// caller alone. A package variable is shared, a declaration without a value
// gives the zero value again, and a parenthesized name is the same name.
func TestResultReachesABranchOnlyThroughThisCallersLocal(t *testing.T) {
	path := contract(t, "Cycles", oneAtATime, "OneAtATime")
	model := func(function string) modelcheck.Model {
		return modelcheck.Model{
			File: lookalike, Function: function, Actors: []string{"First", "Second", "Third"},
			Calls: map[string][]string{"j.cycle": {"Start", "End"}},
			Sync:  map[string]modelcheck.Primitive{"j.mu": {Kind: modelcheck.Mutex}},
		}
	}
	// The second caller's failed TryLock can clear what the first stored.
	modelcheck.ExpectViolation(t, model("job.runShared"), path, "OneAtATime")
	modelcheck.Verify(t, model("job.runParens"), path)

	// The first pass takes the lock and skips the cycle. The second pass
	// starts with locked false again, so it runs the cycle.
	const working = "EXTENDS Naturals\nVARIABLES worked, passes\nvars == <<worked, passes>>\nInit == worked = FALSE /\\ passes = 0\nNext(self) == passes' = passes + 1 /\\ UNCHANGED worked\nStart(self) == worked' = TRUE /\\ UNCHANGED passes\nEnd(self) == UNCHANGED vars\nNeverWorked == ~worked\n"
	fresh := model("job.runFresh")
	fresh.Actors = []string{"Only"}
	fresh.Calls["j.next"] = []string{"Next"}
	fresh.Conditions = map[string]string{"j.more()": "passes < 2", "j.first()": "passes = 1"}
	modelcheck.ExpectViolation(t, fresh, contract(t, "Working", working, "NeverWorked"), "NeverWorked")
}

// Recognition and the check agree on where a value lives. A value a call
// returns or an index finds, and one reached from a local, are not at a fixed
// place. A type that only looks like a mutex is refused even when a call
// returns it.
func TestWhereAValueLivesDecidesWhatIsShared(t *testing.T) {
	for _, test := range []struct{ function, key, why string }{
		{"boxes.byKey", "b.locks[key]", "b.locks is a map of *sync.Mutex, so which value a call reaches depends on the index"},
		{"muBox.byCall", "m.get()", "m.get() is the result of a call"},
		{"server.shadow", "s.mu", "s is a local variable, which a call can make anew"},
		{"svc.stop", "s.release", "s.release is a struct field that holds a function made by sync.OnceFunc"},
	} {
		checkUnmodeledSync(t, lookalike, test.function, test.key, test.why)
	}

	model := modelcheck.Model{
		File: lookalike, Function: "gated", Actors: []string{"First"},
		Sync: map[string]modelcheck.Primitive{"openGate()": {Kind: modelcheck.Mutex}},
	}
	rejectedBy(t, model, "Gates", "openGate().Lock is a method of lookalike.gate, not sync.Mutex")
	// A local mutex is refused by the check with the same reason.
	local := modelcheck.Model{
		File: guarded, Function: "tally", Actors: []string{"First", "Second"},
		Sync: map[string]modelcheck.Primitive{"mu": {Kind: modelcheck.Mutex}},
	}
	if _, err := modelcheck.GenerateSync(local); err == nil || !strings.Contains(err.Error(), "mu is declared Mutex in Sync, but mu is a local variable, which a call can make anew") {
		t.Errorf("want a local mutex refused, got %v", err)
	}
}

// Two types that embed a mutex, or a struct holding one, by value have a
// mutex each. The types see two places for one entry and ask.
func TestEmbeddedMutexesOfTwoTypesAreTwoValues(t *testing.T) {
	const counting = `EXTENDS Integers
VARIABLES n, saw, lost
vars == <<n, saw, lost>>
Init == n = 0 /\ lost = FALSE /\ saw = [a \in {"Opener", "Closer"} |-> 0]
Read(self) == saw' = [saw EXCEPT ![self] = n] /\ UNCHANGED <<n, lost>>
Write(self) == n' = n + 1 /\ lost' = (lost \/ n # saw[self]) /\ UNCHANGED saw
NoLostUpdate == ~lost
`
	path := contract(t, "Counting", counting, "NoLostUpdate")
	for _, test := range []struct{ open, close, key string }{
		{"openCounter.open", "closeCounter.close", "c"},
		{"baseOpener.open", "baseCloser.close", "c.mu"},
	} {
		model := modelcheck.Model{
			Actors: []string{"Opener", "Closer"},
			Processes: map[string]modelcheck.Process{
				"Opener": {File: lookalike, Function: test.open},
				"Closer": {File: lookalike, Function: test.close},
			},
			Assigns: map[string][]string{"n": {"Read"}, "c.n": {"Write"}, "c.shared.n": {"Write"}},
			Sync:    map[string]modelcheck.Primitive{test.key: {Kind: modelcheck.Mutex}},
		}
		shared, apart := choice(t, model, test.key, path)
		var lost *modelcheck.Violation
		if shared != nil || !errors.As(apart, &lost) || lost.Name != "NoLostUpdate" {
			t.Errorf("%s: want one mutex to pass and a mutex each to lose an update, got %v and %v", test.open, shared, apart)
		}
	}
}

// A writer that unlocks while it still waits for readers leaves Go's RWMutex
// broken. The check reports it as it reports an unlock of a free lock.
func TestUnlockingWhileTheWriterWaitsStopsTheCheck(t *testing.T) {
	const code = "package rw\n\nimport \"sync\"\n\ntype box struct{ rw sync.RWMutex }\n\nfunc (b *box) read() {\n\tb.rw.RLock()\n\tb.rw.RUnlock()\n}\n\nfunc (b *box) write() {\n\tb.rw.Lock()\n\tb.rw.Unlock()\n}\n\nfunc (b *box) release() {\n\tif b.ready {\n\t\tb.rw.Unlock()\n\t}\n}\n"
	source := writeSource(t, "rw.go", code)
	const nothing = "EXTENDS Naturals\nVARIABLES idle\nvars == <<idle>>\nInit == idle = 0\nAlways == idle = 0\n"
	model := modelcheck.Model{
		Actors: []string{"Reader", "Writer", "Releaser"},
		Processes: map[string]modelcheck.Process{
			"Reader":   {File: source, Function: "box.read"},
			"Writer":   {File: source, Function: "box.write"},
			"Releaser": {File: source, Function: "box.release"},
		},
		Sync: map[string]modelcheck.Primitive{"b.rw": {Kind: modelcheck.RWMutex}},
		// The releaser unlocks only while the writer waits for the reader.
		Conditions: map[string]string{"b.ready": `GoSyncState("b.rw").waiting /\ GoSyncState("b.rw").readers > 0`},
	}
	var failure *modelcheck.Violation
	err := modelcheck.Check(t.Context(), model, contract(t, "Nothing", nothing, "Always"))
	if !errors.As(err, &failure) || failure.Status != "deadlock" || !strings.Contains(failure.State["fatal error"], "whose writer still waits for readers") {
		t.Fatalf("want the unlock while the writer waits to stop the check, got %v", err)
	}
}

// A file under check can be a test file. Its package's types still decide
// what is a mutex.
func TestTestFileIsCheckedAgainstItsTypes(t *testing.T) {
	const ledger = "testdata/lookalike/ledger_test.go"
	outline := mustInspect(t, ledger, "testLedger.deposit")
	if outline.Untyped != "" || len(outline.Sync) != 0 {
		t.Errorf("want the test file typed and its gate not listed, got Untyped %q, Sync %+v", outline.Untyped, outline.Sync)
	}
	model := modelcheck.Model{
		File: ledger, Function: "testLedger.deposit", Actors: []string{"First"},
		Sync: map[string]modelcheck.Primitive{"l.mu": {Kind: modelcheck.Mutex}},
	}
	rejectedBy(t, model, "Ledger", "is a method of lookalike.gate, not sync.Mutex")
}

// A receiver passed by value is the caller's copy, so its mutex keeps no two
// callers apart. Inspect does not offer it, and the check refuses it.
func TestValueReceiverMutexIsEachCallersOwn(t *testing.T) {
	const code = "package copy\n\nimport \"sync\"\n\ntype box struct {\n\tmu sync.Mutex\n\tn  *int\n}\n\nfunc (b box) add() {\n\tb.mu.Lock()\n\t*b.n++\n\tb.mu.Unlock()\n}\n"
	source := writeSource(t, "copy.go", code)
	outline := mustInspect(t, source, "box.add")
	if len(outline.Sync) != 1 || outline.Sync[0].Kind != "" || !strings.Contains(outline.Sync[0].Unmodeled, "b is passed by value, so each call works on a copy of its own") {
		t.Errorf("want b.mu listed without a meaning, got %+v (Untyped %q)", outline.Sync, outline.Untyped)
	}
	model := modelcheck.Model{
		File: source, Function: "box.add", Actors: []string{"First", "Second"},
		Sync: map[string]modelcheck.Primitive{"b.mu": {Kind: modelcheck.Mutex}},
	}
	if _, err := modelcheck.GenerateSync(model); err == nil || !strings.Contains(err.Error(), "b.mu is declared Mutex in Sync, but b is passed by value, so each call works on a copy of its own") {
		t.Errorf("want a mutex in a copy refused, got %v", err)
	}
}

// Cond.Wait unlocks its mutex while it waits. The model does not follow that,
// so a declared mutex in a function that waits is refused, and Inspect does
// not offer it.
func TestCondWaitKeepsTheMutexOutOfSync(t *testing.T) {
	outline := mustInspect(t, lookalike, "waiter.take")
	for _, site := range outline.Sync {
		if site.Key == "w.mu" && (site.Kind != "" || !strings.Contains(site.Unmodeled, "sync.Cond.Wait, which unlocks a mutex while it waits")) {
			t.Errorf("want w.mu not offered beside Cond.Wait, got %+v", site)
		}
	}
	model := modelcheck.Model{
		File: lookalike, Function: "waiter.take", Actors: []string{"First"},
		Sync: map[string]modelcheck.Primitive{"w.mu": {Kind: modelcheck.Mutex}},
	}
	rejectedBy(t, model, "Waiting", "Sync declares w.mu a mutex, and the function calls sync.Cond.Wait")
}

// A Cond.Wait anywhere in the function, in a function literal too, refuses a
// mutex the function declares in Sync, whether the literal runs there or not.
func TestCondWaitInAFunctionLiteralIsRefused(t *testing.T) {
	head := "package cw\n\nimport \"sync\"\n\ntype w struct {\n\tmu    sync.Mutex\n\tc     sync.Cond\n\tlater func()\n}\n\nfunc (x *w) take() {\n"
	model := func(body string) modelcheck.Model {
		return modelcheck.Model{
			File: writeSource(t, "cw.go", head+body+"}\n"), Function: "w.take", Actors: []string{"First"},
			Sync: map[string]modelcheck.Primitive{"x.mu": {Kind: modelcheck.Mutex}},
		}
	}
	for name, body := range map[string]string{
		"called literal":     "\tx.mu.Lock()\n\tfunc() { x.c.Wait() }()\n\tx.mu.Unlock()\n",
		"stored literal":     "\tx.mu.Lock()\n\tx.later = func() { x.c.Wait() }\n\tx.mu.Unlock()\n",
		"mutex in a literal": "\tfunc() { x.mu.Lock() }()\n\tx.c.Wait()\n\tdefer func() { x.mu.Unlock() }()\n",
	} {
		if _, err := modelcheck.Generate(model(body), "Waiting"); err == nil || !strings.Contains(err.Error(), "Sync declares x.mu a mutex, and the function calls sync.Cond.Wait") {
			t.Errorf("%s: want the mutex refused beside Cond.Wait, got %v", name, err)
		}
	}
	// Control: without the Wait, the same code is followed.
	for name, body := range map[string]string{
		"stored literal":     "\tx.mu.Lock()\n\tx.later = func() {}\n\tx.mu.Unlock()\n",
		"mutex in a literal": "\tfunc() { x.mu.Lock() }()\n\tdefer func() { x.mu.Unlock() }()\n",
	} {
		if _, err := modelcheck.Generate(model(body), "Waiting"); err != nil {
			t.Errorf("%s: want the code followed without a Wait, got %v", name, err)
		}
	}
}

// A literal of a type that does not resolve must not stop recognition of
// what does resolve.
func TestUnresolvedLiteralDoesNotStopRecognition(t *testing.T) {
	const code = "package box\n\nimport \"sync\"\n\ntype box struct{ mu sync.Mutex }\n\nvar spare = missing{}\n\nfunc (b *box) add() {\n\tb.mu.Lock()\n\tb.mu.Unlock()\n}\n"
	source := writeSource(t, "box.go", code)
	outline := mustInspect(t, source, "box.add")
	if len(outline.Sync) != 1 || outline.Sync[0].Kind != modelcheck.Mutex || !strings.Contains(outline.Untyped, "undefined: missing") {
		t.Errorf("want b.mu recognized beside the type error, got Sync %+v, Untyped %q", outline.Sync, outline.Untyped)
	}
}

// GoSync is the module that holds the state of the values in Sync, so a
// contract cannot have that name while the model has Sync.
func TestContractCannotBeNamedGoSyncWithSync(t *testing.T) {
	model := modelcheck.Model{
		File: guarded, Function: "counter.add", Actors: []string{"First"},
		Sync: map[string]modelcheck.Primitive{"c.mu": {Kind: modelcheck.Mutex}},
	}
	rejectedBy(t, model, "GoSync", `contract module "GoSync" is reserved`)
	model.Sync = nil
	mustGenerate(t, model, "GoSync")
}

// A sync value whose only calls never run is not offered: the generator
// would find no call to give it a meaning.
func TestSyncValueOnlyInCodeThatNeverRunsIsNotOffered(t *testing.T) {
	const code = "package late\n\nimport \"sync\"\n\ntype box struct{ mu sync.Mutex }\n\nfunc (b *box) late() {\n\treturn\n\tb.mu.Lock()\n}\n"
	source := writeSource(t, "late.go", code)
	outline := mustInspect(t, source, "box.late")
	if len(outline.Sync) != 0 {
		t.Errorf("want nothing offered, got %+v", outline.Sync)
	}
}

// LoadTypes loads what its patterns name.
func TestLoadTypesKeepsOnlyWhatItRead(t *testing.T) {
	dir := writeFiles(t, map[string]string{
		"go.mod":      "module example.test/load\n\ngo 1.27.3\n",
		"box.go":      "package load\n\nimport \"sync\"\n\ntype box struct{ mu sync.Mutex }\n\nfunc (b *box) add() {\n\tb.mu.Lock()\n\tb.mu.Unlock()\n}\n",
		"sub/flag.go": "package sub\n\nimport \"sync/atomic\"\n\ntype flag struct{ on atomic.Bool }\n\nfunc (f *flag) set() { f.on.Store(true) }\n",
	})
	typed := func(file string) bool {
		outlines, err := modelcheck.InspectFile(filepath.Join(dir, file))
		if err != nil {
			t.Fatal(err)
		}
		return outlines[0].Untyped == ""
	}
	if err := modelcheck.LoadTypes(dir, "."); err != nil {
		t.Fatal(err)
	}
	if !typed("box.go") || typed("sub/flag.go") {
		t.Errorf("want only the named package loaded")
	}
	if err := modelcheck.LoadTypes(dir, "./..."); err != nil {
		t.Fatal(err)
	}
	if !typed("sub/flag.go") {
		t.Errorf("want the sub package loaded")
	}
}

// writeSource writes Go source to a file of its own, which the go command
// loads as a package of one file, so its types are known.
func writeSource(t *testing.T, name, code string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	modelcheck.WriteTestFile(t, path, code, 0o600)
	return path
}

// choice runs the model three ways: as given, where the check must refuse
// to guess whether the callers share the value; with Name, as one shared
// value; and with ByActor, as one value per caller. It returns the errors of
// the last two.
func choice(t *testing.T, model modelcheck.Model, key, path string) (shared, apart error) {
	t.Helper()
	var refused *modelcheck.SyncChoiceError
	if err := modelcheck.Check(t.Context(), model, path); !errors.As(err, &refused) || refused.Key != key {
		t.Fatalf("want the check to refuse to guess about %s, got %v", key, err)
	}
	if !strings.Contains(refused.Error(), "give the entry Name if it is one value, or ByActor for one value per caller") {
		t.Errorf("the refusal does not name both choices: %v", refused)
	}
	entry := model.Sync[key]
	model.Sync = maps.Clone(model.Sync)
	entry.Name = "one " + key
	model.Sync[key] = entry
	shared = modelcheck.Check(t.Context(), model, path)
	entry.Name, entry.ByActor = "", map[string]string{}
	for _, actor := range model.Actors {
		entry.ByActor[actor] = actor + "'s " + key
	}
	model.Sync[key] = entry
	apart = modelcheck.Check(t.Context(), model, path)
	return shared, apart
}

// A local struct that holds a pointer to a mutex does not say which mutex,
// so Inspect does not offer it.
func TestLocalHoldingAPointerToAMutexIsNotOffered(t *testing.T) {
	source := writeSource(t, "wrap.go", "package wrap\n\nimport \"sync\"\n\nfunc lockFresh() {\n\tx := struct{ mu *sync.Mutex }{new(sync.Mutex)}\n\tx.mu.Lock()\n\tx.mu.Unlock()\n}\n")
	outline := mustInspect(t, source, "lockFresh")
	if len(outline.Sync) != 1 || outline.Sync[0].Kind != "" || !strings.Contains(outline.Sync[0].Unmodeled, "x.mu is a pointer to a sync.Mutex") {
		t.Errorf("want x.mu not offered, got %+v", outline.Sync)
	}
}

// A Name that is another entry's key joins that entry, as a Name both
// entries share does.
func TestNameJoinsTheEntryItNames(t *testing.T) {
	path := contract(t, "StaleWrite", staleWrite, "NoLostUpdate")
	modelcheck.Verify(t, counterLocks("", "c.mu"), path)
}

// writePackage writes a module of one package and returns its directory, so
// the Go types of every file load together.
func writePackage(t *testing.T, files map[string]string) string {
	t.Helper()
	files["go.mod"] = "module example.test/pkg\n\ngo 1.27.3\n"
	return writeFiles(t, files)
}

// A followed function in another file is read with that file's types. The
// caller's calls after it are read with the caller's again, so its Unlock
// frees the mutex its Lock took.
func TestFollowedFunctionInAnotherFileLeavesTheCallersLock(t *testing.T) {
	dir := writePackage(t, map[string]string{
		"run.go": "package pkg\n\nimport \"sync\"\n\ntype s struct {\n\tmu   sync.Mutex\n\tflag sync.Mutex\n}\n\nfunc (x *s) start() {}\nfunc (x *s) end()   {}\n\nfunc (x *s) run() {\n\tx.mu.Lock()\n\tx.start()\n\tx.help()\n\tx.end()\n\tx.mu.Unlock()\n}\n",
		// The comment moves help's calls to offsets the caller's file does
		// not have.
		"help.go": "package pkg\n\n// help takes a lock of its own while the caller holds x.mu, and lets it go\n// before it returns.\nfunc (x *s) help() {\n\tx.flag.Lock()\n\tx.flag.Unlock()\n}\n",
	})
	run := filepath.Join(dir, "run.go")
	model := modelcheck.Model{
		Actors:    []string{"First", "Second"},
		Processes: map[string]modelcheck.Process{"First": {File: run, Function: "s.run"}, "Second": {File: run, Function: "s.run"}},
		Calls:     map[string][]string{"x.start": {"Start"}, "x.end": {"End"}},
		Follow:    map[string]string{"x.help": "s.help"},
		Sync:      map[string]modelcheck.Primitive{"x.mu": {Kind: modelcheck.Mutex}, "x.flag": {Kind: modelcheck.Mutex}},
	}
	path := contract(t, "OneAtATime", oneAtATime, "OneAtATime")
	modelcheck.Verify(t, model, path)
	modelcheck.ExpectViolation(t, without(model, "x.mu"), path, "OneAtATime")
}

// A condition written for one function keeps its meaning there when the
// model declares Sync values.
func TestFunctionConditionHoldsBesideSync(t *testing.T) {
	source := writeSource(t, "on.go", "package on\n\nimport \"sync\"\n\ntype s struct {\n\tmu sync.Mutex\n\ton bool\n}\n\nfunc (x *s) hit() {}\n\nfunc (x *s) run() {\n\tx.mu.Lock()\n\tif x.on {\n\t\tx.hit()\n\t}\n\tx.mu.Unlock()\n}\n")
	model := modelcheck.Model{
		File: source, Function: "s.run", Actors: []string{"Only"},
		Calls:      map[string][]string{"x.hit": {"Hit"}},
		Conditions: map[string]string{"x.on": "FALSE", "s.run: x.on": "TRUE"},
		Sync:       map[string]modelcheck.Primitive{"x.mu": {Kind: modelcheck.Mutex}},
	}
	path := contract(t, "Hits", hits, "NeverHit")
	modelcheck.ExpectViolation(t, model, path, "NeverHit")
	// Control: without the function's own condition the branch is never
	// taken.
	delete(model.Conditions, "s.run: x.on")
	modelcheck.Verify(t, model, path)
}

const hits = `VARIABLES hit
vars == <<hit>>
Init == hit = FALSE
Hit(self) == hit' = TRUE
NeverHit == ~hit
`

// A local of a followed function that holds a result is that function's
// own. A local of the caller spelled the same keeps the caller's result.
func TestFollowedFunctionsResultLocalIsItsOwn(t *testing.T) {
	// help holds x.b when it tries it, so its own attempt always fails,
	// the opposite of a lone caller's attempt on x.a.
	source := writeSource(t, "try.go", "package try\n\nimport \"sync\"\n\ntype s struct{ a, b sync.Mutex }\n\nfunc (x *s) hit() {}\n\nfunc (x *s) run() {\n\tok := x.a.TryLock()\n\tx.help()\n\tif !ok {\n\t\tx.hit()\n\t}\n}\n\nfunc (x *s) help() {\n\tx.b.Lock()\n\tok := x.b.TryLock()\n\tif !ok {\n\t\tx.b.Unlock()\n\t}\n}\n")
	model := modelcheck.Model{
		Actors:    []string{"First", "Second"},
		Processes: map[string]modelcheck.Process{"First": {File: source, Function: "s.run"}, "Second": {File: source, Function: "s.run"}},
		Calls:     map[string][]string{"x.hit": {"Hit"}},
		Follow:    map[string]string{"x.help": "s.help"},
		Sync:      map[string]modelcheck.Primitive{"x.a": {Kind: modelcheck.Mutex}, "x.b": {Kind: modelcheck.Mutex}},
	}
	path := contract(t, "Hits", hits, "NeverHit")
	// The first caller keeps x.a, so the second caller's attempt fails.
	modelcheck.ExpectViolation(t, model, path, "NeverHit")
	// Control: a caller alone takes x.a, while the helper's attempt fails.
	// A helper's ok stored in the caller's register would reach Hit.
	model.Actors = []string{"First"}
	delete(model.Processes, "Second")
	modelcheck.Verify(t, model, path)
}

// Work done at most once, counted up to two.
const countWork = `EXTENDS Naturals
VARIABLES works
vars == <<works>>
Init == works = 0
Work(self) == works' = IF works < 2 THEN works + 1 ELSE works
Hit(self) == works' = 2
AtMostOnce == works <= 1
`

// A goroutine whose only work is a call on a Sync value changes what other
// callers see, so it is not left out unasked.
func TestGoroutineWithASyncCallMustBeNamed(t *testing.T) {
	source := writeSource(t, "hold.go", "package hold\n\nimport \"sync\"\n\ntype s struct{ mu sync.Mutex }\n\nfunc (x *s) hit() {}\n\nfunc (x *s) run() {\n\tgo func() {\n\t\tx.mu.Lock()\n\t}()\n\tif !x.mu.TryLock() {\n\t\tx.hit()\n\t}\n}\n")
	model := modelcheck.Model{
		File: source, Function: "s.run", Actors: []string{"Only"},
		Calls: map[string][]string{"x.hit": {"Hit"}},
		Sync:  map[string]modelcheck.Primitive{"x.mu": {Kind: modelcheck.Mutex}},
	}
	path := contract(t, "Hits", hits, "NeverHit")
	if err := modelcheck.Check(t.Context(), model, path); !errors.Is(err, modelcheck.ErrUnboundGo) || !strings.Contains(err.Error(), `the call on the Sync entry "x.mu"`) {
		t.Fatalf("want the goroutine reported as unbound, got %v", err)
	}
	// Named, the goroutine can hold the lock when the caller tries it.
	model.Actors = []string{"Only", "Holder"}
	model.Go = map[string][]string{"func": {"Holder"}}
	modelcheck.ExpectViolation(t, model, path, "NeverHit")
	// Left out on purpose, the lock stays free.
	model.Actors = []string{"Only"}
	model.Go = map[string][]string{"func": {}}
	modelcheck.Verify(t, model, path)
}

// A function a call runs that is not a method on the actor's receiver gives
// no Sync value its meaning, even when it spells one like the caller does.
func TestSyncInAFunctionAnActorCallsIsRefused(t *testing.T) {
	source := writeSource(t, "two.go", "package two\n\nimport \"sync\"\n\ntype counter struct{ mu sync.Mutex }\n\nvar c counter\n\nfunc (c *counter) add() {\n\tc.mu.Lock()\n\tother()\n\tc.mu.Unlock()\n}\n\nfunc other() {\n\tc.mu.Lock()\n\tc.mu.Unlock()\n}\n")
	model := modelcheck.Model{
		File: source, Function: "counter.add", Actors: []string{"Only"},
		Follow: map[string]string{"other": "other"},
		Sync:   map[string]modelcheck.Primitive{"c.mu": {Kind: modelcheck.Mutex}},
	}
	rejectedBy(t, model, "Two", "the walk reaches it through the call other, which is not a method called on the actor's own receiver")
	// Control: bound by hand, the call is not followed and the key is one.
	model.Follow = nil
	mustGenerate(t, model, "Two")
}

// A write of a struct that holds a mutex replaces the mutex, whatever the
// key's spelling. The refusal names the way out: leave the mutex out of Sync
// and bind its calls by hand, which the contract then describes.
func TestWriteOfAHolderIsRefusedWithAWayOut(t *testing.T) {
	source := writeSource(t, "conn.go", "package conn\n\nimport \"sync\"\n\ntype conn struct {\n\tmu sync.Mutex\n\tn  int\n}\n\nfunc (c *conn) start() {}\nfunc (c *conn) end()   {}\n\nfunc (c *conn) reset() {\n\tc.mu.Lock()\n\tc.start()\n\tc.end()\n\tc.mu.Unlock()\n\t*c = conn{}\n}\n")
	model := modelcheck.Model{
		File: source, Function: "conn.reset", Actors: []string{"First", "Second"},
		Calls: map[string][]string{"c.start": {"Start"}, "c.end": {"End"}},
		Sync:  map[string]modelcheck.Primitive{"c.mu": {Kind: modelcheck.Mutex}},
	}
	var write *modelcheck.SyncWriteError
	_, err := modelcheck.Generate(model, "OneAtATime")
	if !errors.As(err, &write) || write.Type != "sync.Mutex" || !strings.Contains(err.Error(), "*c is assigned while the function runs, and it holds a sync.Mutex") || !strings.Contains(err.Error(), "leave the sync.Mutex values out of Sync and bind their calls to actions in Calls") {
		t.Fatalf("want the write refused with the way out, got %v", err)
	}
	// The way out: the contract takes the lock, and the check runs.
	const locked = `VARIABLES running, overlapped, holder
vars == <<running, overlapped, holder>>
Init == running = {} /\ overlapped = FALSE /\ holder = ""
Acquire(self) == holder = "" /\ holder' = self /\ UNCHANGED <<running, overlapped>>
Release(self) == holder' = "" /\ UNCHANGED <<running, overlapped>>
Start(self) == running' = running \cup {self} /\ overlapped' = (overlapped \/ running # {}) /\ UNCHANGED holder
End(self) == running' = running \ {self} /\ UNCHANGED <<overlapped, holder>>
OneAtATime == ~overlapped
`
	path := contract(t, "OneAtATime", locked, "OneAtATime")
	model.Sync = nil
	model.Calls["c.mu.Lock"] = []string{"Acquire"}
	model.Calls["c.mu.Unlock"] = []string{"Release"}
	modelcheck.Verify(t, model, path)
	delete(model.Calls, "c.mu.Lock")
	delete(model.Calls, "c.mu.Unlock")
	modelcheck.ExpectViolation(t, model, path, "OneAtATime")
}

// Sync needs the Go types of what the rule reads: the way to each declared
// value, and the target of each write. A file whose receiver type is not
// there, or a write to a field the types do not know, is refused rather
// than taken as declared.
func TestSyncNeedsTheTypesItReads(t *testing.T) {
	missing := writeSource(t, "missing.go", "package missing\n\nimport \"sync\"\n\nfunc work() {}\n\nfunc (x *gone) run() {\n\tx.once.Do(work)\n\tx.once = sync.Once{}\n\tx.once.Do(work)\n}\n")
	model := modelcheck.Model{
		File: missing, Function: "gone.run", Actors: []string{"Only"},
		Calls: map[string][]string{"x.once.Do": {"Work"}},
		Sync:  map[string]modelcheck.Primitive{"x.once": {Kind: modelcheck.Once}},
	}
	rejectedBy(t, model, "Count", "missing.go:9:2: x.once is assigned while the function runs, and Sync needs the Go type of every write")
	path := contract(t, "Count", countWork, "AtMostOnce")
	model.Sync = nil
	modelcheck.ExpectViolation(t, model, path, "AtMostOnce")

	unknown := writeSource(t, "unknown.go", "package unknown\n\nimport \"sync\"\n\ntype s struct{ once sync.Once }\n\nfunc work() {}\n\nfunc (x *s) run() {\n\tx.once.Do(work)\n\tx.later = 1\n}\n")
	model = modelcheck.Model{
		File: unknown, Function: "s.run", Actors: []string{"Only"},
		Sync: map[string]modelcheck.Primitive{"x.once": {Kind: modelcheck.Once}},
	}
	var write *modelcheck.SyncWriteError
	if _, err := modelcheck.Generate(model, "Count"); !errors.As(err, &write) || !strings.Contains(err.Error(), "unknown.go:11:2: x.later is assigned while the function runs, and Sync needs the Go type of every write") {
		t.Errorf("want a write the types do not know refused, got %v", err)
	}
}

// A file whose module the go command cannot read has no types at all. Its
// declared calls are refused rather than taken as declared.
func TestFileWithoutTypesIsRefused(t *testing.T) {
	dir := writeFiles(t, map[string]string{
		"go.mod":  "this is not a go.mod\n",
		"lock.go": "package lock\n\nimport \"sync\"\n\ntype s struct{ mu sync.Mutex }\n\nfunc (x *s) run() {\n\tx.mu.Lock()\n\tx.mu.Unlock()\n}\n",
	})
	model := modelcheck.Model{
		File: filepath.Join(dir, "lock.go"), Function: "s.run", Actors: []string{"Only"},
		Sync: map[string]modelcheck.Primitive{"x.mu": {Kind: modelcheck.Mutex}},
	}
	rejectedBy(t, model, "Lock", "x.mu is declared Mutex in Sync, and Sync needs the Go types of the code it reads, which could not be loaded")
	// Control: without Sync the file is read from its syntax, as before.
	model.Sync = nil
	mustGenerate(t, model, "Lock")
}

// Go evaluates a select case's operands before it chooses a case, default
// or not, so a Sync call there changes its value at no place in the order
// of steps. It is refused.
func TestSyncCallInASelectCaseIsRefused(t *testing.T) {
	path := contract(t, "Hits", hits, "NeverHit")
	source := writeSource(t, "sel.go", "package sel\n\nimport \"sync\"\n\ntype s struct{ mu sync.Mutex }\n\nfunc (x *s) hit() {}\n\nfunc (x *s) run(ch chan bool) {\n\tselect {\n\tcase ch <- x.mu.TryLock():\n\tdefault:\n\t}\n\tif !x.mu.TryLock() {\n\t\tx.hit()\n\t}\n}\n")
	model := modelcheck.Model{
		File: source, Function: "s.run", Actors: []string{"Only"},
		Calls: map[string][]string{"x.hit": {"Hit"}},
		Sync:  map[string]modelcheck.Primitive{"x.mu": {Kind: modelcheck.Mutex}},
	}
	const want = "x.mu.TryLock (Mutex.TryLock) is part of a select case, where Go evaluates it before the case is chosen"
	var place *modelcheck.SyncPlaceError
	if err := modelcheck.Check(t.Context(), model, path); !errors.As(err, &place) || !strings.Contains(err.Error(), want) {
		t.Fatalf("want %q, got %v", want, err)
	}
	// Control: the same attempt as a statement before the select takes the
	// mutex, so the second attempt fails and the work is hit.
	model.File = writeSource(t, "before.go", "package before\n\nimport \"sync\"\n\ntype s struct{ mu sync.Mutex }\n\nfunc (x *s) hit() {}\n\nfunc (x *s) run(ch chan bool) {\n\tok := x.mu.TryLock()\n\tselect {\n\tcase ch <- ok:\n\tdefault:\n\t}\n\tif !x.mu.TryLock() {\n\t\tx.hit()\n\t}\n}\n")
	modelcheck.ExpectViolation(t, model, path, "NeverHit")
}

// A result stored in a variable a goroutine literal shares with the function
// around it is not the literal's own: another goroutine can write it between
// the attempt and the read. Here one literal's attempt fails while the parent
// holds the mutex, the other's succeeds after, and both read success.
func TestResultInACapturedVariableIsShared(t *testing.T) {
	path := contract(t, "OneAtATime", oneAtATime, "OneAtATime")
	literal := func(declare string) string {
		return "\tgo func() {\n\t\tok " + declare + " x.mu.TryLock()\n\t\tif ok {\n\t\t\tx.start()\n\t\t\tx.end()\n\t\t\tx.mu.Unlock()\n\t\t}\n\t}()\n"
	}
	head := "package lit\n\nimport \"sync\"\n\ntype s struct{ mu sync.Mutex }\n\nfunc (x *s) start() {}\nfunc (x *s) end()   {}\n\nfunc (x *s) run() {\n\tx.mu.Lock()\n"
	model := modelcheck.Model{
		File:     writeSource(t, "shared.go", head+"\tok := false\n\t_ = ok\n"+literal("=")+literal("=")+"\tx.mu.Unlock()\n}\n"),
		Function: "s.run", Actors: []string{"Parent", "A", "B"},
		Go:    map[string][]string{"func": {"A"}, "func#2": {"B"}},
		Calls: map[string][]string{"x.start": {"Start"}, "x.end": {"End"}},
		Sync:  map[string]modelcheck.Primitive{"x.mu": {Kind: modelcheck.Mutex}},
	}
	modelcheck.ExpectViolation(t, model, path, "OneAtATime")
	// Control: each literal's own ok holds its own attempt.
	model.File = writeSource(t, "own.go", head+literal(":=")+literal(":=")+"\tx.mu.Unlock()\n}\n")
	modelcheck.Verify(t, model, path)
}

// A goroutine's function literal reads the receiver and parameters of the
// function around it. When a Follow entry runs that function, as launch
// here, they hold whatever the call passed: each caller's own local, so the
// Once is refused, naming the entry. launch's own b keeps the caller's b
// from renaming s, so the callees' check of captured names lets it through.
func TestGoroutineLiteralTakesTheScopeOfItsGoStatement(t *testing.T) {
	path := contract(t, "Count", countWork, "AtMostOnce")
	source := writeSource(t, "g.go", "package g\n\nimport \"sync\"\n\ntype box struct{ once sync.Once }\n\nfunc work() {}\n\nfunc run() {\n\tvar b box\n\tlaunch(&b)\n}\n\nfunc launch(s *box) {\n\tb := 0\n\t_ = b\n\tgo func() { s.once.Do(work) }()\n}\n")
	model := modelcheck.Model{
		Actors:    []string{"First", "Second", "C1", "C2"},
		Processes: map[string]modelcheck.Process{"First": {File: source, Function: "run"}, "Second": {File: source, Function: "run"}},
		Follow:    map[string]string{"launch": "launch"},
		Go:        map[string][]string{"func": {"C1", "C2"}},
		Calls:     map[string][]string{"s.once.Do": {"Work"}},
		Sync:      map[string]modelcheck.Primitive{"s.once": {Kind: modelcheck.Once}},
	}
	const want = `s belongs to the function around this goroutine's literal, which Follow["launch"] also runs through a call`
	var place *modelcheck.SyncPlaceError
	if err := modelcheck.Check(t.Context(), model, path); !errors.As(err, &place) || !strings.Contains(err.Error(), want) {
		t.Errorf("want %q, got %v", want, err)
	}
	// Control: each caller's local is its own, so the work runs twice.
	modelcheck.ExpectViolation(t, without(model, "s.once"), path, "AtMostOnce")

	// Started in the function the actor runs, a literal shares the actor's
	// receiver: both goroutines reach one Once. start follows near, in its
	// own file, and helps, in another file at start's offset; neither makes
	// start a function a call runs.
	dir := writePackage(t, map[string]string{
		"types.go": "package own\n\nimport \"sync\"\n\ntype srv struct{ once sync.Once }\n\nfunc work() {}\n",
		"a.go":     "package own\n\nfunc (s *srv) start() {\n\ts.helps()\n\ts.near()\n\tgo func() { s.once.Do(work) }()\n\tgo func() { s.once.Do(work) }()\n}\n\nfunc (s *srv) near() {}\n",
		"b.go":     "package own\n\nfunc (s *srv) helps() {}\n",
	})
	shared := modelcheck.Model{
		File: filepath.Join(dir, "a.go"), Function: "srv.start", Actors: []string{"Parent", "C1", "C2"},
		Follow: map[string]string{"s.helps": "srv.helps", "s.near": "srv.near"},
		Go:     map[string][]string{"func": {"C1"}, "func#2": {"C2"}},
		Calls:  map[string][]string{"s.once.Do": {"Work"}},
		Sync:   map[string]modelcheck.Primitive{"s.once": {Kind: modelcheck.Once}},
	}
	modelcheck.Verify(t, shared, path)
	modelcheck.ExpectViolation(t, without(shared, "s.once"), path, "AtMostOnce")
}
