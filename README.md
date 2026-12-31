# <img src="docs/images/logo.svg" width="36" alt=""> go2tla

The Go package `go.kenn.io/go2tla` turns a selected function's control flow into TLA+ and checks it from an ordinary Go test. With a `Model`, you name the concurrent callers, describe what the shared operations do, and state the rule they must obey. Declare a `sync.Mutex`, `sync.RWMutex` or `sync.Once` in `Model.Sync` and the generator supplies its meaning. The generator reads the order of branches, calls, and returns from Go. [Everystate](https://github.com/mattzcarey/everystate), the external checker, explores the resulting model.

New to `go2tla` or model checking? Start with the [Introduction](docs/introduction.md).

![How go2tla works. You write the setup, the callers and the rules in Go. It tries every order the callers can run in, and reports a pass or the steps that broke a rule. To use it, add the package, install the Everystate checker, write a Scenario, break the code on purpose to prove the check works, and run go test in CI.](docs/images/how-it-works.svg)

## Try it

With Go 1.27.5 or later and [mise](https://mise.jdx.dev/) installed, run the standalone fixture from the root of this checkout. `mise install` puts the pinned checker on `PATH`.

```sh
mise install
go test -count=1 -v -run '^TestQueuedWorker$' .
```

The test should pass. It first checks that a deferred merge worker cannot submit after an immediate request has already been accepted. Then it moves the same guard outside the lock in a temporary copy of the source. The test requires the checker to catch the resulting race and name the Go call that made the stale submission. [Read the counterexample](docs/getting-started.md#deliberate-failing-run)

## Use it in your own repository

A `Model` check is a Go test, a TLA+ contract and a config beside the code they read. The Go source needs no annotations or changes. The `go2tla` command finds candidate functions, lists what each offers to bind, and writes the starter files. With a [`Scenario`](docs/reference.md#checks-written-in-go), you can write the setup, callers and rules entirely in Go.

```sh
go get -tool go.kenn.io/go2tla/cmd/go2tla
go tool go2tla scan ./internal/queue
go tool go2tla inspect internal/queue/worker.go Worker.merge
go tool go2tla init internal/queue/worker.go Worker.merge
```

The starter test fails until you state the rule the callers must obey. [Add a check to a repository you already have](docs/adopting.md) follows these steps on a cache that two callers share.

### Let a coding agent write the check

This repository ships two agent skills. [`go2tla-write-check`](skills/go2tla-write-check/SKILL.md) teaches an agent to write a check and prove that it can fail. [`go2tla-check-result`](skills/go2tla-check-result/SKILL.md) teaches it what to do with a violation, a refusal, or a search that stopped early.

In Claude Code, install them as a plugin:

```sh
claude plugin marketplace add kenn-io/go2tla
claude plugin install go2tla@go2tla
```

In Codex:

```sh
codex plugin marketplace add kenn-io/go2tla
codex plugin add go2tla@go2tla
```

The plugin follows this repository, not the version your module pins. To use the skills of the pinned version, [copy them out of the module](docs/adopting.md#7-give-the-skills-to-a-coding-agent).

## Is the model right?

For a `Scenario`, read [what a passing check does not prove](docs/reference.md#what-a-passing-check-does-not-prove) about library writes, sampled results and callbacks.

A check proves a rule about the model. `go2tla.Conform` tests the model itself: it runs the real functions, records what they did, and fails when the model does not allow that run. It checks the order of steps, branches, calls and blocking. It catches a change to state only if the recording shows it directly or a later step depends on it. [Checking a model against real runs](docs/reference.md#checking-a-model-against-real-runs) describes what it records and where it stops short.

## What goes in the Go test?

Each actor executes the selected function once. Here the `//tla:process` comment identifies the function in `merge.go`. In existing code you set `Function` to its name. The `Calls` and `Conditions` maps connect expressions in that function to the operations and predicates in your contract. `Assigns` does the same for assignments, which is how code under a mutex usually changes shared state. [Go source](testdata/merge/merge.go) · [Contract](examples/forge/Queue.tla)

The lock in this example is a function of the code under check, so the contract describes it. A `sync.Mutex` is declared in `Sync` and stays out of the contract, as in [`TestLoadOnce`](verify_test.go). [Go sync types](docs/reference.md#go-sync-types)

When the callers run different code, such as a launch racing a teardown, set `Processes` to give each actor its own function. [Reference](docs/reference.md#type-model) · [Test](verify_test.go)

When the lock is taken inside a helper, set `Follow` to step through the helper where it is called. [Reference](docs/reference.md#followed-calls) · [Test](callees_test.go)

```go
func TestMerge(t *testing.T) {
	model := go2tla.Model{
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
	go2tla.Verify(t, model, "examples/forge/Queue.tla")
}
```

## Developer guides

- [Introduction](docs/introduction.md). What `go2tla` solves, why regular tests and `-race` miss logic races, a runnable example, and what a passing check does and does not prove.
- [Add a check to a repository you already have](docs/adopting.md). Find a function, write the starter files, state the rule, add a control, and run it from a hook and CI.
- [Write your first check](docs/getting-started.md). Install the dependency, read a failure, and add the test helper and optional `golangci-lint` plugin to your project.
- [Follow a merge through Forge](docs/forge-walkthrough.md). See how an admission callback, a lock, and a provider call become TLA+ transitions, and which assumptions the Go code leaves to you.
- [Look up a binding or supported Go construct](docs/reference.md). It also covers the `go2tla` command and what happens when the checker is not installed.
- [Replay a frontend bug](docs/frontend-trace-checking.md). Compare what Chromium observed on a background refresh with a hand-written rule for Forge's **Request changes** form.

## License

[MIT](LICENSE)
