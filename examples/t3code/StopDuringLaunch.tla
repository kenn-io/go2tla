---- MODULE StopDuringLaunch ----
\* A T3 Code launch and a Stop of its session, which a runtime list shows as
\* soon as the launch records it. The property: no T3 Code agent runs without
\* a session row Forge can find.
VARIABLES owner, row, sawRow, running
vars == <<owner, row, sawRow, running>>
Init == owner = "" /\ row = FALSE /\ sawRow = FALSE /\ running = FALSE

\* workspaceRuntimeLocks.Lock and its unlock.
Acquire(self) == /\ owner = "" /\ owner' = self
                 /\ UNCHANGED <<row, sawRow, running>>
Release(self) == /\ owner = self /\ owner' = ""
                 /\ UNCHANGED <<row, sawRow, running>>
\* recordRuntimeSession writes the session row.
Record(self) == /\ row' = TRUE /\ UNCHANGED <<owner, sawRow, running>>
\* T3 Code accepts the launch and starts the agent.
Accept(self) == /\ running' = TRUE /\ UNCHANGED <<owner, row, sawRow>>
\* storedT3CodeSession reads the row.
ReadRow(self) == /\ sawRow' = row /\ UNCHANGED <<owner, row, running>>
\* stopT3CodeThread ends the agent if T3 Code started it.
ForceStop(self) == /\ running' = FALSE /\ UNCHANGED <<owner, row, sawRow>>
\* Forgetting the session deletes the row.
DeleteRow(self) == /\ row' = FALSE /\ UNCHANGED <<owner, sawRow, running>>

NoUntrackedAgent == ~(running /\ ~row)
====
