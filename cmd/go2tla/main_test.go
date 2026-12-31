package main

import (
	"bytes"
	"errors"
	"flag"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"go.kenn.io/go2tla/internal/engine"
	"go.kenn.io/go2tla/internal/everystate"
	"go.kenn.io/go2tla/internal/scenariotest"
)

const placeholderFailure = "invariant-init RuleNotWrittenYet violated"

func wantOutput(t *testing.T, got string, parts ...string) {
	t.Helper()
	for _, part := range parts {
		if !strings.Contains(got, part) {
			t.Errorf("missing %q in output:\n%s", part, got)
		}
	}
}

func command(t *testing.T, args ...string) string {
	t.Helper()
	var out bytes.Buffer
	if err := run(t.Context(), args, &out); err != nil {
		t.Fatalf("go2tla %s: %v", strings.Join(args, " "), err)
	}
	return out.String()
}

func read(t *testing.T, path string) string {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

func starterFor(t *testing.T, file string, functions []string, contract string, follow map[string]string) starter {
	t.Helper()
	s, err := build(file, functions, contract, nil, follow)
	if err != nil {
		t.Fatalf("build starter for %v: %v", functions, err)
	}
	return s
}

func write(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestScanSeparatesFunctionsItCanModel(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "store.go", `package store

func (s *store) put(v string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.value = v
}

func (s *store) drain(job any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch job.(type) {
	case func():
	}
}

func (s *store) size() int { return len(s.value) }
`)
	write(t, dir, "store_test.go", "package store\n\nfunc helper(s *store) { s.mu.Lock() }\n")

	out := command(t, "scan", dir)
	if !strings.Contains(out, "store.go:3  store.put  locks s.mu") {
		t.Errorf("scan does not list the function it can model:\n%s", out)
	}
	if strings.Contains(out, "store.drain") || strings.Contains(out, "store.size") || strings.Contains(out, "helper") {
		t.Errorf("scan lists a function that switches on a type, takes no lock, or is test code:\n%s", out)
	}
	if !strings.Contains(out, "2 functions take a lock or use a sync type. 1 can be modeled now; 1 use syntax the generator does not support (type switch in 1).") {
		t.Errorf("scan does not count what blocks the rest:\n%s", out)
	}
	if all := command(t, "scan", "-all", dir); !strings.Contains(all, "store.go:9  store.drain  not yet: type switch") {
		t.Errorf("scan -all does not explain the blocked function:\n%s", all)
	}
}

// The starter must work in a repository that only imports this module: the
// test compiles there, runs the checker, and fails on the placeholder rule
// alone. Finished with a rule, it passes because of the mutex the starter
// declared from the package's types, and fails once that line is removed.
func TestInitStartsACheckInAnotherModule(t *testing.T) {
	dir, file, test := module(t, "internal/engine/testdata/cache/cache.go")

	out := command(t, "init", "-contract", "LoadOnce", file, "cache.get")
	if !strings.Contains(out, "go test -count=1 -run '^TestGo2tlaLoadOnce$'") {
		t.Fatalf("init does not say how to run the check:\n%s", out)
	}
	if err := run(t.Context(), []string{"init", "-contract", "LoadOnce", file, "cache.get"}, &bytes.Buffer{}); err == nil {
		t.Fatal("init overwrote a check that already exists")
	}

	test(placeholderFailure)

	// Finish the check as internal/engine/testdata/cache/LoadOnce.tla does: its contract
	// counts loads and has no lock.
	finished := read(t, "../../internal/engine/testdata/cache/LoadOnce.tla")
	write(t, dir, "LoadOnce.tla", finished)
	write(t, dir, "LoadOnce.cfg", "INIT GoInit\nNEXT GoNext\nINVARIANT AtMostOneLoad\n")
	bound := read(t, filepath.Join(dir, "load_once_go2tla_test.go"))
	const declared = `"c.mu": {Kind: go2tla.Mutex}, // sync.Mutex` + "\n"
	for placeholder, binding := range map[string]string{
		`// "load": {"Action"},`:     `"load": {"Load"},`,
		`// "c.loaded": {"Action"},`: `"c.loaded": {"MarkLoaded"},`,
		`// "c.loaded": "TRUE",`:     `"c.loaded": "loaded",`,
		declared:                     declared,
	} {
		if strings.Count(bound, placeholder) != 1 {
			t.Fatalf("starter does not have %s once:\n%s", placeholder, bound)
		}
		bound = strings.Replace(bound, placeholder, binding, 1)
	}
	write(t, dir, "load_once_go2tla_test.go", bound)
	test("")
	write(t, dir, "load_once_go2tla_test.go", strings.Replace(bound, declared, "", 1))
	test("invariant AtMostOneLoad violated")
}

func TestInitRefusesAFunctionItCannotModel(t *testing.T) {
	file := write(t, t.TempDir(), "worker.go", "package worker\n\nfunc run(job any) {\n\tswitch job.(type) {\n\tcase func():\n\t}\n}\n")
	err := run(t.Context(), []string{"init", file, "run"}, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "worker.go:4:2: type switch is not supported") {
		t.Fatalf("want the type switch reported with its position, got %v", err)
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(file), "*.tla")); len(left) != 0 {
		t.Fatalf("init wrote %v for a function it cannot model", left)
	}
}

// module copies a fixture into a new module that imports this checkout, as a
// repository that adopts the tool does. test runs go test there and requires
// it to pass, or to fail with the specified diagnostic.
func module(t *testing.T, fixture string) (dir, file string, test func(wantFailure string) string) {
	t.Helper()
	if testing.Short() {
		t.Skip("builds a module")
	}
	scenariotest.Checker(t)
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	dir = t.TempDir()
	source := read(t, filepath.Join(root, fixture))
	file = write(t, dir, filepath.Base(fixture), source)
	write(t, dir, "go.mod", "module example.test/fixture\n\ngo 1.27.3\n\nrequire go.kenn.io/go2tla v0.0.0\n\nreplace go.kenn.io/go2tla => "+root+"\n")
	sums := read(t, filepath.Join(root, "go.sum"))
	write(t, dir, "go.sum", sums)
	gotool := goTool(t)
	// A fixture may import golang.org/x/sync, as guarded.go does. Without the
	// require its package does not type-check, and init declares no Sync. This
	// module's go.sum already has the sum.
	version, err := exec.CommandContext(t.Context(), gotool, "list", "-m", "-f", "{{.Version}}", "golang.org/x/sync").Output()
	if err != nil {
		t.Fatal(err)
	}
	edit := exec.CommandContext(t.Context(), gotool, "mod", "edit", "-require=golang.org/x/sync@"+strings.TrimSpace(string(version)))
	edit.Dir = dir
	if output, err := edit.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, output)
	}
	return dir, file, func(wantFailure string) string {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), gotool, "test", "-count=1", "-mod=mod", ".")
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GO2TLA_REQUIRE_EVERYSTATE=1")
		output, err := cmd.CombinedOutput()
		got := string(output)
		if wantFailure == "" && err != nil {
			t.Fatalf("want the generated test to pass, got %v:\n%s", err, got)
		}
		if wantFailure != "" && (err == nil || !strings.Contains(got, wantFailure)) {
			t.Fatalf("want the generated test to fail with %q, got %v:\n%s", wantFailure, err, got)
		}
		return got
	}
}

