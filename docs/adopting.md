# Add a check to a repository you already have

A check lives beside the code it reads: a Go test, a TLA+ contract and a three-line config in the package directory. The Go source stays as it is. You do not annotate it, split functions, or rewrite loops to suit the tool.

Two callers ask an empty cache for a value. Can both run the loader? Try the steps below with [cache.go](../internal/engine/testdata/cache/cache.go), then use the same commands on a function in your own module.

## 1. Add the command

If you are following the walkthrough in this checkout, skip to step 2. In another Go module, add the command.

```sh
go get -tool go.kenn.io/go2tla/cmd/go2tla
go tool go2tla doctor
```

`go get` and `go build` download nothing. The first check or `doctor` run downloads [Everystate](https://github.com/mattzcarey/everystate) 0.4.14 (about 2 MB) from its GitHub release into your user cache directory and reuses that copy on later runs without network access. `doctor` fetches the copy if there is none, prints which checker a check runs, its version, and where it came from, and prints a warning for another version in `EVERYSTATE_BIN`. It fails only if there is no checker or it does not run. See [Running the checker](reference.md#running-the-checker) for the lookup order, cache directories, checksum check, proxy settings and supported platforms.

## 2. Find a function and inspect it

For this walkthrough, start at the root of a clean go2tla checkout. Build the command locally and copy the fixture into a new package so you can run its tests directly. In your own module use `go tool go2tla` from step 1 in place of `./go2tla`.

```sh
go build -o ./go2tla ./cmd/go2tla
mkdir demo
cp internal/engine/testdata/cache/cache.go demo/
./go2tla scan ./demo
```

```text
demo/cache.go:14  cache.get  locks c.mu (sync.Mutex)
```

There are two methods named `get` in this file. Select the one on `cache`.

```sh
./go2tla inspect demo/cache.go cache.get
```

Look for the call to `load` on line 18, the assignment to `c.loaded` on line 19 and the condition `!c.loaded` on line 17. The mutex already has a meaning in the model. You supply the meaning of the call, assignment and condition.

## 3. Write the starter files

```sh
./go2tla init -contract LoadCheck demo/cache.go cache.get
go test -count=1 -run '^TestGo2tlaLoadCheck$' ./demo
```

The starter deliberately fails before either caller takes a step.

```text
go2tla: invariant-init RuleNotWrittenYet violated after 0 steps
```

## 4. Count loads

Replace the contents of `demo/LoadCheck.tla` with the following contract. The rule needs a count and a flag. The value returned by the loader can be any string without affecting either one.

```tla
---- MODULE LoadCheck ----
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
```

In `demo/LoadCheck.cfg`, change the last line to `INVARIANT AtMostOneLoad`. In `demo/load_check_go2tla_test.go`, fill in the three maps below and keep the generated `Sync` entry for `c.mu`.

```go
Calls:      map[string][]string{"load": {"Load"}},
Assigns:    map[string][]string{"c.loaded": {"MarkLoaded"}},
Conditions: map[string]string{"c.loaded": "loaded"},
```

Binding `c.loaded` lets the generator apply the negation in `!c.loaded`. When the first caller marks the cache loaded and unlocks, the second skips the load.

## 5. Check that the lock matters

Keep the generated call to `Verify`. Add these lines immediately after it, inside the test. The control asks what would happen if the model ignored the mutex. The Go code stays unchanged.

```go
model.Sync = nil
t.Log(go2tla.ExpectViolation(t, model, "LoadCheck.tla", "AtMostOneLoad"))
```

```sh
go test -count=1 -v -run '^TestGo2tla' ./demo/...
```

Both callers see an empty cache before either loads the value. The test passes because the control breaks the named rule.

```text
    load_check_go2tla_test.go:42: go2tla: invariant AtMostOneLoad violated after 4 steps
           0  Initial state
           1  First  cache.go:17:6  c.loaded
           2  Second  cache.go:17:6  c.loaded
           3  First  cache.go:18:3  load / Load  [loads: 0 -> 1]
           4  Second  cache.go:18:3  load / Load  [loads: 1 -> 2]
        final state: loaded=FALSE loads=2
--- PASS: TestGo2tlaLoadCheck (0.14s)
```

[The repository test](../internal/engine/verify_test.go) runs this check as `TestLoadOnce`. To follow calls into helpers, see [Followed calls](reference.md#followed-calls). For a check that reads the data directly from Go, see [the lease example](../examples/leasetunnel).

## 6. Run it on every change

Commit the test, contract and config alongside the source. The generated model is temporary. The test reads the Go source and builds the model each time it runs, so a refactor that moves a guard changes the model on the next run. A `Calls`, `Assigns` or `Sync` entry that no longer matches any code fails the test, and for a call the error names the call the code makes now. A `Sync` entry also fails when the value's Go type changes, say from `sync.Mutex` to `sync.RWMutex`. A `Conditions` key that no longer matches is ignored, which leaves that branch explored both ways.

The checks are ordinary tests, so `go test ./...` already runs them. Name them `TestGo2tla...`, as `init` does, to run them alone.

```sh
go test -count=1 -run '^TestGo2tla' ./demo/...
```

A prek or pre-commit hook can run that command when a Go file, contract or config in a checked package changes.

```toml
{
  id = "go2tla",
  name = "Race checks against TLA+ contracts",
  language = "system",
  entry = "go test -count=1 -run ^TestGo2tla ./demo/...",
  files = "^demo/.*\\.(go|tla|cfg)$",
  pass_filenames = false,
}
```

When no checker is available (no network on the first run, a cache directory that cannot be written, or a platform Everystate has no release for), `Verify` and `ExpectViolation` skip the test on a developer's machine and say why and what to do. They fail when `CI` or `GO2TLA_REQUIRE_EVERYSTATE` is set, so a job that gates a merge cannot pass without checking anything. A CI job needs no install step, only access to `github.com` on its first run or a cached directory. See [Running the checker](reference.md#running-the-checker).

## 7. Give the skills to a coding agent

Go downloads the whole module, so the skills of the version pinned in step 1 are already on disk in the module's `skills/` directory. Copy them into your repository for Claude Code:

```sh
mkdir -p .claude/skills
cp -r "$(go list -m -f '{{.Dir}}' go.kenn.io/go2tla)"/skills/* .claude/skills/
chmod -R u+w .claude/skills/go2tla-*
```

Codex reads `.agents/skills` instead of `.claude/skills`.

The files in Go's module cache are read-only. Without `chmod`, the next copy fails. Copy them again after you update `go.kenn.io/go2tla`. [The README](../README.md#let-a-coding-agent-write-the-check) has the commands that install the same skills as a plugin.

## Channels and goroutines

[The signing-key example](../examples/jwks) binds a channel receive and close in a `Model`. [The idle timer example](../examples/idleclose) uses a Go `Scenario` to check a request that waits for a close. See [channel operations](reference.md#channel-operations) and [Go statements](reference.md#go-statements) for how to bind these operations.

## What the generator cannot read yet

For a Go `Scenario`, see [how to read a refusal and choose a stub, a helper or a Go test](refusals.md).

`scan` and `inspect` report these, and `init` refuses a function that has one.

- **`goto`, `panic` and `recover`.** A deferred function literal that calls `recover` keeps its function out.
- **Type switches, and `select {}` with no cases.**

Three more limits do not reject a function.

- **Only a mutex and a `Once` have a built-in meaning, and only at a fixed place.** A `sync.Mutex`, `sync.RWMutex` or `sync.Once` must be a package variable, or a field held by value behind a pointer receiver or pointer parameter. A function made by `sync.OnceFunc` must be held in a package variable or a local that is only called. `Sync` works in the function each actor runs and in methods it calls on its own receiver; through any other followed call it is refused. Anything else, and `atomic.Bool`, singleflight, `sync.WaitGroup` and `errgroup`, are bound like any call. [The reference](reference.md#where-a-value-must-be) lists each shape with the reason.
- **A call or a receive inside a `select` case cannot be bound.** In `case <-ctx.Done():` bind the channel, `"ctx.Done()"`.
- **A wait is reported only when every caller is stuck or has returned.** A caller that waits for ever beside one that never stops passes.

Following a call has two limits of its own. A function that calls itself is followed once, from the function that calls it first. And the model does not carry what a followed function returns back to its caller, so bind the condition that tests the result.

A loop runs any number of times unless you bind its condition, so a contract that counts without a limit can give the checker an endless search. The check stops such a search once it has found more than 100,000 states, and fails with a list of the loops and which of them are unbound. Bind the loop, or stop a counter at the first value the rule forbids.

[The reference](reference.md) lists every binding rule.
