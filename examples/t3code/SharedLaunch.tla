---- MODULE SharedLaunch ----
EXTENDS Naturals
\* Two identical launch requests for one workspace. Forge joins a launch
\* already in flight (singleflight.Group.DoChan) instead of starting another.
\* The property: requests that overlap a launch in flight share its thread.
VARIABLES inflight, leader, threads, overlapped
vars == <<inflight, leader, threads, overlapped>>
Init == inflight = FALSE /\ leader = "" /\ threads = 0 /\ overlapped = FALSE

\* s.t3Launches.DoChan registers a new launch or joins the one in flight.
Join(self) == /\ overlapped' = (overlapped \/ inflight)
              /\ IF inflight
                    THEN UNCHANGED <<inflight, leader>>
                    ELSE inflight' = TRUE /\ leader' = self
              /\ UNCHANGED threads
\* The launch in flight starts one T3 Code thread. A joined request runs nothing.
Run(self) == /\ threads' = IF leader = self THEN threads + 1 ELSE threads
             /\ UNCHANGED <<inflight, leader, overlapped>>
\* awaitT3Launch returns once the launch the request joined has finished.
Finish(self) == \/ /\ leader = self
                   /\ inflight' = FALSE /\ leader' = ""
                   /\ UNCHANGED <<threads, overlapped>>
                \/ /\ leader /= self /\ ~inflight
                   /\ UNCHANGED vars

OverlappingRequestsShareAThread == overlapped => threads <= 1
====
