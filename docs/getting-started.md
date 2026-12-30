# Write your first check

`go2tla` (`go.kenn.io/go2tla`, package `modelcheck`) extracts a Go function's control-flow graph into a small TLA+ program and runs [Everystate](https://github.com/mattzcarey/everystate) inside `go test`. The generator reads branches and deferred cleanup from Go. Your contract describes the shared operations and which states are forbidden.

## Prerequisites

1. **Go 1.27.5 or later**, as [`go.mod`](../go.mod) requires.
2. **Everystate 0.4.6** on `PATH`. In a checkout of this repository, [`mise.toml`](../mise.toml) pins it and `mise install` puts it there. In your own repository, add `"github:mattzcarey/everystate" = "0.4.6"` under `[tools]` in its `mise.toml`. `EVERYSTATE_BIN=/absolute/path/to/everystate` selects another executable.
3. **Optional:** `golangci-lint` v2.14.0, to build the [`modelcheck` linter plugin](../lint/plugin.go).

Without the checker, `Verify` skips the test and says how to install it. It fails instead when `CI` or `MODELCHECK_REQUIRE_EVERYSTATE` is set.

Pass `-count=1` to `go test` when a check reads source outside the package or after you change the checker, so Go's test cache cannot return an old result.

To add a check to a repository you already have, [the adoption guide](adopting.md) is shorter than this page.

## Step 1: Run a passing check and a deliberate failure

To get a checkout, run `gh repo clone kenn-io/go2tla` with an account that can read the repository. From the checkout root, install the checker and run the tests of the root package.

```sh
mise install
go test -count=1 -v -run '^TestQueuedWorker$' .
```

Expected output:

```text
=== RUN   TestQueuedWorker
--- PASS: TestQueuedWorker (0.00s)
PASS
```

Look closely at what [`TestQueuedWorker`](../verify_test.go) just verified.

### The Go function under test

[`testdata/merge/merge.go`](../testdata/merge/merge.go) models two callers hitting the same merge-admission function for one pull request—an immediate user request (`deferred == false`) and a background "merge after CI" worker (`deferred == true`):

```go
//tla:process
func merge(r *request, p provider, deferred bool) {
	release := r.acquire()
	defer release()
	if deferred && r.superseded {
		return
	}
	queued := p.enqueue()
	if queued {
		r.supersede()
	}
}
```

The `//tla:process` doc comment marks this function so `modelcheck.Model` can locate it without naming `Function`. (In existing codebases like Forge, you can omit the comment and set `Model.Function` instead.)

### The test bindings

In [`verify_test.go`](../verify_test.go), the test names two concurrent actors and maps Go calls and conditions to the TLA+ contract:

```go
model := modelcheck.Model{
	File:   "testdata/merge/merge.go",
	Actors: []string{"Deferred", "Immediate"},
	Calls: map[string][]string{
		"r.acquire":   {"Acquire"},
		"release":     {"Release"},
		"p.enqueue":   {"Submit", "Accept"},
		"r.supersede": {"Supersede"},
	},
	Conditions: map[string]string{
		"deferred":     `self = "Deferred"`,
		"r.superseded": "superseded",
		"queued":       "TRUE",
	},
}
modelcheck.Verify(t, model, "examples/forge/Queue.tla")
```

Two choices in this test affect the schedules Everystate explores.

- `"p.enqueue": {"Submit", "Accept"}` splits one Go call into **two** sequential steps. Between `Submit` and `Accept`, the other actor is free to take any enabled step (such as trying to acquire the lock).
- `Conditions` maps `deferred` and `r.superseded` individually. `go2tla` reads `if deferred && r.superseded` as Go does, one operand at a time. The model first tests `self = "Deferred"`, and only the deferred worker goes on to test `superseded` in a second step. Another actor can run between the two.

### Passing run

On the unmodified `merge.go`, Everystate exhaustively explores all **33 distinct reachable states** (maximum depth 19) for every interleaving of `Deferred` and `Immediate`. `NoStaleSubmission` holds in every state, so `modelcheck.Verify` passes.

### Deliberate failing run

Right after `modelcheck.Verify` passes, [`TestQueuedWorker`](../verify_test.go) creates a temporary mutated copy of `merge.go` that moves the intact guard **outside** the lock:

```go
if deferred && r.superseded {
	return
}
release := r.acquire()
defer release()
```

It then runs `modelcheck.Check(t.Context(), model, contract)` and asserts that Everystate catches the race via `*modelcheck.Violation`:

```go
var failure *modelcheck.Violation
err = modelcheck.Check(t.Context(), model, contract)
if !errors.As(err, &failure) || failure.Name != "NoStaleSubmission" || !strings.Contains(err.Error(), "p.enqueue") {
	t.Fatalf("want stale submission from checking outside the lock, got %v", err)
}
```

