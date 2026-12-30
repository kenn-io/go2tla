---- MODULE Teardown ----
VARIABLES stopping, inflight, running, removed
vars == <<stopping, inflight, running, removed>>
Init == stopping = FALSE /\ inflight = FALSE /\ running = FALSE /\ removed = FALSE

Claim(self) == inflight' = ~stopping /\ UNCHANGED <<stopping, running, removed>>
Release(self) == inflight' = FALSE /\ UNCHANGED <<stopping, running, removed>>
Start(self) == running' = (running \/ ~removed) /\ UNCHANGED <<stopping, inflight, removed>>
StopLaunches(self) == stopping' = TRUE /\ UNCHANGED <<inflight, running, removed>>
Resume(self) == stopping' = FALSE /\ UNCHANGED <<inflight, running, removed>>
\* Stopping waits for claimed launches to finish.
StopAll(self) == ~inflight /\ running' = FALSE /\ UNCHANGED <<stopping, inflight, removed>>
Remove(self) == removed' = TRUE /\ UNCHANGED <<stopping, inflight, running>>

NothingRunsAfterRemoval == ~(removed /\ running)
====
