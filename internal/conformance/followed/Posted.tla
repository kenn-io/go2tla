---- MODULE Posted ----
\* Contract for ledger.post in ledger.go. It counts the entries, up to a
\* limit so a search of the model ends.
EXTENDS Naturals

VARIABLES entries
vars == <<entries>>
Init == entries = 0

Add(self) == entries' = IF entries < 8 THEN entries + 1 ELSE entries

Counted == entries \in 0..8
====
