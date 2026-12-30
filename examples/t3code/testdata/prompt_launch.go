// Package testdata holds the T3 Code server's side of a launch, and the
// prompt-path fixes considered for Forge, as Go functions the checker reads.
// It is never built.
package testdata

// t3Server is T3 Code handling a launch Forge sent: it commits the thread at
// some point after the launch arrives, possibly after Forge stopped waiting
// for the reply, and the user may later settle the thread in T3 Code.
func t3Server() {
	commitThread()
	if userSettles {
		settleThread()
	}
}

// submitT3CodeAgentMessage with the first candidate fix: the prompt takes the
// workspace runtime lock the launch holds across recording and sending, and
// reloads the row under it. The rest is Forge's code at the pinned revision.
func (s *Handler) submitLockedPrompt(ctx context.Context, row *db.WorkspaceRuntimeSession, message string, messageBytes int) (AgentMessageResult, error) {
	unlock := s.workspaceRuntimeLocks.Lock(row.WorkspaceID)
	defer unlock()
	t3Row, err := s.storedT3CodeSession(ctx, row.WorkspaceID, row.SessionKey)
	if err != nil {
		return AgentMessageResult{}, httpapi.Internal(err.Error())
	}
	if t3Row == nil {
		return AgentMessageResult{}, errSessionGone
	}
	command := localruntime.ACPCommand{Type: "prompt", Text: message}
	if err := s.deliverToT3CodeThread(ctx, row.T3CodeThreadID, command); err != nil {
		if errors.Is(err, errT3CodeUnlinked) {
			s.endT3CodeSession(ctx, row.WorkspaceID, row.SessionKey)
		}
		return AgentMessageResult{}, httpapi.Internal(err.Error())
	}
	return AgentMessageResult{}, nil
}
