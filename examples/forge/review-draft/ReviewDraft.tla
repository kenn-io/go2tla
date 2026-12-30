---- MODULE ReviewDraft ----
VARIABLES open, hasDraft

Init == /\ open = FALSE /\ hasDraft = FALSE

OpenForm == /\ ~open /\ open' = TRUE /\ hasDraft' = FALSE
TypeDraft == /\ open /\ UNCHANGED open /\ hasDraft' = TRUE

\* A background refresh of the same pull request preserves the editor.
Refresh == UNCHANGED <<open, hasDraft>>

Next == OpenForm \/ TypeDraft \/ Refresh
====