// Several functions race each other. The test file init writes must give
// each its own caller and declare the mutex they share: it compiles, fails on
// the placeholder rule, and passes once the rule is one the mutex makes true.
// The rule reads the mutex from the contract, which extends GoSync to do so.
func TestInitRacesSeveralFunctions(t *testing.T) {
	dir, file, test := module(t, "internal/engine/testdata/unlocked/unlocked.go")
	command(t, "init", "-contract", "Leases", file, "proxy.open", "proxy.revoke")
	written := read(t, filepath.Join(dir, "leases_go2tla_test.go"))
	wantOutput(t, written,
		`"Open":   {File: "unlocked.go", Function: "proxy.open"}`,
		`"Revoke": {File: "unlocked.go", Function: "proxy.revoke"}`,
		`"p.mu": {Kind: go2tla.Mutex}, // sync.Mutex`,
		// ok is two variables in open, so each assignment is offered whole.
		`// "l, ok := p.leases[id]": {"Action"}`,
	)
	test(placeholderFailure)

	contract := filepath.Join(dir, "Leases.tla")
	text := read(t, contract)
	// Both callers take the lock, and nobody else does.
	const rule, variables = "RuleNotWrittenYet == FALSE", "VARIABLES state\n"
	if strings.Count(text, rule) != 1 || strings.Count(text, variables) != 1 {
		t.Fatalf("contract is not the starter this test edits:\n%s", text)
	}
	holders := func(names string) {
		reading := strings.Replace(text, variables, "EXTENDS GoSync\n"+variables, 1)
		write(t, dir, "Leases.tla", strings.Replace(reading, rule, `RuleNotWrittenYet == GoSyncState("p.mu") \in {`+names+`}`, 1))
	}
	holders(`"", "Open", "Revoke"`)
	test("")
	holders(`"", "Open"`)
	test("Revoke  unlocked.go")

	if _, err := build(file, []string{"proxy.open", "proxy.revoke"}, "Leases2", []string{"OnlyOne"}, nil); err == nil {
		t.Fatal("accepted one caller name for two functions")
	}
}

// inspect lists a channel operation, a go statement and what a goroutine's
// function literal offers, each under the Model field that binds it.
func TestInspectListsChannelOperationsAndGoStatements(t *testing.T) {
	const fixture = "../../internal/engine/testdata/channels/channels.go"
	for function, want := range map[string][]string{
		"gate.wait": {
			"Channel receives (Model.Receives keys):\n  \"g.opened\"                               line 36  (select case)\n  \"ctx.Done()\"                             line 39  (select case)",
			"\"ctx.Done\"                               line 39  (nested in another expression, so it cannot be bound)",
		},
		"queue.kick":     {"Channel sends (Model.Sends keys):\n  \"q.wake\"                                 line 20  (select case)"},
		"gate.open":      {"Channel closes (Model.Closes keys):\n  \"g.opened\"                               line 47"},
		"reader.current": {"Go statements (Model.Go keys):\n  \"r.refresh\"                              line 98"},
		"consumer.drain": {"Channel receives (Model.Receives keys):\n  \"range c.jobs\"                           line 72  (range loop; a receive on each turn when it ranges over a channel)"},
		"gate.twice":     {"\"done\"                                   line 344  (2 uses; names 2 variables, so it cannot be bound)"},
		"front.start":    {"\"s.run\"                                  line 320  (it may run code of this package, so a model must bind it, or give it {} to start nothing modeled)\n      or \"front.start s.run\", when another selected function has a go statement with this key"},
		"manager.begin": {
			"\"func\"                                   line 118  (function literal; the started actor runs its body)",
			"The actors Model.Go[\"func\"] starts run the function literal, which offers:",
			"\"m.run\"                                  line 120",
			"Channel closes (Model.Closes keys):\n  \"m.done\"                                 line 119  (deferred)",
		},
		"server.relay": {"\"s.requests\"                             line 160  (nested in another expression, so it cannot be bound)"},
	} {
		out := command(t, "inspect", fixture, function)
		wantOutput(t, out, want...)
	}
	if out := command(t, "inspect", fixture); !strings.Contains(out, "manager.begin  0 calls, 0 assignments, 0 conditions, 1 go statements, ok") ||
		!strings.Contains(out, "gate.wait  3 calls, 0 assignments, 0 conditions, 2 channel operations, ok") {
		t.Errorf("the file summary does not count channel operations and go statements:\n%s", out)
	}
}

