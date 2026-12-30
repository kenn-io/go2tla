---- MODULE StaleWrite ----
EXTENDS Naturals
VARIABLES version, saw, lost
vars == <<version, saw, lost>>

Init == version = 0 /\ lost = FALSE /\ saw = [a \in {"First", "Second"} |-> 0]

\* A caller reads the shared version, then writes. A write over a version
\* that moved since the read loses the other caller's update.
Read(self) == saw' = [saw EXCEPT ![self] = version] /\ UNCHANGED <<version, lost>>
Write(self) == version' = version + 1 /\ lost' = (lost \/ version # saw[self]) /\ UNCHANGED saw

NoLostUpdate == ~lost
====
