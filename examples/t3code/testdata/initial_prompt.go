// Package testdata holds excerpts of Forge's opening-prompt and delivery
// paths, and the fixes considered for them, as Go functions the checker
// reads. It is never built.
package testdata

// submitInitialMessageT3 is SubmitInitialMessageService's path for a T3 Code
// session at the pinned revision. The scan of the runtime manager's sessions
// is left out: a T3 Code session is never in the runtime manager, so the scan
// finds nothing and the stored row decides.
func (s *Handler) submitInitialMessageT3(ctx context.Context, req InitialMessageRequest) (InitialMessageResult, error) {
	proposed := initialMessageAttempt{TargetKey: req.TargetKey, Message: req.Message}
	if existing, ok := s.initialMessageAttempt(req.WorkspaceID, req.RuntimeSessionKey); ok {
		return existingInitialMessageAttemptResult(existing, proposed)
	}
	t3Row, err := s.storedT3CodeSession(ctx, req.WorkspaceID, req.RuntimeSessionKey)
	if err != nil {
		return InitialMessageResult{}, httpapi.Internal("read T3 Code session failed")
	}
	if t3Row == nil {
		return InitialMessageResult{}, httpapi.Conflict(httpapi.CodeConflict, "agent runtime session is not live", nil)
	}
	attempt, reserved := s.reserveInitialMessageAttempt(req.WorkspaceID, req.RuntimeSessionKey, proposed)
	if !reserved {
		return existingInitialMessageAttemptResult(attempt, proposed)
	}
	err = s.deliverToT3CodeThread(ctx, t3Row.T3CodeThreadID, localruntime.ACPCommand{Type: "prompt", Text: req.Message})
	if err != nil {
		return s.handleInitialMessageSubmitError(req.WorkspaceID, req.RuntimeSessionKey, proposed, err)
	}
	delivered := s.finishInitialMessageAttempt(req.WorkspaceID, req.RuntimeSessionKey, initialMessageDelivered)
	return initialMessageAttemptResult(delivered), nil
}

// submitInitialMessageT3Locked is submitInitialMessageT3 with one candidate
// fix: the request takes the workspace runtime lock the launch holds across
// recording, reserving, and sending, and reads the row under it.
func (s *Handler) submitInitialMessageT3Locked(ctx context.Context, req InitialMessageRequest) (InitialMessageResult, error) {
	proposed := initialMessageAttempt{TargetKey: req.TargetKey, Message: req.Message}
	unlock := s.workspaceRuntimeLocks.Lock(req.WorkspaceID)
	defer unlock()
	if existing, ok := s.initialMessageAttempt(req.WorkspaceID, req.RuntimeSessionKey); ok {
		return existingInitialMessageAttemptResult(existing, proposed)
	}
	t3Row, err := s.storedT3CodeSession(ctx, req.WorkspaceID, req.RuntimeSessionKey)
	if err != nil {
		return InitialMessageResult{}, httpapi.Internal("read T3 Code session failed")
	}
	if t3Row == nil {
		return InitialMessageResult{}, httpapi.Conflict(httpapi.CodeConflict, "agent runtime session is not live", nil)
	}
	attempt, reserved := s.reserveInitialMessageAttempt(req.WorkspaceID, req.RuntimeSessionKey, proposed)
	if !reserved {
		return existingInitialMessageAttemptResult(attempt, proposed)
	}
	err = s.deliverToT3CodeThread(ctx, t3Row.T3CodeThreadID, localruntime.ACPCommand{Type: "prompt", Text: req.Message})
	if err != nil {
		return s.handleInitialMessageSubmitError(req.WorkspaceID, req.RuntimeSessionKey, proposed, err)
	}
	delivered := s.finishInitialMessageAttempt(req.WorkspaceID, req.RuntimeSessionKey, initialMessageDelivered)
	return initialMessageAttemptResult(delivered), nil
}

// launchReservingFirst is launchT3CodeThread at the pinned revision with the
// other candidate fix: the opening prompt is reserved before the session row
// makes the session visible, and released if the row cannot be written. The
// session is still recorded before T3 Code gets the launch. Steps that do
// not touch the prompt, the row, or the lock are left out.
func (s *Handler) launchReservingFirst(ctx context.Context, summary *db.WorkspaceSummary, session localruntime.SessionInfo, initialMessage string, prepared *t3code.PreparedLaunch) (localruntime.SessionInfo, error) {
	if err := s.runtime.BeginLaunch(summary.ID); err != nil {
		return localruntime.SessionInfo{}, httpapi.Conflict(httpapi.CodeConflict, "workspace is being stopped", nil)
	}
	defer s.runtime.EndLaunch(summary.ID)
	unlock := s.workspaceRuntimeLocks.Lock(summary.ID)
	defer unlock()
	attempt := initialMessageAttempt{TargetKey: session.TargetKey, Message: initialMessage}
	if session.InitialMessageProvided {
		s.reserveInitialMessageAttempt(summary.ID, session.Key, attempt)
	}
	if err := s.recordRuntimeSession(ctx, summary.ID, session, "session"); err != nil {
		if session.InitialMessageProvided {
			s.releaseInitialMessageAttempt(summary.ID, session.Key, attempt)
		}
		return localruntime.SessionInfo{}, err
	}
	err := s.t3Code.SendLaunch(ctx, prepared)
	if err == nil {
		return session, nil
	}
	return session, nil
}

// removeT3Binary is the t3 executable going away, as during a T3 Code update.
func removeT3Binary() {
	removeBinary()
}

// deliverAtPinned is deliverToT3CodeThread at the pinned revision, from
// `t3 thread show` to `t3 thread send`, followed by how its caller
// classifies the error. Every failure of `t3 thread show`, including a
// missing executable, is a t3PromptNotSentError. sendToT3CodeThread returns
// errT3CLINotFound itself, which is not one, so handleInitialMessageSubmitError
// marks the opening prompt uncertain and submitT3CodeAgentMessage answers 500.
func (s *Handler) deliverAtPinned(ctx context.Context, thread, text string) {
	_, err := checkT3CodeThreadSettled(ctx, s.t3CLI(), thread)
	if err != nil {
		reportNotSent()
		return
	}
	err = sendToT3CodeThread(ctx, s.t3CLI(), thread, text)
	if err == nil {
		reportDelivered()
		return
	}
	reportUncertain()
}

// deliverWrappingMissingCLI is deliverAtPinned with the fix: a send whose
// executable was missing never started, so it is a t3PromptNotSentError.
func (s *Handler) deliverWrappingMissingCLI(ctx context.Context, thread, text string) {
	_, err := checkT3CodeThreadSettled(ctx, s.t3CLI(), thread)
	if err != nil {
		reportNotSent()
		return
	}
	err = sendToT3CodeThread(ctx, s.t3CLI(), thread, text)
	if err == nil {
		reportDelivered()
		return
	}
	if errors.Is(err, errT3CLINotFound) {
		reportNotSent()
		return
	}
	reportUncertain()
}
