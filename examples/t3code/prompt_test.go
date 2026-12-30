package t3code_test

import (
	"maps"
	"testing"

	"go.kenn.io/go2tla"
)

// endsMissingThreads is the Forge revision where a prompt that finds its
// thread missing in T3 Code ends the session.
const endsMissingThreads = "9b9bcea36"

// Can a prompt to a T3 Code session, sent while its launch is in flight, end
// the session before T3 Code commits the thread, leaving a running thread no
// Forge session tracks? The launcher runs Forge's launchT3CodeThread, the
// prompter submitT3CodeAgentMessage, and T3 Code's server commits the thread
// at any point after the launch reaches it.
func TestPromptDuringLaunch(t *testing.T) {
	const pkg = "internal/server/workspaceapi/"
	model := func(prompter modelcheck.Process, calls map[string][]string, conditions map[string]string) modelcheck.Model {
		m := modelcheck.Model{
			Actors: []string{"Launcher", "Prompter", "T3"},
			Processes: map[string]modelcheck.Process{
				"Launcher": {File: forgeFile(t, endsMissingThreads, pkg+"t3code_sessions.go"), Function: "launchT3CodeThread"},
				"Prompter": prompter,
				"T3":       {File: "testdata/prompt_launch.go", Function: "t3Server"},
			},
			Calls: map[string][]string{
				"s.workspaceRuntimeLocks.Lock": {"Acquire"},
				"unlock":                       {"Release"},
				"s.recordRuntimeSession":       {"Record"},
				"s.t3Code.SendLaunch":          {"Send"},
				"commitThread":                 {"Commit"},
				"settleThread":                 {"Settle"},
				"s.deliverToT3CodeThread":      {"Show"},
				"s.endT3CodeSession":           {"DeleteRow"},
			},
			Conditions: map[string]string{
				// Every other step succeeds and no deletion stops launches.
				"err != nil": "FALSE",
				"err := s.runtime.BeginLaunch(summary.ID); err != nil": "FALSE",
				// SendLaunch returns success only once T3 Code committed the
				// thread; otherwise the reply was lost and the outcome is
				// unknown, so Forge keeps the session.
				"err == nil": "committed",
				"s.t3CodeLaunchStartedNothing(cleanupCtx, threadID, err)": "FALSE",
				// deliverToT3CodeThread fails with errT3CodeUnlinked when
				// `t3 thread show` finds the thread missing or settled.
				"err := s.deliverToT3CodeThread(ctx, row.T3CodeThreadID, command); err != nil": "~sawCommitted \\/ sawSettled",
				"errors.Is(err, errT3CodeUnlinked)":                                            "TRUE",
				"refusal, ok := errors.AsType[localruntime.ACPMirrorRefusalError](err); ok":    "FALSE",
			},
		}
		maps.Copy(m.Calls, calls)
		maps.Copy(m.Conditions, conditions)
		return m
	}
	forgePrompt := modelcheck.Process{File: forgeFile(t, endsMissingThreads, pkg+"t3code_sessions.go"), Function: "submitT3CodeAgentMessage"}
	lockedPrompt := modelcheck.Process{File: "testdata/prompt_launch.go", Function: "submitLockedPrompt"}

	// The prompt reads the thread before T3 Code commits it, finds it
	// missing, and ends the session; T3 Code then commits a thread no row
	// tracks.
	t.Run("ends_missing_threads", func(t *testing.T) {
		violation(t, model(forgePrompt, nil, nil), "PromptDuringLaunch.tla", "NoUntrackedThread")
	})

	// Taking the launch's lock is not enough: a launch whose reply is lost
	// returns, and releases the lock, before T3 Code commits the thread.
	t.Run("lock_alone", func(t *testing.T) {
		reload := map[string][]string{"s.storedT3CodeSession": {"ReadRow"}}
		violation(t, model(lockedPrompt, reload, map[string]string{"t3Row == nil": "~sawRow"}), "PromptDuringLaunch.tla", "NoUntrackedThread")
	})

	// What holds: a prompt ends the session only when T3 Code reports the
	// thread settled, not when it reports the thread missing, which it also
	// does for a thread it has not committed yet. Ending only on "missing"
	// is the defect, so the control is ends_missing_threads above.
	t.Run("ends_only_settled_threads", func(t *testing.T) {
		settledOnly := map[string]string{
			"err := s.deliverToT3CodeThread(ctx, row.T3CodeThreadID, command); err != nil": "sawSettled",
		}
		modelcheck.Verify(t, model(forgePrompt, nil, settledOnly), "PromptDuringLaunch.tla")
	})
}

