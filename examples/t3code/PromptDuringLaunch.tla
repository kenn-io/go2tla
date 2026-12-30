---- MODULE PromptDuringLaunch ----
\* A T3 Code launch, a prompt to its session, and T3 Code's own server. Forge
\* records the session, then sends the launch. T3 Code commits the thread at
\* some point after it arrives; when the reply is lost, Forge keeps the session
\* without knowing whether T3 Code committed yet. The property: a thread T3
\* Code runs is tracked by a Forge session row, unless the user settled it.
VARIABLES owner, row, sent, committed, settled, sawRow, sawCommitted, sawSettled
vars == <<owner, row, sent, committed, settled, sawRow, sawCommitted, sawSettled>>
Init == /\ owner = "" /\ row = FALSE /\ sent = FALSE
        /\ committed = FALSE /\ settled = FALSE
        /\ sawRow = FALSE /\ sawCommitted = FALSE /\ sawSettled = FALSE

Keep(vs) == UNCHANGED vs

\* workspaceRuntimeLocks.Lock and its unlock.
Acquire(self) == /\ owner = "" /\ owner' = self
                 /\ Keep(<<row, sent, committed, settled, sawRow, sawCommitted, sawSettled>>)
Release(self) == /\ owner = self /\ owner' = ""
                 /\ Keep(<<row, sent, committed, settled, sawRow, sawCommitted, sawSettled>>)
\* recordRuntimeSession writes the session row.
Record(self) == /\ row' = TRUE
                /\ Keep(<<owner, sent, committed, settled, sawRow, sawCommitted, sawSettled>>)
\* SendLaunch hands the launch to T3 Code.
Send(self) == /\ sent' = TRUE
              /\ Keep(<<owner, row, committed, settled, sawRow, sawCommitted, sawSettled>>)
\* T3 Code commits the thread any time after the launch arrives.
Commit(self) == /\ sent /\ ~committed /\ committed' = TRUE
                /\ Keep(<<owner, row, sent, settled, sawRow, sawCommitted, sawSettled>>)
\* The user settles the thread in T3 Code.
Settle(self) == /\ committed /\ settled' = TRUE
                /\ Keep(<<owner, row, sent, committed, sawRow, sawCommitted, sawSettled>>)
\* storedT3CodeSession reloads the row.
ReadRow(self) == /\ sawRow' = row
                 /\ Keep(<<owner, row, sent, committed, settled, sawCommitted, sawSettled>>)
\* `t3 thread show` before delivery. A prompt reaches a session only once its
\* row is listed, so the request starts after Record.
Show(self) == /\ row
              /\ sawCommitted' = committed /\ sawSettled' = settled
              /\ Keep(<<owner, row, sent, committed, settled, sawRow>>)
\* endT3CodeSession forgets the row.
DeleteRow(self) == /\ row' = FALSE
                   /\ Keep(<<owner, sent, committed, settled, sawRow, sawCommitted, sawSettled>>)

NoUntrackedThread == (committed /\ ~settled) => row
====
