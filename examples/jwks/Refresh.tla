---- MODULE Refresh ----
EXTENDS Naturals, GoSync

VARIABLES reserved, finished, requests, held
vars == <<reserved, finished, requests, held>>
Init == reserved = FALSE /\ finished = FALSE /\ requests = 0 /\ held = FALSE

Reserve(self) == reserved' = TRUE /\ UNCHANGED <<finished, requests, held>>
Request(self) ==
    /\ requests' = requests + 1
    /\ held' = (held \/ GoSyncState("w.mu") = self)
    /\ UNCHANGED <<reserved, finished>>
Publish(self) == finished' = TRUE /\ UNCHANGED <<reserved, requests, held>>
Join(self) == finished /\ UNCHANGED vars

SingleRefresh == requests <= 1
UnlockedRequest == ~held
====
