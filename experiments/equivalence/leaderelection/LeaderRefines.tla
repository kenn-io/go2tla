---- MODULE LeaderRefines ----
\* The refinement mapping from the generated model (GoFlow, which reads
\* examples/leaderelection) to LeaderHand. LeaderSites is written by run.sh:
\* it names the generated pc of each mutex call by its Go position.
EXTENDS GoFlow, LeaderSites, TLC

\* The candidate object a caller made, found by its id field. Before the
\* caller's first step it has made none, and believes nothing yet.
Objects(c) == {o \in GoObjects("candidate") : goHeap[o]["id"] = c}
Belief(c, field, none) ==
  IF Objects(c) = {} THEN none ELSE goHeap[CHOOSE o \in Objects(c) : TRUE][field]

Local(c, name) == goLocals[c][name]

MapTerm == goHeap[goRoot]["term"]
MapLeader == goHeap[goRoot]["leader"]
MapLock == goHeap[goRoot]["mu"]

MapPc == [c \in GoActors |->
  CASE goPC[c] \in {1, SiteReadLock} -> "read"
    [] goPC[c] = SiteReadUnlock -> "readUnlock"
    [] goPC[c] = SiteClaimLock -> "claim"
    [] goPC[c] = SiteClaimUnlock -> IF Local(c, "5.result") THEN "won" ELSE "lost"
    [] goPC[c] = 0 -> "done"]

\* Inside read, before its deferred unlock, the values are read's results.
\* After it, they are campaign's locals term and leader.
MapSeen == [c \in GoActors |->
  CASE goPC[c] = SiteReadUnlock ->
         [term |-> Local(c, "4.result"), leader |-> Local(c, "4.result#2")]
    [] goPC[c] \in {SiteClaimLock, SiteClaimUnlock} ->
         [term |-> Local(c, "3.term"), leader |-> Local(c, "3.leader")]
    [] OTHER -> [term |-> 0, leader |-> ""]]

MapLeading == [c \in GoActors |-> Belief(c, "leading", FALSE)]
MapMyTerm == [c \in GoActors |-> Belief(c, "term", 0)]

Hand == INSTANCE LeaderHand WITH
  term <- MapTerm, leader <- MapLeader, lock <- MapLock, pc <- MapPc,
  seen <- MapSeen, leading <- MapLeading, myTerm <- MapMyTerm

HandSpec == Hand!Spec

\* Each generated state as the hand spec's variables, and whether it is
\* the state Setup ends in, before GoStarts runs every caller to its first
\* mutex call. That step changes nothing the hand spec has, so run.sh
\* expects one generated state for each hand state, and that one more.
SetUpOnly == \A c \in GoActors : goPC[c] = 1
MappedPrinted == PrintT(<<Hand!vars, SetUpOnly>>)
====
