//go:build linux

package sentinels

import (
	"testing"

	"go.kenn.io/go2tla/internal/scenariotest"
)

// A syscall.Errno in an error compares as its number does, as Go compares
// it, and one an outside call gives may be any.
func TestASyscallErrnoComparesAsGo(t *testing.T) {
	b, c := fresh(), fresh()
	b.errno()
	c.errnoControl()
	if !b.ok || c.ok {
		t.Fatalf("Go gives %v and %v", b.ok, c.ok)
	}
	scenariotest.Verify(t, fresh, (*box).errno, "OK", isOK)
	scenariotest.Breaks(t, fresh, (*box).errnoControl, "OK", isOK)
	scenariotest.Breaks(t, fresh, (*box).busy, "OK", isOK)
	scenariotest.Breaks(t, fresh, (*box).busy, "NotOK", notOK)
}

// An errno asked whether it is an error of io/fs runs Errno's own Is,
// which the check does not, so the check stops there.
func TestASyscallErrnoAgainstAnFSErrorStops(t *testing.T) {
	scenariotest.UnfinishedBecause(t, scenariotest.One(fresh, (*box).notExist, "OK", isOK), "",
		"errors.Is meets an error with an Is or Unwrap method of its own")
}
