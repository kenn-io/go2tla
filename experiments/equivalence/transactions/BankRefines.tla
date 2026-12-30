---- MODULE BankRefines ----
\* The refinement mapping from the generated model (GoFlow, which reads
\* examples/transactions) to BankHand. BankSites is written by run.sh: it
\* names the generated pc of each mutex call by its Go position.
EXTENDS GoFlow, BankSites, TLC

\* The row object the bank's map holds under id r.
Row(r) == goHeap[goHeap[goRoot]["rows"]][r]

MapBalance == [r \in {1, 2} |-> goHeap[Row(r)]["balance"]]
MapOwner == [r \in {1, 2} |-> goHeap[Row(r)]["mu"]]

MapPc == [t \in {"toB", "toA"} |->
  CASE goPC[t] \in {1, SiteLockFirst} -> "lockFirst"
    [] goPC[t] = SiteLockSecond -> "lockSecond"
    [] goPC[t] = SiteUnlockSecond -> "unlockSecond"
    [] goPC[t] = SiteUnlockFirst -> "unlockFirst"
    [] goPC[t] = 0 -> "done"]

Hand == INSTANCE BankHand WITH
  balance <- MapBalance, owner <- MapOwner, pc <- MapPc

HandSpec == Hand!Spec

\* Each generated state as the hand spec's variables, and whether it is
\* the state Setup ends in, before GoStarts runs every caller to its first
\* mutex call. That step changes nothing the hand spec has, so run.sh
\* expects one generated state for each hand state, and that one more.
SetUpOnly == \A t \in GoActors : goPC[t] = 1
MappedPrinted == PrintT(<<Hand!vars, SetUpOnly>>)
====
