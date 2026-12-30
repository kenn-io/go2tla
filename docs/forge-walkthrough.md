# Follow a merge through Forge

## The concurrency question

Forge supports a **"merge after CI"** background worker for pull requests. Suppose one pull request is open with a merge queue enabled:

1. A deferred worker (`Deferred`) is polling CI and becomes eligible to enqueue the PR.
2. Meanwhile, a maintainer clicks an immediate merge/enqueue (`Immediate`) on the same PR.
3. Enqueueing leaves the PR **open** (the merge queue owns landing it later), so the deferred worker's head SHA and open-PR checks can still pass even after `Immediate` has already enqueued the PR.

**Required rule:** once `Immediate`'s enqueue is accepted by the provider, the superseded `Deferred` worker must **never** submit another enqueue for that PR.

From the `go2tla` checkout, set `FORGE_DIR` to a local Forge checkout. The excerpts, line numbers, and state counts below use [Forge revision `d3671044b`](https://github.com/kenn-io/forge/commit/d3671044b57a6669acfa9f6d8f0476326260828a).

```sh
FORGE_DIR=/absolute/path/to/forge \
  mise x 'github:mattzcarey/everystate@0.4.6' -- go test -count=1 -v ./examples/forge
```

## What the developer writes vs. what `go2tla` infers

`go2tla` does no repository-wide discovery, points-to analysis, or goroutine-lifetime inference. Responsibility splits cleanly:

| Stage | What the developer writes | What `go2tla` infers |
|---|---|---|
| Entry point | `File` + `Function` name (or a single `//tla:process` comment in `File`). | Parses the Go AST, locates the function, and validates it against [`process.Validate`](../internal/process/process.go). |
| Control flow | Nothing—taken directly from Go source. | Builds a live CFG via `golang.org/x/tools/go/cfg`, assigns program counters (`goPC`), follows `if`, `switch`, loops and `return`, and maps each edge back to `file:line:col`. |
| Cleanup (`defer`) | Binds the deferred callee in `Calls` (e.g., `"release": {"Release"}`). | Detects `defer release()`, emits a registration step (`goDeferred'[self] = TRUE`), and executes `IF goDeferred[self] THEN Release(self) ELSE UNCHANGED vars` on **every** `return`. |
| Side-effecting calls | `Calls`: maps formatted Go callee spellings to 1+ TLA+ action names. | Inserts one atomic step per listed action in order (creating intermediate PCs where other actors can interleave) and errors if any bound callee is missing, nested, or short-circuited. |
| Branch guards | `Conditions`: maps Go expressions (or `init; cond` `if`-headers) to TLA+ predicates. | Composes Go `!`, `&&`, `||`, parentheses, and `true`/`false`; negates guards on `else` edges; makes unmapped branches nondeterministic (exploring both paths). |
| Inline admission callback | [`ErrorGuard`](../guard.go): locates the callback call site, maps its branch predicates, and lists `Refused` error expressions. | Reads the callback's ordered `if cond { return err }` clauses and final `return` directly from Go AST and synthesizes a nested TLA+ `IF ... THEN ... ELSE ...` expression. |
| Concurrency & property | Bounded `Actors` list, independent contract `.tla` (`Init`, `vars`, actions, invariant/property), and sibling `.cfg`. | Generates `GoFlow.tla` instantiating every step for every actor, runs Everystate, and rewrites `ActorNStepM` traces into actor names and Go source positions in [`*modelcheck.Violation`](../verify.go). |

---

## Step 1: The Go source in Forge (no source annotations needed)

Both `Immediate` and `Deferred` enter the same method in Forge: [`mergePRWithBodyAdmitted`](https://github.com/kenn-io/forge/blob/d3671044b57a6669acfa9f6d8f0476326260828a/internal/server/pullapi/routes.go#L1771-L2013) (`internal/server/pullapi/routes.go`). Only the deferred worker passes a non-nil `admit` callback, constructed in [`completeDeferredMerge`](https://github.com/kenn-io/forge/blob/d3671044b57a6669acfa9f6d8f0476326260828a/internal/server/pullapi/deferred_merge.go#L888-L914).

The two callers take the following path through the handler.

```go
// internal/server/pullapi/routes.go (excerpt)
func (s *Handler) mergePRWithBodyAdmitted(..., admit func(toQueue bool) error) (mergePRBody, error) {
	// ... capability & mutator lookups (lines 1781-1798) ...
	release := s.mergeLocks.Lock(deferredMergeKey(repo.Repo, number)) // line 1799
	defer release()                                                    // line 1800

	// ... PR load, preflight, queueMutator selection (lines 1802-1829) ...

	if admit != nil {                                                  // line 1830
		if err := admit(queueMutator != nil); err != nil {             // line 1831
			return mergePRBody{}, err                                  // line 1832
		}
	}

	// ...
	enqueue := func(queueMutator platform.MergeQueueMutator) (platform.MergeResult, error) {
		return queueMutator.EnqueueMergeRequest(...)
	}
	switch {                                                           // line 1844
	case queueMutator != nil:                                          // line 1845
		result, err = enqueue(queueMutator)                            // line 1846
	// ... other merge paths ...
	}
	// ... error handling & result.Merged branch ...

	if result.Queued {                                                 // line 1980
		s.supersedeDeferredMerge(deferredMergeKey(repo.Repo, number))  // line 1983
		// ... workspace cleanup & syncer record ...
	}

	return mergePRBody{...}, nil                                       // line 2005
}
```

And the inline callback passed by the deferred worker in `deferred_merge.go`:

```go
// internal/server/pullapi/deferred_merge.go (lines 903-914)
result, err := s.mergePRWithBodyAdmitted(
	ctx, string(repoProviderKind(repo)), repoProviderHost(repo), repo.Owner, repo.Name, number, body,
	func(toQueue bool) error {
		if handle.isSuperseded() {
			return errMergeNotAdmitted
		}
		if needsQueue && !toQueue {
			return errors.New("the base branch no longer has a merge queue; merge was not performed")
		}
		return nil
	},
)
```

Notice why Forge did not need any edits to run `go2tla`: `mergePRWithBodyAdmitted` has no `//tla:process` comment, and the `enqueue := func(...) { ... }` closure declaration at line 1839 is ignored by `process.Validate` (only *immediately invoked* function literals are rejected).

---

## Step 2: Extraction and binding (`examples/forge/forge_test.go`)

### Extracting the callback predicate with `ErrorGuard`

Because `mergePRWithBodyAdmitted` receives the worker's guard through a function parameter `admit`, [`forge_test.go`](../examples/forge/forge_test.go#L19-L28) uses [`modelcheck.ErrorGuard`](../guard.go) to read the actual callback from `deferred_merge.go`:

```go
callback := modelcheck.ErrorGuard{
	File:     filepath.Join(pkg, "deferred_merge.go"),
	Function: "completeDeferredMerge",
	Call:     "s.mergePRWithBodyAdmitted",
	Conditions: map[string]string{
		"handle.isSuperseded()": "superseded",
		"needsQueue && !toQueue": "FALSE",
	},
	Refused: []string{
		"errMergeNotAdmitted",
		`errors.New("the base branch no longer has a merge queue; merge was not performed")`,
	},
}
guard, err := callback.Predicate()
```

`callback.Predicate()` parses `completeDeferredMerge`, verifies there is exactly one inline `func` argument passed to `s.mergePRWithBodyAdmitted`, walks its ordered `if ... { return ... }` clauses, maps each `Refused` return to `TRUE` and `return nil` to `FALSE`, and produces:

```tla
IF (superseded) THEN (TRUE) ELSE (IF (FALSE) THEN (TRUE) ELSE (FALSE))
```

If someone changes, moves, or deletes `if handle.isSuperseded()` in `deferred_merge.go`, `callback.Predicate()` immediately reflects the edited Go source.

### Binding calls and conditions on `mergePRWithBodyAdmitted`

Next, [`forge_test.go`](../examples/forge/forge_test.go#L32-L50) builds the `modelcheck.Model`:

```go
model := modelcheck.Model{
	File:     filepath.Join(pkg, "routes.go"),
	Function: "mergePRWithBodyAdmitted",
	Actors:   []string{"Immediate", "Deferred"},
	Calls: map[string][]string{
		"s.mergeLocks.Lock":        {"Acquire"},
		"release":                  {"Release"},
		"enqueue":                  {"Submit", "Accept"},
		"s.supersedeDeferredMerge": {"Supersede"},
	},
	Conditions: map[string]string{
		"admit != nil": `self = "Deferred"`,
		"err := admit(queueMutator != nil); err != nil": guard,
		"queueMutator != nil":                           "TRUE",
		"queueMutator == nil":                           "FALSE",
		"err != nil":                                    "FALSE",
		"result.Queued":                                 "TRUE",
		"result.Merged":                                 "FALSE",
	},
}
```

Three bindings determine which paths Everystate explores.

1. **Splitting `enqueue` into two actions (`{"Submit", "Accept"}`):** Calling GitHub/GitLab to enqueue is not instantaneous. Splitting the call creates an intermediate program counter between sending the request (`Submit`) and learning it was accepted (`Accept`), so the checker can interleave the other actor right in the middle of the RPC.
2. **Disambiguating `err != nil` with an `if`-header key:** `mergePRWithBodyAdmitted` has many `if err != nil` checks. In [`model.go`](../model.go), `headers()` indexes every `if init; cond` by `"<formatted init>; <formatted cond>"` and checks that key before bare `cond`. So `"err := admit(queueMutator != nil); err != nil"` receives `guard` from `ErrorGuard.Predicate()`, while every other `"err != nil"` maps to `"FALSE"` (modeling the happy-path scenario where lookups and provider calls do not error).
3. **Leaving irrelevant checks unmapped:** Conditions like `mr == nil` or `body.DeleteWorkspaceID != ""` are omitted from `Conditions`, so Everystate explores **both** outcomes nondeterministically without forcing you to stub every branch in a 240-line handler.

---

## Step 3: Generated `GoFlow.tla`

`modelcheck.Generate(model, "Queue")` turns `mergePRWithBodyAdmitted` into a `GoFlow.tla` module (`EXTENDS Queue`). Every live CFG edge becomes one TLA+ action per actor (`Actor1` = `"Immediate"`, `Actor2` = `"Deferred"`).

Here are the actual generated steps along the Forge transition path:

### Initialization

```tla
---- MODULE GoFlow ----
EXTENDS Queue
VARIABLES goPC, goDeferred
GoActors == {"Immediate", "Deferred"}
GoInit == /\ Init
          /\ goPC = [a \in GoActors |-> 1]
          /\ goDeferred = [a \in GoActors |-> FALSE]
```

Both actors begin at block `1` (`goPC[a] = 1`) with no deferred lock release registered (`goDeferred[a] = FALSE`).

### 1. Acquiring the per-PR merge lock (`routes.go:1799`) and registering `defer release()` (`routes.go:1800`)

```tla
\* .../routes.go:1799:2 s.mergeLocks.Lock / Acquire
Actor1Step10 == LET self == "Immediate" IN
  /\ goPC[self] = 9
  /\ Acquire(self)
  /\ UNCHANGED goDeferred
  /\ goPC' = [goPC EXCEPT ![self] = 79]

\* .../routes.go:1800:2 defer release (register Release)
Actor1Step11 == LET self == "Immediate" IN
  /\ goPC[self] = 79
  /\ goDeferred' = [goDeferred EXCEPT ![self] = TRUE]
  /\ UNCHANGED vars
  /\ goPC' = [goPC EXCEPT ![self] = 80]
```

`go2tla` emits identical pairs (`Actor2Step10`, `Actor2Step11`) for `"Deferred"`. Notice `defer release()` does **not** call `Release(self)` yet—it only flips `goDeferred[self]` to `TRUE` and leaves contract `vars` unchanged.

### 2. Checking `admit` (`routes.go:1830-1831`)

At line 1830 (`if admit != nil`), `Immediate` (`self = "Immediate"`) can only take the false edge (`~(self = "Deferred")`) and skips straight to `switch` at line 1845. `Deferred` takes the true edge (`self = "Deferred"`) into block `31`, where `ErrorGuard.Predicate()` guards the two branches of line 1831:

```tla
\* .../routes.go:1831:41 err != nil
Actor2Step35 == LET self == "Deferred" IN
  /\ goPC[self] = 31
  /\ (IF (superseded) THEN (TRUE) ELSE (IF (FALSE) THEN (TRUE) ELSE (FALSE)))
  /\ UNCHANGED <<vars, goDeferred>>
  /\ goPC' = [goPC EXCEPT ![self] = 33]

\* .../routes.go:1831:41 err != nil
Actor2Step36 == LET self == "Deferred" IN
  /\ goPC[self] = 31
  /\ (~(IF (superseded) THEN (TRUE) ELSE (IF (FALSE) THEN (TRUE) ELSE (FALSE))))
  /\ UNCHANGED <<vars, goDeferred>>
  /\ goPC' = [goPC EXCEPT ![self] = 34]
```

- When `superseded = TRUE`, `Actor2Step35` is enabled → block `33` (`return` at line 1832, which releases the lock and finishes).
- When `superseded = FALSE`, `Actor2Step36` is enabled → block `34` → line 1845 (`switch`) → line 1846 (`enqueue`).

### 3. The split provider enqueue (`routes.go:1846`)

Because `"enqueue"` maps to `{"Submit", "Accept"}`, the single Go line `result, err = enqueue(queueMutator)` generates **two** consecutive actions with intermediate PC `81`:

```tla
\* .../routes.go:1846:3 enqueue / Submit
Actor2Step43 == LET self == "Deferred" IN
  /\ goPC[self] = 37
  /\ Submit(self)
  /\ UNCHANGED goDeferred
  /\ goPC' = [goPC EXCEPT ![self] = 81]

\* .../routes.go:1846:3 enqueue / Accept
Actor2Step44 == LET self == "Deferred" IN
  /\ goPC[self] = 81
  /\ Accept(self)
  /\ UNCHANGED goDeferred
  /\ goPC' = [goPC EXCEPT ![self] = 82]
```

(Note: `routes.go:1880` also calls `enqueue(fallback)` inside `if queueMutator == nil`, so `GoFlow.tla` generates `Submit`/`Accept` steps there too—which are unreachable in this fixture because `"queueMutator == nil"` is `"FALSE"`.)

### 4. Superseding (`routes.go:1983`) and deferred unlock on `return` (`routes.go:2005`)

```tla
\* .../routes.go:1983:3 s.supersedeDeferredMerge / Supersede
Actor1Step95 == LET self == "Immediate" IN
  /\ goPC[self] = 72
  /\ Supersede(self)
  /\ UNCHANGED goDeferred
  /\ goPC' = [goPC EXCEPT ![self] = 87]

\* .../routes.go:2005:2 return
Actor1Step98 == LET self == "Immediate" IN
  /\ goPC[self] = 73
  /\ (IF goDeferred[self] THEN Release(self) ELSE UNCHANGED vars)
  /\ UNCHANGED goDeferred
  /\ goPC' = [goPC EXCEPT ![self] = 0]
```

Every `return` block sets `goPC'[self] = 0` and runs `Release(self)` if and only if that actor already passed `defer release()`.

Finally, `GoNext` disjoins every `Actor*Step*` action plus a terminal stuttering step so Everystate does not report a deadlock once both actors have returned:

```tla
GoNext ==
  \/ Actor1Step1
  \/ Actor2Step1
  \* ... all generated steps ...
  \/ (\A a \in GoActors : goPC[a] = 0) /\ UNCHANGED <<vars, goPC, goDeferred>>
```

---

## Step 4: The independent contract (`Queue.tla` and `Queue.cfg`)

[`examples/forge/Queue.tla`](../examples/forge/Queue.tla) is written independently of Forge's implementation:

```tla
---- MODULE Queue ----
VARIABLES owner, superseded, accepted, stale
vars == <<owner, superseded, accepted, stale>>
Init == owner = "" /\ superseded = FALSE /\ accepted = FALSE /\ stale = FALSE

Acquire(self) == /\ owner = "" /\ owner' = self
                 /\ UNCHANGED <<superseded, accepted, stale>>
Release(self) == /\ owner = self /\ owner' = ""
                 /\ UNCHANGED <<superseded, accepted, stale>>
Submit(self) == /\ stale' = (stale \/ (self = "Deferred" /\ accepted))
                /\ UNCHANGED <<owner, superseded, accepted>>
Accept(self) == /\ accepted' = (accepted \/ self = "Immediate")
                /\ UNCHANGED <<owner, superseded, stale>>
Supersede(self) == /\ superseded' = TRUE
                   /\ UNCHANGED <<owner, accepted, stale>>
NoStaleSubmission == ~stale
====
```

And [`examples/forge/Queue.cfg`](../examples/forge/Queue.cfg):

```tla
INIT GoInit
NEXT GoNext
INVARIANT NoStaleSubmission
```

Notice the critical design choice in `Queue.tla`: **`accepted` and `superseded` are separate variables.**

- `accepted` tracks external provider truth—whether `Immediate` actually got the PR onto the merge queue.
- `superseded` tracks Forge's internal flag read by `handle.isSuperseded()`.
- `Submit(self)` sets `stale' = TRUE` whenever `"Deferred"` submits after `accepted` is already `TRUE`—regardless of what `superseded` says.

Because the safety property watches `accepted`, this contract catches **both** a missing/misplaced guard in `completeDeferredMerge` **and** a bug where `Immediate` forgets to call `s.supersedeDeferredMerge` (or calls it after releasing the lock).

---

## Step 5: Bounded concurrent actors and passing search

With `GoActors == {"Immediate", "Deferred"}`, Everystate starts from `GoInit` and explores every enabled step for either actor:

- Before line 1799 (`s.mergeLocks.Lock`), both actors can interleave freely through the pre-lock capability checks.
- At line 1799, `Acquire(self)` requires `owner = ""`, so whichever actor runs `Acquire` first holds the lock (`owner = "Immediate"` or `owner = "Deferred"`) and blocks the other actor at PC `9`.
- If `Deferred` acquires first, `accepted` is still `FALSE`, so `Deferred` submits legally and releases the lock before `Immediate` runs.
- If `Immediate` acquires first, `Immediate` runs `Submit`, `Accept` (`accepted' = TRUE`), `Supersede` (`superseded' = TRUE`), and `return` (`Release`, `owner' = ""`). When `Deferred` then acquires the lock and reaches line 1831, `superseded` is `TRUE`, so `Actor2Step35` routes `Deferred` to the early `return` at line 1832 without ever reaching `enqueue`.

Everystate reported the following counts on Forge `d3671044b`.

```json
{"status":"ok","generated":538,"distinct":337,"queue":0,"depth":53}
```

All **337 distinct reachable states** satisfy `NoStaleSubmission`.

---

## Step 6: Deliberate failure and reading the counterexample

The `without_final_guard` subtest in [`examples/forge/forge_test.go`](../examples/forge/forge_test.go#L52-L80) deletes one `if` block in a temporary copy of `deferred_merge.go`:

```go
// Removed in temporary copy:
if handle.isSuperseded() {
	return errMergeNotAdmitted
}
```

Re-running `callback.Predicate()` on that mutated file produces:

```tla
IF (FALSE) THEN (TRUE) ELSE (FALSE)
```

With the same contract and actors, `modelcheck.Check` returns a `*modelcheck.Violation` for `NoStaleSubmission`. The counterexample contains 45 states, including the initial state. The excerpts below show the order of the two callers. Step numbers are the ones the error prints, with the initial state as step 0.

```text
modelcheck: invariant NoStaleSubmission
Initial state
Immediate  .../routes.go:1787:5  err != nil
Deferred   .../routes.go:1787:5  err != nil
Immediate  .../routes.go:1790:75  err != nil
Deferred   .../routes.go:1790:75  err != nil
Immediate  .../routes.go:1796:5  err != nil
Deferred   .../routes.go:1796:5  err != nil
Immediate  .../routes.go:1799:2  s.mergeLocks.Lock / Acquire          <-- owner = "Immediate"
Immediate  .../routes.go:1800:2  defer release (register Release)     <-- goDeferred["Immediate"] = TRUE
... (pre-enqueue checks under the lock, steps 9-16) ...
Immediate  .../routes.go:1846:3  enqueue / Submit
Immediate  .../routes.go:1846:3  enqueue / Accept                     <-- accepted = TRUE
... (post-enqueue checks, steps 19-27) ...
Immediate  .../routes.go:1983:3  s.supersedeDeferredMerge / Supersede <-- superseded = TRUE
Immediate  .../routes.go:1987:6  body.DeleteWorkspaceID != ""
Immediate  .../routes.go:2000:3
Immediate  .../routes.go:2005:2  return                               <-- deferred Release: owner = ""
Deferred   .../routes.go:1799:2  s.mergeLocks.Lock / Acquire          <-- owner = "Deferred"
Deferred   .../routes.go:1800:2  defer release (register Release)     <-- goDeferred["Deferred"] = TRUE
... (pre-admit checks under the lock, steps 34-39) ...
Deferred   .../routes.go:1830:5  admit != nil                         <-- enters admit block
Deferred   .../routes.go:1831:41  err != nil                          <-- guard evaluates to FALSE despite superseded=TRUE
Deferred   .../routes.go:1780:24
Deferred   .../routes.go:1845:7  queueMutator != nil
Deferred   .../routes.go:1846:3  enqueue / Submit                     <-- stale = TRUE (invariant fails)
final state: accepted=TRUE owner="Deferred" stale=TRUE superseded=TRUE
```

*(Step lines above are excerpted for readability, and the `<--` notes are added by hand. The error itself numbers each step and prints the contract variables a step changed in brackets, such as `[owner: "" -> "Deferred"]`.)*

Look at the final state:

- `owner="Deferred"`. `Deferred` holds the PR lock.
- `accepted=TRUE` and `superseded=TRUE`. `Immediate` already enqueued the PR, marked `Deferred` superseded, and returned.
- `stale=TRUE`. `NoStaleSubmission` (`~stale`) is false.

The printed state leaves out `goPC` and `goDeferred`, the generated module's own variables. `Violation.State` still holds them. There `goPC` is `0` for `Immediate`, which has returned, and `81` for `Deferred`, which has run `Submit` at `routes.go:1846:3` and sits between `Submit` and `Accept`.

---

## Bounds and assumptions

**Established under the stated bounds:** For one open PR, one `Immediate` caller, one `Deferred` worker eligible after CI, and an accepting merge queue, no interleaving of `mergePRWithBodyAdmitted` allows `Deferred` to submit an enqueue after `Immediate` has been accepted—given the bindings in `forge_test.go` and the action semantics in `Queue.tla`.

**Outside the model (assumptions you still verify separately with unit/integration tests):**

- Both callers compute the same lock key (`deferredMergeKey(repo.Repo, number)`).
- `s.mergeLocks.Lock` actually provides mutual exclusion matching `Acquire`/`Release`.
- Unbound helper calls inside `mergePRWithBodyAdmitted` do not perform a hidden provider mutation or mutate `superseded`.
- Error-path branches pinned to `"FALSE"` (`err != nil`, `needsQueue && !toQueue`, `queueMutator == nil`), the worker's CI polling loop, and the GitHub/GitLab provider implementation are outside this scenario.