// The starter for code with channels and goroutines lists their keys, and
// loads in the checker as written.
func TestInitListsChannelOperationsAndGoStatements(t *testing.T) {
	dir := t.TempDir()
	source := read(t, "../../internal/engine/testdata/channels/channels.go")
	file := write(t, dir, "channels.go", source)
	s := starterFor(t, file, []string{"manager.begin", "manager.cancel"}, "Attempt", nil)
	wantOutput(t, s.files[s.test],
		"Receives: map[string][]string{\n\t\t\t// \"m.done\": {\"Action\"}, // manager.cancel, line 127",
		"Closes: map[string][]string{\n\t\t\t// \"m.done\": {\"Action\"}, // go func, line 119",
		"Go: map[string][]string{\n\t\t\t// \"func\": {\"Started\"}, // manager.begin, line 118",
		"// \"m.run\": {\"Action\"}, // go func, line 120",
	)
	command(t, "init", "-contract", "Attempt", file, "manager.begin", "manager.cancel")
	engine.ExpectViolation(t, s.model, filepath.Join(dir, "Attempt.tla"), placeholder)

	// Two functions with one go key get a key each, because the generator
	// refuses to share one. A key that cannot be bound is left out.
	pair := starterFor(t, file, []string{"pair.startLeft", "pair.startRight"}, "Pair", nil)
	wantOutput(t, pair.files[pair.test], `// "pair.startLeft func": {"Started"}`, `// "pair.startRight func": {"Started"}`)
	left := starterFor(t, file, []string{"server.relay", "gate.twice", "consumer.drain"}, "Left", nil)
	if text := left.files[left.test]; strings.Contains(text, `"s.requests": {"Action"}`) || strings.Contains(text, `"done": {"Action"}`) ||
		!strings.Contains(text, `// "range c.jobs": {"Action"}, // consumer.drain, line 72; only when the loop ranges over a channel`) {
		t.Errorf("starter offers a nested receive or a key for two channels, or leaves out the range loop:\n%s", text)
	}

	// A lock that a goroutine's function literal takes too is the same
	// mutex, so the starter declares it in Sync, and an actor the author
	// names for the goroutine takes it too. The starter loads in the checker.
	hub := starterFor(t, file, []string{"hub.start"}, "Hub", nil)
	if text := hub.files[hub.test]; len(hub.model.Calls) != 0 || hub.model.Sync["h.mu"].Kind != engine.Mutex || !strings.Contains(text, `// "func": {"Started"}`) {
		t.Errorf("starter does not declare the lock its goroutine takes, or does not list the goroutine:\n%s", text)
	}
	command(t, "init", "-contract", "Hub", file, "hub.start")
	// The goroutine changes the lock, so leaving it out unasked would hide
	// what it does: the first run asks for its actor.
	if err := engine.Check(t.Context(), hub.model, filepath.Join(dir, "Hub.tla")); !errors.Is(err, engine.ErrUnboundGo) {
		t.Errorf("want the starter's goroutine that takes the lock reported as unbound, got %v", err)
	}
	// So is one that only another function's goroutine takes, on another
	// type. Binding it would make two locks one.
	twoTypes := write(t, dir, "two.go", `package channels

import "sync"

type A struct{ mu sync.Mutex }

type B struct{ mu sync.Mutex }

func (s *A) start() {
	s.mu.Lock()
	defer s.mu.Unlock()
}

func (s *B) start() {
	go func() {
		s.mu.Lock()
		defer s.mu.Unlock()
	}()
}
`)
	two := starterFor(t, twoTypes, []string{"A.start", "B.start"}, "Two", nil)
	if text := two.files[two.test]; len(two.model.Calls) != 0 || two.model.Sync["s.mu"].Kind != engine.Mutex || !strings.Contains(text, `// "func": {"Started"}, // B.start`) {
		t.Errorf("want a starter that declares s.mu and lists B.start's goroutine, got %v with %v:\n%s", two.model.Calls, two.model.Sync, text)
	}
	if _, err := engine.Generate(two.model, "Two"); !errors.Is(err, engine.ErrUnboundGo) {
		t.Errorf("want B.start's goroutine that takes its lock reported as unbound, got %v", err)
	}
	// Named, the goroutine takes B's s.mu, which is not A's: the check
	// asks rather than make them one.
	named := two.model
	named.Actors = append(slices.Clone(named.Actors), "Started")
	named.Go = map[string][]string{"func": {"Started"}}
	var choice *engine.SyncChoiceError
	if _, err := engine.Generate(named, "Two"); !errors.As(err, &choice) || choice.Key != "s.mu" {
		t.Errorf("want the check to ask whether A's and B's s.mu are one, got %v", err)
	}
	// A lock the goroutine names only in code that never runs is still
	// declared.
	deadLock := write(t, dir, "dead.go", `package channels

import "sync"

type S struct{ mu sync.Mutex }

func (s *S) f() {
	s.mu.Lock()
	defer s.mu.Unlock()
	go func() {
		return
		s.mu.Lock()
	}()
}
`)
	dead, err := build(deadLock, []string{"S.f"}, "Dead", nil, nil)
	if err != nil || dead.model.Sync["s.mu"].Kind != engine.Mutex {
		t.Errorf("want the lock declared when the goroutine cannot reach its own use, got %v with %v", err, dead.model.Sync)
	}

	// A channel key that is nested in one of the functions is offered for
	// none of them: the binding is shared.
	shared, err := build(file, []string{"take", "deliver"}, "Shared", nil, nil)
	if err != nil || strings.Contains(shared.files[shared.test], `"jobs": {"Action"}`) {
		t.Errorf("starter offers a receive key that is nested in another function, or fails: %v", err)
	}

	// A function with neither keeps the starter it had.
	cache := read(t, "../../internal/engine/testdata/cache/cache.go")
	plain := starterFor(t, write(t, dir, "cache.go", cache), []string{"cache.get"}, "LoadOnce", nil)
	for _, field := range []string{"Sends:", "Receives:", "Closes:", "Go:"} {
		if strings.Contains(plain.files[plain.test], field) {
			t.Errorf("starter for code without channels has a %s section:\n%s", field, plain.files[plain.test])
		}
	}
}

// A version manager's shim can print warnings on standard error before it
// runs the checker. They are not the checker's version line.
func TestDoctorReadsTheVersionPastWarnings(t *testing.T) {
	real := scenariotest.Checker(t)
	shim := write(t, t.TempDir(), "everystate", "#!/bin/sh\necho 'shim WARN something is out of date' >&2\nexec "+real+" \"$@\"\n")
	if err := os.Chmod(shim, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("EVERYSTATE_BIN", shim)
	if out := command(t, "doctor"); out != "everystate "+everystate.Version+" at "+shim+" (EVERYSTATE_BIN)\n" {
		t.Fatalf("doctor did not report the version: %s", out)
	}
	// Another version is the user's choice, and doctor warns of it.
	old := write(t, t.TempDir(), "everystate", "#!/bin/sh\necho 'everystate 0.4.6 - a TLA+ model checker'\n")
	if err := os.Chmod(old, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("EVERYSTATE_BIN", old)
	if out := command(t, "doctor"); !strings.HasPrefix(out, "everystate 0.4.6 at "+old) || !strings.Contains(out, "may miss a violation") {
		t.Fatalf("doctor does not warn of another version: %s", out)
	}
	// It fails where the checker does not run, and where there is none.
	for _, bin := range []string{write(t, t.TempDir(), "everystate", "not a program"), filepath.Join(t.TempDir(), "missing")} {
		t.Setenv("EVERYSTATE_BIN", bin)
		if err := run(t.Context(), []string{"doctor"}, io.Discard); err == nil {
			t.Errorf("doctor passes with %s", bin)
		}
	}
	t.Setenv("EVERYSTATE_BIN", shim)
	var help bytes.Buffer
	if err := run(t.Context(), []string{"doctor", "-h"}, &help); !errors.Is(err, flag.ErrHelp) || strings.Contains(help.String(), shim) {
		t.Fatalf("doctor -h ran the check instead of printing help: %v\n%s", err, help.String())
	}
}

func TestScanAcceptsOneFile(t *testing.T) {
	file := write(t, t.TempDir(), "store.go", "package store\n\nfunc (s *store) put() {\n\ts.mu.Lock()\n\tdefer s.mu.Unlock()\n}\n")
	if out := command(t, "scan", file); !strings.Contains(out, "store.go:3  store.put  locks s.mu") {
		t.Fatalf("scan of one file lists nothing:\n%s", out)
	}
}

// Methods of two types can share a name, and a function can sit in an
// external test package. The starter must still name its callers apart and
// declare a package that compiles.
func TestInitNamesCallersApart(t *testing.T) {
	dir := t.TempDir()
	file := write(t, dir, "helpers_test.go", "package cache_test\n\nfunc (c *cache) get() { c.mu.Lock(); c.mu.Unlock() }\n\nfunc (s *store) get() { s.mu.Lock(); s.mu.Unlock() }\n")
	s := starterFor(t, file, []string{"cache.get", "store.get"}, "Gets", nil)
	if got := strings.Join(s.model.Actors, " "); got != "CacheGet StoreGet" {
		t.Errorf("callers: got %q", got)
	}
	if test := s.files[s.test]; !strings.HasPrefix(test, "package cache_test\n") {
		t.Errorf("starter declares the wrong package:\n%s", test[:40])
	}
}

func TestScanSkipsWhatTheGoToolSkips(t *testing.T) {
	dir := t.TempDir()
	const code = "package store\n\nfunc (s *store) put() {\n\ts.mu.Lock()\n\tdefer s.mu.Unlock()\n}\n"
	write(t, dir, "store.go", code)
	for _, sub := range []string{"testdata", "vendor"} {
		if err := os.Mkdir(filepath.Join(dir, sub), 0o700); err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(dir, sub), "store.go", code)
	}
	plain := command(t, "scan", dir)
	// The same tree inside a Git repository lists the same functions.
	isolatedGit(t, dir, "init", "-q")
	isolatedGit(t, dir, "add", "-A")
	tracked := command(t, "scan", dir)
	if plain != tracked || !strings.Contains(plain, "1 functions take a lock") {
		t.Fatalf("scan differs with Git:\n%s\n%s", plain, tracked)
	}
}

// isolatedGit runs git on a fixture repository. It drops every inherited
// GIT_ variable, which a Git hook sets and which can point git at the
// caller's repository, and gives it a scratch global config.
func isolatedGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(withoutGit(os.Environ()), "GIT_CONFIG_GLOBAL="+filepath.Join(t.TempDir(), "gitconfig"), "GIT_CONFIG_NOSYSTEM=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func withoutGit(env []string) []string {
	return slices.DeleteFunc(slices.Clone(env), func(kv string) bool { return strings.HasPrefix(kv, "GIT_") })
}

// goTool finds the go command for a nested build. A toolchain manager such as
// mise sets GOROOT, and its go on PATH may be a wrapper, so GOROOT comes first.
// Without it, the go on PATH is the one to use.
func goTool(t *testing.T) string {
	t.Helper()
	if root := os.Getenv("GOROOT"); root != "" {
		return filepath.Join(root, "bin", "go")
	}
	path, err := exec.LookPath("go")
	if err != nil {
		t.Fatalf("no go command: GOROOT is not set and go is not on PATH: %v", err)
	}
	return path
}

// Check writes GoFlow and GoProbe beside a contract, so a starter may not
// take either name.
func TestInitRefusesAReservedContractName(t *testing.T) {
	dir := t.TempDir()
	file := write(t, dir, "store.go", "package store\n\nfunc (s *store) put() {\n\ts.mu.Lock()\n\tdefer s.mu.Unlock()\n}\n")
	for _, name := range []string{"GoFlow", "GoProbe"} {
		err := run(t.Context(), []string{"init", "-contract", name, file, "store.put"}, &bytes.Buffer{})
		if err == nil || !strings.Contains(err.Error(), "not be GoFlow or GoProbe") {
			t.Errorf("-contract %s: want a refusal, got %v", name, err)
		}
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "*.tla")); len(left) != 0 {
		t.Fatalf("init wrote %v", left)
	}
}

