---- MODULE InitialPromptDuringLaunch ----
EXTENDS Naturals
\* A T3 Code launch that carries its opening prompt, a request that submits
\* the opening prompt to the same session, and T3 Code's own server. The
\* launch sends the prompt inside the launch, so T3 Code delivers it when it
\* commits the thread. The request sends it again with `t3 thread send` once
\* `t3 thread show` finds the thread. Forge reserves the opening prompt so it
\* goes out once. The property: the prompt is delivered at most once.
VARIABLES owner, row, reservedBy, sent, committed, deliveries, sawRow, sawCommitted
vars == <<owner, row, reservedBy, sent, committed, deliveries, sawRow, sawCommitted>>
Init == /\ owner = "" /\ row = FALSE /\ reservedBy = "" /\ sent = FALSE
        /\ committed = FALSE /\ deliveries = 0
        /\ sawRow = FALSE /\ sawCommitted = FALSE

Keep(vs) == UNCHANGED vs

\* workspaceRuntimeLocks.Lock and its unlock.
Acquire(self) == /\ owner = "" /\ owner' = self
                 /\ Keep(<<row, reservedBy, sent, committed, deliveries, sawRow, sawCommitted>>)
Release(self) == /\ owner = self /\ owner' = ""
                 /\ Keep(<<row, reservedBy, sent, committed, deliveries, sawRow, sawCommitted>>)
\* recordRuntimeSession writes the session row, which lists the session.
Record(self) == /\ row' = TRUE
                /\ Keep(<<owner, reservedBy, sent, committed, deliveries, sawRow, sawCommitted>>)
\* reserveInitialMessageAttempt takes the session's opening prompt unless
\* another caller already holds it.
Reserve(self) == /\ reservedBy' = IF reservedBy = "" THEN self ELSE reservedBy
                 /\ Keep(<<owner, row, sent, committed, deliveries, sawRow, sawCommitted>>)
\* SendLaunch hands the launch, with its opening prompt, to T3 Code.
Send(self) == /\ sent' = TRUE
              /\ Keep(<<owner, row, reservedBy, committed, deliveries, sawRow, sawCommitted>>)
\* T3 Code commits the thread any time after the launch arrives, and runs the
\* opening prompt the launch carried.
Commit(self) == /\ sent /\ ~committed /\ committed' = TRUE
                /\ deliveries' = deliveries + 1
                /\ Keep(<<owner, row, reservedBy, sent, sawRow, sawCommitted>>)
\* storedT3CodeSession reads the session row.
ReadRow(self) == /\ sawRow' = row
                 /\ Keep(<<owner, row, reservedBy, sent, committed, deliveries, sawCommitted>>)
\* deliverToT3CodeThread: `t3 thread show`, which reports a thread T3 Code
\* has not committed yet as missing, and then `t3 thread send` when it found
\* the thread. A missing thread is a prompt Forge did not send.
Show(self) == /\ sawCommitted' = committed
              /\ Keep(<<owner, row, reservedBy, sent, committed, deliveries, sawRow>>)
SendPrompt(self) == /\ deliveries' = IF sawCommitted THEN deliveries + 1 ELSE deliveries
                    /\ Keep(<<owner, row, reservedBy, sent, committed, sawRow, sawCommitted>>)

AtMostOnePrompt == deliveries <= 1
====
