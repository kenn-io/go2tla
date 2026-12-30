package t3code_test

import (
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"go.kenn.io/go2tla"
)

// The checks read Forge's T3 Code agent type at two revisions of the
// feat/t3-code-agent-type branch: the first cut, and the fix for these races.
const (
	before = "3bb14ff64"
	after  = "60f203bc8"
	// recordFirst records the T3 Code session before T3 Code starts it.
	recordFirst = "626565156"
	// stopWaits makes the launch hold the workspace runtime lock Stop takes.
	stopWaits = "6c6576bde"
	// prepareFirst prepares the launch before taking the lock and sends it
	// with SendLaunch.
	prepareFirst = "4acb7f951"
)

// forgeFile writes rel from FORGE_DIR at rev to a temporary file.
func forgeFile(t *testing.T, rev, rel string) string {
	t.Helper()
	dir := os.Getenv("FORGE_DIR")
	if dir == "" {
		t.Skip("set FORGE_DIR to a kenn-io/forge checkout with the t3code agent type")
	}
	out, err := exec.CommandContext(t.Context(), "git", "-C", dir, "show", rev+":"+rel).Output()
	if err != nil {
		t.Skipf("FORGE_DIR has no %s:%s: %v", rev, rel, err)
	}
	path := filepath.Join(t.TempDir(), filepath.Base(rel))
	if err := os.WriteFile(path, out, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// violation requires a counterexample for the named invariant and logs it.
func violation(t *testing.T, m modelcheck.Model, contract, invariant string) *modelcheck.Violation {
	t.Helper()
	failure := modelcheck.ExpectViolation(t, m, contract, invariant)
	t.Log(failure)
	return failure
}

// Can a T3 Code agent keep running in a workspace checkout after deletion
// removes it? The launcher runs Forge's launch function and the deleter runs
// runWorkspaceDeletion. The model starts after the launcher has passed the
// workspace ready check, before deletion begins.
func TestT3LaunchDuringDeletion(t *testing.T) {
	const pkg = "internal/server/workspaceapi/"
	model := func(t *testing.T, rev, launchFunction string, calls map[string][]string, conditions map[string]string) modelcheck.Model {
		m := modelcheck.Model{
			Actors: []string{"Launcher", "Deleter"},
			Processes: map[string]modelcheck.Process{
				"Launcher": {File: forgeFile(t, rev, pkg+"t3code_sessions.go"), Function: launchFunction},
				"Deleter":  {File: forgeFile(t, rev, pkg+"workspace_deletion.go"), Function: "runWorkspaceDeletion"},
			},
			Calls: map[string][]string{
				"s.t3Code.LaunchThread":   {"Accept"},
				"s.recordRuntimeSession":  {"Record"},
				"s.runtime.BeginStopping": {"BeginStopping"},
				"s.runtime.EndStopping":   {"EndStopping"},
				// Delete runs the stop callback, then removes the checkout.
				"s.workspaces.Delete": {"StopRuntimes", "RemoveWorktree"},
			},
			// The configured client, setup and clean worktree let both callers
			// reach the modeled operations. Unbound branches explore both ways.
			Conditions: map[string]string{
				"s.t3Code == nil":  "FALSE",
				"s.runtime != nil": "TRUE",
				"err != nil":       "FALSE",
				"len(dirty) > 0":   "FALSE",
				"err := waitForWorkspaceSetup(ctx, setupDone); err != nil": "FALSE",
			},
		}
		maps.Copy(m.Calls, calls)
		maps.Copy(m.Conditions, conditions)
		return m
	}

	// The first cut's deletion never stopped T3 threads, so a completed
	// launch followed by a deletion already leaves the agent running.
	t.Run("before", func(t *testing.T) {
		violation(t, model(t, before, "launchT3CodeWorkspaceSession", nil, nil), "DeleteCurrent.tla", "NoAgentInRemovedWorktree")
	})

	// Stopping recorded T3 threads during deletion is not enough: T3 can
	// accept the launch before Forge records it, so deletion stops nothing.
	t.Run("before_with_stop_recorded_threads", func(t *testing.T) {
		failure := violation(t, model(t, before, "launchT3CodeWorkspaceSession", nil, nil), "DeleteStopsRecorded.tla", "NoAgentInRemovedWorktree")
		accepted, stopped := -1, -1
		for i, step := range failure.Steps {
			switch {
			case strings.HasPrefix(step, "Launcher ") && strings.Contains(step, "LaunchThread / Accept"):
				accepted = i
			case strings.HasPrefix(step, "Launcher ") && strings.Contains(step, "recordRuntimeSession / Record") && stopped < 0:
				t.Fatalf("record happened before deletion stopped runtimes: %s", step)
			case strings.HasPrefix(step, "Deleter ") && strings.Contains(step, "StopRuntimes"):
				stopped = i
			}
		}
		if accepted < 0 || stopped < 0 {
			t.Fatalf("expected a T3 accept and a deletion stop in the counterexample")
		}
	})

	// The fix stops every recorded thread after waiting for admitted
	// launches, and each launch takes the runtime manager's admission.
	t.Run("after", func(t *testing.T) {
		const refused = "err := s.runtime.BeginLaunch(summary.ID); err != nil"
		calls := map[string][]string{"s.runtime.BeginLaunch": {"Claim"}, "s.runtime.EndLaunch": {"Release"}}
		modelcheck.Verify(t, model(t, after, "launchT3CodeThread", calls, map[string]string{refused: "~inflight"}), "DeleteStopsRecorded.tla")

		// Control: a launch that ignores a refused admission fails the
		// check, so the pass depends on the admission check.
		violation(t, model(t, after, "launchT3CodeThread", calls, map[string]string{refused: "FALSE"}), "DeleteStopsRecorded.tla", "NoAgentInRemovedWorktree")
	})
}

// Do two launch requests for the same workspace create two T3 threads, as a
// double-click sends?
func TestT3DoubleLaunch(t *testing.T) {
	const file = "internal/server/workspaceapi/t3code_sessions.go"

	// The first cut sent one orchestration.launchThread per request.
	t.Run("before", func(t *testing.T) {
		m := modelcheck.Model{
			File: forgeFile(t, before, file), Function: "launchT3CodeWorkspaceSession",
			Actors: []string{"FirstClick", "SecondClick"},
			Calls: map[string][]string{
				"s.t3Code.LaunchThread":  {"Accept"},
				"s.recordRuntimeSession": {"Record"},
			},
			Conditions: map[string]string{"s.t3Code == nil": "FALSE", "err != nil": "FALSE"},
		}
		violation(t, m, "DoubleLaunch.tla", "AtMostOneThread")
	})

	// The fix starts the thread only inside a shared launch, so a request
	// that arrives while one is in flight shares its thread.
	t.Run("after", func(t *testing.T) {
		m := modelcheck.Model{
			File: forgeFile(t, after, file), Function: "launchT3CodeWorkspaceSession",
			Actors: []string{"FirstClick", "SecondClick"},
			Calls: map[string][]string{
				"s.t3Launches.DoChan": {"Join", "Run"},
				"awaitT3Launch":       {"Finish"},
			},
			Conditions: map[string]string{"s.t3Code == nil": "FALSE"},
		}
		modelcheck.Verify(t, m, "SharedLaunch.tla")
	})
}