// fixtures copies files from this module's testdata into a new directory,
// because init writes beside the file it reads.
func fixtures(t *testing.T, names ...string) string {
	t.Helper()
	dir := t.TempDir()
	// A module of their own makes the files one package, so their Go types
	// load together.
	write(t, dir, "go.mod", "module example.test/fixtures\n\ngo 1.27.3\n")
	for _, name := range names {
		source := read(t, filepath.Join("../../internal/engine/testdata", name))
		write(t, dir, filepath.Base(name), source)
	}
	return dir
}

// rule gives the starter's rule in the contract init wrote a new right side.
func rule(t *testing.T, contract, holds string) {
	t.Helper()
	text := read(t, contract)
	lines := strings.Split(text, "\n")
	i := slices.IndexFunc(lines, func(line string) bool { return strings.HasPrefix(line, placeholder+" == ") })
	if i < 0 {
		t.Fatalf("contract has no rule:\n%s", text)
	}
	lines[i] = placeholder + " == " + holds
	if err := os.WriteFile(contract, []byte(strings.Join(lines, "\n")), 0o600); err != nil {
		t.Fatal(err)
	}
}

// A function that takes two mutexes and defers both unlocks gets a starter
// that declares both. The written test runs in a module of its own: it fails
// on the placeholder rule, passes on a rule the unlock order makes true, and
// fails on the reverse of that rule. The rule reads the mutexes from GoSync.
func TestInitStartsACheckOfTwoDeferredUnlocks(t *testing.T) {
	dir, file, test := module(t, "internal/engine/testdata/callees/defers.go")
	if out := command(t, "scan", file); !strings.Contains(out, "transfer  locks from.mu (sync.Mutex), to.mu (sync.Mutex)") {
		t.Fatalf("scan does not list transfer as a function to check:\n%s", out)
	}
	command(t, "init", file, "transfer")
	written := read(t, filepath.Join(dir, "transfer_go2tla_test.go"))
	wantOutput(t, flat(written),
		`"from.mu": {Kind: go2tla.Mutex}, // sync.Mutex`,
		`"to.mu": {Kind: go2tla.Mutex}, // sync.Mutex`,
	)
	test(placeholderFailure)

	// The deferred unlocks run newest first, so the second lock is let go
	// before the first.
	contract := filepath.Join(dir, "Transfer.tla")
	text := read(t, contract)
	write(t, dir, "Transfer.tla", strings.Replace(text, "VARIABLES state", "EXTENDS GoSync\nVARIABLES state", 1))
	rule(t, contract, `GoSyncState("to.mu") # "" => GoSyncState("from.mu") = GoSyncState("to.mu")`)
	test("")
	rule(t, contract, `GoSyncState("from.mu") # "" => GoSyncState("to.mu") = GoSyncState("from.mu")`)
	test("defers.go:13:2  from.mu.Lock / Mutex.Lock")
}

// inspect names the function a call could follow. With the call followed,
// inspect lists that function's keys and init declares the mutex it takes,
// spelled as the caller spells it.
func TestInspectAndInitFollowACall(t *testing.T) {
	dir := fixtures(t, "callees/resolver.go", "callees/helpers.go")
	file := filepath.Join(dir, "resolver.go")
	if out := command(t, "inspect", file, "resolver.get"); !strings.Contains(out, "-follow r.reserve=resolver.reserve steps through it") || strings.Contains(out, "st.mu.Lock") {
		t.Errorf("inspect does not offer to follow r.reserve, or lists a lock get does not take:\n%s", out)
	}
	follow := []string{"-follow", "r.reserve=resolver.reserve", "-follow", "r.publish=resolver.publish", "-follow", "st.lookup=issuer.lookup"}
	out := command(t, append(append([]string{"inspect"}, follow...), file, "resolver.get")...)
	wantOutput(t, out,
		`"r.reserve"                              line 24  (followed below)`,
		"resolver.reserve  "+filepath.Join(dir, "helpers.go")+":12  run by r.reserve at resolver.go:24",
		`Write "resolver.reserve: KEY" to bind a key in this function only.`,
		`"st.mu.Lock"                             line 13`,
		`"st.fetching"                            line 18`,
		`another function here assigns another variable of this name; bind "issuer.lookup: ok"`,
	)

	command(t, append(append([]string{"init", "-contract", "Fetch"}, follow...), file, "resolver.get")...)
	test := read(t, filepath.Join(dir, "fetch_go2tla_test.go"))
	for _, want := range []string{
		`"r.reserve": "resolver.reserve",`,
		// st is a parameter of get, not its receiver, so the lock lookup
		// takes is left for the author to bind.
		"st.mu (sync.Mutex) is left out of Sync",
		"the walk reaches it through the call st.lookup, which is not a method called on the actor's own receiver",
		`// "st.fetching": {"Action"}, // resolver.reserve, line 18`,
		`// "fetch": "fetch", // resolver.get, line 27`,
		`// "resolver.get: ok": {"Action"}, // resolver.get, line 21`,
		`// "issuer.lookup: ok": {"Action"}, // issuer.lookup, line 7`,
	} {
		if !strings.Contains(test, want) && !strings.Contains(flat(test), want) {
			t.Errorf("starter test has no line %q:\n%s", want, test)
		}
	}
	if strings.Contains(test, `// "r.reserve": {"Action"}`) {
		t.Errorf("starter test offers to bind a call it follows:\n%s", test)
	}
	s := starterFor(t, file, []string{"resolver.get"}, "Other", map[string]string{"r.reserve": "resolver.reserve", "r.publish": "resolver.publish", "st.lookup": "issuer.lookup"})
	engine.ExpectViolation(t, s.model, filepath.Join(dir, "Fetch.tla"), placeholder)
}

