---- MODULE StopMissingThread ----
\* A T3 Code launch, a Stop of its session, and T3 Code's own server. Forge
\* records the session, then sends the launch. T3 Code commits the thread at
\* some point after it arrives; when the reply is lost, Forge keeps the session
\* and returns without knowing whether T3 Code committed yet. The Stop route
\* holds the workspace runtime lock the launch holds. The property: a thread
\* T3 Code runs has a session row and is not unlinked as stopped.
VARIABLES owner, row, sent, committed, settled, stopped, unlinked, sawCommitted, sawSettled
vars == <<owner, row, sent, committed, settled, stopped, unlinked, sawCommitted, sawSettled>>
Init == /\ owner = "" /\ row = FALSE /\ sent = FALSE
        /\ committed = FALSE /\ settled = FALSE /\ stopped = FALSE /\ unlinked = FALSE
        /\ sawCommitted = FALSE /\ sawSettled = FALSE

\* workspaceRuntimeLocks.Lock and its unlock.
Acquire(self) == /\ owner = "" /\ owner' = self
                 /\ UNCHANGED <<row, sent, committed, settled, stopped, unlinked, sawCommitted, sawSettled>>
Release(self) == /\ owner = self /\ owner' = ""
                 /\ UNCHANGED <<row, sent, committed, settled, stopped, unlinked, sawCommitted, sawSettled>>
\* The Stop route takes the same lock for a session it found listed, so only
\* once the launch recorded it.
StopAcquire(self) == /\ row /\ owner = "" /\ owner' = self
                     /\ UNCHANGED <<row, sent, committed, settled, stopped, unlinked, sawCommitted, sawSettled>>
\* recordRuntimeSession writes the session row.
Record(self) == /\ row' = TRUE
                /\ UNCHANGED <<owner, sent, committed, settled, stopped, unlinked, sawCommitted, sawSettled>>
\* SendLaunch hands the launch to T3 Code.
Send(self) == /\ sent' = TRUE
              /\ UNCHANGED <<owner, row, committed, settled, stopped, unlinked, sawCommitted, sawSettled>>
\* T3 Code commits the thread any time after the launch arrives.
Commit(self) == /\ sent /\ ~committed /\ committed' = TRUE
                /\ UNCHANGED <<owner, row, sent, settled, stopped, unlinked, sawCommitted, sawSettled>>
\* The user settles the thread in T3 Code.
Settle(self) == /\ committed /\ settled' = TRUE
                /\ UNCHANGED <<owner, row, sent, committed, stopped, unlinked, sawCommitted, sawSettled>>
\* stopRunningT3CodeThread reads the thread with `t3 thread show`.
ReadThread(self) == /\ sawCommitted' = committed /\ sawSettled' = settled
                    /\ UNCHANGED <<owner, row, sent, committed, settled, stopped, unlinked>>
\* stopRunningT3CodeThread stops a running thread, and stops nothing for one
\* it found missing or settled.
StopRunning(self) == /\ stopped' = (stopped \/ (sawCommitted /\ ~sawSettled))
                     /\ UNCHANGED <<owner, row, sent, committed, settled, unlinked, sawCommitted, sawSettled>>
\* unlinkT3CodeThread marks the thread stopped for Forge, so its hooks are
\* never adopted.
Unlink(self) == /\ unlinked' = TRUE
                /\ UNCHANGED <<owner, row, sent, committed, settled, stopped, sawCommitted, sawSettled>>
\* The session ends: stopWorkspaceT3CodeThreads calls endT3CodeSession.
EndSession(self) == /\ row' = FALSE
                    /\ UNCHANGED <<owner, sent, committed, settled, stopped, unlinked, sawCommitted, sawSettled>>

Running == committed /\ ~stopped /\ ~settled
NoUntrackedThread == Running => (row /\ ~unlinked)
====
