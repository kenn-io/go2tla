---- MODULE SessionLock ----
\* Two embed requests call EnsureSession while a valid T3 session is cached.
\* The property: no request waits on the client lock while the lock holder is
\* in a network call to T3 Code.
VARIABLES owner, waiting, net
vars == <<owner, waiting, net>>
Callers == {"First", "Second"}
Init == /\ owner = ""
        /\ waiting = [a \in Callers |-> FALSE]
        /\ net = [a \in Callers |-> FALSE]

\* c.mu.Lock: the caller starts waiting, then takes the lock when it is free.
Request(self) == /\ waiting' = [waiting EXCEPT ![self] = TRUE]
                 /\ UNCHANGED <<owner, net>>
Acquire(self) == /\ owner = "" /\ owner' = self
                 /\ waiting' = [waiting EXCEPT ![self] = FALSE]
                 /\ UNCHANGED net
Release(self) == /\ owner = self /\ owner' = ""
                 /\ UNCHANGED <<waiting, net>>
\* An HTTP request or subprocess that talks to T3 Code.
NetStart(self) == /\ net' = [net EXCEPT ![self] = TRUE]
                  /\ UNCHANGED <<owner, waiting>>
NetEnd(self) == /\ net' = [net EXCEPT ![self] = FALSE]
                /\ UNCHANGED <<owner, waiting>>

NoWaitBehindNetwork == ~(\E a, b \in Callers : a /= b /\ net[a] /\ waiting[b])
====
