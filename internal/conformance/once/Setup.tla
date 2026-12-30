---- MODULE Setup ----
\* Contract for service.use in service.go. It counts how often the setup
\* ran, up to a limit so a search of the model ends.
EXTENDS Naturals

VARIABLES inits
vars == <<inits>>
Init == inits = 0

Setup(self) == inits' = IF inits < 3 THEN inits + 1 ELSE inits

Counted == inits \in 0..3
====
