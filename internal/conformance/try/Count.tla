---- MODULE Count ----
\* Contract for gate.put and gate.claim in gate.go. It counts the additions.
EXTENDS Naturals

VARIABLES n
vars == <<n>>
Init == n = 0

Inc(self) == n' = IF n < 4 THEN n + 1 ELSE n

Counted == n \in 0..4
====
