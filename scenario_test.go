package go2tla_test

import (
	_ "embed"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

// Read test and non-test files together, functions from another package
// in an external test, and a standard library declaration. Each test
// verifies a rule and requires its control to violate the rule.
func TestScenarioWithTrimpath(t *testing.T) {
	go2tla.ParallelGo(t)
	scenariotest.Checker(t)
	tests := []string{"TestAnAtomicAddIsOneStep", "TestARuleReadsAFieldInACell", "TestAStandardLibraryErrorReadsItsText",
		"TestAnotherPackagesLibraryValuesRead", "TestTheListingSharesTheBuildOfTheTestBinary"}
	cmd := exec.CommandContext(t.Context(), "go", "test", "-trimpath", "-count=1", "-v",
		"-run", "^("+strings.Join(tests, "|")+")$",
		"./internal/scenarios/atomics", "./internal/extract", "./internal/scenarios/sentinels", "./internal/scenarios/libvalues", ".")
	// Also trim paths in Go commands the reader runs unless it asks for
	// source positions, as in repositories that set the flag globally.
	cmd.Env = append(os.Environ(), "GOFLAGS=-trimpath", "GOROOT=")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go test -trimpath: %v\n%s", err, out)
	}
	for _, name := range tests {
		if !strings.Contains(string(out), "--- PASS: "+name+" (") {
			t.Errorf("%s did not pass under -trimpath:\n%s", name, out)
		}
	}
}

// Neither file is visible to go list unless it gets the test binary's tag.
func TestScenarioWithTrimpathAndTags(t *testing.T) {
	go2tla.ParallelGo(t)
	scenariotest.Checker(t)
	cmd := exec.CommandContext(t.Context(), "go", "test", "-trimpath", "-tags=feature", "-count=1", "-v", "./internal/scenarios/tagged")
	cmd.Env = append(os.Environ(), "GOFLAGS=")
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "--- PASS: TestTaggedCounter (") {
		t.Fatalf("go test -trimpath -tags=feature: %v\n%s", err, out)
	}
}

// Generate returns the module a check would run, which extends the state
// and reads the contract under a name.
func checkModule(t testing.TB, contract string, actors map[string]string) {
	t.Helper()
	check := go2tla.SourceScenario{
		File: "testdata/scenario/tally.go", Setup: "fresh",
		Actors: actors,
	}
	// The name is interpolated directly after INSTANCE. A path must
	// never be accepted in place of a module identifier.
	if _, err := check.Generate("../" + contract); err == nil || !strings.Contains(err.Error(), "invalid contract module") {
		t.Fatalf("expected a path to be refused as a module name, got %v", err)
	}
	module, err := check.Generate(contract)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"---- MODULE GoFlow ----\nEXTENDS GoData, Integers, Sequences, FiniteSets, TLC\n",
		"GoContract == INSTANCE " + contract + "\n",
		"GoInit == ", "GoNext ==\n", "GoStarts ==\n", "GoFollows == goStop = \"\"\n", "GoSetUp == (goFatal = \"\" /\\ goStop = \"\") \\/ (\\E a \\in GoActors : goPC[a] # 1)\n====\n",
	} {
		if !strings.Contains(module, want) {
			t.Errorf("the module has no %q:\n%s", want, module)
		}
	}
	for i, actor := range slices.Sorted(maps.Keys(actors)) {
		prefix := "Actor" + strconv.Itoa(i+1) + "At"
		// Each critical section contributes a lock and an unlock.
		pcs := []string{"3", "7"}
		if actors[actor] == "addRelocked" {
			pcs = []string{"3", "6", "8", "11"}
		}
		for _, pc := range pcs {
			action := prefix + pc + " == goPC[" + strconv.Quote(actor) + "] = " + pc + " "
			if strings.Count(module, action) != 1 {
				t.Errorf("expected a single %q in module", action)
			}
		}
	}
	if strings.Contains(module, "EXTENDS "+contract) || strings.Contains(module, "GoRule") {
		t.Errorf("the module extends the contract, or names a rule it was not given:\n%s", module)
	}
}

