package t3code_test

import (
	"maps"
	"testing"

	"go.kenn.io/go2tla"
)

// reservesAfterRecording is the Forge revision where a T3 Code launch records
// its session before it reserves the opening prompt, and a prompt send whose
// t3 executable is missing is not reported as unsent.
const reservesAfterRecording = "076135074"

// Can a T3 Code launch that carries its opening prompt, and a request that
// submits the opening prompt to the same session, deliver it twice? The
// launcher runs Forge's launchT3CodeThread, the submitter the T3 Code path
// of SubmitInitialMessageService, and T3 Code's server commits the thread,
// running the prompt the launch carried, any time after the launch reaches
// it.
func TestInitialPromptDuringLaunch(t *testing.T) {
	const pkg = "internal/server/workspaceapi/"
	pinnedLaunch := modelcheck.Process{File: forgeFile(t, reservesAfterRecording, pkg+"t3code_sessions.go"), Function: "launchT3CodeThread"}
	reserveFirstLaunch := modelcheck.Process{File: "testdata/initial_prompt.go", Function: "launchReservingFirst"}
	pinnedSubmit := modelcheck.Process{File: "testdata/initial_prompt.go", Function: "submitInitialMessageT3"}
	lockedSubmit := modelcheck.Process{File: "testdata/initial_prompt.go", Function: "submitInitialMessageT3Locked"}
	model := func(launcher, submitter modelcheck.Process) modelcheck.Model {
		return modelcheck.Model{
			Actors: []string{"Launcher", "Submitter", "T3"},
			Processes: map[string]modelcheck.Process{
				"Launcher":  launcher,
				"Submitter": submitter,
				"T3":        {File: "testdata/prompt_launch.go", Function: "t3Server"},
			},
			Calls: map[string][]string{
				"s.workspaceRuntimeLocks.Lock":   {"Acquire"},
				"unlock":                         {"Release"},
				"s.recordRuntimeSession":         {"Record"},
				"s.reserveInitialMessageAttempt": {"Reserve"},
				"s.t3Code.SendLaunch":            {"Send"},
				"commitThread":                   {"Commit"},
				"s.storedT3CodeSession":          {"ReadRow"},
				"s.deliverToT3CodeThread":        {"Show", "SendPrompt"},
			},
			Conditions: map[string]string{
				// Every other step succeeds and no deletion stops launches.
				"err != nil": "FALSE",
				"err := s.runtime.BeginLaunch(summary.ID); err != nil":                             "FALSE",
				"err := s.recordRuntimeSession(ctx, summary.ID, session, \"session\"); err != nil": "FALSE",
				// The launch carries an opening prompt.
				"session.InitialMessageProvided": "TRUE",
				// SendLaunch returns success only once T3 Code committed the
				// thread; otherwise the reply was lost and the outcome is
				// unknown, so Forge keeps the session.
				"err == nil": "committed",
				"s.t3CodeLaunchStartedNothing(cleanupCtx, threadID, err)": "FALSE",
				// The user does not settle the thread.
				"userSettles": "FALSE",
				// The submitter's reads of the reservation and the row.
				"existing, ok := s.initialMessageAttempt(req.WorkspaceID, req.RuntimeSessionKey); ok": "reservedBy # \"\"",
				"t3Row == nil": "~sawRow",
				"!reserved":    "reservedBy # \"Submitter\"",
			},
		}
	}

	// The submitter sees the row the launch just recorded, reserves the
	// prompt before the launch does, and sends it with `t3 thread send` once
	// T3 Code committed the thread that already ran the launch's copy.
	t.Run("records_before_reserving", func(t *testing.T) {
		violation(t, model(pinnedLaunch, pinnedSubmit), "InitialPromptDuringLaunch.tla", "AtMostOnePrompt")
	})

	// Fix: reserve before the row makes the session visible. A request that
	// sees the session finds the prompt reserved. The control is
	// records_before_reserving above.
	t.Run("reserves_before_recording", func(t *testing.T) {
		modelcheck.Verify(t, model(reserveFirstLaunch, pinnedSubmit), "InitialPromptDuringLaunch.tla")
	})

	// Fix: the request takes the workspace runtime lock the launch holds
	// across recording, reserving, and sending. It sees either no row or a
	// reserved prompt. The control is records_before_reserving above.
	t.Run("submit_takes_the_lock", func(t *testing.T) {
		modelcheck.Verify(t, model(pinnedLaunch, lockedSubmit), "InitialPromptDuringLaunch.tla")
	})
}

// Is a prompt whose t3 executable disappeared between `t3 thread show` and
// `t3 thread send` reported as unsent? The prompter runs the delivery steps
// of deliverToT3CodeThread and its caller's reading of the error; the
// remover deletes the executable at any point.
func TestPromptWithMissingCLI(t *testing.T) {
	model := func(prompter string, conditions map[string]string) modelcheck.Model {
		m := modelcheck.Model{
			Actors: []string{"Prompter", "Remover"},
			Processes: map[string]modelcheck.Process{
				"Prompter": {File: "testdata/initial_prompt.go", Function: prompter},
				"Remover":  {File: "testdata/initial_prompt.go", Function: "removeT3Binary"},
			},
			Calls: map[string][]string{
				"removeBinary":             {"Remove"},
				"checkT3CodeThreadSettled": {"Check"},
				"sendToT3CodeThread":       {"SendPrompt"},
				"reportNotSent":            {"ReportNotSent"},
				"reportUncertain":          {"ReportUncertain"},
				"reportDelivered":          {"ReportDelivered"},
			},
			Conditions: map[string]string{
				// `t3 thread show` failed only if the executable was gone.
				"err != nil": "~sawBinary",
				"err == nil": "delivered",
			},
		}
		maps.Copy(m.Conditions, conditions)
		return m
	}

	// The executable is there for `t3 thread show` and gone for
	// `t3 thread send`; the send never started, but the caller reads it as
	// a prompt whose delivery is uncertain.
	t.Run("pinned", func(t *testing.T) {
		violation(t, model("deliverAtPinned", nil), "PromptMissingCLI.tla", "NotSentReportedAsNotSent")
	})

	// Fix: a missing executable from the send is a prompt not sent. The
	// control is pinned above.
	t.Run("wraps_missing_cli", func(t *testing.T) {
		fix := map[string]string{"errors.Is(err, errT3CLINotFound)": "missingAtSend"}
		modelcheck.Verify(t, model("deliverWrappingMissingCLI", fix), "PromptMissingCLI.tla")
	})
}
