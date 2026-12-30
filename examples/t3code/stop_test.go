package t3code_test

import (
	"maps"
	"testing"

	"go.kenn.io/go2tla"
)

// Can stopping a T3 Code session while its launch is in flight leave the agent
// running without a session row? Forge records the session before T3 Code
// starts the thread, so a runtime list shows it during the launch.
func TestStopDuringLaunch(t *testing.T) {
	const pkg = "internal/server/workspaceapi/"
	model := func(t *testing.T, rev string, calls map[string][]string) modelcheck.Model {
		m := modelcheck.Model{
			Actors: []string{"Launcher", "Stopper"},
			Processes: map[string]modelcheck.Process{
				"Launcher": {File: forgeFile(t, rev, pkg+"t3code_sessions.go"), Function: "launchT3CodeThread"},
				"Stopper":  {File: forgeFile(t, rev, pkg+"routes_handlers.go"), Function: "stopWorkspaceRuntimeSession"},
			},
			Calls: map[string][]string{
				"s.recordRuntimeSession":            {"Record"},
				"s.t3Code.LaunchThread":             {"Accept"},
				"s.storedT3CodeSession":             {"ReadRow"},
				"s.stopT3CodeThread":                {"ForceStop"},
				"s.workspaces.ForgetRuntimeSession": {"DeleteRow"},
			},
			// Every call succeeds and no deletion is stopping launches.
			Conditions: map[string]string{
				"err != nil":   "FALSE",
				"err == nil":   "TRUE",
				"t3Row != nil": "sawRow",
				"err := s.runtime.BeginLaunch(summary.ID); err != nil": "FALSE",
			},
		}
		maps.Copy(m.Calls, calls)
		return m
	}

	// Stop reads the recorded row before T3 Code starts the thread, finds
	// nothing to stop, and forgets the row; the launch then starts an agent
	// no row tracks.
	t.Run("record_first", func(t *testing.T) {
		violation(t, model(t, recordFirst, nil), "StopDuringLaunch.tla", "NoUntrackedAgent")
	})

	// The fix holds the workspace runtime lock from recording until the
	// launch's outcome is known, and Stop takes the same lock.
	t.Run("stop_waits", func(t *testing.T) {
		lock := map[string][]string{"s.workspaceRuntimeLocks.Lock": {"Acquire"}, "unlock": {"Release"}}
		modelcheck.Verify(t, model(t, stopWaits, lock), "StopDuringLaunch.tla")

		// Control: without the lock the same code fails, so the pass depends
		// on it.
		violation(t, model(t, stopWaits, nil), "StopDuringLaunch.tla", "NoUntrackedAgent")
	})

	// Preparing the launch moved before the lock; recording and sending stay
	// under it.
	t.Run("prepare_first", func(t *testing.T) {
		calls := map[string][]string{
			"s.workspaceRuntimeLocks.Lock": {"Acquire"}, "unlock": {"Release"},
			"s.t3Code.SendLaunch": {"Accept"},
		}
		m := model(t, prepareFirst, calls)
		delete(m.Calls, "s.t3Code.LaunchThread")
		modelcheck.Verify(t, m, "StopDuringLaunch.tla")

		// Control: without the lock it fails again.
		unlocked := model(t, prepareFirst, map[string][]string{"s.t3Code.SendLaunch": {"Accept"}})
		delete(unlocked.Calls, "s.t3Code.LaunchThread")
		violation(t, unlocked, "StopDuringLaunch.tla", "NoUntrackedAgent")
	})
}
