---- MODULE LeaderHand ----
\* examples/leaderelection/election.go, written by hand. Each candidate runs
\* campaign once: read() locks, copies term and leader, unlocks; if nobody
\* leads, claim() locks, takes the next term only if the term has not moved,
\* unlocks; a winner then records that it leads. One step per mutex call, and
\* the plain code after a call runs in its step, as in PlusCal with a label
\* at each lock and unlock.
EXTENDS Naturals, Sequences

\* The three candidates of TestNoSplitBrain.
Candidates == {"a", "b", "c"}
None == ""

VARIABLES
  term, leader,   \* the election record
  lock,           \* who holds e.mu, or None
  pc,             \* where each candidate is
  seen,           \* what each candidate read, while it still needs it
  leading, myTerm \* what each candidate believes

vars == <<term, leader, lock, pc, seen, leading, myTerm>>

NoRead == [term |-> 0, leader |-> None]

Init ==
  /\ term = 0
  /\ leader = None
  /\ lock = None
  /\ pc = [c \in Candidates |-> "read"]
  /\ seen = [c \in Candidates |-> NoRead]
  /\ leading = [c \in Candidates |-> FALSE]
  /\ myTerm = [c \in Candidates |-> 0]

ReadLock(c) ==
  /\ pc[c] = "read"
  /\ lock = None
  /\ lock' = c
  /\ seen' = [seen EXCEPT ![c] = [term |-> term, leader |-> leader]]
  /\ pc' = [pc EXCEPT ![c] = "readUnlock"]
  /\ UNCHANGED <<term, leader, leading, myTerm>>

\* A candidate that saw a leader follows it and stops.
ReadUnlock(c) ==
  /\ pc[c] = "readUnlock"
  /\ lock' = None
  /\ IF seen[c].leader # None
       THEN /\ pc' = [pc EXCEPT ![c] = "done"]
            /\ seen' = [seen EXCEPT ![c] = NoRead]
       ELSE /\ pc' = [pc EXCEPT ![c] = "claim"]
            /\ UNCHANGED seen
  /\ UNCHANGED <<term, leader, leading, myTerm>>

ClaimLock(c) ==
  /\ pc[c] = "claim"
  /\ lock = None
  /\ lock' = c
  /\ IF term = seen[c].term
       THEN /\ term' = term + 1
            /\ leader' = c
            /\ pc' = [pc EXCEPT ![c] = "won"]
       ELSE /\ UNCHANGED <<term, leader>>
            /\ pc' = [pc EXCEPT ![c] = "lost"]
  /\ UNCHANGED <<seen, leading, myTerm>>

ClaimUnlock(c) ==
  /\ pc[c] \in {"won", "lost"}
  /\ lock' = None
  /\ IF pc[c] = "won"
       THEN /\ leading' = [leading EXCEPT ![c] = TRUE]
            /\ myTerm' = [myTerm EXCEPT ![c] = seen[c].term + 1]
       ELSE UNCHANGED <<leading, myTerm>>
  /\ pc' = [pc EXCEPT ![c] = "done"]
  /\ seen' = [seen EXCEPT ![c] = NoRead]
  /\ UNCHANGED <<term, leader>>

\* Every candidate has returned: the program has ended.
Terminated == (\A c \in Candidates : pc[c] = "done") /\ UNCHANGED vars

Next ==
  \/ \E c \in Candidates :
       ReadLock(c) \/ ReadUnlock(c) \/ ClaimLock(c) \/ ClaimUnlock(c)
  \/ Terminated

Spec == Init /\ [][Next]_vars

\* The rules of election_test.go.
NoSplitBrain ==
  \A a, b \in Candidates :
    (a # b /\ leading[a] /\ leading[b]) => myTerm[a] # myTerm[b]

SomeoneLeads ==
  (\A c \in Candidates : pc[c] = "done") => \E c \in Candidates : leading[c]

\* The state both specs share, compared by run.sh as printed text. The
\* checker prints a set or a function in the order it built it, which can
\* differ between two specs, so the candidates come in the order given.
Proj(order) == <<term, leader, lock,
  [i \in 1..Len(order) |->
     LET c == order[i] IN <<c, pc[c] = "done", leading[c], myTerm[c]>>]>>
====
