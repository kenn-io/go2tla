---- MODULE BankHand ----
\* examples/transactions/bank.go, written by hand. Each transfer locks the
\* lower row id, then the higher, moves n while it holds both, then unlocks
\* the second row and the first (the deferred unlocks run in reverse). One
\* step per mutex call, and the plain code after a call runs in its step, as
\* in PlusCal with a label at each lock and unlock.
EXTENDS Integers, Sequences

\* The two transfers of TestTransfersLoseNoUpdate.
Transfers == {"toB", "toA"}
From == [t \in Transfers |-> IF t = "toB" THEN 1 ELSE 2]
To == [t \in Transfers |-> IF t = "toB" THEN 2 ELSE 1]
Amount == [t \in Transfers |-> IF t = "toB" THEN 10 ELSE 30]
Rows == {1, 2}
None == ""

VARIABLES
  balance, \* each row's balance
  owner,   \* who holds each row's lock, or None
  pc       \* where each transfer is

vars == <<balance, owner, pc>>

First(t) == IF From[t] < To[t] THEN From[t] ELSE To[t]
Second(t) == IF From[t] < To[t] THEN To[t] ELSE From[t]

Init ==
  /\ balance = [r \in Rows |-> 100]
  /\ owner = [r \in Rows |-> None]
  /\ pc = [t \in Transfers |-> "lockFirst"]

LockFirst(t) ==
  /\ pc[t] = "lockFirst"
  /\ owner[First(t)] = None
  /\ owner' = [owner EXCEPT ![First(t)] = t]
  /\ pc' = [pc EXCEPT ![t] = "lockSecond"]
  /\ UNCHANGED balance

LockSecondAndMove(t) ==
  /\ pc[t] = "lockSecond"
  /\ owner[Second(t)] = None
  /\ owner' = [owner EXCEPT ![Second(t)] = t]
  /\ balance' = [balance EXCEPT ![From[t]] = @ - Amount[t],
                                ![To[t]] = @ + Amount[t]]
  /\ pc' = [pc EXCEPT ![t] = "unlockSecond"]

UnlockSecond(t) ==
  /\ pc[t] = "unlockSecond"
  /\ owner' = [owner EXCEPT ![Second(t)] = None]
  /\ pc' = [pc EXCEPT ![t] = "unlockFirst"]
  /\ UNCHANGED balance

UnlockFirst(t) ==
  /\ pc[t] = "unlockFirst"
  /\ owner' = [owner EXCEPT ![First(t)] = None]
  /\ pc' = [pc EXCEPT ![t] = "done"]
  /\ UNCHANGED balance

\* Every transfer has returned: the program has ended.
Terminated == (\A t \in Transfers : pc[t] = "done") /\ UNCHANGED vars

Next ==
  \/ \E t \in Transfers :
       LockFirst(t) \/ LockSecondAndMove(t) \/ UnlockSecond(t) \/ UnlockFirst(t)
  \/ Terminated

Spec == Init /\ [][Next]_vars

\* The rule of bank_test.go.
NoLostUpdate ==
  (\A t \in Transfers : pc[t] = "done") => balance[1] = 120 /\ balance[2] = 80

\* The state both specs share, compared by run.sh as printed text, with the
\* transfers in the order given.
Proj(order) == <<balance[1], balance[2], owner[1], owner[2],
  [i \in 1..Len(order) |-> <<order[i], pc[order[i]] = "done">>]>>
====