// Two functions that race may each run the same helper. A lock the helper
// takes is one lock for both callers, and init declares it once.
func TestInitFollowsAHelperBothCallersRun(t *testing.T) {
	dir := t.TempDir()
	file := write(t, dir, "pair.go", `package pair

import "sync"

type Proxy struct{ mu sync.Mutex }

func (p *Proxy) Revoke() {
	p.prune()
	p.mu.Lock()
	p.mu.Unlock()
}

func (p *Proxy) Open() {
	p.prune()
	p.mu.Lock()
	p.mu.Unlock()
}

func (p *Proxy) prune() {
	p.mu.Lock()
	p.mu.Unlock()
}
`)
	s := starterFor(t, file, []string{"Proxy.Revoke", "Proxy.Open"}, "Leases", map[string]string{"p.prune": "Proxy.prune"})
	if got := s.model.Sync; len(got) != 1 || got["p.mu"].Kind != engine.Mutex || len(s.model.Calls) != 0 {
		t.Fatalf("want one mutex declared for both callers and the helper, got %v and %v", got, s.model.Calls)
	}
	out := command(t, "inspect", "-follow", "p.prune=Proxy.prune", file, "Proxy.Revoke")
	if strings.Contains(out, "something else") || strings.Contains(out, "no key binds it") {
		t.Errorf("inspect reports a clash where every function locks the same p.mu:\n%s", out)
	}
}

// A helper that locks something of its own under the caller's spelling is
// another lock, and one the helper makes on each call. The check refuses to
// give it a built-in meaning, so the starter leaves the mutex out of Sync,
// says why, and lists each function's lock calls to bind by hand.
func TestInitRefusesAHelperThatLocksSomethingElseUnderTheSameName(t *testing.T) {
	dir := t.TempDir()
	file := write(t, dir, "locks.go", `package locks

import "sync"

type counter struct{ mu sync.Mutex }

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
`)
	s := starterFor(t, file, []string{"counter.add"}, "Locks", map[string]string{"fresh": "fresh"})
	if len(s.model.Sync) != 0 {
		t.Errorf("starter declares %+v", s.model.Sync)
	}
	test := flat(s.files[s.test])
	wantOutput(t, test,
		"c.mu (sync.Mutex) is left out of Sync",
		"c is declared in a function the caller runs through a call, so Go makes a new one on each call, and it points to a value that holds a sync.Mutex",
		`// "counter.add: c.mu.Lock": {"Action"},`,
		`// "fresh: c.mu.Lock": {"Action"},`,
	)
	out := command(t, "inspect", "-follow", "fresh=fresh", file, "counter.add")
	if !strings.Contains(out, `another function here uses this key for something else; bind "fresh: c.mu.Lock"`) {
		t.Errorf("inspect does not say how to bind the helper's lock:\n%s", out)
	}
}

// inspect says when no key can bind a call: one helper run twice with
// different things under one spelling.
func TestInspectSaysWhenNoKeyBindsACall(t *testing.T) {
	file := write(t, t.TempDir(), "locks.go", `package locks

import "sync"

type account struct{ mu sync.Mutex }

type ledger struct{ from, to *account }

func (l *ledger) move() {
	acct := l.from
	lock(acct)
	l.swap()
}

func (l *ledger) swap() {
	acct := l.to
	lock(acct)
}

func lock(x *account) {
	x.mu.Lock()
	x.mu.Unlock()
}
`)
	follow := []string{"-follow", "lock=lock", "-follow", "l.swap=ledger.swap"}
	out := command(t, append(append([]string{"inspect"}, follow...), file, "ledger.move")...)
	if strings.Count(out, "two calls run lock and pass different things under this spelling, so no key binds it") != 4 {
		t.Errorf("inspect does not mark the lock and the unlock in both runs:\n%s", out)
	}
	// The helper's acct is a variable of its own, so the starter leaves the
	// mutex out of Sync and says why. A call no key can bind is not offered.
	s := starterFor(t, file, []string{"ledger.move"}, "Ledger", map[string]string{"lock": "lock", "l.swap": "ledger.swap"})
	if test := flat(s.files[s.test]); !strings.Contains(test, "acct.mu (sync.Mutex) is left out of Sync") || strings.Contains(test, `"acct.mu.Lock": {"Action"}`) {
		t.Errorf("starter does not leave acct.mu out of Sync, or offers a key that cannot bind:\n%s", s.files[s.test])
	}
}

// A followed method spells its receiver as its caller does. A caller that
// names the lock's holder like the method's receiver is not a second lock.
func TestInitFollowsAMethodWhoseReceiverTheCallerNamesAlike(t *testing.T) {
	dir := t.TempDir()
	file := write(t, dir, "res.go", `package res

import "sync"

type issuer struct{ mu sync.Mutex }

type Resolver struct{}

func (s *issuer) lookup() {
	s.mu.Lock()
	s.mu.Unlock()
}

func (r *Resolver) get(s *issuer) {
	s.mu.Lock()
	s.mu.Unlock()
	s.lookup()
}
`)
	s := starterFor(t, file, []string{"Resolver.get"}, "Get", map[string]string{"s.lookup": "issuer.lookup"})
	// s is a parameter, not get's receiver, so s.lookup() leaves the place
	// Sync gives its meaning in, and the starter leaves s.mu to be bound.
	if got := s.model.Sync; len(got) != 0 || !strings.Contains(flat(s.files[s.test]), "the walk reaches it through the call s.lookup") {
		t.Fatalf("want s.mu left out with the reason, got %v:\n%s", got, s.files[s.test])
	}
}

// A Follow line init offers for a call that two functions spell alike is
// limited to the function that makes it, as its Calls line is.
func TestInitOffersFollowLinesLimitedToTheirFunction(t *testing.T) {
	dir := t.TempDir()
	file := write(t, dir, "c.go", `package c

func (c *C) bump() {}

func (c *C) add() {
	c.bump()
	fresh()
}

func fresh() {
	c := &C{}
	c.bump()
}
`)
	command(t, "init", "-follow", "fresh=fresh", file, "C.add")
	written := read(t, filepath.Join(dir, "add_go2tla_test.go"))
	wantOutput(t, written, `// "C.add: c.bump": "C.bump"`, `// "fresh: c.bump": "C.bump"`)
}

