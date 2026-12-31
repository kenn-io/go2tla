---- MODULE Fetch ----
\* Contract for resolver.get and resolver.refresh in resolver.go, with the
\* helpers in helpers.go followed.
VARIABLES lock, fetching, owners, inFetch, cached, saw
vars == <<lock, fetching, owners, inFetch, cached, saw>>
Init == /\ lock = "" /\ fetching = FALSE /\ cached = FALSE
        /\ owners = {} /\ inFetch = {} /\ saw = {}

\* st.mu.Lock waits until no caller holds the issuer's lock.
Acquire(self) == lock = "" /\ lock' = self /\ UNCHANGED <<fetching, owners, inFetch, cached, saw>>
Release(self) == lock = self /\ lock' = "" /\ UNCHANGED <<fetching, owners, inFetch, cached, saw>>

\* key, ok := st.keys[kid] in lookup: what this caller found in the cache.
See(self) == /\ saw' = (IF cached THEN saw \cup {self} ELSE saw \ {self})
             /\ UNCHANGED <<lock, fetching, owners, inFetch, cached>>
\* st.fetching = true in reserve: this caller owns the fetch.
Reserve(self) == /\ fetching' = TRUE /\ owners' = owners \cup {self}
                 /\ UNCHANGED <<lock, inFetch, cached, saw>>
\* st.keys = keys in publish.
Store(self) == cached' = TRUE /\ UNCHANGED <<lock, fetching, owners, inFetch, saw>>
\* st.fetching = false in publish.
Finish(self) == fetching' = FALSE /\ UNCHANGED <<lock, owners, inFetch, cached, saw>>

\* fetch takes time: other callers run between its start and its end.
StartFetch(self) == inFetch' = inFetch \cup {self} /\ UNCHANGED <<lock, fetching, owners, cached, saw>>
EndFetch(self) == inFetch' = inFetch \ {self} /\ UNCHANGED <<lock, fetching, owners, cached, saw>>

AtMostOneFetch == \A a, b \in inFetch : a = b
\* Not a rule of the code: it breaks when a caller that reserved the fetch
\* lets the next caller fetch. A test uses it to see that step happen.
StaysReserved == owners = {} \/ fetching
====
