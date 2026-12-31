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

// WithContract gives a check its rules in the contract at path, for a check
// that a function builds and several contracts read.
func WithContract[T any](check go2tla.Scenario[T], path string) go2tla.Scenario[T] {
	check.Contract = path
	return check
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
	ExpectViolation(t testing.TB, name string, opts ...go2tla.Option) *go2tla.Violation
}) *go2tla.Violation {
	t.Helper()
	// A deadlock is the one counterexample that names no rule.
	failure := check.ExpectViolation(t, "")
	if failure.Status != "deadlock" {
		t.Fatalf("want a deadlock, got %v", failure)
	}
	Followed(t, failure)
	return failure
}

// checked is a check whose result a test reads for itself.
type checked interface {
	Check(ctx context.Context, opts ...go2tla.Option) error
	Verify(t testing.TB, opts ...go2tla.Option)
}

// Panic requires a check to end with the program stopped, by a panic or by
// a fatal error of the Go runtime, and returns that result. It names no
// rule, whatever rule the stopped state would break, and no ExpectViolation
// accepts it. Without the checker it skips or fails the test as Verify does.
// Each supplied fragment must occur in the stopped state's fatal error.
func Panic(t testing.TB, check checked, fragments ...string) *go2tla.Violation {
	t.Helper()
	err := check.Check(t.Context())
	if errors.Is(err, go2tla.ErrNoChecker) {
		check.Verify(t)
	}
	failure, ok := errors.AsType[*go2tla.Violation](err)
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
func StopBreaks(t testing.TB, check checked, rule string) *go2tla.Violation {
	t.Helper()
	failure := Panic(t, check)
	if failure.Broke != rule {
		t.Fatalf("want the program stopped in a state that breaks %s, got %v", rule, failure)
	}
	return failure
}

// Unfinished requires a check to end without a verdict, and returns what
// stopped it. Without the checker it skips or fails the test as Verify does.
func Unfinished(t testing.TB, check checked, opts ...go2tla.Option) *go2tla.Unfinished {
	t.Helper()
	err := check.Check(t.Context(), opts...)
	if errors.Is(err, go2tla.ErrNoChecker) {
		check.Verify(t, opts...)
	}
	stopped, ok := errors.AsType[*go2tla.Unfinished](err)
	if !ok {
		t.Fatalf("want a search that was stopped, got %v", err)
	}
	return stopped
}

// UnfinishedBecause checks the reason for stopping, independently of the trace.
func UnfinishedBecause(t testing.TB, check checked, reasons ...string) *go2tla.Unfinished {
	t.Helper()
	stopped := Unfinished(t, check)
	for _, want := range reasons {
		if !strings.Contains(stopped.Reason, want) {
			t.Errorf("want a reason containing %q, got %q", want, stopped.Reason)
		}
	}
	return stopped
}

// PanicWithPrefix checks the fatal error in the stopped state.
func PanicWithPrefix(t testing.TB, check checked, prefix string) {
	t.Helper()
	if got := Panic(t, check).State["fatal error"]; !strings.HasPrefix(got, prefix) {
		t.Errorf("want a fatal error starting with %q, got %q", prefix, got)
	}
}

// PanicContaining checks the diagnostic the test writer would see.
func PanicContaining(t testing.TB, check checked, want string) {
	t.Helper()
	if got := Panic(t, check).Error(); !strings.Contains(got, want) {
		t.Errorf("want a panic containing %q, got %s", want, got)
	}
}
