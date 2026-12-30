---- MODULE Count ----
\* Contract for the functions in machine.go. It counts up and down within
\* limits, so a search of the model ends.
EXTENDS Integers

VARIABLES n
vars == <<n>>
Init == n = 0

Up(self) == n' = IF n < 4 THEN n + 1 ELSE n
Down(self) == n' = IF n > -4 THEN n - 1 ELSE n

Counted == n \in -4..4
====
