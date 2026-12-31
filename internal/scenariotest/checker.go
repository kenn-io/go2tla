package scenariotest

import (
	"errors"
	"os"
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/everystate"
)

// Checker gives the path of the checker, for a test that runs it itself or
// reads the error of Check. Without one it skips or fails the test as Verify
// does.
func Checker(t testing.TB) string {
	t.Helper()
	found, err := everystate.Find(t.Context(), os.Stderr)
	unchecked(t, err)
	return found.Path
}

// unchecked ends the test for an error of the search for a checker. Only a
// machine without one may skip, and only where the result gates no merge: any
// other error, as a checksum that does not match, fails.
func unchecked(t testing.TB, err error) {
	t.Helper()
	switch {
	case err == nil:
	case errors.Is(err, go2tla.ErrNoChecker) && os.Getenv("CI") == "" && os.Getenv("GO2TLA_REQUIRE_EVERYSTATE") == "":
		t.Skip(err)
	default:
		t.Fatal(err)
	}
}