// A scenario can name its functions, for code the test binary does not
// build. The functions are found in any file of the package.
func TestScenarioNamedBySourceReadsTheFunctionsItNames(t *testing.T) {
	path := contract(t, "Tally",
		"EXTENDS GoData\nCounted == GoDone(\"First\") /\\ GoDone(\"Second\") => goHeap[goRoot][\"n\"] = 2\n", "Counted")
	check := go2tla.SourceScenario{
		File: "testdata/scenario/tally.go", Setup: "fresh",
		Actors: map[string]string{"First": "add", "Second": "add"},
	}
	checkModule(t, "Tally", check.Actors)
	check.Verify(t, path)

	// Control: one caller named differently lets go of the lock between its
	// read and its write, and an update is lost.
	check.Actors = map[string]string{"First": "add", "Second": "addRelocked"}
	failure := check.ExpectViolation(t, path, "Counted")
	// The caller named addRelocked is the one that locks a second time.
	const relock = "Second  testdata/scenario/callers.go:20:2  t.mu.Lock"
	if !slices.ContainsFunc(failure.Steps, func(step string) bool { return strings.HasPrefix(step, relock) }) {
		t.Errorf("no step %q in:\n%v", relock, failure)
	}
}

// A test file read with the package may hold a literal of a type the check
// cannot resolve, as one of a package the build does not have. Following a
// function value of the package reads past it.
func TestAnUnresolvedLiteralInATestFileDoesNotStopTheRead(t *testing.T) {
	dir := t.TempDir()
	for name, text := range map[string]string{
		"p.go":      "package p\n\ntype box struct {\n\tn    int\n\tbump func(*box)\n}\n\nfunc inc(b *box) { b.n++ }\n\nfunc fresh() *box { return &box{bump: inc} }\n\nfunc run(b *box) { b.bump(b) }\n",
		"p_test.go": "package p\n\nimport \"example.com/missing\"\n\nvar _ = missing.Thing{1}\n",
	} {
		go2tla.WriteTestFile(t, filepath.Join(dir, name), text, 0o644)
	}
	_, err := go2tla.SourceScenario{
		File: filepath.Join(dir, "p_test.go"), Setup: "fresh",
		Actors: map[string]string{"First": "run"},
	}.Generate("Rules")
	if err != nil {
		t.Fatalf("want the scenario read, got: %v", err)
	}
}

//go:embed internal/scenarios/dispatch/dispatch.go
var dispatchSource string

//go:embed internal/scenarios/dispatch/extra_test.go
var extraStoreSource string

func TestUnrelatedStoreDoesNotChangeTheModule(t *testing.T) {
	checkStoreReachability(t, t.TempDir(), "withMem", "extraStore")
}

func checkStoreReachability(t testing.TB, dir, setup, store string) {
	t.Helper()
	// Keep source positions identical before and after adding a sibling.
	path := filepath.Join(dir, "dispatch_test.go")
	go2tla.WriteTestFile(t, path, dispatchSource, 0600)
	generate := func(setup string) string {
		t.Helper()
		s := go2tla.SourceScenario{File: path, Setup: setup, Actors: map[string]string{"a": "addOnce"}}
		module, err := s.Generate("X")
		if err != nil {
			t.Fatal(err)
		}
		return module
	}
	before := generate(setup)
	extra := strings.ReplaceAll(extraStoreSource, "extraStore", store)
	sibling := filepath.Join(dir, "extra_test.go")
	go2tla.WriteTestFile(t, sibling, extra, 0600)
	defer os.Remove(sibling)
	if generate(setup) != before {
		t.Errorf("adding unused %s changed the module for %s", store, setup)
	}
	if !strings.Contains(generate("withExtra"), "*dispatch."+store) {
		t.Errorf("no branch for installed %s", store)
	}
}
