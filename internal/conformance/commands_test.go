package conformance

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	"go.kenn.io/go2tla/internal/everystate"
)

func requireChecker(t *testing.T) {
	t.Helper()
	if _, err := everystate.Find(t.Context(), os.Stderr); err != nil {
		if os.Getenv("CI") != "" || os.Getenv("GO2TLA_REQUIRE_EVERYSTATE") != "" {
			t.Fatal(err)
		}
		t.Skip(err)
	}
}

// The model is read from the files the build tags select, so the second
// run must be built with the same tags. The fixture has two bodies for one
// function, and its test passes only when the one the model read runs.
func TestSecondProcessIsBuiltAsTheFirst(t *testing.T) {
	requireChecker(t)
	out, err := exec.CommandContext(t.Context(), "go", "test", "-count=1", "-tags=conformancetag,locked", "./tagged").CombinedOutput()
	if err != nil {
		t.Fatalf("want the tagged fixture to pass: %v\n%s", err, out)
	}
}

// Each broken fixture must fail its own test and report why.
func TestConformFailsItsTest(t *testing.T) {
	requireChecker(t)
	out, err := exec.CommandContext(t.Context(), "go", "test", "-count=1", "-run", "^(TestNothingRan|TestSecondRunFails|TestTwice|TestWrongFollow)$", "./testdata/broken").CombinedOutput()
	if err == nil {
		t.Fatalf("want the tests to fail, and they passed:\n%s", out)
	}
	for _, want := range []string{
		"--- FAIL: TestNothingRan", `the run "one at a time: First, then Second" was not recorded: First at `,
		// Every run is judged, not only the first.
		"--- FAIL: TestSecondRunFails", `the run "one at a time: Second, then First" was not recorded: First at `,
		"--- FAIL: TestTwice", "Conform was already called in TestTwice",
		"--- FAIL: TestWrongFollow", "the model follows the call c.touch into counter.other, and the types say the call runs (*broken.counter).touch",
	} {
		if !strings.Contains(string(out), want) {
			t.Errorf("want %q in the output:\n%s", want, out)
		}
	}
}

// The calling test still reports coverage whether -cover comes from
// the command line or GOFLAGS.
func TestCoverageSubprocess(t *testing.T) {
	requireChecker(t)
	for _, how := range []struct{ goflags, arg string }{{"", "-cover"}, {"-cover", ""}} {
		args := []string{"test", "-count=1", "-v", "-run", "^TestAddConforms$"}
		if how.arg != "" {
			args = append(args, how.arg)
		}
		cmd := exec.CommandContext(t.Context(), "go", append(args, "./counter")...)
		cmd.Env = append(os.Environ(), "GOFLAGS="+how.goflags)
		if out, err := cmd.CombinedOutput(); err != nil || !strings.Contains(string(out), "coverage:") {
			t.Errorf("GOFLAGS=%q %s: want the test covered and passed, got %v:\n%s", how.goflags, how.arg, err, out)
		}
	}
}
