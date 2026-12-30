---- MODULE Nothing ----
\* The fixture binds no action. The contract only gives the model a state.
VARIABLES idle
vars == <<idle>>
Init == idle = TRUE
Idle == idle
====
