---- MODULE Tally ----
\* Contract for tally.count in tally.go. It counts the additions, up to a
\* limit so a search of the model ends.
EXTENDS Naturals

VARIABLES n
vars == <<n>>
Init == n = 0

First(self) == n' = IF n < 6 THEN n + 1 ELSE n
Second(self) == n' = IF n < 6 THEN n + 1 ELSE n

Counted == n \in 0..6
====
