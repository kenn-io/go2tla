---- MODULE Billing ----
EXTENDS Naturals
VARIABLES seen, charges
Init == seen = {} /\ charges = 0
Deliver(k) == /\ seen' = seen \cup {k}
              /\ charges' = IF k \in seen THEN charges ELSE charges + 1
====
