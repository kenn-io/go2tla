// Package scenariotest holds what the tests of the scenario fixtures share.
package scenariotest

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.kenn.io/go2tla"
)

// Contract writes a contract module and its config to a temporary directory
// and returns the contract's path. body is the module's text between its
// first and last lines. Each config line is a directive that names a rule,
// such as "INVARIANT IsOne".
func Contract(t testing.TB, module, body string, config ...string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, module+".tla")
	files := map[string]string{
		path:                              "---- MODULE " + module + " ----\n" + body + "====\n",
		filepath.Join(dir, module+".cfg"): "INIT GoInit\nNEXT GoNext\n" + strings.Join(config, "\n") + "\n",
	}
	for name, content := range files {
		if err := os.WriteFile(name, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

// StepWith returns the index of the first step, at or after from, that
// holds every part. It fails the test when no step does.
func StepWith(t testing.TB, steps []string, from int, parts ...string) int {
	t.Helper()
next:
	for i := from; i < len(steps); i++ {
		for _, part := range parts {
			if !strings.Contains(steps[i], part) {
				continue next
			}
		}
		return i
	}
	t.Fatalf("no step from %d on holds %q:\n%s", from, parts, strings.Join(steps, "\n"))
	return -1
}

// Deadlock requires a check to end with a caller that can never take its
// next step, and returns that counterexample. Without the checker it skips
// or fails the test as ExpectViolation does.
func Deadlock(t testing.TB, check interface {
	ExpectViolation(t testing.TB, contract, name string, opts ...modelcheck.Option) *modelcheck.Violation
}, contract string) *modelcheck.Violation {
	t.Helper()
	// A deadlock is the one counterexample that names no rule.
	failure := check.ExpectViolation(t, contract, "")
	if failure.Status != "deadlock" {
		t.Fatalf("want a deadlock, got %v", failure)
	}
	return failure
}

// checked is a check whose result a test reads for itself.
type checked interface {
	Check(ctx context.Context, contract string, opts ...modelcheck.Option) error
	Verify(t testing.TB, contract string, opts ...modelcheck.Option)
}

// Panic requires a check to end with the program stopped, by a panic or by
// a fatal error of the Go runtime, and returns that result. It names no
// rule, whatever rule the stopped state would break, and no ExpectViolation
// accepts it. Without the checker it skips or fails the test as Verify does.
// Each supplied fragment must occur in the stopped state's fatal error.
func Panic(t testing.TB, check checked, contract string, fragments ...string) *modelcheck.Violation {
	t.Helper()
	err := check.Check(t.Context(), contract)
	if errors.Is(err, modelcheck.ErrNoChecker) {
		check.Verify(t, contract)
	}
	failure, ok := errors.AsType[*modelcheck.Violation](err)
	if !ok || failure.Status != "panic" {
		t.Fatalf("want the program stopped, got %v", err)
	}
	for _, want := range fragments {
		if got := failure.State["fatal error"]; !strings.Contains(got, want) {
			t.Errorf("fatal error %q, want %q", got, want)
		}
	}
	return failure
}

// StopBreaks requires a check to end with the program stopped, in a state
// that breaks the rule of that name, and returns that result. The rule is
// one about how the program may stop, so that a test can ask whether the
// program can stop in a state the rule leaves out.
func StopBreaks(t testing.TB, check checked, contract, rule string) *modelcheck.Violation {
	t.Helper()
	failure := Panic(t, check, contract)
	if failure.Broke != rule {
		t.Fatalf("want the program stopped in a state that breaks %s, got %v", rule, failure)
	}
	return failure
}

// Unfinished requires a check to end without a verdict, and returns what
// stopped it. Without the checker it skips or fails the test as Verify does.
func Unfinished(t testing.TB, check checked, contract string, opts ...modelcheck.Option) *modelcheck.Unfinished {
	t.Helper()
	err := check.Check(t.Context(), contract, opts...)
	if errors.Is(err, modelcheck.ErrNoChecker) {
		check.Verify(t, contract, opts...)
	}
	stopped, ok := errors.AsType[*modelcheck.Unfinished](err)
	if !ok {
		t.Fatalf("want a search that was stopped, got %v", err)
	}
	return stopped
}

// UnfinishedBecause checks the reason for stopping, independently of the trace.
func UnfinishedBecause(t testing.TB, check checked, contract string, reasons ...string) *modelcheck.Unfinished {
	t.Helper()
	stopped := Unfinished(t, check, contract)
	for _, want := range reasons {
		if !strings.Contains(stopped.Reason, want) {
			t.Errorf("want a reason containing %q, got %q", want, stopped.Reason)
		}
	}
	return stopped
}

// PanicWithPrefix checks the fatal error in the stopped state.
func PanicWithPrefix(t testing.TB, check checked, contract, prefix string) {
	t.Helper()
	if got := Panic(t, check, contract).State["fatal error"]; !strings.HasPrefix(got, prefix) {
		t.Errorf("want a fatal error starting with %q, got %q", prefix, got)
	}
}

// PanicContaining checks the diagnostic the test writer would see.
func PanicContaining(t testing.TB, check checked, contract, want string) {
	t.Helper()
	if got := Panic(t, check, contract).Error(); !strings.Contains(got, want) {
		t.Errorf("want a panic containing %q, got %s", want, got)
	}
}
