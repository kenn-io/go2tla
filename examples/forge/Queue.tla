---- MODULE Queue ----
VARIABLES owner, superseded, accepted, stale
vars == <<owner, superseded, accepted, stale>>
Init == owner = "" /\ superseded = FALSE /\ accepted = FALSE /\ stale = FALSE

Acquire(self) == /\ owner = "" /\ owner' = self
                 /\ UNCHANGED <<superseded, accepted, stale>>
Release(self) == /\ owner = self /\ owner' = ""
                 /\ UNCHANGED <<superseded, accepted, stale>>
Submit(self) == /\ stale' = (stale \/ (self = "Deferred" /\ accepted))
                /\ UNCHANGED <<owner, superseded, accepted>>
Accept(self) == /\ accepted' = (accepted \/ self = "Immediate")
                /\ UNCHANGED <<owner, superseded, stale>>
Supersede(self) == /\ superseded' = TRUE
                   /\ UNCHANGED <<owner, accepted, stale>>
NoStaleSubmission == ~stale
====
