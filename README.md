# <img src="docs/images/logo.svg" width="36" alt=""> go2tla

[![Go Reference](https://pkg.go.dev/badge/go.kenn.io/go2tla.svg)](https://pkg.go.dev/go.kenn.io/go2tla)

**See the concurrency bug that sailed past `go test -race`, step by step, before production finds it.**

You write the setup, the callers, and the rules in Go, and `go2tla` runs from an ordinary `go test`. It tries every order of the callers and start state you name, up to the state limit, and reports a pass or the exact Go steps that broke a rule. Unlike `go test -race`, which reports data races only on the schedules a test run happens to take, `go2tla` catches logic races even when every access holds a lock.

Paste this to your coding agent:

```text
Set up go2tla from https://github.com/kenn-io/go2tla and read its skills.
```

Skills: [`go2tla-write-check`](skills/go2tla-write-check/SKILL.md) for writing a check and proving it can fail, and [`go2tla-check-result`](skills/go2tla-check-result/SKILL.md) for acting on a violation, a refusal, or a search that stopped early.

New to `go2tla`? Start with the [Introduction](docs/introduction.md).

![How go2tla works. You write the setup, the callers and the rules in Go. It tries every order the callers can run in, and reports a pass or the steps that broke a rule. To use it, add the package, write a Scenario, break the code on purpose to prove the check works, and run go test in CI.](docs/images/how-it-works.svg)

## See a check pass and fail

Two callers each try to withdraw 80 from an account holding 100. Every read and write of `balance` holds `a.mu`, so `go test -race` passes on both methods below, while `withdrawInTwoSteps` drops the lock between the check and the subtraction.

```go
type account struct {
	mu      sync.Mutex
	balance int
}

func (a *account) withdraw(n int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.balance >= n {
		a.balance -= n
	}
}

func (a *account) withdrawInTwoSteps(n int) {
	a.mu.Lock()
	enough := a.balance >= n
	a.mu.Unlock()
	if enough {
		a.mu.Lock()
		a.balance -= n
		a.mu.Unlock()
	}
}
```

In a test inside the same package, write a `Scenario` for the safe code and an `ExpectViolation` control for the broken variant:

```go
func TestWithdraw(t *testing.T) {
	go2tla.Scenario[*account]{
		Setup: func() *account { return &account{balance: 100} },
		Actors: map[string]func(*account){
			"ann": func(a *account) { a.withdraw(80) },
			"bob": func(a *account) { a.withdraw(80) },
		},
		Rules: map[string]func(*account) bool{
			"NeverOverdrawn": func(a *account) bool { return a.balance >= 0 },
		},
	}.Verify(t)
}

func TestWithdrawControl(t *testing.T) {
	v := go2tla.Scenario[*account]{
		Setup: func() *account { return &account{balance: 100} },
		Actors: map[string]func(*account){
			"ann": func(a *account) { a.withdrawInTwoSteps(80) },
			"bob": func(a *account) { a.withdrawInTwoSteps(80) },
		},
		Rules: map[string]func(*account) bool{
			"NeverOverdrawn": func(a *account) bool { return a.balance >= 0 },
		},
	}.ExpectViolation(t, "NeverOverdrawn")
	t.Log(v)
}
```

`TestWithdraw` passes across every interleaving. `TestWithdrawControl` logs the counterexample that breaks `NeverOverdrawn`, listing what each step changed:

```text
go2tla: invariant NeverOverdrawn violated after 8 steps
   0  Initial state
   1  ann  account_test.go:26:11  starts; bob  account_test.go:27:11  starts
          ann enters function literal(a: account)
          ann enters account.withdrawInTwoSteps(a: account, n: 80)
          bob enters function literal(a: account)
          bob enters account.withdrawInTwoSteps(a: account, n: 80)
   2  ann  account.go:19:2  a.mu.Lock
          account.mu: unlocked -> locked by ann
          ann's enough: false -> true  (account.go:20)
   3  ann  account.go:21:2  a.mu.Unlock
          account.mu: locked by ann -> unlocked
   4  bob  account.go:19:2  a.mu.Lock
          account.mu: unlocked -> locked by bob
          bob's enough: false -> true  (account.go:20)
   5  bob  account.go:21:2  a.mu.Unlock
          account.mu: locked by bob -> unlocked
   6  ann  account.go:23:3  a.mu.Lock
          account.balance: 100 -> 20  (account.go:24)
          account.mu: unlocked -> locked by ann
   7  ann  account.go:25:3  a.mu.Unlock
          account.mu: locked by ann -> unlocked
          ann returns
   8  bob  account.go:23:3  a.mu.Lock
          account.balance: 20 -> -60  (account.go:24)
          account.mu: unlocked -> locked by bob
final state:
      account {mu: locked by bob, balance: -60}
```

To run this example from a checkout of this repository (Go 1.27.5 or later):

```sh
go test -count=1 -v -run '^TestTheScenarioExample$' .
```

## Use it in your own repository

Requires Go 1.27.5 or later.

1. Add the package to your module:

    ```sh
    go get go.kenn.io/go2tla
    ```

2. Write a `Scenario` in a `*_test.go` file inside the package under test (not an external `_test` package), with `Setup`, `Actors`, `Rules`, and a control calling `ExpectViolation`.

3. Run `go test`.

Under the hood, `go2tla` builds a TLA+ model and runs the [Everystate](https://github.com/mattzcarey/everystate) checker. If `EVERYSTATE_BIN` is set, `go2tla` runs it whatever its version. Otherwise it uses an `everystate` on `PATH` whose version matches `go2tla.Version` exactly; on the first run without either, `go2tla` downloads its own copy (about 2 MB) into your cache directory and verifies its checksum, and later runs need no network. Prebuilt releases cover Linux and macOS on `amd64` and `arm64`, and Windows on `amd64`. When no checker is found and none can be fetched, `Verify` and `ExpectViolation` skip the test on a developer machine and fail it when `CI` or `GO2TLA_REQUIRE_EVERYSTATE` is set. See [Running the checker](docs/reference.md#running-the-checker).

## What a pass assumes

- **No data races.** Callers switch only at synchronization points: calls on sync types, atomic operations, or channel operations. Keep running `go test -race` on real concurrent runs.
- **Fixed scenario and bounded search.** A pass covers only the callers and start state you named. Searches stop after 100,000 distinct states unless `MaxStates` changes the limit.
- **Sampled library results.** For outside calls the check does not read from source, some results are sampled (for example, a signed integer is `-1`, `0`, or `1`). Read [what a passing check does not prove](docs/reference.md#what-a-passing-check-does-not-prove) before relying on a green check.

## go2tla checks its own code

Two parts of `go2tla` have checks in `go test ./...` and CI with no build tag: the run recorder for `Conform` ([`internal/engine/record_go2tla_test.go`](internal/engine/record_go2tla_test.go), [`internal/record/session_go2tla_test.go`](internal/record/session_go2tla_test.go), [`internal/record/session.go`](internal/record/session.go)) and the package cache shared by parallel checks ([`internal/engine/bodies_go2tla_test.go`](internal/engine/bodies_go2tla_test.go), [`internal/engine/bodies.go`](internal/engine/bodies.go)). Each rule also runs on a weakened copy where it must fail, and each check shows that the callers overlap. Stubs replace what each leaves out: how callers end (return, panic, `runtime.Goexit`) and the tracker in the recorder, and `go`, type checking, and the file system in the cache. If you want an example to copy, start from [`internal/engine/bodies_go2tla_test.go`](internal/engine/bodies_go2tla_test.go); the recorder's check is split over two files only because `go2tla` imports the package it checks. Ordinary tests stay beside these checks because a bug in `go2tla` could hide a bug in `go2tla`. A check also assumes there is no data race, so those tests run under the race detector too when that code changes.

## Code a Scenario cannot read: Model and the go2tla command

When a function is too large or uses constructs a `Scenario` refuses, you can use `go2tla.Model` to bind selected calls, assignments, conditions, channels, goroutines, and sync primitives to a hand-written TLA+ contract and `.cfg` file. `go2tla.Conform` then runs the real code and fails when the model does not allow what the code did; see [Checking a model against real runs](docs/reference.md#checking-a-model-against-real-runs).

The `go2tla` command finds candidate functions, lists what a function offers a `Model` to bind, writes starter files for a `Model` (not a `Scenario`), and checks your Everystate setup:

```sh
go get -tool go.kenn.io/go2tla/cmd/go2tla
go tool go2tla scan ./internal/queue
go tool go2tla inspect internal/queue/worker.go Worker.merge
go tool go2tla init internal/queue/worker.go Worker.merge
go tool go2tla doctor
```

[Add a check to a repository you already have](docs/adopting.md) walks through those commands.

### Let a coding agent write the check

This repository ships two agent skills: [`go2tla-write-check`](skills/go2tla-write-check/SKILL.md) and [`go2tla-check-result`](skills/go2tla-check-result/SKILL.md).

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

## Developer guides

- [Introduction](docs/introduction.md). What `go2tla` solves, why regular tests and `-race` miss logic races, a runnable example, and what a passing check does and does not prove.
- [When a scenario refuses a function](docs/refusals.md). How to read refusal messages and write stubs.
- [Add a check to a repository you already have](docs/adopting.md). Find a function, write starter `Model` files, state the rule, add a control, and run checks in hooks and CI.
- [Write your first check](docs/getting-started.md). Run a `Model` check, read a failure, and set up the optional `golangci-lint` plugin.
- [Follow a merge through Forge](docs/forge-walkthrough.md). See how an admission callback, a lock, and a provider call become TLA+ transitions, and which assumptions the Go code leaves to you.
- [API and supported Go syntax](docs/reference.md). Look up every `Scenario` and `Model` option, supported Go construct, the `go2tla` command, and how `go2tla` finds or fetches the checker.
- [Replay a frontend bug](docs/frontend-trace-checking.md). Compare what Chromium observed on a background refresh with a hand-written rule for Forge's **Request changes** form.

## License

[MIT](LICENSE)

The gopher is adapted from the [Go gopher](https://go.dev/doc/gopher/modelsheet.jpg) by Renee French, licensed under [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/).
