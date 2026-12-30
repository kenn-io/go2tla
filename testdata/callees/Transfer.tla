---- MODULE Transfer ----
\* Contract for transfer and transferLoose in defers.go.
VARIABLES fromLock, toLock
vars == <<fromLock, toLock>>
Init == fromLock = "" /\ toLock = ""

LockFrom(self) == fromLock = "" /\ fromLock' = self /\ UNCHANGED toLock
UnlockFrom(self) == fromLock = self /\ fromLock' = "" /\ UNCHANGED toLock
LockTo(self) == toLock = "" /\ toLock' = self /\ UNCHANGED fromLock
UnlockTo(self) == toLock = self /\ toLock' = "" /\ UNCHANGED fromLock

\* Whoever holds the second account still holds the first.
SecondHeldInsideFirst == toLock # "" => fromLock = toLock
====