A passing test is quiet about the expected failure. To see the trace yourself, add `t.Log(err)` after the call to `modelcheck.Check` in `TestQueuedWorker` and rerun with `-v -count=1`. Each step gives the actor, the Go position, the call or condition, and the contract variables the step changed. One run produced the following trace (paths abbreviated).

```text
modelcheck: invariant NoStaleSubmission violated after 14 steps
   0  Initial state
   1  Deferred  .../merge.go:19:5  deferred
   2  Immediate  .../merge.go:19:5  deferred
   3  Deferred  .../merge.go:19:17  r.superseded
   4  Immediate  .../merge.go:22:2  r.acquire / Acquire  [owner: "" -> "Immediate"]
   5  Immediate  .../merge.go:23:2  defer release (register Release)
   6  Immediate  .../merge.go:24:2  p.enqueue / Submit
   7  Immediate  .../merge.go:24:2  p.enqueue / Accept  [accepted: FALSE -> TRUE]
   8  Immediate  .../merge.go:25:5  queued
   9  Immediate  .../merge.go:26:3  r.supersede / Supersede  [superseded: FALSE -> TRUE]
  10  Immediate  .../merge.go:26:3
  11  Immediate  .../merge.go:28:1  return  [owner: "Immediate" -> ""]
  12  Deferred  .../merge.go:22:2  r.acquire / Acquire  [owner: "" -> "Deferred"]
  13  Deferred  .../merge.go:23:2  defer release (register Release)
  14  Deferred  .../merge.go:24:2  p.enqueue / Submit  [stale: FALSE -> TRUE]
final state: accepted=TRUE owner="Deferred" stale=TRUE superseded=TRUE
```

Read that trace top to bottom: `Deferred` reads `deferred`, then `r.superseded` while `superseded` is still `FALSE`, pauses before taking the lock, lets `Immediate` complete the entire enqueue-supersede-release cycle, then acquires the lock and reaches `p.enqueue / Submit` while `accepted` is already `TRUE`. That flips `stale` to `TRUE` and breaks `NoStaleSubmission`.

Writing a **negative control** like this (mutating a temporary copy to confirm the check fails) is good practice: it proves your contract and bindings actually detect the bug you care about.

## Just enough TLA+ for `go2tla`

You only need a tiny slice of TLA+ to read and write contracts. Here is the entire [`examples/forge/Queue.tla`](../examples/forge/Queue.tla) contract and its companion [`examples/forge/Queue.cfg`](../examples/forge/Queue.cfg):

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

```tla
INIT GoInit
NEXT GoNext
INVARIANT NoStaleSubmission
```

Translate each TLA+ piece into Go mental models:

| TLA+ syntax | Meaning for a Go developer |
|---|---|
| `VARIABLES a, b` | Shared model state fields (like a struct holding lock owner and flags). |
| `vars == <<a, b>>` | Tuple of all contract variables; `go2tla`'s generated `GoFlow.tla` requires this exact name `vars`. |
| `Init == ...` | Initial values before any actor runs; required by `GoFlow.tla`. |
| `/\` and `\/` and `~` | Logical `&&`, `\|\|`, and `!`. |
| `x'` (primed variable) | The value of `x` **after** this atomic step finishes. Unprimed `x` is the value **before** the step. |
| `UNCHANGED <<a, b>>` | `a' = a /\ b' = b`. Every action must constrain every variable in `vars` (either assign `v'` or list `v` in `UNCHANGED`). |
| `owner = ""` inside `Acquire(self)` | A **precondition** (guard). If `owner` is not `""`, `Acquire(self)` is disabled—that actor cannot take this step until the lock is free, just like blocking on `Mutex.Lock()`. |
| `INVARIANT NoStaleSubmission` | A state predicate (`~stale`) that must be true in **every** reachable state. |
| `PROPERTY Name` | A temporal property (e.g., ordering or progress across transitions) when a state invariant is not enough. A plain state predicate here is rejected: the checker would test it in the initial state only. |

You do **not** write `GoInit` or `GoNext` yourself. `go2tla` generates a temporary module named `GoFlow.tla` that `EXTENDS` your contract module, adds per-actor program counters (`goPC`) and deferred-cleanup flags (`goDeferred`), and defines `GoInit` and `GoNext`. Your `.cfg` file tells Everystate to check that generated behavior against your invariant or property.

## Step 2: Add `go2tla` to your own Go repository

### 1. Import the module and its command

```sh
go get -tool go.kenn.io/go2tla/cmd/modelcheck
```

Until the module has a published version, point it at a local checkout first with `go mod edit -replace go.kenn.io/go2tla=/absolute/path/to/go2tla`.

`go tool modelcheck init FILE FUNCTION` writes a starter contract, config and test beside `FILE`, which replaces the next two steps. [The adoption guide](adopting.md) follows that route. The rest of this section writes the files by hand.

### 2. Write the contract and `.cfg`