// A go statement a model must bind does not stop init. The starter lists it
// with both choices, and its first run stops on it at its line.
func TestInitLeavesAGoStatementToBindForTheFirstRun(t *testing.T) {
	dir, file, test := module(t, "internal/engine/testdata/callees/spawn.go")
	if out := command(t, "inspect", file, "pool.grow"); !strings.Contains(out, `"p.fill"`) || !strings.Contains(out, "it may run code of this package, so a model must bind it, or give it {} to start nothing modeled") {
		t.Errorf("inspect does not say p.fill must be bound:\n%s", out)
	}
	command(t, "init", file, "pool.grow")
	written := read(t, filepath.Join(dir, "grow_go2tla_test.go"))
	if !strings.Contains(written, `// "p.fill": {"Started"}, // pool.grow, line 19; it may run code of this package, so bind it or write {} to start nothing modeled`) {
		t.Errorf("starter does not offer both choices for p.fill:\n%s", written)
	}
	test("spawn.go:19:2: go statement not bound: it may start p.fill")
}

// With -follow, inspect and init still list a go statement that must be
// bound, and init's starter says what to write for it.
func TestInspectAndInitFollowACallBesideAGoStatementToBind(t *testing.T) {
	dir := t.TempDir()
	file := write(t, dir, "w.go", "package w\n\nfunc parent() {\n\thelper()\n\tgo worker()\n}\n\nfunc helper() {}\n\nfunc worker() {}\n")
	out := command(t, "inspect", "-follow", "helper=helper", file, "parent")
	if !strings.Contains(out, `"worker"`) || !strings.Contains(out, "it may run code of this package, so a model must bind it") {
		t.Errorf("inspect -follow does not say worker must be bound:\n%s", out)
	}
	command(t, "init", "-follow", "helper=helper", file, "parent")
	written := read(t, filepath.Join(dir, "parent_go2tla_test.go"))
	wantOutput(t, written,
		`// "worker": {"Started"}, // parent, line 5; it may run code of this package, so bind it or write {} to start nothing modeled`,
		"must be listed, with actors or with {} to start nothing modeled; any other",
	)
	if strings.Contains(written, "A go statement left out starts nothing.") {
		t.Errorf("starter says an unlisted go statement starts nothing:\n%s", written)
	}
}

const guarded = "../../internal/engine/testdata/guarded/guarded.go"

// A caller reads the shared version, then writes. A write over a version
// that moved since the read loses an update.
const staleWrite = `---- MODULE Conns ----
EXTENDS Naturals
VARIABLES version, saw, lost
vars == <<version, saw, lost>>
Init == version = 0 /\ lost = FALSE /\ saw = [a \in {"Open", "Close", "CloseGuarded"} |-> 0]
Read(self) == saw' = [saw EXCEPT ![self] = version] /\ UNCHANGED <<version, lost>>
Write(self) == version' = version + 1 /\ lost' = (lost \/ version # saw[self]) /\ UNCHANGED saw
NoLostUpdate == ~lost
====
`

var lineNumber = regexp.MustCompile(`, line \d+`)

// flat puts generated source on one line with single spaces and without the
// fixture's line numbers, so a test can look for a binding however gofmt
// aligned it and wherever the fixture has it.
func flat(source string) string {
	return lineNumber.ReplaceAllString(strings.Join(strings.Fields(source), " "), "")
}

// Two types can each name a lock s.mu. The starter declares s.mu once, and
// because the types place it in two values it writes both choices: one value
// for every caller, or one each. Only the author decides. One each finds the
// lost update.
func TestInitTellsApartTwoLocksSpelledAlike(t *testing.T) {
	scenariotest.Checker(t)
	dir := t.TempDir()
	contract := write(t, dir, "Conns.tla", staleWrite)
	write(t, dir, "Conns.cfg", "INIT GoInit\nNEXT GoNext\nINVARIANT NoLostUpdate\n")
	assigns := map[string][]string{"n": {"Read"}, "s.conns": {"Write"}, "s.srv.conns": {"Write"}}

	s := starterFor(t, guarded, []string{"Server.open", "Session.close"}, "Conns", nil)
	test := flat(s.files[s.test])
	wantOutput(t, test,
		`"s.mu": {Kind: go2tla.Mutex},`,
		`// "s.mu": {Kind: go2tla.Mutex, Name: "s.mu"}, // one value every caller shares`,
		`// "s.mu": {Kind: go2tla.Mutex, ByActor: map[string]string{"Close": "Close's s.mu", "Open": "Open's s.mu"}}, // one value for each caller`,
	)
	s.model.Assigns = assigns
	var refused *engine.SyncChoiceError
	if err := engine.Check(t.Context(), s.model, contract); !errors.As(err, &refused) {
		t.Fatalf("want the starter's model to ask about s.mu, got %v", err)
	}
	s.model.Sync["s.mu"] = engine.Primitive{Kind: engine.Mutex, ByActor: map[string]string{"Close": "Close's s.mu", "Open": "Open's s.mu"}}
	engine.ExpectViolation(t, s.model, contract, "NoLostUpdate")

	s = starterFor(t, guarded, []string{"Server.open", "Session.closeGuarded"}, "Conns", nil)
	// The Server's lock reached through the pointer s.srv is not at a fixed
	// place, so the starter leaves it to be bound by hand and says why.
	if _, declared := s.model.Sync["s.srv.mu"]; declared || s.model.Sync["s.mu"].Name != "" {
		t.Errorf("starter declares s.srv.mu or joins two spellings: %+v", s.model.Sync)
	}
	if test := flat(s.files[s.test]); !strings.Contains(test, `// "s.srv.mu.Lock": {"Action"}, // Session.closeGuarded; sync.Mutex has no built-in meaning: s.srv is a pointer, so what it points to can change`) {
		t.Errorf("starter does not say why s.srv.mu is left out:\n%s", s.files[s.test])
	}
}

// A starter for each built-in type runs in a module that only imports this
// one: it compiles with its Sync entries, fails on the placeholder rule alone,
// and passes once the rule holds, so the declared values load in the checker
// and leave no caller stuck.
func TestInitStartsACheckForEachSyncType(t *testing.T) {
	dir, file, test := module(t, "internal/engine/testdata/guarded/guarded.go")
	starters := map[string][]string{
		"Counting":  {"counter.add"},
		"Table":     {"table.get", "table.set"},
		"Trying":    {"job.runOnce"},
		"Dialing":   {"conn.send"},
		"Releasing": {"server.stop"},
		"Closing":   {"stream.close"},
		"Reporting": {"reports.report"},
		"Conns":     {"Server.open", "Session.close"},
	}
	for contract, functions := range starters {
		command(t, append([]string{"init", "-contract", contract, file}, functions...)...)
	}
	// Server.open and Session.close each lock an s.mu of their own type. The
	// starter asks which it is; pick one lock each, as its comment offers.
	conns := filepath.Join(dir, "conns_go2tla_test.go")
	text := read(t, conns)
	const active = `"s.mu": {Kind: go2tla.Mutex},` + "\n"
	apart := regexp.MustCompile(`// ("s\.mu": \{Kind: go2tla\.Mutex, ByActor: .*\}\}), // one value for each caller`).FindStringSubmatch(text)
	if apart == nil || !strings.Contains(text, active) {
		t.Fatalf("the Conns starter does not offer a lock for each caller:\n%s", text)
	}
	write(t, dir, "conns_go2tla_test.go", strings.Replace(text, active, apart[1]+",\n", 1))
	output := test(placeholderFailure)
	if got := strings.Count(output, placeholderFailure); got != len(starters) {
		t.Fatalf("want each of the %d starters to fail on its placeholder rule, got %d:\n%s", len(starters), got, output)
	}
	for contract := range starters {
		path := filepath.Join(dir, contract+".tla")
		text := read(t, path)
		const rule = "RuleNotWrittenYet == FALSE"
		if strings.Count(text, rule) != 1 {
			t.Fatalf("%s has no single placeholder rule:\n%s", contract, text)
		}
		write(t, dir, contract+".tla", strings.Replace(text, rule, `RuleNotWrittenYet == state = "start"`, 1))
	}
	test("")
}

