---- MODULE PromptMissingCLI ----
\* A prompt to a T3 Code thread and the t3 executable going away. Forge runs
\* `t3 thread show`, then `t3 thread send`; the executable can disappear in
\* between, for example during a T3 Code update. A send whose executable was
\* missing never started, so T3 Code never got the prompt. The property: such
\* a prompt is reported as not sent, which releases the opening prompt's
\* reservation and makes a follow-up retryable, never as one whose delivery
\* is uncertain.
VARIABLES binary, sawBinary, missingAtSend, delivered, reported
vars == <<binary, sawBinary, missingAtSend, delivered, reported>>
Init == /\ binary = TRUE /\ sawBinary = FALSE /\ missingAtSend = FALSE
        /\ delivered = FALSE /\ reported = "none"

Keep(vs) == UNCHANGED vs

\* The t3 executable is removed.
Remove(self) == /\ binary' = FALSE
                /\ Keep(<<sawBinary, missingAtSend, delivered, reported>>)
\* checkT3CodeThreadSettled runs `t3 thread show`; it fails with
\* exec.ErrNotFound when the executable is gone.
Check(self) == /\ sawBinary' = binary
               /\ Keep(<<binary, missingAtSend, delivered, reported>>)
\* sendToT3CodeThread runs `t3 thread send`, which reaches T3 Code only if
\* the executable is there.
SendPrompt(self) == /\ delivered' = binary /\ missingAtSend' = ~binary
                    /\ Keep(<<binary, sawBinary, reported>>)
\* How the caller sees the result: not sent, uncertain, or delivered.
ReportNotSent(self) == /\ reported' = "notSent"
                       /\ Keep(<<binary, sawBinary, missingAtSend, delivered>>)
ReportUncertain(self) == /\ reported' = "uncertain"
                         /\ Keep(<<binary, sawBinary, missingAtSend, delivered>>)
ReportDelivered(self) == /\ reported' = "delivered"
                         /\ Keep(<<binary, sawBinary, missingAtSend, delivered>>)

NotSentReportedAsNotSent == missingAtSend => reported # "uncertain"
====