Place `<Name>.tla` and `<Name>.cfg` side by side (for example in `testdata/` or beside the test file):

- The contract module name inside `---- MODULE <Name> ----` must match the filename `<Name>.tla` and cannot be `GoFlow`.
- Define `Init`, `vars`, each action `Op(self)` referenced by `Model.Calls`, and a named operator for each invariant or property.
- In `<Name>.cfg`, put one directive per line with `INIT GoInit`, `NEXT GoNext`, and at least one `INVARIANT <Name>` or `PROPERTY <Name>`.

See [docs/reference.md](reference.md#contract-and-config) for the exact config parser rules.

### 3. Write the Go test

Use `modelcheck.Verify` for the check, `modelcheck.ExpectViolation` for a control that must fail, and `modelcheck.Generate` to read the generated module.

```go
// Read the generated TLA+ while you write bindings.
tla, err := modelcheck.Generate(model, "Queue")
if err != nil {
	t.Fatal(err)
}
t.Log(tla)

// Fail the test if any interleaving breaks the contract.
modelcheck.Verify(t, model, "Queue.tla")

// Require a counterexample from a model without the guard.
failure := modelcheck.ExpectViolation(t, brokenModel, "Queue.tla", "NoStaleSubmission")
t.Log(failure)
```

### 4. Practical workflow tips

- **Start with 2 actors** representing the specific race you care about (for example `"Immediate"` and `"Deferred"`). More actors can increase the number of distinct states sharply.
- **Bind only the calls and assignments that affect your contract variables.** Unbound ones are assumed not to change `vars`. Every entry in `Calls` and `Assigns` must appear in a selected Go function, or generation fails, which catches a binding left behind by a refactor.
- **Split non-atomic calls into multiple actions** (such as `"enqueue": {"Submit", "Accept"}`) whenever another goroutine can interleave between sending a request and observing its result.
- **Inspect unmapped conditions carefully.** Any `if`, `switch` or loop condition missing from `Conditions` becomes nondeterministic—Everystate explores **both** branches. That is useful for branches you do not care about, or you can pin known scenario facts (`"err != nil": "FALSE"`) to prune irrelevant error paths.
- **Keep one control** that removes or misplaces the guard, by dropping its bindings or by editing a copy of the file in `t.TempDir()`, and requires the failure with `modelcheck.ExpectViolation`.

## Step 3: Catch unsupported syntax in `golangci-lint`

The generator cannot model type switches, `goto`, `panic`, `recover` and a few other constructs ([full list](reference.md#supported-go)). `go tool modelcheck inspect FILE FUNCTION` reports them for any function. If you mark modeled functions with `//tla:process`, the lint plugin reports them during lint as well. It also reports, in all of your code, each [sync value the checker cannot follow](reference.md#sync-values-the-checker-cannot-follow), such as a `*sync.Mutex` field, as `modelcheck scan` does.

[`go.kenn.io/go2tla/lint`](../lint/plugin.go) registers a `golangci-lint` v2 module plugin named `modelcheck`.

### 1. Declare the custom binary in `.custom-gcl.yml`

```yaml
version: v2.14.0
plugins:
  - module: go.kenn.io/go2tla
    import: go.kenn.io/go2tla/lint
    path: /absolute/path/to/go2tla
```

### 2. Enable the plugin in `.golangci.yml`

```yaml
version: "2"
linters:
  enable: [modelcheck]
  settings:
    custom:
      modelcheck:
        type: module
```

### 3. Build and run

```sh
golangci-lint custom
./custom-gcl run ./...
```

For a `//tla:process` function with a type switch and a `select` with no cases, `./custom-gcl` reports both. It accepts the `go` statement and the channel receive in the same function.

```go
//tla:process
func run(job any, done chan bool) {
	go func() {}()
	<-done
	switch job.(type) {
	case func():
	}
	select {}
}
```

```text
sample.go:7:2: type switch is not supported: a branch is modeled by its condition, and a type case has none (modelcheck)
	switch job.(type) {
	^
sample.go:10:2: select with no cases is not supported: it never returns, so the caller would never finish (modelcheck)
	select {}
	^
2 issues:
* modelcheck: 2
```

### Lint coverage

- It runs in syntax-only mode (`LoadModeSyntax`) and executes [`process.Validate`](../internal/process/process.go) on functions with an exact `//tla:process` doc-comment line.
- It does **not** run Everystate, check functions selected only by `Model.Function` without `//tla:process`, or verify bindings and contracts. Those stay in `go test`.

## Next steps

- Follow a real production transition end-to-end in [docs/forge-walkthrough.md](forge-walkthrough.md).
- Look up every API field, binding rule, and rejected AST construct in [docs/reference.md](reference.md).
- See how `everystate conform` checks recorded browser traces for Forge's frontend in [docs/frontend-trace-checking.md](frontend-trace-checking.md).