// Two parameters of one type are most likely two values. The starter keeps
// them apart, and two callers of audit then overlap, as they can in Go.
func TestInitKeepsTwoParametersOfOneTypeApart(t *testing.T) {
	s := starterFor(t, "../../internal/engine/testdata/lookalike/lookalike.go", []string{"audit"}, "Audit", nil)
	if got := s.model.Sync; got["a.mu"].Name != "" || got["b.mu"].Name != "" || len(got) != 2 {
		t.Errorf("want a.mu and b.mu as two mutexes, got %+v", got)
	}
}

// A Once in a receiver passed by value is each call's copy, which no Sync
// entry can follow. The starter does not declare it and says why. A contract
// name the generator refuses is reported before anything is written.
func TestInitLeavesOutAOnceInACopy(t *testing.T) {
	file := write(t, t.TempDir(), "copy.go", "package copy\n\nimport \"sync\"\n\ntype server struct{ once sync.Once }\n\nfunc work() {}\n\nfunc (s server) stop() { s.once.Do(work) }\n")
	s := starterFor(t, file, []string{"server.stop"}, "Stop", nil)
	if len(s.model.Sync) != 0 {
		t.Errorf("starter declares %+v", s.model.Sync)
	}
	if test := flat(s.files[s.test]); !strings.Contains(test, `// "s.once.Do": {"Action"}, // server.stop; sync.Once has no built-in meaning: s is passed by value, so each call works on a copy of its own`) {
		t.Errorf("starter does not say why s.once is left out:\n%s", s.files[s.test])
	}
	if _, err := build(guarded, []string{"counter.add"}, "GoSync", nil, nil); err == nil || !strings.Contains(err.Error(), `contract module "GoSync" is reserved`) {
		t.Errorf("want the reserved contract name refused, got %v", err)
	}
}

// The starter declares each sync type the package's types identify, and says
// which calls have no built-in meaning and why.
func TestInitDeclaresTheSyncTypesItRecognizes(t *testing.T) {
	for _, test := range []struct {
		functions []string
		want      []string
	}{
		{[]string{"table.get", "table.set"}, []string{
			`"t.mu": {Kind: go2tla.RWMutex}, // sync.RWMutex`,
			"Do not model them here: t.mu (sync.RWMutex).",
			`write \* GoSyncState("t.mu").`,
		}},
		{[]string{"conn.send"}, []string{
			`"c.once": {Kind: go2tla.Once}, // sync.Once`,
			`// "c.once.Do": {"Action"}, // conn.send; what the function it runs does`,
		}},
		{[]string{"server.stop"}, []string{`// "s.release": {"Action"}, // server.stop; function made by sync.OnceFunc has no built-in meaning: s.release is a struct field`}},
		{[]string{"current"}, []string{
			`"loadSettings": {Kind: go2tla.Once}, // sync.OnceValue`,
			`// "loadSettings": {"Action"}, // current; what the function it runs does`,
		}},
		{[]string{"stream.close"}, []string{`// "s.closed.CompareAndSwap": {"Action"}, // stream.close; atomic.Bool has no built-in meaning: only a mutex or a Once has a built-in meaning`}},
		{[]string{"reports.report"}, []string{
			`// "r.flights.Do": {"Action"}, // reports.report; singleflight.Group has no built-in meaning: only a mutex or a Once has a built-in meaning`,
			`// "r.served.Add": {"Action"}, // reports.report; atomic.Int64 has no built-in meaning: the value of a counter is not modeled`,
		}},
		{[]string{"workers.finish"}, []string{
			`// "w.wg.Wait": {"Action"}, // workers.finish; sync.WaitGroup has no built-in meaning: the count is not modeled; bind Add, Done and Wait to actions`,
		}},
	} {
		s := starterFor(t, guarded, test.functions, "Starter", nil)
		written := s.files[s.test] + s.files["Starter.tla"]
		wantOutput(t, flat(written), test.want...)
	}
	// A recognized call is declared, not offered for binding as well.
	s := starterFor(t, guarded, []string{"table.get", "table.set"}, "Starter", nil)
	if test := s.files[s.test]; strings.Contains(test, `"t.mu.RLock"`) || strings.Contains(test, `"t.mu.Lock"`) {
		t.Errorf("starter offers a call Sync already covers:\n%s", test)
	}
	// Nor is a branch on the result of a recognized call.
	s = starterFor(t, guarded, []string{"job.runOnce"}, "Starter", nil)
	if test := s.files[s.test]; strings.Contains(test, "TryLock()") {
		t.Errorf("starter offers a condition Sync already decides:\n%s", test)
	}
}

// A write of a type on the way to a declared value can replace it. The
// starter leaves that one value out of Sync, says why, and keeps the rest.
func TestInitLeavesOutAValueTheCodeReplaces(t *testing.T) {
	file := write(t, t.TempDir(), "swap.go", "package swap\n\nimport \"sync\"\n\ntype holder struct{ once sync.Once }\n\ntype counter struct {\n\tmu sync.Mutex\n\tn  int\n}\n\nfunc work() {}\n\nfunc run(b *holder, other holder, c *counter) {\n\tc.mu.Lock()\n\tb.once.Do(work)\n\t*b = other\n\tb.once.Do(work)\n\tc.mu.Unlock()\n}\n"+
		"\ntype gauge struct{ mu sync.Mutex }\nfunc read(c *gauge) { c.mu.Lock(); c.mu.Unlock() }\n")
	s := starterFor(t, file, []string{"run"}, "Swap", nil)
	if _, kept := s.model.Sync["c.mu"]; !kept || len(s.model.Sync) != 1 {
		t.Errorf("want only c.mu declared, got %+v", s.model.Sync)
	}
	test := flat(s.files[s.test])
	wantOutput(t, test,
		"b.once (sync.Once) is left out of Sync",
		"*b is assigned while the function runs, and it holds a sync.Once, so that sync.Once can be a new one after it",
		`// "b.once.Do": {"Action"}, // run; b.once is left out of Sync, see above`,
	)

	// When another caller has its own c.mu, dropping b.once must
	// still leave the sharing decision to the author.
	s = starterFor(t, file, []string{"run", "read"}, "Swap", nil)
	if entry, kept := s.model.Sync["c.mu"]; !kept || len(s.model.Sync) != 1 || entry.Name != "" || len(entry.ByActor) != 0 {
		t.Fatalf("want only an unresolved c.mu, got %+v", s.model.Sync)
	}
	wantOutput(t, flat(s.files[s.test]), "b.once (sync.Once) is left out of Sync", "one value for each caller")
}

