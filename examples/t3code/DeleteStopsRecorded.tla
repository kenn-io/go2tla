---- MODULE DeleteStopsRecorded ----
\* One workspace. The launcher has already passed the ready check and is
\* inside launchT3CodeWorkspaceSession. The deleter runs runWorkspaceDeletion.
VARIABLES stopping, inflight, running, recorded, removed
vars == <<stopping, inflight, running, recorded, removed>>
Init == /\ stopping = FALSE /\ inflight = FALSE /\ running = FALSE
        /\ recorded = FALSE /\ removed = FALSE

\* s.t3Code.LaunchThread: T3 starts an agent thread in the existing worktree.
\* Assume T3 refuses a worktree that is already gone.
Accept(self) == /\ running' = (running \/ ~removed)
                /\ UNCHANGED <<stopping, inflight, recorded, removed>>
\* s.recordRuntimeSession: Forge stores the runtime row.
Record(self) == /\ recorded' = TRUE
                /\ UNCHANGED <<stopping, inflight, running, removed>>
\* Runtime-manager launch admission, used only by the admission variant.
Claim(self) == /\ inflight' = ~stopping
               /\ UNCHANGED <<stopping, running, recorded, removed>>
Release(self) == /\ inflight' = FALSE
                 /\ UNCHANGED <<stopping, running, recorded, removed>>

BeginStopping(self) == /\ stopping' = TRUE
                       /\ UNCHANGED <<inflight, running, recorded, removed>>
EndStopping(self) == /\ stopping' = FALSE
                     /\ UNCHANGED <<inflight, running, recorded, removed>>
\* The beforeDestructive callback in s.workspaces.Delete. StopWorkspace waits
\* for claimed launches, then stops runtime-manager and dormant ACP sessions.
\* Proposed fix: also stop every recorded T3 thread.
StopRuntimes(self) == /\ ~inflight /\ running' = (running /\ ~recorded)
                      /\ UNCHANGED <<stopping, inflight, recorded, removed>>
\* cleanupWorkspaceArtifactsForDelete removes the checkout.
RemoveWorktree(self) == /\ removed' = TRUE
                        /\ UNCHANGED <<stopping, inflight, running, recorded>>

NoAgentInRemovedWorktree == ~(removed /\ running)
====
