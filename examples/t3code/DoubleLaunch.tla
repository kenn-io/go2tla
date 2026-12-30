---- MODULE DoubleLaunch ----
EXTENDS Naturals
\* Two launch requests for the same workspace and target, such as a
\* double-click. The property: at most one T3 thread results.
VARIABLES threads, rows
vars == <<threads, rows>>
Init == threads = 0 /\ rows = 0
Accept(self) == threads' = threads + 1 /\ UNCHANGED rows
Record(self) == rows' = rows + 1 /\ UNCHANGED threads
AtMostOneThread == threads <= 1
====
