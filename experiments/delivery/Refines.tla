---- MODULE Refines ----
EXTENDS Graph, Integers
VARIABLES id, key
Init == id = 1 /\ key = -1
Next == \E e \in Edges : /\ id = e[1] /\ key' = e[2] /\ id' = e[3]
vars == <<id, key>>
Contract == INSTANCE Billing WITH seen <- States[id].seen, charges <- States[id].charges
Follows == Contract!Init /\ [][Contract!Deliver(key')]_vars
====
