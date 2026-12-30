---- MODULE Live ----
EXTENDS Refines
FairRun == Spec /\ WF_vars(Next)
AckEventually == <>closed["main_channel_2"]
====
