---- MODULE Ack ----
VARIABLES committed, acknowledged
Init == ~committed /\ ~acknowledged
Commit == ~committed /\ committed' /\ UNCHANGED acknowledged
Acknowledge == committed /\ ~acknowledged /\ acknowledged' /\ UNCHANGED committed
Spec == Init /\ [][Commit \/ Acknowledge]_<<committed, acknowledged>>
====