// Can stopping a T3 Code session whose launch outcome is unknown unlink and
// forget a thread T3 Code commits afterwards? A launch whose reply is lost
// keeps its session and returns, releasing the workspace runtime lock, while
// T3 Code may still commit the thread. The stopper runs Forge's
// stopT3CodeThread; its stopRunningT3CodeThread is modeled as reading the
// thread and stopping it only if it runs, which is what that function does.
// A forced deletion unlinks a thread it could not stop on purpose, so it is
// left out.
func TestStopDuringUnknownLaunch(t *testing.T) {
	const pkg = "internal/server/workspaceapi/"
	model := func(t *testing.T, conditions map[string]string) modelcheck.Model {
		m := modelcheck.Model{
			Actors: []string{"Launcher", "Stopper", "T3"},
			Processes: map[string]modelcheck.Process{
				"Launcher": {File: forgeFile(t, endsMissingThreads, pkg+"t3code_sessions.go"), Function: "launchT3CodeThread"},
				"Stopper":  {File: forgeFile(t, endsMissingThreads, pkg+"t3code_sessions.go"), Function: "stopT3CodeThread"},
				"T3":       {File: "testdata/prompt_launch.go", Function: "t3Server"},
			},
			Calls: map[string][]string{
				"s.workspaceRuntimeLocks.Lock": {"Acquire"},
				"unlock":                       {"Release"},
				"s.recordRuntimeSession":       {"Record"},
				"s.t3Code.SendLaunch":          {"Send"},
				"commitThread":                 {"Commit"},
				"settleThread":                 {"Settle"},
				// The Stop route takes the workspace runtime lock before it
				// calls stopT3CodeThread and holds it until the session ends,
				// so taking it is folded into the first call and releasing it
				// into the last.
				"s.stopRunningT3CodeThread": {"StopAcquire", "ReadThread", "StopRunning"},
				"s.unlinkT3CodeThread":      {"Unlink", "EndSession", "Release"},
			},
			Conditions: map[string]string{
				"err != nil": "FALSE",
				"err := s.runtime.BeginLaunch(summary.ID); err != nil": "FALSE",
				"err == nil": "committed",
				"s.t3CodeLaunchStartedNothing(cleanupCtx, threadID, err)": "FALSE",
				// T3 Code is running.
				"s.t3Code == nil || s.t3Code.ServerAbsent()": "FALSE",
				// stopRunningT3CodeThread returns nil for a thread it found
				// missing, so Stop goes on to unlink it.
				"err := s.stopRunningT3CodeThread(ctx, threadID); err != nil": "FALSE",
			},
		}
		maps.Copy(m.Conditions, conditions)
		return m
	}

	// Stop reads the thread before T3 Code commits it, stops nothing, unlinks
	// it, and ends the session; T3 Code then commits a thread that runs with
	// no row and is unlinked as stopped.
	t.Run("missing_means_nothing_to_stop", func(t *testing.T) {
		violation(t, model(t, nil), "StopMissingThread.tla", "NoUntrackedThread")
	})

	// The fix: a thread T3 Code reports missing is an error to retry later,
	// so Stop keeps the row and does not unlink it. The control is
	// missing_means_nothing_to_stop above.
	t.Run("missing_is_retried", func(t *testing.T) {
		retry := map[string]string{"err := s.stopRunningT3CodeThread(ctx, threadID); err != nil": "~sawCommitted"}
		modelcheck.Verify(t, model(t, retry), "StopMissingThread.tla")
	})
}