// Without types nothing says s.mu is a sync.Mutex. The starter declares
// nothing, says why, and says to bind the calls by hand.
func TestInitWithoutTypesDeclaresNoSyncType(t *testing.T) {
	file := write(t, t.TempDir(), "store.go", "package store\n\nfunc (s *store) put() {\n\ts.mu.Lock()\n\tdefer s.mu.Unlock()\n\ts.n++\n}\n")
	s := starterFor(t, file, []string{"store.put"}, "Put", nil)
	if len(s.model.Sync) != 0 {
		t.Errorf("starter declares %+v without types", s.model.Sync)
	}
	test := s.files[s.test]
	wantOutput(t, test,
		"// s.mu look like sync.Mutex values, but the Go types could not be",
		"// loaded, and Sync needs them. Bind their Lock and Unlock calls to",
		`// "s.mu.Lock": {"Action"}, // store.put, line 4`,
	)
	if out := command(t, "init", file, "store.put"); !strings.Contains(out, "The Go types could not be relied on") || !strings.Contains(out, "undefined: store") {
		t.Errorf("init does not say the types were missing:\n%s", out)
	}
}

// scan finds a function by the sync types it uses as well as by the locks it
// takes, and says what the Go types make of each lock.
func TestScanNamesTheSyncTypes(t *testing.T) {
	out := flat(command(t, "scan", guarded))
	wantOutput(t, out,
		"counter.add locks c.mu (sync.Mutex)",
		"table.peek uses t.mu (sync.RWMutex)",
		"conn.send uses c.once (sync.Once)",
		"session.release locks s.mu (sync.Mutex)",
		"tally locks mu (sync.Mutex, no built-in meaning)",
	)
	if strings.Contains(out, "found by method name alone") {
		t.Errorf("scan reports missing types for a package that has them:\n%s", out)
	}
	// A lock of the code's own is still where callers meet.
	out = flat(command(t, "scan", "../../internal/engine/testdata/lookalike"))
	wantOutput(t, out,
		"ledger.deposit locks l.mu (not a sync type)",
		"merges.merge locks m.locks (not a sync type)",
		"vault.deposit locks v.mu (sync.RWMutex)",
	)
}

// Without types, a function that only uses a Once is not found, and scan
// says it read the file without them even when it lists nothing.
func TestScanSaysWhatItReadWithoutTypes(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "conn.go", "package conn\n\nfunc (c *conn) send() {\n\tc.once.Do(c.dial)\n}\n")
	out := command(t, "scan", dir)
	if !strings.Contains(out, "0 functions take a lock or use a sync type") || !strings.Contains(out, "1 of 1 files were read without their Go types") {
		t.Errorf("scan does not say the types were missing:\n%s", out)
	}
}

func TestInspectListsSyncTypes(t *testing.T) {
	out := flat(command(t, "inspect", guarded, "reports.report"))
	wantOutput(t, out,
		`"r.flights.Do" line`,
		`"r.flights" line 289 singleflight.Group has no built-in meaning: only a mutex or a Once has a built-in meaning; bind Do to actions in Calls`,
		`atomic.Int64 has no built-in meaning: the value of a counter is not modeled; bind the calls to actions`,
	)
	// A branch on a lock attempt follows the attempt, so it is not offered
	// for binding.
	out = command(t, "inspect", guarded, "job.runOnce")
	if want := `(follows the result of the call when the Sync entry "j.mu" is declared)`; !strings.Contains(out, want) || strings.Contains(out, "or bind its part") {
		t.Errorf("inspect does not say the branch follows the TryLock:\n%s", out)
	}
}

// scan lists the sync values the checker cannot follow anywhere in the tree,
// after the functions that take a lock, each with what to do, and a count by
// kind.
func TestScanListsSyncValuesTheCheckerCannotFollow(t *testing.T) {
	out := flat(command(t, "scan", "../../internal/engine/testdata/shapes"))
	wantOutput(t, out,
		"Sync values the checker cannot follow:",
		"shapes.go:42 server.locks is a map of *sync.Mutex, so which value a call reaches depends on the index; hold the value by value in a field of the type that owns what it guards",
		"shapes.go:43 server.ptr is a pointer to a sync.Mutex, so the sync.Mutex it reaches can change",
		"shapes.go:107 parameter m is a pointer to a sync.Mutex",
		"shapes.go:129 s.state is assigned, and it holds a sync.Mutex, so that sync.Mutex can be a new one after it; do not overwrite a sync value",
		"6 sync values the checker cannot follow (sync value overwritten in place: 3, pointer to a sync value: 2, sync values in a map, a slice or an array: 1).",
	)
	// A tree with no such value has no such section.
	if out := command(t, "scan", "../../internal/engine/testdata/cache"); strings.Contains(out, "cannot follow") {
		t.Errorf("scan lists sync values for a tree that has none:\n%s", out)
	}
}

// inspect offers a value that Generate still refuses for where it is, such
// as a function made by sync.OnceFunc called with defer. The starter leaves
// it out of Sync and says why.
func TestInitLeavesOutAValueTheCheckRefuses(t *testing.T) {
	s := starterFor(t, "../../internal/engine/testdata/holders/holders.go", []string{"deferred"}, "Deferred", nil)
	if len(s.model.Sync) != 0 {
		t.Errorf("starter declares %+v", s.model.Sync)
	}
	if test := flat(s.files[s.test]); !strings.Contains(test, "cleanup (sync.OnceFunc) is left out of Sync") || !strings.Contains(test, "a deferred Once.Do is not supported") {
		t.Errorf("starter does not leave cleanup out with the reason:\n%s", s.files[s.test])
	}
}

// init finishes a starter whatever the check refuses about a function made
// by sync.OnceFunc: a write of a sync.Once beside it, a call in a go
// statement, and two functions' locals of one name.
func TestInitFinishesAStarterForOnceFuncHolders(t *testing.T) {
	const holders = "../../internal/engine/testdata/holders/holders.go"
	for _, test := range []struct {
		functions []string
		want      string
	}{
		{[]string{"mixed"}, "loadOnce (sync.OnceFunc) is left out of Sync"},
		{[]string{"spawn"}, "started (sync.OnceFunc) is left out of Sync"},
		{[]string{"first", "second"}, `"cleanup": {Kind: go2tla.Once}, // sync.OnceFunc`},
	} {
		s, err := build(holders, test.functions, "Starter", nil, nil)
		if err != nil {
			t.Errorf("%v: %v", test.functions, err)
			continue
		}
		if written := flat(s.files[s.test]); !strings.Contains(written, test.want) {
			t.Errorf("%v: starter does not have %s:\n%s", test.functions, test.want, s.files[s.test])
		}
	}
}
