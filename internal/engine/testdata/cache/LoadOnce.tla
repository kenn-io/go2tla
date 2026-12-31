---- MODULE LoadOnce ----
\* Contract for cache.get in cache.go. Callers that arrive together must not
\* both load the value. The test declares c.mu a sync.Mutex in Model.Sync, so
\* the lock is not modeled here.
EXTENDS Naturals

VARIABLES loaded, loads
vars == <<loaded, loads>>
Init == loaded = FALSE /\ loads = 0

Load(self) == loads' = loads + 1 /\ UNCHANGED loaded
\* c.loaded = true
MarkLoaded(self) == loaded' = TRUE /\ UNCHANGED loads

AtMostOneLoad == loads <= 1
====
