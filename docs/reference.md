# API and supported Go syntax

## Package API (`go.kenn.io/go2tla`)

### `type Model`

Declared in [`go2tla.go`](../go2tla.go).

```go
type Model struct {
	File, Function string
	Actors         []string
	Processes      map[string]Process
	Calls          map[string][]string
	Follow         map[string]string
	Assigns        map[string][]string
	Conditions     map[string]string
	Sends          map[string][]string
	Receives       map[string][]string
	Closes         map[string][]string
	Go             map[string][]string
	Sync           map[string]Primitive
}

type Process struct {
	File, Function string
}

type Primitive struct {
	Kind    Kind
	Name    string
	ByActor map[string]string
}
```

- **`File`** is the path to the Go source file that holds the function. A test names it relative to its own package directory.
- **`Function`** selects the function. Use a function name, or `Type.method` (also written `(*Type).method`) when several types in the file have a method of that name. When a function and a method share a name, the bare name is the function. A name that fits several methods is an error that lists the choices. An empty `Function` selects the single function in `File` whose doc comment has the line `//tla:process`.
- **`Actors`** names the concurrent callers. Each runs its function once. Names must be unique and non-empty.
- **`Processes`** gives an actor its own `Process{File, Function}`, so callers can run different code, such as a launch racing a teardown. Actors without an entry run `File` and `Function`. Every key must name an actor.
- **`Calls`** maps a callee, as written in the source (`"r.acquire"`, `"s.mergeLocks.Lock"`, `"enqueue"`), to one or more TLA+ actions that take `self`.
- **`Follow`** maps a call, as written (`"r.reserve"`), to the function it runs (`"resolver.reserve"`). The actor then steps through that function where the call is. [Followed calls](#followed-calls) has the rules.
- **`Assigns`** maps the left side of an assignment, as written (`"c.loaded"`, `"w.started"`, `"ok"`), to one or more actions that run when a statement assigns to it. `=`, operator assignments such as `+=`, `:=`, `++` and `--` all count. So does a `var` declaration that gives a value, and a `range` statement, which assigns its key and value once per element. A key may also be a whole assignment statement, such as `"l, ok := p.leases[id]"`, which selects that statement alone.
- **`Conditions`** maps a branch condition, as written, to a TLA+ expression over the contract's variables and `self`.
- **`Sends`**, **`Receives`** and **`Closes`** map a channel, as written (`"q.wake"`, `"w.done"`, `"ctx.Done()"`), to one or more actions that run when a statement sends on it, receives from it or closes it. The first action also says when the operation can happen. [Channel operations](#channel-operations) has the rules.
- **`Go`** maps the callee of a `go` statement, as written (`"r.refresh"`), to the actors that statement starts. The key `"func"` names a goroutine that runs a function literal. [Go statements](#go-statements) has the rules.
- **`Sync`** says which values are Go sync types, such as `"c.mu": {Kind: go2tla.Mutex}`. The generator gives their calls the meaning Go gives them, and the contract does not mention them. [Go sync types](#go-sync-types) lists the kinds and the rules. A `Sync` key cannot be limited to one function.

`Calls`, `Follow`, `Assigns`, `Conditions` and the four maps above are shared by every selected function, and matched by spelling. `s.mu.Lock` in two functions is one binding even when `s` is a different type in each. An empty key is an error.

A key that starts with a function and a colon applies in that function alone: `"Server.open: s.mu.Lock"`. The function is named as `go2tla inspect` prints it, `Type.method` or a function name. In that function it is used in place of the plain key. Use it to give one spelling two meanings, as [`TestKeyLimitedToAFunctionTellsTwoLocksApart`](../internal/engine/callees_test.go) does for two types that each have a lock named `s.mu`.

### `Generate`, `Check`, `Verify` and `ExpectViolation`

- **`Generate(model, contractModule) (string, error)`** returns the text of the generated `GoFlow` module without running the checker. Use it to read what a model produces.
- **`GenerateSync(model) (string, error)`** returns the text of the `GoSync` module, which declares the state of the values in `Model.Sync`. It is empty for a model without `Sync`.
- **`Check(ctx, model, contract, opts...) error`** generates the module, validates the config beside `contract`, runs Everystate, and returns `nil`, a `*Violation`, an `*Unfinished`, or a setup error. `contract` is the path to the `.tla` file.
- **`Verify(t, model, contract, opts...)`** fails the test on any error from `Check`.
- **`ExpectViolation(t, model, contract, name, opts...) *Violation`** requires a counterexample for the invariant or property called `name`, and returns it. Use it for a control. It fails the test when the check passes or fails some other way.
- **`MaxStates(n)`** is the one option. It sets how many distinct states a search may find. See [A search that is stopped](#a-search-that-is-stopped).

### A missing checker

`Check` returns an error that wraps `ErrNoChecker` when no checker is available, such as with no network on the first run, a cache directory that cannot be written, or a platform Everystate has no release for. `Verify` and `ExpectViolation` then skip the test and say why and what to do, unless `CI` or `GO2TLA_REQUIRE_EVERYSTATE` is set, in which case they fail it. A download whose checksum does not match fails the test even without those variables. `Version` is the Everystate release this package is tested against (`0.4.14`). See [Running the checker](#running-the-checker) for how `Check` chooses and fetches the executable.

`Check` looks for the checker last, so a wrong model, contract or config is still reported on a machine without it.

An executable `EVERYSTATE_BIN` names that returns no verdict and cannot report its version also counts as missing. That is what a version manager's shim does when no version is selected for the directory. On `PATH`, such a shim is passed over.

### A search that is stopped

`Check` stops a search once it has found more than `DefaultMaxStates` distinct states, which is 100,000, and returns an `*Unfinished`. After the initial states, the checker reads the limit between the states it expands, so one state's successors can carry the count past it: `worker.handle` in [`testdata/loops/loops.go`](../internal/engine/testdata/loops/loops.go), with `w.log` bound to an action `count' \in 1..20000` and `Init` setting `count` to 0, was stopped after more than 20,000 states under `MaxStates(10)`. `Verify` and `ExpectViolation` fail the test with its message. The error is not a `*Violation` and does not wrap `ErrNoChecker`, so the test is not skipped.

```go
type Unfinished struct {
	Contract      string
	Limit         int
	States, Depth int
	Loops         []LoopSite
	Reason        string
}

type LoopSite struct {
	Function string
	Pos      token.Position
	Key      string
	Bound    string
}
```

- **`States`** is the number of distinct states found. **`Depth`** is how many steps the search had gone from the initial state.
- **`Reason`** says why a scenario stopped before reaching the state limit. In that case `Loops` names the loop the step was in, if known.
- For a `Model`, **`Loops`** lists every loop the model reaches, each with its function and position: in the selected functions, the functions they follow, the function literals they call in place and the goroutine literals `Go` starts. The key of a loop in a followed function is spelled as the caller spells it, and a function followed twice with different arguments lists its loop once for each key. A loop after a `return` is left out, as the generator leaves it out. The list does not evaluate the contract, so a loop behind a branch bound to `FALSE` is still listed. `Key` is its `Model.Conditions` key. `Bound` is what the model reads to decide on another trip. It covers only the loop's own condition, and is empty when no binding of that condition can end the loop. A branch inside the loop may still end it. A `for` with no condition, or with the condition `true`, has an empty `Key`. A loop inside a function literal that is only stored, or passed as a value, is left out, because the model does not run it.

The message sorts the loops into three lists: unbound, with no condition to bind, and bound. A bound loop is shown with its expression, because a loop bound to an expression that stays true also runs for ever. The generator reads the operands of `&&` and `||` one at a time once any of them is bound, and an operand with no binding may read either way. So `for q.next() && !stop` with only `q.next()` bound to `count < 3` is listed as bound to `q.next(): count < 3`. With `stop` bound to `count >= 3` as well, it is bound to `q.next(): count < 3, then stop: count >= 3`. Each read is its own step, and another actor can run between them, so the list is not one formula. The checker gives no trace for a stopped search, so the message cannot say which loop the search was in.

This is the error for `pool.closeAll` in [`testdata/loops/loops.go`](../internal/engine/testdata/loops/loops.go) with `c.close` bound to an action that adds one to a counter. The contract's path is shortened here.

```text
go2tla: the search of Counting.tla was stopped after 100001 distinct states, 62500 steps from the initial state, with more left to explore. Nothing was proven.
The limit is 100000 states.
These loops have a condition the contract does not bind. If the search should end, bind the key in Model.Conditions, so the contract says when the loop ends:
  testdata/loops/loops.go:30:2  pool.closeAll  range conns
A search does not end when a contract action's value grows on every trip around a loop. Stop that value at the first one a rule forbids. For a model that is finite but larger than the limit, pass go2tla.MaxStates.
```

Two searches get a different message. With no loop the model reaches, in any of the code `Loops` covers, every actor stops after a fixed number of steps, so the message says the model is finite but larger than the limit. A search stopped while it builds the initial states says that `Init` alone allows more states than the limit. `Init == a \in 1..100 /\ b \in 1..100 /\ c \in 1..100`, a million initial states, is stopped at the eleventh under `MaxStates(10)`.

`MaxStates(n)` changes the limit for one call. The limit does not stop a model with exactly `n` states. `MaxStates(0)` removes the limit, and a search that does not end then runs until its context is cancelled. A negative `n` is an error. A model that ends can still be larger than the default: the same function, with `c.close` bound to an action that adds one to `closed` until it reaches 20,000 and `p.done` bound to an action that sets `finished`, has 180,009 states. It fails under the default and passes with `MaxStates(0)`.

The default is low because one state can be large. A contract that appended to a sequence on every trip used 1.5 GB to reach 100,000 states.

```go
go2tla.Verify(t, model, "Queue.tla", go2tla.MaxStates(1_000_000))
```

A counterexample the checker finds before the stop is returned as a `*Violation`. That includes a liveness property, which the checker tests on the part of the graph it searched before the stop. One beyond the stop is not found: an `Init` that breaks a rule only in a state past the limit is reported as an `*Unfinished`, and a higher limit finds the counterexample.

A contract can stop the search itself with `TLCSet("exit", TRUE)`. `Check` returns an `*Unfinished` for that too, and its message says that no limit was reached.

### `type Violation`

```go
type Violation struct {
	Status, Name string
	Steps        []string
	State        map[string]string
	Final        []string
	Waiting      []string
	Broke        string
}
```

`Check` returns it when Everystate reports `invariant`, `invariant-init`, `action-property`, `implied-init`, `liveness` or `deadlock`. `invariant-init` and `implied-init` mean the rule is already broken in the initial state. `Steps` has one string per step. The first is `Initial state`; each later one starts with the actor, the Go position, and the call, assignment or condition. In a `Model` check, the contract variables the step changed follow on the same line. In a scenario, [what the step changed](#what-a-step-changed) follows in the same string, one indented line per change, in Go terms. `State` holds the final state as the checker prints it, with the names a contract uses. Only a scenario fills `Final`, listing each object of the final state in Go terms; a `Model` check leaves it empty. A scenario can also report `panic` with no `Name`. If the state where it stopped breaks a rule, `Broke` names that rule. Read it with `errors.As`.

A `deadlock` has no `Name`. It means the run reached a state where a caller has not returned and no caller can take a step. With `Model.Sync` it can also mean a caller did what stops a Go program, such as unlocking a mutex nobody holds; `State` then has Go's message under `fatal error`. `Waiting` then has one line for each step such a caller is waiting to take, as in `Request waits at slot.go:46:3  <-s.retired goes on`. [Waiting and deadlock](#waiting-and-deadlock) says what is and is not reported.

A step inside a followed function or a function literal has the position of the line that ran there. These steps mark the way in and out:

| Step | Meaning |
|---|---|
| `call r.reserve` | The actor enters the function the call runs. The position is the call. |
| `return` | The actor leaves a function. Inside a followed function it goes back to the call. |
| `defer c.mu.Unlock` | A `defer` statement adds the call to the actor's deferred calls. |
| `deferred c.mu.Unlock / Release` | A return runs a deferred call. The position is its `defer` statement. |
| `run deferred r.publish` | A return enters a deferred followed call. For a deferred function literal the step reads `run deferred function literal`. |
| `deferred calls done` | Every deferred call of the function has run. The position is its closing brace. |

The simplest use of `defer` keeps two older steps instead: `defer release (register Release)` at the `defer` statement, and a `return` that runs the action. That is an actor whose function has one bound deferred call, with one action, outside a loop, and defers nothing in a function it follows or a function literal it calls. Each actor is judged on its own.

### `Conform`, `Run` and `Mismatch`

Declared in [`go2tla.go`](../go2tla.go) and [`results.go`](../results.go). [Checking a model against real runs](#checking-a-model-against-real-runs) says what they do.

```go
func Conform(t testing.TB, model Model, contract string, callers func() map[string]func(), runs ...Run)

func OneAtATime(order ...string) Run
func Interleave(turns ...string) Run

type Mismatch struct {
	Run              string
	Actor, Pos, Step string
	Message          string
	Steps            []string
}
```

- **`Conform`** runs the real code a model was read from and fails the test when the model does not allow what the code did.
- **`callers`** builds the objects of one run and returns each actor's call, with its arguments, under the actor's name. It is called once for each run.
- **`OneAtATime`** and **`Interleave`** each name one run. With none, `Conform` records one run for each actor going first.
- **`Mismatch`** is the error `Conform` reports for a run the model does not allow. `Actor`, `Pos` and `Step` say what the code did that the model cannot do, and `Steps` lists what was recorded before it.

### `type ErrorGuard`

Declared in [`go2tla.go`](../go2tla.go).

```go
type ErrorGuard struct {
	File, Function, Call string
	Conditions           map[string]string
	Refused              []string
}

func (g ErrorGuard) Predicate() (string, error)
```

`Predicate` reads an inline callback passed to `Call` inside `Function` and returns a TLA+ expression that is true when the callback returns an error. Use it when the function under check receives its guard as a parameter.

1. `Function` must contain exactly one call to `Call` with an inline function literal argument.
2. A block of the callback ends in a `return` of one value. Before that it may have `if` statements whose bodies follow the same rule. An `if` with an initializer or an `else` is rejected.
3. Every `if` condition must resolve through `Conditions`, with the same composition rules as `Model.Conditions`.
4. A returned value must be `nil` or be listed in `Refused`, as written in the source.

### Telemetry

A check can send traces and metrics of its own work to an OpenTelemetry collector over OTLP/HTTP. It is off unless `OTEL_EXPORTER_OTLP_ENDPOINT` is set, and `OTEL_SDK_DISABLED=true` turns it off again. While it is off, nothing is set up and nothing is sent.

```sh
OTEL_EXPORTER_OTLP_ENDPOINT=http://127.0.0.1:4318 OTEL_SERVICE_NAME=go2tla-perf \
  go test -count=1 ./examples/leaderelection
```

`OTEL_SERVICE_NAME` defaults to `go2tla`. The other `OTEL_EXPORTER_OTLP_*` variables, such as headers and timeouts, work as the OpenTelemetry Go exporters read them. The exporter speaks `http/protobuf` only. With `OTEL_EXPORTER_OTLP_PROTOCOL=grpc`, telemetry stays off, and `go test -v` shows a line that says why.

Each check is one trace. Its root span, `go2tla.check`, carries the scenario name, the rule names, and the size in bytes of the TLA+ staged for the checker: the generated modules, and the contract with every `.tla` file beside it. For a scenario it also carries the package count and the number of functions lowered. Under it are spans for each stage: `go2tla.load` (reading the package and running `go list -export`), `go2tla.typecheck`, `go2tla.lower`, with one `go2tla.lower.function` for each function body it walks, `go2tla.emit`, `go2tla.everystate` for each run of the checker, and `go2tla.parse_verdict`. A `Model` check has no load, type-check or per-function spans and no package or function counts: its `go2tla.lower` span covers that work and carries `go2tla.programs`, one for each actor. Each search's `go2tla.everystate` span carries the checker's status and its counts.

Each search sets these gauges, labelled `package` (the test binary's package), `scenario` and `status`: `go2tla.checker.states.generated`, `go2tla.checker.states.distinct`, `go2tla.checker.depth`, `go2tla.checker.queue`, `go2tla.checker.duration` (wall time in seconds) and `go2tla.checker.states.rate` (generated states per second). Prometheus names them `go2tla_checker_states_generated` and so on, with `_seconds` and `_per_second` on the last two.

The scenario name is the name of the test that called `Verify` or `ExpectViolation`. A direct call to `Check` is named after its contract, or `GoRules` when its rules are in Go. These test helpers flush the telemetry when the test ends. A program that calls `Check` outside a test calls `FlushTelemetry` before it exits.

`GO2TLA_CPUPROFILE` and `GO2TLA_MEMPROFILE` write pprof profiles of each check's generation: loading, type-checking, lowering and emitting, but not the checker run. The file name you give gets the test binary's package name and the scenario name before its extension, so `GO2TLA_CPUPROFILE=/tmp/cpu.pprof` writes `/tmp/cpu-leaderelection-TestNoSplitBrain.pprof`. A scenario that generates more than once gets `-2`, `-3` and so on. The memory profile is Go's `allocs` profile, which counts the whole process's allocations up to the end of that generation. While profiling, checks generate one at a time. Everystate has no profiling option of its own.

## The `go2tla` command

Install it with `go get -tool go.kenn.io/go2tla/cmd/go2tla` and run it as `go tool go2tla`. [Add a check to a repository you already have](adopting.md) walks through it.

| Command | What it does |
|---|---|
| `scan [-all] [DIR\|FILE]` | Lists the non-test functions under `DIR`, or in one file, that take a lock or use a sync type with a built-in meaning, and can be modeled. It finds a lock by the method names `Lock`, `RLock` and `TryLock`, and says what the Go types make of it: `locks p.mu (sync.Mutex)`, or `locks s.mergeLocks (not a sync type)` for a lock of the code's own. `-all` also lists the ones that cannot, with the reason. In a Git repository it reads tracked and untracked files and leaves out ignored ones. It always leaves out `vendor`, `testdata`, `node_modules` and directories whose names start with a dot. |
| `inspect [-follow CALL=FUNCTION] FILE [FUNCTION]` | Lists a function's calls, assignments, conditions, channel operations and `go` statements as the keys a model uses, and the sync types it uses as `Sync` entries, and names the function each call could follow. For a goroutine that runs a function literal it lists the literal's keys too. `-follow`, which may be repeated, also lists the function that call runs, with its keys spelled as the caller spells them. Without `FUNCTION` it summarizes every function in the file. |
| `init [-contract NAME] [-actors A,B] [-follow CALL=FUNCTION] FILE FUNCTION...` | Writes `NAME.tla`, `NAME.cfg` and `name_go2tla_test.go` beside `FILE`. One function is run by every actor. Several functions race, one actor each. `-follow` writes a `Follow` entry and offers the keys of the function the call runs. The test declares in `Sync` the built-in sync values it can follow, in a followed function too, spelled as the caller spells it. Without the types it declares nothing and lists the locks it found by name as a commented `Sync`. For a mutex or a `Once` whose sharing the types cannot tell, it writes both choices as comments. It refuses to overwrite a file and refuses a function it cannot model. A `go` statement a model must bind is written as a commented `Go` line with both choices, so the starter's first run stops on it at its line. |
| `doctor` | Prints which checker a check runs, its version, and where it came from, and fetches `go2tla`'s own copy if there is none. Fails only if there is no checker or it does not run. Prints a warning for another version in `EVERYSTATE_BIN`. It reads the checker's standard output only, so warnings a version manager prints on standard error do not confuse it. |

### `go2tla inspect`

When you write a [`Model`](#type-model) by hand, run `go tool go2tla inspect FILE FUNCTION` to get the exact keys and `Sync` entries to copy into it.

Here is the output of `go run ./cmd/go2tla inspect internal/engine/testdata/cache/cache.go cache.get`:

```text
cache.get  internal/engine/testdata/cache/cache.go:14

Calls (Model.Calls keys):
  "c.mu.Lock"                              line 15  (meaning from the Sync entry "c.mu")
  "c.mu.Unlock"                            line 16  (deferred; meaning from the Sync entry "c.mu")
  "load"                                   line 18

Sync types (Model.Sync entries):
  "c.mu": {Kind: go2tla.Mutex}             line 15  sync.Mutex, declared as cache.mu

Assignments (Model.Assigns keys):
  "c.value"                                line 18
  "c.loaded"                               line 19

Conditions (Model.Conditions keys):
  "!c.loaded"                              line 17
      or bind its part "c.loaded"
```

Each heading names the `Model` field it maps to, with every key spelled exactly as `Model` must spell it. `inspect` leaves out code that never runs, for example statements after a `return`, and binding it is an error.

When a call can be followed, `inspect` prints a `-follow` suggestion beside it. For an interface call, it offers every method of that name in the directory, and you pick the one your test runs. You cannot bind a call inside a larger expression; `inspect` flags it as nested.

Under `Sync types`, values you can declare in [`Model.Sync`](#go-sync-types) appear as map entries, and other sync values show the reason they have no built-in meaning. To include a [followed call](#followed-calls), pass `-follow CALL=FUNCTION`; `inspect` prints the followed function below the caller, with its keys spelled as the caller spells them.

## Binding rules

Every key is matched against the source as `gofmt` prints it.

What a name refers to comes from Go's type checker, `go/types`. Each file the generator reads is checked with the other files of its package: the files of its directory that the build includes and that declare the same package, and for a test file the test files of that package too. The build is the one the test runs in: the build tags, the tags `-race`, `-msan` and `-asan` add, and the cgo setting that the running test binary records, so `go test -tags=feature` reads the files that build includes, and `go list -export` reads its imports in the same build. The `go2tla` command, built for itself, takes the tags from `-tags` in `GOFLAGS`.

The check is lenient. A package whose imports cannot be found is still checked, and every name the check can resolve is used. A name it cannot resolve, such as a method on a type from a missing import, is treated as described where it matters below. Imported packages are read from the compiler's export data, which `go list -export` finds in the build cache or builds there, once per process for each directory. `go list` runs in the directory of the file being read, so import paths mean what its `go.mod` says, wherever the tool runs; outside any module, the standard library is still found. An import the check cannot read, because a module is missing from the cache or the toolchain cannot build a package, leaves names that depend on it unresolved, so a decision about them falls back to the rules for unresolved names. The fallbacks lean toward refusing a `go` statement and toward a parameter keeping its own name, so a missing import shows up as an error or an unbound key, not as code left out.

### Calls

- A bound call must have one place in the order of steps. It may be a whole statement (`r.supersede()`), the single value assigned, declared or returned (`release := r.acquire()`, `return f()`), a deferred call, or a whole condition, switch value or range operand (`if c.try() {`, `if !c.try() {`).
- A bound call nested in a larger expression (`foo(bound())`, `ok && bound()`) is an error.
- Several actions (`"enqueue": {"Submit", "Accept"}`) become one step each, so other actors can run between them.
- A key that matches no call in any selected function is an error. When the code has a call that ends in the same name, the error names it.
- A call to a named function or method changes nothing unless it is bound, followed or covered by `Sync`.
- A bound deferred call is added to the actor's deferred calls at its `defer` statement and runs when the function returns. A function may defer any number of calls. A return runs them newest first, and one with several actions runs them in order, one step each. A `defer` statement in a loop defers its call once for each trip. The loop's condition must be bound, as `range locks` or `i < n`, because a loop that can run any number of times would defer without limit and the checker's search would not end. A bound deferred call in a loop whose condition is not bound is an error that names the condition to bind.
- A deferred call to a named function or method also needs a binding, `Follow` or `Sync` to have an effect. A deferred function literal runs its body on return.

### Followed calls

`Follow` names the function a call runs. The actor steps through that function at the call and comes back where the function returns.

```go
Follow: map[string]string{
	"st.lookup": "issuer.lookup",
	"r.reserve": "resolver.reserve",
},
```

- The value selects a function as `Function` does. It is looked up in the caller's file and in the other Go files of that directory that are not tests and that the build includes. A name that fits functions in several files is an error that lists them. `"path/file.go:Type.method"` names a function in one file, in any directory.
- Following is one call at a time. A call that `Follow` does not name keeps its meaning: bound in `Calls`, or changing nothing.
- A followed call must have one place in the order of steps, as a bound call must. It may be deferred. It then runs when the function that deferred it returns.
- A call cannot be both in `Calls` and in `Follow`. A `Follow` key that matches no call is an error.
- The followed function must be one the generator can model. The error lists every construct that is not.
- The deferred calls of a followed function run when it returns, before the caller goes on.
- A function followed from two call sites is stepped through at each.
- A function cannot be followed into itself, directly or through other functions. Limit the `Follow` key to the function that makes the first call, as `"start: c.retry": "counter.retry"` does. The call the function makes to itself is then not followed, and may be bound in `Calls`.
- The model does not carry a function's result back to the caller. Bind the condition that tests it, as [`callees_test.go`](../internal/engine/callees_test.go) binds `"r.reserve(st)"` to what `reserve` recorded in the contract.
- In a deferred call that a followed function makes, a parameter that stands for a variable of a caller further out keeps its own name. A followed `s.close()` that defers `s.release()` reads `release` in its own names, so bind those keys by its function, as `"server.release: r.mu.Unlock"`. Whether that caller passed something else that changes the variable before the deferred call runs is not followed.
- A call that passes an address into a variable, `&x` or `&x.f`, and also passes that variable, or a field of it, as the receiver or another argument gives the function two names for one variable, and it could change one through the other: `helper(x, &x)`, `helper(s.f, &s.f)`, `x.take(&x)` with a value receiver. Following it is an error; bind the call in `Calls` instead, or for a function literal called in place, move it into a named function first. A pointer passed with an address into what it points at, `s.fill(&s.buf)` with a pointer receiver or `helper(p, &p.f)`, is followed: both see the same storage. A pointer passed with its own address, `helper(p, &p)`, is refused, because the function can replace the pointer. A pointer to a variable held anywhere else, as in a field, is not tracked: there is no alias analysis.

Inside a followed function, its receiver and parameters are spelled as the caller spells what it passed. `reserve` names the issuer `state`, and `get` calls `r.reserve(st)`, so the lock `reserve` takes has the key `st.mu.Lock`. One key therefore names one thing in every function the actor runs.

- A parameter whose type is a pointer, map, slice or channel, also through a named type such as `type locks map[string]bool`, takes the caller's spelling when the call passes a variable or a field of one: `st`, `c.mu`, `&c.mu`, `c.items`. So does a pointer receiver. What the function reads and writes through it is what the caller passed. Passed `&x`, the function's `*p` is spelled `x`. A deferred call runs later than Go reads its arguments, at the `defer` statement, so its parameter takes the caller's spelling only when that spelling still names the same thing when the call runs. The argument must be a variable the caller owns, a local or a parameter of its own: not a field or an element, which anything may replace, nor a name an earlier call spelled as one, nor a parameter that itself took the spelling of a caller further out, nor a package variable, which other code may assign, nor a variable declared inside a loop, which is new storage on each turn. And the caller must never assign it again, nor take its address anywhere else, with `&` or a pointer-receiver method, through which other code may assign it, unless the call itself passes its address, as `&x` or a concrete value passed to a pointer receiver; an address names the variable however it is assigned. A value of an interface holds what it was assigned, so it is not passed by address. Any other parameter of a deferred call keeps the function's own name, and `inspect -follow` lists the key to bind.
- A method promoted from an embedded field runs on that field, through as many embedded fields as the type check finds: `d.lock()` followed to `Base.lock` spells `b.mu` as `d.Base.mu`.
- Any other parameter holds a copy made at the call. It takes the caller's spelling only when the call passes one of the caller's own variables by itself, the function writes nothing through it, and the call is not deferred. Nothing can then change the variable while the function runs.
- A copy of shared state keeps the function's own name. In `late(st.on)` the state can change after the call, and in `defer f(st.on)` Go reads the argument at the `defer` statement. A condition on such a name is not the caller's condition. Bind it by the function's name, or leave it to be explored both ways.
- A parameter whose type the check could not read, as one from a missing import, counts as a copy unless its type is written as a pointer, map, slice or channel.
- Go's `true` and `false` are spelled as written, so `if done` in a function passed `true` is a known branch. A variable named `true` or `false`, in the function or in another file of the package, is a value like any other.
- A name keeps the function's own spelling when the call passes anything else, such as the result of another call, or when the function assigns to the name or takes its address, through which it may be assigned. `go2tla inspect -follow` prints the spelling to bind.
- In `Type.method(x)` and `(*Type).method(x)` the first argument is the receiver.
- A name keeps its own spelling when the caller's spelling is a name the function already uses for something else, a variable of the package included.
- A field key of a struct literal, `fetchJob{state: state}`, and a label keep their names.
- The spelling carries through every level: a function that is followed passes its caller's spelling on to the functions followed from it.
- A function literal that a `go` statement in a followed function starts cannot read a parameter that took the caller's spelling. The goroutine can run after the call returns, when the caller's variable may hold something else, and a second call can pass something else again. Generation fails with an error that names the parameter. Bind the call in `Calls` instead of following it, or give the go statement an empty list in `Go` to leave the goroutine out. The same holds for a parameter of a function literal called in place; move that literal into a named function to bind its call. A goroutine literal that reads a parameter keeping its own name, the function's own locals, or variables of the package is supported.
- A receiver or parameter that keeps its own name stands for what that one call passed. A function called through a method value, as `lockA := a.lock; lockA()`, keeps its receiver's name.

A function's own variables are not the caller's. A `Calls`, `Follow` or `Assigns` key that names one variable in one function and another variable in a function the same caller runs is an error. The error gives the key to write instead, limited to one function: `"issuer.lookup: ok"`. `Conditions` keys are not checked this way.

One function run twice can be passed two different things under one spelling: `lock(acct)` passed `l.from` in one function and `l.to` in another, `touch(first())` and `touch(second())`, or `lockA()` and `lockB()` for two method values of `Account.lock`. A key limited to the function would still bind both, so a binding of it is an error. So is a key for two functions of one name, such as `get` in two packages. Give what the callers pass different names, or bind the call to `lock` instead of following it.

A function literal called in place, `func() { ... }()`, is always stepped through, and needs no `Follow` entry. So is a deferred one, `defer func() { ... }()`, which runs when the function returns. Its parameters are spelled as the call passes them, by the rules above. Its steps and keys belong to the function that holds it.

### Assignments

- A bound assignment runs its actions after the calls on the same statement, because Go evaluates the right side first.
- A bound key or value of a `range` statement runs its actions at the start of each iteration.
- A key for the whole statement comes before a key for its left side, and runs once for the statement. It binds every statement spelled that way in the functions a caller runs. The same read in two helpers, such as `key, ok := st.keys[kid]`, is one key. Limit it to one function to bind one of them.
- One name can be two variables, such as an `ok` declared again in an inner block. A left-side key that matches assignments to both is an error, because one action would mix what each holds. Bind the whole statements instead. When the two variables are in two functions, one of them followed from the other, limit the key to one function instead. The same care applies to `Conditions`, where it is not checked: `"ok"` gives every `ok` in the function one meaning, and an `if` with an initializer can be told apart by its `"<init>; <cond>"` key.
- A `var` declaration without a value is not an assignment.
- A key that matches no assignment in any selected function is an error.
- Bind a local when it holds what the caller read from shared state. The action records the value, and a later condition can test what the caller saw.

### Conditions

1. For `if init; cond`, the key `"<init>; <cond>"` is tried first. Use it to tell one `err != nil` from another.
2. Otherwise a key for the whole condition is used when there is one. The condition is then one read of the state. The constants `true` and `false` are never looked up, so `inspect` does not offer them as keys.
3. Otherwise the condition is read as Go reads it, one operand of `&&` and `||` at a time, left to right, stopping as soon as the result is known. Each operand is a step of its own, so another actor can run between two reads. An operand is resolved by its key. `!x` reverses `x`, parentheses are removed, and `true` and `false` are known. An operand that does not resolve is explored both ways.
4. A condition in which no operand resolves is one branch, explored both ways.
5. A case of a switch on a value is keyed as the comparison it stands for. `case "stop":` under `switch kind` has the key `kind == "stop"`.
6. A `for` condition is keyed like any other. A range loop has the key `range <operand>`, such as `range conns`. Its expression is true while the loop takes another element.
7. An unbound loop runs any number of times.
8. An unused key is not an error.

### Channel operations

A channel has no meaning of its own in the model. The generator reads syntax only, so it cannot tell a buffered channel from an unbuffered one, or a signal from a queue. You say what the channel is in the contract, the way `Acquire` says what a lock is.

```tla
\* l.slots holds one token. A send waits while it is full.
Put(self) == tokens = 0 /\ tokens' = 1 /\ UNCHANGED working
Take(self) == tokens = 1 /\ tokens' = 0 /\ UNCHANGED working
```

```go
Sends:    map[string][]string{"l.slots": {"Put"}},
Receives: map[string][]string{"l.slots": {"Take"}},
```

- A step that runs an action exists only in states where the action can happen. `l.slots <- struct{}{}` bound to `Put` waits while `tokens = 0` is false. This is how a receive blocks.
- A bound receive must be the whole of what a statement evaluates: `<-ch`, `v := <-ch`, `v, ok := <-ch`, `var v = <-ch`, `return <-ch`, the value another statement sends (`out <- <-ch`), a whole condition (`if <-ch {`), or the receive of a select case. A bound receive anywhere else is an error.
- A bound receive runs after the bound calls of its statement and before the bound assignment that stores the value. A bound send runs after the bound call or receive that produces the value it sends.
- Several actions become one step each. The first decides when the operation can happen.
- A channel operation that is not bound never waits and changes nothing.
- `Closes` binds `close(ch)` by its channel. The close must be a whole statement or deferred. A deferred close is one of the function's deferred calls, and runs at its return. `Calls["close"]` still binds every close in the function, and binding one close both ways is an error.
- A receive from a closed channel does not wait in Go. The action must say so, as `Pass(self) == open /\ UNCHANGED vars` does for a channel that is only ever closed.
- One name can be two channels, such as a `done` declared again in an inner block or in the function literal of a goroutine. A key that matches operations on both in one function is an error, because a wait on one would be let through when the other is ready. Sends, receives, closes and range loops on one spelling count together, and `ctx.Done()` on two variables named `ctx` is two channels. A `Go` key whose callee starts with two variables of one name, such as the `w` of `w.Run`, is an error for the same reason.
- A key that matches no operation of its kind in any selected function is an error. When the operation is only in code that never runs, such as a statement after a `return`, the error says so, and `inspect` does not list it. When it is only in a function literal that a `go` statement starts and `Go` leaves out, the error says that instead. A `Calls` or `Follow` key reports both cases the same way.

#### `select`

- Each case is a step from the `select` to the case's statements. A case whose send or receive is bound can be taken only when its first action can happen, and runs it. The rest of its actions and the bound assignment of `case v := <-ch` follow as steps of their own.
- A case that is not bound can always be taken. Leave `case <-ctx.Done():` unbound to let the caller give up at any time, or bind it to an action that is never enabled to model a caller that never gives up.
- `default` can be taken only when no bound case can. It is written as `~ENABLED Action(self)` for the first action of each bound case. With no bound case the default can always be taken.
- Without a `default` the caller waits until a case can be taken.
- A bound call inside a case, such as the `ctx.Done` of `case <-ctx.Done():` or the `f` of `case ch <- f():`, is an error. Go evaluates it to choose a case, so it has no step of its own. Bind the channel, `"ctx.Done()"`. A bound receive that is the value a case sends is an error for the same reason.
- `select {}` with no cases is rejected, because the caller would never return.

#### `range` over a channel

The source does not say whether `for x := range ch` ranges over a channel. The loop has a key of its own in `Receives`, `range ch`, which makes each turn a receive. The turn then waits until the first action can happen, and runs it. The same key in `Conditions` says when the loop takes another turn, which for a channel is until it is closed and empty.

```go
Receives:   map[string][]string{"range c.jobs": {"Take"}},
Conditions: map[string]string{"range c.jobs": `queued = 1 \/ ~closed`},
```

Without the `Receives` entry the loop never waits. Without the condition it can end at any time. The channel's own key, `"c.jobs"`, binds `<-c.jobs` and does not touch a loop, so a slice of the same name in another function stays a plain loop. Binding `"c.jobs"` when the function only ranges over it is an error that names the loop's key. A loop with two variables is not over a channel. The key does not bind it, and a key that matches only such loops is an error.

### Go statements

`Go` names the actors a `go` statement starts. Those actors are idle until the statement runs.

```go
Actors: []string{"First", "Second", "Refresh1", "Refresh2"},
Processes: map[string]go2tla.Process{
	"Refresh1": {File: file, Function: "reader.refresh"},
	"Refresh2": {File: file, Function: "reader.refresh"},
},
Go: map[string][]string{"r.refresh": {"Refresh1", "Refresh2"}},
```

- The key is the callee as written. Each actor needs a `Processes` entry for the function it runs, because the generator does not follow the call.
- A key belongs to the `go` statements of one function. When two selected functions have a `go` statement with the same key, name the function in each key, as in `"front.start s.run"` and `"sched.start s.run"`. The two may start different code under one spelling, so a shared key is an error. Two functions of one name in two files cannot be told apart and cannot both be bound in one model.
- Each run of the statement starts the next actor that is still idle. A statement that runs when none is left fails the check with the invariant `EveryGoStatementStartsANamedActor`, which `Check` adds. Name one actor for each goroutine the scenario can start, or bind the loop or branch around the statement so it runs no more often.
- An actor that no run starts stays idle, and the check can still pass. An actor that no run could start is an error: its `go` statement is only in code run by actors that are never started themselves.
- A goroutine that runs a function literal has the key `"func"`. Its actors run the literal's body, so they take no `Processes` entry. A second literal in the same function is `"func#2"`, counted in source order. A literal that another goroutine's literal starts is counted with the rest.
- A `go` statement must be bound when its goroutine may run code the model reads. Unbound, it is an error that names its position and both ways out: name the actors it starts, or write `Model.Go[key] = []string{}` to say it starts nothing modeled. `Check` wraps that error in `ErrUnboundGo`.
  - A callee may run code of this package when the type check says it is a function or method the package declares, including a generic one, a method expression and a method promoted from an embedded field. A method of an interface runs whatever the value's dynamic type has, so it counts when the package declares a method of that name. A callee the check could not resolve counts when the package declares a function or method of its name. The callee's body is not read. A function or method of an imported package, and a function value held in a variable, a parameter or a field, are left unbound without an error, and start nothing. For an external test package, the package under test, which the same directory declares, counts as this package, including what its `export_test.go` files add.
  - A function literal must be bound when the actor that would run it does bound work: a bound call, assignment, channel operation, call on a `Sync` value or `go` statement, in the literal, in a literal it calls in place, or in a function it follows. A `go` statement there that must be bound counts too. The literal is read as its actor would read it, so a called literal's parameters are spelled as the call passes them.
  - An empty list starts nothing. It adds no actor and no invariant.
  - An actor that `Processes` gives the same function does not stand in for the go statement, which may start it any number of times.
- An actor in `Go` must be listed in `Actors`, and can be listed in `Go` once.
- A `Calls` key does not match the callee of a `go` statement, because that call does not run in the caller's order of steps. Binding such a callee in `Calls` with the statement unbound is an error that points to `Go`.

### Waiting and deadlock

A caller that waits for a step that never becomes possible stops the run. When no caller can take a step and one of them has not returned, `Check` returns a `Violation` with the status `deadlock`. This is how a goroutine left waiting on a channel shows up.

The checker reports this only when every caller is stuck or has returned. A caller that waits for ever beside one that never stops, such as a server loop with an unbound case, is not reported.

A caller that is meant to wait for ever, such as a worker that ranges over a channel nobody closes, needs a way out in the model or it is a deadlock. Leave its loop condition or one `select` case unbound.

## Go sync types

A value listed in `Model.Sync` gets Go's meaning from the generator. The generated module holds its state in variables of its own, so the contract's `vars`, `Init` and `UNCHANGED` lists never mention it. A value that is not listed keeps the rule for any other call: it changes nothing unless bound.

```go
Sync: map[string]go2tla.Primitive{
	"c.mu": {Kind: go2tla.Mutex},
},
```

### What has a built-in meaning

| Go type | `Kind` | Calls | Meaning in the model |
|---|---|---|---|
| `sync.Mutex` | `Mutex` | `Lock`, `Unlock`, `TryLock` | `Lock` waits until the mutex is free. `Unlock` frees it, whoever holds it, as Go allows. `TryLock` takes it if it is free and returns whether it did. |
| `sync.RWMutex` | `RWMutex` | `Lock`, `Unlock`, `TryLock`, `RLock`, `RUnlock`, `TryRLock` | Readers hold the lock together and a writer holds it alone. `Lock` is two steps: it shuts out other writers and new readers, then waits for the readers inside to leave. So a caller that takes the read lock twice can deadlock behind a waiting writer, as in Go. |
| `sync.Once` | `Once` | `Do` | The first caller runs the function. A caller that arrives while it runs waits, and every later caller goes on at once. |
| A variable that holds the result of `sync.OnceFunc`, `sync.OnceValue` or `sync.OnceValues` | `Once`, keyed by the variable's name | The call itself, as `loadSettings()` | The same as `Once.Do`. A package variable is one `Once` for every caller. A local is one for each caller, because each call of its function makes its own, and a `Name` or `ByActor` on it is an error. |

Every object starts as Go's zero value: unlocked, not done.

`Once.Do`, and a call of a variable that holds a function made by `sync.OnceFunc`, choose which caller runs the function. To say what the function does, bind the same callee in `Calls`, as in `"c.once.Do": {"BeginDial", "EndDial"}` or `"loadSettings": {"Load"}`. Those actions run only for the caller that runs the function, between the steps that start and finish it. Any other built-in call that is also bound in `Calls` is an error.

Unlocking a mutex nobody holds, and `RUnlock` with no reader inside, stop a Go program. The model stops too: no caller takes another step, and the checker reports a deadlock whose last step is that call. The final state has Go's message under `fatal error`, such as `"sync: unlock of unlocked mutex"`. An `Unlock` of an `RWMutex` whose writer still waits for readers is reported the same way. Go does not stop there, but that writer then waits for ever, because `RUnlock` no longer wakes it.

### Where a value must be

The model keeps one state for each value, so a value must be one the code cannot swap for another while the model runs. The check follows a mutex or a `Once` at a fixed place:

- a package variable, or
- a pointer receiver or pointer parameter that points to a struct,

followed only by fields held by value, embedded ones included, ending in the value. `s.mu`, `s.state.mu`, `registry.mu`, `mu`, and an embedded mutex locked as `g.Lock()` are all at a fixed place.

`Sync` gives a value its meaning in two places: the function an actor runs, and the methods it calls directly on its own receiver, as `s.prune()` from a method of `s`, and on through methods those call on theirs. There, the actor's own receiver and parameters are your statement that the actors share what they point to: two actors that run `(*server).start` start on one server. A method with a value receiver holds a copy, as Go makes one, so once the chain passes through one, a value reached from the receiver of a method it calls is refused, naming that call. A package variable is the same value whatever receiver reaches it, so it is followed through the whole chain. A function literal is the code around it, but its parameters hold whatever its call passed, so a value reached from one is refused. A function literal a `go` statement starts shares the receiver and parameters of the function around it with the actor that runs that function, when no `Follow` entry runs that function too. When one does, a value it reaches from them is refused, naming the entry, because a call can pass each caller's own value. A `Sync` value the walk reaches through any other followed call is refused, naming the call: a function a call runs, as `help(&s.state)`, a method on another variable, a method through an interface, a method promoted from an embedded field, a method expression, and a call through a function value or a field that holds one. Bind such a call's effects by hand in `Calls`, or follow it without `Sync`.

Anything else is refused, with an error that names the expression and says to bind its calls to actions in `Calls` instead. `Generate` and `Check` return it as a `*SyncPlaceError`.

| Shape | Reason the error gives |
|---|---|
| A pointer after the root, as `s.inner.mu` where `inner` is a `*state` | `s.inner is a pointer, so what it points to can change` |
| An embedded pointer, as `o.mu` where `o` embeds `*state` | `the embedded field state is a pointer, so what it points to can change` |
| A pointer to the value itself, as a field, a variable or a parameter `m *sync.Mutex` | `m is a pointer to a sync.Mutex, so the sync.Mutex it reaches can change` |
| An element of a map, a slice or an array, as `s.locks[key]` | `s.locks is a map of *sync.Mutex, so which value a call reaches depends on the index` |
| A local variable, as `var l sync.Mutex` | `l is a local variable, which a call can make anew` |
| A receiver or parameter passed by value | `s is passed by value, so each call works on a copy of its own` |
| A call result, as `s.get().mu` | `s.get() is the result of a call` |

A variable that holds a function made by `sync.OnceFunc`, `OnceValue` or `OnceValues` is followed when it is a package variable, or a local declared outside any loop in the function that calls it, and when every use of it in the package is a direct call outside any function literal. Its identity is its Go object, so no spelling is involved. Anything else is refused, naming the use:

| Use | Reason |
|---|---|
| A struct field that holds one | `h.release is a struct field that holds a function made by sync.OnceFunc, OnceValue or OnceValues, and a field can be replaced through any value that holds it` |
| An assignment to the variable | `reassigned is assigned, which replaces the function` |
| `&v` | `addressed has its address taken, so it can be replaced through it` |
| Passing it to a call | `passed is passed to a call, which can keep it or run it` |
| A use in a function literal | `captured is used in a function literal, which can run it at any time` |
| A local declared in a loop | `do is declared inside a loop, so Go makes a new one on each pass` |
| A local of a function a call runs, which the walk follows | `do is declared in a function the caller runs through a call, so Go makes a new one on each call` |

A function a call returns, as in `f := newCleanup()` where `newCleanup` returns `sync.OnceFunc(...)`, reaches its caller as a plain function. Its calls are bound by hand.

### Writes that replace a value

In every body the walk enters, the check refuses a write that can give a followed value a new one, with a `*SyncWriteError`, with a `Name` too:

- an assignment whose target holds a declared `Kind`'s Go type by value, or points to a value that does, as `s.state = state{}`, `*b = onceBox{}` or `s = other` for a pointer receiver `s`;
- an assignment whose target's type has a type parameter, as `*b = box[T]{}` in a followed generic function;
- a declaration of such a value inside a loop, or in a function the walk enters through a call.

Every type on the way to a followed value holds it by value, so these writes are every write the walk can see that changes which value a key reaches. Types match by package path and name, so a function in another file of the package agrees, and a `Mutex` of another package that is named `sync` is not a `sync.Mutex`: a key whose calls reach one is refused. A sync value is one value: a `sync.Once` holds a mutex of its own, which is not a mutex the code declares. Code the model does not walk, such as a call that is not followed, is not read, as for any unbound call.

`go2tla init` leaves a refused value out of `Sync`, lists its calls in `Calls` to bind by hand, and writes the reason as a comment.

### Sync values the checker cannot follow

The shapes the check refuses are likely bugs of their own: which mutex or `Once` a call reaches can change while the program runs. `go2tla scan` prints those outside test files after the functions that take a lock, with a count by kind, and the [lint plugin](#golangci-lint-plugin) reports them for all code. Both, and the refusals above, use one set of rules in [`internal/syncshape`](../internal/syncshape/syncshape.go), so their texts agree.

A hazard is:

- a field, a variable or a parameter whose type is a pointer to a `sync.Mutex`, `sync.RWMutex` or `sync.Once`, in a named or an anonymous struct, named or not;
- a map, a slice or an array of those, or of the values themselves;
- a function made by `sync.OnceFunc`, `OnceValue` or `OnceValues` held anywhere but a variable the check follows: a struct field, a returned value, or a variable that is reassigned, has its address taken, is passed, is used in a function literal, or is declared in a loop;
- an assignment that overwrites a sync value in place, as `s.mu = sync.Mutex{}` or `*b = onceBox{}`, a name `:=` assigns again, and a range loop that assigns with `=`.

A use in a test file is not reported: the list is of the package's own code.

A pointer to a struct that holds a mutex is not a hazard: a receiver or parameter of that type is where the check starts. Each hazard comes with what to do instead: hold the value by value in a field of the type that owns what it guards, hold a function made by `sync.OnceFunc` in a package variable or a local that is only called, or bind the calls by hand.

### What does not

`inspect` lists these with the reason, and `init` writes the reason beside the call. Their calls can still be bound to contract actions.

| Go type or call | Why |
|---|---|
| `atomic.Bool`, `singleflight.Group` | Only a mutex or a `Once` has a built-in meaning. Bind the calls to actions. |
| `sync.WaitGroup` | The count is not modeled. Bind `Add`, `Done` and `Wait` to contract actions, as for any call. A bound call waits until its action can happen, so `Wait` waits for the actors `Go` starts, as [`TestWaitGroupWaitIsABoundCallThatWaits`](../internal/engine/channels_test.go) shows. |
| `errgroup.Group`, `sync.WaitGroup.Go` | Their `Go` method starts a goroutine inside the package, which no `go` statement in the code shows. Bind their calls to actions. |
| `sync.Cond` | `Wait` blocks until another goroutine signals, and unlocks the condition's mutex while it waits. The model does not follow that, so in a function that calls `Wait` anywhere, in a function literal too, a mutex is not offered, and declaring one is an error. A `Wait` in a function the caller follows is not seen from the caller, so do not declare a mutex the caller holds across that call. |
| `sync.RWMutex.RLocker` | It returns the read lock as a value, which the generator does not follow. |
| `atomic.Int32`, `Int64`, `Uint32`, `Uint64`, `Uintptr`, `atomic.Pointer`, `atomic.Value`, and the functions of `sync/atomic` such as `atomic.AddInt64` | The model has no numbers or pointers of its own. |
| `sync.Map`, `sync.Pool` | Their contents are not modeled. |
| `sync.Locker` | An interface, so the type behind it decides what `Lock` means. |

### Results in branches

`TryLock` and `TryRLock` return a `bool`. When the call is the whole condition, as in `if !j.mu.TryLock() {`, the branch follows what the call returned. Binding that condition in `Conditions` as well is an error.

A local also carries the result to a later branch when the result is all it ever holds, as in `locked := j.mu.TryLock()`. A local that is also assigned something else is left unbound, so a branch on it is explored both ways. So is a package variable, and a local declared without a value, as in `var locked bool`, because the declaration sets it to `false` each time it runs. So is a variable a function literal shares with the function around it, because another goroutine can write it between the attempt and the read.

A call that changes its object must be one step in the order of steps, by the rule for [bound calls](#calls). `if j.ready && j.mu.TryLock() {` is an error, and so is a call in a `select` case, as `case ch <- j.mu.TryLock():`, because Go evaluates it before it chooses a case.

### Which value a key means

A key names a receiver as written, and each method called on it is taken by its Go name. The Go types decide only what kind of value a key is. Which values are one is the author's to say: the check never joins two spellings, and never splits one.

- **Two expressions, one value.** Give the entries one `Name`. `"c.mu": {Kind: Mutex, Name: "counter.mu"}` and `"st.mu": {Kind: Mutex, Name: "counter.mu"}` are one mutex. So are `"c.mu": {Kind: Mutex}` and `"st.mu": {Kind: Mutex, Name: "c.mu"}`. The types do not check a `Name`. It is your statement about the code, like a `Calls` binding, and a control test is what shows it is right.
- **One expression, a value per caller.** `ByActor` names the object for each actor: `"s.mu": {Kind: Mutex, ByActor: map[string]string{"Open": "Server.mu", "Close": "Session.mu"}}`. Use it for a lock per request or per key. An actor without an entry uses `Name`, or the key.
- **One expression the types place in more than one value.** `s.mu` in `Server.open` and in `Session.close`, or `c` that embeds a mutex in two types, is refused with an error that names the places and both choices: `Name` for one value the callers share, and `ByActor` for one value each. This holds for every kind, because either guess can take behaviors away: one mutex for two adds exclusion Go does not have, and two for one lets a `TryLock` succeed that Go fails. `go2tla init` writes both choices as comments under the entry, and the starter's first run asks which.
- **How the types place a value.** A value is known by its root and the fields after it: the type of a receiver or parameter, or the package variable. An entry with `Name` or `ByActor` is not asked about.

A counterexample shows each object under its `Name`, or its key, such as `Server.mu="Open"` or `c.mu="First"`. A local holder shows one object for each declaration and each caller, as `cleanup (line 12, column 2) of First`.

A `Sync` entry that matches no call in any selected function is an error.

### How a value is identified

Spelling cannot tell a `sync.Mutex` from another type with a `Lock` method, so recognition uses the Go types. `inspect` and `init` load the package that holds the file with `go/packages`, which runs `go list`. Every file of a package that one load reads shares its types. The load is of the build the code under check runs in, with the build tags the walk reads files by, so `go test -tags=feature` confirms the types that build declares. Each call of `Generate` or `Check` loads the packages it reads once, and the next call loads them again, so it reads the package, what it imports and `go.mod` as they are then.

`Generate` and `Check` read the model as declared, and then confirm it against the same types. A value declared `Mutex` whose `Lock` belongs to another type is an error, whether that type is a `sync.RWMutex` or a type of your own. The types also place each receiver, which the check uses only to ask about a key in more than one place, as [Which value a key means](#which-value-a-key-means) says.

`Sync` needs the Go types of what it reads. A declared call whose method the types do not resolve, and a write in a body the walk enters whose target's type they do not resolve, are each refused with the package's first type error. Nothing is taken as declared. A package that type-checks only in part is fine when those types resolve. A test file is loaded with its package's tests. A file copied into a temporary directory for a control is loaded on its own, so it must resolve those types alone.

A model without `Sync` still uses Go types to resolve calls, as described in [Binding rules](#binding-rules).

Loading costs time once per package in each call of `Generate` or `Check`.

`go2tla scan` loads every package under its directory in one run, or the one package that holds a file it is given. A file the load did not cover, such as one built only for another operating system, is read from syntax: its locks are found by method name, and a function there that only uses a `Once` is not listed. `scan` says how many files it read that way.

### Reading a value's state from the contract

`Check` writes a module `GoSync` beside the generated one. It declares the variables and defines `GoSyncState(name)`, the state of the value a test names. A contract that needs that state extends the module:

```tla
EXTENDS GoSync
\* s.cur = 0
WriteCur(self) == unlockedWrite' = (unlockedWrite \/ GoSyncState("s.mu") # self)
```

The name is the entry's `ByActor` name, else its `Name`, else its key. A name the model does not declare stops the check with the checker's error. A contract may read this state and must not change it. A file named `GoSync.tla` beside the contract is an error while the model has `Sync`.

| `Kind` | `GoSyncState(name)` |
|---|---|
| `Mutex` | The actor that last took the lock, or `""` when it is free. |
| `RWMutex` | `[writer, waiting, readers]`: the writer or `""`, whether that writer still waits for readers to leave, and the number of readers inside. |
| `Once` | `[running, done]`: the actor running the function or `""`, and whether it has returned. |

### Limits

- `Once.Do`, a call of a variable that holds a function made by `sync.OnceFunc`, and a writer's `RWMutex.Lock` take several steps and cannot be deferred. Any other built-in call can, alongside the function's other deferred calls.

## Checks written in Go

A `Scenario` is a check whose callers are Go functions. The tool reads the code they run and keeps the values it touches in state of its own, so the check has no `Calls`, `Assigns` or `Conditions`, and the rule can be written in Go or in a TLA+ contract. It reads a part of Go. [What it reads](#what-a-scenario-reads) lists it.

```go
// in package counter, beside the code it checks
func TestLostUpdateNeedsTheLock(t *testing.T) {
	check := go2tla.Scenario[*counter]{
		Setup: func() *counter { return &counter{} },
		Actors: map[string]func(*counter){
			"First":  (*counter).add,
			"Second": func(c *counter) { c.add() },
		},
		Contract: "Count.tla",
	}
	check.Verify(t)
}
```

- **`Setup`** builds what the callers share and returns it. It runs once, alone, before any caller.
- **`Actors`** names the callers. Each takes what `Setup` returned and runs once. A caller is a function literal, a declared function, or a method written as `(*counter).add`.
- **`Rules`** states the rules in Go. See [Rules in Go](#rules-in-go).
- **`Reached`** names states the check must come to, written like `Rules`. See [States a check must reach](#states-a-check-must-reach).
- **`Contract`** is the path of a TLA+ contract that states the rules instead, with its `.cfg` file beside it. A check needs `Rules` or `Contract`, and refuses both.
- **`FollowLibrarySource`** lets checks with Go rules read some simple library functions. It defaults to false. See [Following library source](#following-library-source).
- **`Stubs`** stands in for calls the tool cannot read. See [Stubs](#stubs).
- **`Verify`, `ExpectViolation`, `Check` and `Generate`** are methods of the scenario, and mean what the functions of those names mean for a `Model`. `MaxStates` applies. `Check` can also return `*Unreached` when the rules hold and a state in `Reached` is never reached. Where the rules hold, `Verify` logs the [conditions that only went one way](#conditions-that-only-went-one-way).
- **`SourceScenario{File, Setup, Actors, Contract}`** names the same functions by name, for code the test binary does not build, such as a fixture under `testdata`. `File` is any Go file of the package.

The functions are never called. The tool asks the Go runtime where each function value's code is and reads that code.

- The test must be in the package under test, so its functions reach unexported fields. A scenario in a package named `x_test` is an error.
- A function literal that reads a variable of the test around it is refused, because the tool does not run the test and cannot know what the variable holds. Write the value in the literal.
- Two function literals that start on one line are refused, because the runtime does not say which one a value came from. So are a method value such as `c.add`, a generic function, and a literal of an `init` function. A literal in the value of a package variable is read, as in `var rules = map[string]func(*box) bool{...}`, which several checks of a package share: the runtime names no variable for it, so the tool finds it by its line among the package variables of its file.
- A method declared on an alias of a pointer type, as `type P = *T` with `func (p P) m()`, is refused. Declare it on `*T`.
- With `go test -trimpath`, the tool uses `go list` to find the package directory in the main module and reads the file there. The functions must belong to one package, which can be another package in the same module. A missing file, an ambiguous import or a line directive in a function the scenario names is an error.

### Steps

The checker switches callers only at a synchronization point: a call on a sync type, or a channel operation. The code from one such point to the next is one step, and the checker never sees a state inside it.

**A scenario assumes the code has no data race, and does not check it.** Go's memory model makes a program without data races behave as some interleaving of its synchronization operations, which is what lets a step be this large. `go test -race` reports a race only on a schedule the tests run, so a race the tests never trigger can let a scenario pass.

A control therefore keeps every read and write under the lock. To show that a lock matters, let go of it between the read and the write. Removing it would make the read and the write one step, and the control would pass:

```go
func (c *counter) addRelocked() {
	c.mu.Lock()
	n := c.n
	c.mu.Unlock()
	c.mu.Lock()
	c.n = n + 1
	c.mu.Unlock()
}
```

With the rule `Counted == GoDone("First") /\ GoDone("Second") => goHeap[goRoot]["n"] = 2`, two callers of `addRelocked` give this counterexample. The lines under a step say [what it changed](#what-a-step-changed).

```text
go2tla: invariant Counted violated after 9 steps
   0  Initial state
   1  First  counter.go:23:1  starts; Second  counter.go:23:1  starts
          First enters counter.addRelocked(c: counter)
          Second enters counter.addRelocked(c: counter)
   2  First  counter.go:24:2  c.mu.Lock
          counter.mu: unlocked -> locked by First
          First's n is 0  (counter.go:25)
   3  First  counter.go:26:2  c.mu.Unlock
          counter.mu: locked by First -> unlocked
   4  Second  counter.go:24:2  c.mu.Lock
          counter.mu: unlocked -> locked by Second
          Second's n is 0  (counter.go:25)
   5  Second  counter.go:26:2  c.mu.Unlock
          counter.mu: locked by Second -> unlocked
   6  First  counter.go:27:2  c.mu.Lock
          counter.n: 0 -> 1  (counter.go:28)
          counter.mu: unlocked -> locked by First
   7  First  counter.go:29:2  c.mu.Unlock
          counter.mu: locked by First -> unlocked
          First returns
   8  Second  counter.go:27:2  c.mu.Lock
          counter.mu: unlocked -> locked by Second
   9  Second  counter.go:29:2  c.mu.Unlock
          counter.mu: locked by Second -> unlocked
          Second returns
final state:
      counter {n: 1}
```

A step is named by the synchronization point it starts at. The one step that no caller takes is `a Done channel closes`. It closes a channel that the check made up for the `Done` method of [an interface](#calling-a-method-through-an-interface) whose type is outside the package. A context that `context.WithCancel` or `context.WithTimeout` makes has no such step: the check never ends one. Step 6 is the second `Lock` of `First` and the write after it. Step 8 writes 1 over 1, and an update is lost.

Step 1 is where the callers start. Every caller runs its code up to its first synchronization point in that one step, one caller after another. No other caller can see that code run without a data race, so a state in which some callers have started and some have not would be one more state the checker stores that no caller could tell apart. A caller that can return before its first synchronization point is the exception: it starts in a step of its own, because `GoDone` shows when it returned, and it may return before another caller starts or after another has returned. A caller whose start stops the program in that step stops the callers after it from starting. When a caller stops the program in its start, the result names where, as [`TestAStopBeforeTheFirstLockSaysWhere`](../internal/scenarios/steps/starts_test.go) shows.

#### What a step changed

The indented lines under a step list its changes, one per line. Changes visible to other callers come first, followed by locks, new objects, and the caller's own variables. Each entry in `Violation.Steps` is one string containing the step line and the indented lines beneath it.

Most tests that call `ExpectViolation` never print the violation, so its `Steps` only compare the states before and after each step. They leave out the Go line of each change, reads of `false`, `0`, and `""`, and calls that a step entered again. When a call may be a new call to the same function, they show what its variables hold now, such as `a's n is 2`, instead of what changed.

The first time `Error` is called, including through `t.Log(v)`, it runs the checker to find the rest and returns the full text. `Steps` stays unchanged. A test that looks for a line or a read in the steps should read the text from `Error`, or call `Check`.

Each change ends with the Go line that made it, as in `(account.go:24)`. It leaves out the position when the change was made at the step's own line, or when the change itself already names that line. When several lines set the parts of a struct or a new object that are shown, it names each line, as in `(account.go:24, 25)`. The value is what it was after the last of those lines.

To find the line, the check has the checker run each step of the counterexample again, one instruction at a time. It follows every way from the state before the step to the state after it. Two ways through the code can end in the same state, as when both channels of a `select` are ready and both cases set a field to 5. Nothing then says which case ran, so the change ends with `(line not known)`. The run that finds Go lines has 5 seconds to finish. If a step cannot be run again, its text includes only what the two states show, as in `Steps` above. When that happens, the end of the final state says so and gives the reason.

For a file outside the package, such as a library file, the position includes the last directory and the file name. A change made by code in a test file, such as a fake, shows the line in the code under check that calls it, if there is one. A synchronization point in a test file, such as a lock in a fake, keeps its own position and adds that call: `(called from store.go:40:7)`.

| Line | Meaning |
|---|---|
| `account.balance: 100 -> 20  (account.go:24)` | A field of an object. An object takes its type name and keeps the same name in every step. When a run has several objects of one type, each gets a different name by adding a number (`candidate#a.1` for the first one caller `a` made at one place in the code) or the place that made it (`job@stepwords.go:62`). |
| `lease.phase: ready (3) -> draining (4)` | A value with a named constant. The name appears when exactly one constant of that type has the value. |
| `ann's enough: false -> true` | A local variable of a caller. Where the caller's code has two variables of one name, the function follows, as in `a's next in candidate.campaign`. |
| `ann's full is false` | A variable that the step certainly set to its zero value, such as when the caller reads a field that is still false. This line does not appear for a nil error, for variables in a test file, or when the step did not run the assignment. |
| `new job {id: 7}` | An object the step made. A struct leaves out zero fields, so `{}` means every field is zero. A field whose address the code takes, as `Scan(&row.ID)` does, has a line of its own, and none while it is zero. Three or more objects that one place made alike share a line, as in `new job#A.1 to 3 {}`. |
| `desk.count["a"]: 1 -> 2`, `desk.byID[1] = job`, `desk.count["a"] deleted, was 2` | A map entry: changed, added, or deleted. |
| `desk.ids[0]: 5 -> 9` | An element of a slice. |
| `desk.ids: [5] -> [5, 6] ([]int#1 -> []int#A.1)` | A slice, with its old and new backing arrays. |
| `desk.old: nil -> [6] of []int#A.1 from element 1` | A slice that names its backing array when the array existed before the step, another slice shares it, or the slice shows only part of it. A starting element past 0 follows. |
| `A's ids: nil -> []int#A.1[0:2]` | A slice of the first two elements of that array. The elements are omitted here because the step wrote to the array after this line, so their values would be from later writes. Each of those writes has its own line. |
| `desk.calls buffer: [] -> [3]` | A channel: its buffer, whether it is closed, and callers waiting to send or receive. |
| `account.mu: unlocked -> locked by ann` | A mutex. A `sync.RWMutex` also shows the number of readers, as in `1 reading`. Its `Lock` is two steps: one marked `(waits for the readers)`, which keeps new readers out, and one marked `(has the lock)`. |
| `a enters election.claim(e: election, read: 1, next: 1, id: "a")` | The caller entered this call. A parameter shows its value only when the check knows what the call passed. Otherwise its name stands alone, and a line below such as `A's n is 2` may give its value after the step. A variable that starts at zero appears once a step gives it a value. One in a block that runs again shows what it was the time before, as `A's i: 2 -> 0`. |
| `a returns` | The caller finished running. |
| `a returns from election.claim` | The step left this call and entered another call of the same function, as in the next turn of a loop. Its variables start again. |
| `a defers e.mu.Unlock() with e = election` | A `defer` statement ran, with the values the deferred call keeps. |
| `A is about to return 1 from desk.locked` | The value of a `return` before its deferred calls run. If the step already shows a long value for a variable, it is not repeated: `A is about to return what A's r is from desk.report`. |
| `A has the result of load(...), not used yet: 3` | The result of a call whose surrounding expression has not finished yet. |
| `a's wait is over: it receives 7` | Another caller's channel operation unblocked this caller. For a sender, it says `its send of 7 went through`; when another caller closed the channel, it says `the channel it receives from was closed`. If the caller was waiting in a `select` with multiple cases, `, case 2 of its select` follows. |
| `a goes on from its wait` | That caller resumed running. |

When a value cannot be written in Go, or the model holds only part of it, the step shows it as the checker prints it, in the form `{checker: ...}`. The step cuts a long value to 60 characters around the change, followed by its full length. `Violation.State` holds the full value.

A step never leaves out a change to an object or to a variable of a running call. It leaves out only values the check keeps for itself to work out an expression or go around a loop. One line at the end of the final state counts those values. Steps do not list variables of a call that has ended. A clock reading shows who took it and where, not whether it carries a monotonic reading.

The final state lists the objects that some step made or changed, and counts the others.

#### Synchronization points

- `Lock` waits until the mutex is free. `Unlock` frees it, whoever holds it.
- `TryLock` returns whether it took the mutex. It never takes one that is held. On a free mutex it has two results: it takes the mutex, or it returns false and leaves the mutex free. Go's memory model says `TryLock` "may be considered to be able to return false even when the mutex l is unlocked", so a rule that needs it to succeed fails, with the failed call as the last step of the counterexample. A check written with `Model` still takes a free mutex every time, which the [limits](#limits-of-the-tool) list.
- Unlocking a mutex nobody holds stops the program, as in Go. The check ends with a `*Violation` whose `Status` is `panic`, and the final state has `fatal error` with `sync: unlock of unlocked mutex` and where the caller stopped.
- When every caller is stuck, the counterexample lists each one and names who holds the lock it waits for, as in `Left waits at steps.go:35:2  t.right.Lock, held by Right`. If that holder has returned, the line says so: `held by Right, which has returned`.
- A lock taken in `Setup`, as a constructor that loads state under its lock takes one, is taken and released at once, since `Setup` runs alone. One `Setup` leaves held stays held, and the callers wait on it. One it would wait for ends the check with an `*Unfinished`, and one it releases unheld stops the program, as in Go. `TryLock` in `Setup` is refused.
- **`sync.RWMutex`** is held to read by any number of callers, or to write by one. `RLock` waits while a caller holds it to write or waits to. `Lock` takes the writer's place at once, which keeps new readers out, and then waits for the readers already in to leave, as Go's does: so a caller that takes the read lock again while a writer waits deadlocks. `TryLock` and `TryRLock` may fail though they could take it, as `TryLock` on a `sync.Mutex` may. Letting go of a lock nobody holds stops the program with `sync: Unlock of unlocked RWMutex` or `sync: RUnlock of unlocked RWMutex`. Its state in a contract is `[w |-> writer, r |-> readers]`: the caller that holds it to write or waits for the readers to leave so it can, or `""`, and how many hold it to read. `RLocker` is refused.
- **`sync/atomic`**: the typed atomics `atomic.Int32`, `Int64`, `Uint32`, `Uint64`, `Bool` and `Pointer`, with `Load`, `Store`, `Add`, `Swap` and `CompareAndSwap`, and the functions `atomic.LoadInt64(&x)`, `StoreInt64`, `AddInt64`, `SwapInt64` and `CompareAndSwapInt64`, and their other widths, on a plain integer. Each operation is a synchronization point: another caller can run before it, and it reads and writes its value in one step. So two `Add(1)` calls lose nothing, while a `Load` and a `Store` in two steps can lose an update. `Add` gives the new value, `Swap` the old one, and `CompareAndSwap` whether it swapped. A typed atomic holds its integer or boolean, as in `goHeap[goRoot]["n"]`, and a rule reads it with `c.n.Load()`. In `Setup`, which runs alone, an atomic operation is no synchronization point, so `Setup` can store a starting value. A deferred atomic call runs on return, as `defer c.n.Add(-1)` and `defer atomic.AddInt64(&c.n, -1)` do, on the place the `defer` named. An `atomic.Pointer[T]` holds its `*T` as the model holds that pointer, so `Load` gives the object last stored, or nil, and `CompareAndSwap(nil, &T{})` lets one caller publish. It reads where the check reads a `*T`, so an `atomic.Pointer[map[string]bool]` holds a cell, and `Store(&map[string]bool{"a": true})` publishes a map whole. For a library object such as a `*regexp.Regexp`, `CompareAndSwap` requires `nil` as its first argument, even when the check knows the object's identity. A pointer to a typed atomic, as the `*atomic.Bool` that `new(atomic.Bool)` makes, the `*atomic.Int64` that `&atomic.Int64{}` makes or a `*atomic.Pointer[T]`, is a cell that holds the atomic's value. Every copy of the pointer works on that one value, also one in a struct passed by value, so two callers that `CompareAndSwap(false, true)` through their copies have one winner. A method called on a nil one stops the program, as in Go. Copying or comparing a typed atomic, also through a pointer as `n := *p`, is refused, and so are `And`, `Or` and `atomic.Value`.

- **`sync.Cond`**, made with `sync.NewCond(&x.mu)`, where `x` points to a struct and `mu` is a `sync.Mutex` field of it, and kept as the pointer it gives. `Wait` is two synchronization points, as in Go: it lets go of the mutex and waits, and once woken it takes the mutex back when it is free. `Signal` wakes any one waiting caller, and `Broadcast` all of them. A caller that waits with no one left to wake it is a deadlock. `Wait` without the mutex stops the program with `sync: unlock of unlocked mutex`. A `sync.Cond` held by value, one over another kind of lock, and one used in `Setup` are refused.
- **`sync.WaitGroup`**, held by value in a struct or as a variable, with `Add`, `Done`, `Wait` and `Go`. Each is a synchronization point. `Add` and `Done` change the count, and `Wait` waits until it is zero. A count below zero stops the program with `sync: negative WaitGroup counter`. `defer wg.Done()` counts down on return. A `sync.WaitGroup` variable lives in an object of its own, so the goroutines that capture it and the functions it is passed to as `&wg` use the one WaitGroup. A `*sync.WaitGroup` is the WaitGroup it points to, made by `&wg` or `&sync.WaitGroup{}`, and a nil one stops the program. `wg.Go(f)` is `Add(1)` and a goroutine that runs `f` and then calls `Done`. In `Setup`, which runs alone, `Add` happens at once, and a `Wait` that would wait ends the check with an `*Unfinished`. A copy of a `sync.WaitGroup`, or of a struct that holds one, is refused, and so is a `*sync.WaitGroup` embedded in a struct.
- **`sync.Once`**, held by value in a struct or as a variable, or through a `*sync.Once` made by `&sync.Once{}`, as a `sync.WaitGroup` is, with `Do`. `Do` is a synchronization point. The first caller to reach it runs the function, a caller that comes while that function runs waits until it returns, and a caller that comes after goes on at once. `Do` called from inside the function it runs waits for good, as in Go, and the check reports a deadlock. An unrecovered panic in the function stops the program. A `recover` outside `Do` that could catch it ends the check with an `*Unfinished`. In `Setup`, which runs alone, `Do` runs the function at once.
- **`sync.OnceFunc`, `sync.OnceValue` and `sync.OnceValues`** make a function value that a call through a value runs as `Do` runs its function: once, with the callers that come while it runs waiting, and every call gives back the results of that one run. Each call of `sync.OnceFunc` makes an object of its own, so two functions it makes run their functions once each. The check finds the function it wraps as it finds the function of any call through a value, so the wrapped function is a function of the package, a method value or a function literal.
- **`errgroup.Group`**, of `golang.org/x/sync/errgroup`, held as a `sync.WaitGroup` is, with `Go`, `Wait` and `SetLimit`. `g.Go(f)` waits while the limit is reached, then counts one and starts a goroutine that runs `f`, keeps the error it returns where the group has none yet, and counts down. `Wait` waits until the count is zero and gives the first error. `SetLimit(n)` limits how many run at once, and stops the program where goroutines of the group still run. `TryGo` and `WithContext` are refused.
- **`semaphore.Weighted`**, of `golang.org/x/sync/semaphore`, made by `semaphore.NewWeighted(n)` and kept as the pointer it gives, in a field, a variable or a map, with `Acquire`, `TryAcquire` and `Release`. Each is a synchronization point. `Acquire(ctx, 1)` waits until a slot is free and takes it; its context is one the library made, which the model never ends, so it returns `nil`. `TryAcquire(1)` takes a free slot and returns true, or returns false. `Release(n)` gives back `n`, and giving back more than is held stops the program with `semaphore: released more than held`. `Acquire` and `TryAcquire` of a weight other than the constant 1 are refused: Go serves the waiters in the order they came, so a waiter for a larger weight keeps a later small one waiting, which the model does not follow.
- **Channels**: `make(chan T)` and `make(chan T, n)`, a send `ch <- v`, a receive as a statement of its own, `<-ch`, `v := <-ch` or `v, ok := <-ch`, `close`, `for v := range ch`, and `select`, with or without `default`. Each operation is a synchronization point. A send waits while the channel has no room, and a receive while it holds nothing, so a send on an unbuffered channel goes ahead when a receiver meets it, whichever of the two comes first. What a caller wrote before a send is there for the caller that receives the value. A `select` takes any one case that can go ahead. With none, it takes its `default`, or waits until one can. Receives from a closed channel drain the buffer before returning the zero value and `false`. Sending on a closed channel, closing one twice and closing a nil one stop the program with Go's message, and an operation on a nil channel waits for good. In `Setup`, which runs alone, an operation that can go ahead does, so `Setup` can fill a buffered channel and close it, and one that would wait ends the check with an `*Unfinished`. A receive inside a larger expression, `len` and `cap` of a channel, a channel of a sync type and `select {}` are refused. A channel is an object in `goHeap`: `[buf |-> <<>>, cap |-> 2, closed |-> FALSE, rq |-> <<>>, sq |-> <<>>]`, with what it holds in `buf` and the callers waiting to receive and to send in `rq` and `sq`.
- **`go` statements** in the code a scenario reads start goroutines, which take steps beside the callers, from one synchronization point to the next, as a caller does. A `go` statement reads what the call is made on and its arguments where it stands, as Go does. `go func() {...}()` shares each variable of the function around it that the literal reads, as a Go closure does: such a variable lives in an object of its own, which the function and the goroutine both read and write, and a lock in one is one lock for both. A loop's variable is each turn's own, so each goroutine a loop starts reads its own turn's. A named result the literal reads is refused, and so are a variable of a `for` loop with no post statement and a parameter of a deferred function literal. The refusal names the variable: copy it into a variable of its own first. `Setup` can start goroutines too, as a constructor that starts a loop does. One `go` statement starts at most 4 goroutines in a check, and a fifth ends the check with an `*Unfinished`. A goroutine still waiting when every caller has returned does not fail the check: the run ends there. A counterexample names a goroutine by its `go` statement and a number, as `go func at pool.go:50 #1`. `go2tla.Done` names a caller, not a goroutine. A [stub](#stubs) stands in for the function a goroutine runs, as for a call. Where a method of an interface starts a goroutine whose code the check cannot read, the check ends with an `*Unfinished` where the method starts it, and a fake beside that type still runs. A `go` statement that starts a method of an interface or a function held in a value is refused.

### What a rule is tested on

A rule is tested in the state `Setup` leaves, before any caller starts, and in the states where every caller is at a synchronization point or has returned. The states inside a step are not states of the model, and neither is a state in which some of the callers that start together have started and others have not. A caller that can return before its first synchronization point starts in a step of its own, so it may start, and return, before or after the others start.

That loses nothing the program itself can see. For one caller to see what another has half done, it has to read what the other writes. Without a lock that read is a data race, which a scenario leaves to `go test -race`. With a lock it is behind a synchronization point, and a synchronization point is where a step ends.

A contract reads memory from outside, with no lock, so it can state a rule about an instant no goroutine can see. Such a rule is not tested at that instant:

```go
func (s *seen) finish() {
	s.mu.Lock()
	s.n = 1
	s.mu.Unlock()
	s.done = 1
}

func (s *seen) find() {
	s.mu.Lock()
	if s.n == 1 {
		s.found = 1
	}
	s.mu.Unlock()
}
```

In Go, `find` can run between the `Unlock` of `finish` and its write of `done`, so the program passes through a state with `found` set and `done` not. The rule `found = 1 => done = 1` passes all the same, because the write of `done` is in the step that starts at the `Unlock`. When `finish` takes the lock again for that write, the rule fails.

So write a rule over state the callers guard with the lock. A rule over a field that some caller writes while it holds no lock is tested only where every caller is at a synchronization point.

No rule is tested where `Setup` stopped before its end. The program never starts from that state, and the result of the check is the stop.

### A loop inside one step

A loop that reaches no synchronization point runs inside one step, where the limit on states cannot count it. A step that runs 1,000 instructions ends the check with an `*Unfinished` whose `Reason` names the loop:

```text
caller A ran 1,000 instructions in one step without reaching a synchronization point inside the loop at loops.go:15:2. A step runs from one call on a sync type to the next, and the checker cannot stop inside one. A loop with no such call in it has to end.
```

A loop that keeps counting across calls on a mutex makes a new state on each turn, and ends at the limit on states with the loop listed. A loop that comes back to a state it was in makes no new states, so the search ends and the rule is tested in every state of the loop.

### Rules in Go

A scenario can state its rules in Go instead of a contract. `Rules` maps each rule's name to a function that takes what `Setup` returned and reports whether a state is allowed. The rule is tested in every state, as an `INVARIANT` of a contract is. `ExpectViolation` names the rule by its key:

```go
func noSplitBrain(e *election) bool {
	for _, a := range go2tla.All[*candidate]() {
		for _, b := range go2tla.All[*candidate]() {
			if a != b && a.leading && b.leading && a.term == b.term {
				return false
			}
		}
	}
	return true
}

go2tla.Scenario[*election]{Setup: newElection, Actors: actors, Rules: map[string]func(*election) bool{"NoSplitBrain": noSplitBrain}}.Verify(t)
```

A rule is never run. The check reads its source and writes it as TLA+ over the state the model keeps: the parameter is `goRoot`, and a rule that reads only `All` and `Done` may leave it unnamed, as `func(*election) bool`, a field read through a pointer reads `goHeap`, `go2tla.All[*T]()` is every object of `T` made so far (`GoObjects`), and `go2tla.Done(name)` is whether that caller has returned (`GoDone`). A rule reads comparisons of booleans, integers, strings and pointers to structs, the ordering of integers and of strings, which compares their bytes as Go does, `&&`, `||`, `!`, field reads of those types and of structs, a map's entry, which is the zero value where the map does not hold the key, and a field of one that is a struct, as `c.states["a"].State`, `Load` of a typed atomic, constants, `if`, `return`, a variable declared with `:=`, and a range over `go2tla.All` whose returns all give one value, `true` or `false`, as a search does. Anything else is refused with its place, arithmetic included: compare the values instead. A rule's name is letters, digits and `_`, and does not start with `Go` or `go`. `go2tla.Done` names a caller of the scenario: a name that is not one is refused. A check takes its rules in Go or from a contract, not both. Calling `All` or `Done` anywhere else panics. Two types can print the same, as `holder[ID]` of an `ID` the package declares and of an `ID` a function declares. A rule with `go2tla.All` over one of them is refused where the scenario also makes the other: rename one.

### States a check must reach

A check also passes when callers never get to the interesting state, as when `Setup` leaves enough for everyone; the rules hold and the pass says nothing about that state. `Reached` (`map[string]func(T) bool`) names states that must each be true in at least one state of some order, possibly different orders. This check starts with five items for two callers:

```go
func inStock(s *sale) bool    { return s.shelf.left >= 0 }
func bobRefused(s *sale) bool { return go2tla.Done("Bob") && !s.bob }

go2tla.Scenario[*sale]{
	Setup: func() *sale { return &sale{shelf: &shelf{left: 5}} },
	Actors: map[string]func(*sale){
		"Ann": func(s *sale) { s.ann = s.shelf.reserve() },
		"Bob": func(s *sale) { s.bob = s.shelf.reserve() },
	},
	Rules:   map[string]func(*sale) bool{"InStock": inStock},
	Reached: map[string]func(*sale) bool{"BobRefused": bobRefused},
}.Verify(t)
```

`Verify` fails the test with this message:

```text
go2tla: the rules hold, but no order of the callers reaches BobRefused. The pass says nothing about it
```

With one item (`left: 1`), the same check passes, because Bob can come second.

- **Form.** Entries are read like `Rules`, never run, with the same Go, `go2tla.All`, `go2tla.Done` and name limits. One name cannot be in both; `Reached` needs `Rules` and is refused alone or with `Contract`. With a contract, state the opposite as an invariant and use `ExpectViolation`. `Generate` ignores `Reached`; `SourceScenario` has no such field.
- **States.** States count where rules are tested: what `Setup` returns and states between steps, not what `Setup` or a step passes through. A condition already true at the start is met at once: `!s.bob` is, `go2tla.Done("Bob") && !s.bob` is not.
- **Verdicts.** It is one search. When rules hold and states are missed, `Check` returns `*Unreached` (neither `*Violation` nor `*Unfinished`; read with `errors.As`), listing every missed name sorted in `States []string`. A broken rule, deadlock, panic or `*Unfinished` stands alone and says nothing about missed states; a search `MaxStates` stopped never says a state cannot be reached. `ExpectViolation` stops at its rule's counterexample, so unmet states do not matter. If the rule holds, the test fails and reports any missed state too.
- **Evaluation.** Reading a value the check does not know ends with `*Unfinished` whose `Reason` names the state, only before the condition is first true; after that it is not read again. Reading through a nil pointer fails with an error, as a rule does: test for nil first, `s.lease != nil && s.lease.open`.

### What a passing check does not prove

A `Scenario` can pass even when the same rule fails in Go. Check these assumptions before relying on the result.

- **Writes.** The [outside-call policy](#writes-to-shared-memory) recognizes the common writers of the standard library. For any other call the check reads the library's source for [what it may write](#what-a-library-call-may-write), and refuses a call that may write memory your code reads.
- **Results.** The check explores [a sample of results](#sampled-results). A branch that needs a signed integer greater than 5 can go untested.
- **Branches.** A branch no order of the callers takes is not checked. Where the rules hold, `Verify` logs the [conditions that only went one way](#conditions-that-only-went-one-way).
- **States never reached.** A check also passes when the callers never get to the interesting state, for example because `Setup` leaves enough for everyone, so the pass says nothing about that state. Name those states in `Reached`; see [States a check must reach](#states-a-check-must-reach).
- **Stored callbacks.** A library can keep a callback in a [private field](#callbacks-and-channels-in-helpers) and run it later. The check can miss the writes it makes.
- **Panics.** When the policy [skips a callback](#callbacks-passed-to-library-calls), it also misses a panic inside it. A passing check cannot establish that the callback returns safely.

### Conditions that only went one way

When the rules hold, `Verify` on `Scenario` or `SourceScenario` logs this, also when a `Reached` state was missed, where it can show why. It only informs: it never fails a test, changes a result or alters how a rule is evaluated. `Check` and `ExpectViolation` log nothing. Nor does `Verify` after a broken rule, a deadlock, a panic or a stopped search, which did not see every order. `go test` shows the log of a passing test only with `-v`. Run a new check once with `-v` and read it, even if a make target or CI omits `-v`.

First come conditions in `Rules` at which a rule can return false:

```text
go2tla: the rules hold, but these parts of them read the same values in every state, or were never reached:
  p.running  is 0 wherever the rule reads it here, though the code writes it at  pool.go:14:2, pool.go:15:2
    AtMostOne  pool_test.go:10:41  p.running <= 1
    WithinLimit  pool_test.go:9:41  p.running <= p.limit
  p.closed  is false wherever the rule reads it here, and no caller sets it
    ClosedIsIdle  pool_test.go:12:43  never came to  p.running == 0 (12:55)
```

Each cause stands above its places: the rule, the position, and the condition, or `never came to` with the conditions not reached from there and their line and column. A line covers that place only. The rest of the rule may be tested, and another place may read the value differently.

- **A count.** A whole-number field of an object, changed by `++`, `--`, `+=`, `-=`, `n = n + x` or `n = n - x`, had its first value each time the rule read it there. `running` rises and falls in one step. Left out are comparisons with `<`, `<=`, `>` or `>=` that one step more would turn, or of two counts that both move, and counts first read after the start, as in an object a caller made or after `go2tla.Done`.
- **A value nobody sets.** No caller has code that sets it. These causes come last. A condition that can break the rule is named only while the value is 0, false, nil or empty, since anything else is a choice of `Setup`, such as a limit of 2. As the reason why another condition was not reached, any such value counts.
- **An empty loop.** A `go2tla.All` loop had no object.

It is silent in doubt: where code could set a value and did not, as a flag that marks a fault; for a count, an empty loop or a value of a loop's object behind a condition that went both ways, which hides states and objects; where a caller puts another object on the way to the value; for `sold > limit && open` when the first never held, since the lock may prevent it; for map entries, which a copy of the map may write, and values it does not follow (durations, `go2tla.Done`, fields of a struct type without a name, and numbers and texts where the check may not know one); and for conditions of nested `go2tla.All` loops read in another order than Go. Silence does not mean a rule was tested; `Reached` shows that a state was reached. Rules of a TLA+ contract and `Reached` functions are not covered.

Then come conditions of the callers' code:

```text
go2tla: the rules hold, but these conditions only ever went one way:
  shelf.go:27:5  s.left == 0  is never true
```

No order took the other way, so the pass says nothing about the code behind it. `is never evaluated` means no caller reached it, and is omitted where another listed condition explains it. Conditions count across all callers. They appear in source order within three groups: never true, then never false, then never evaluated.

Covered are `if` and `for` conditions, cases of a `switch` with or without a value, and each `&&` or `||` operand in them. Not covered are `select`, type switches, `range`, other boolean expressions, code in `_test.go` files (stubs too), followed library source, constant conditions and those only `Setup` runs. The last line, `not listed:`, counts comparisons of an error with `nil` that never saw an error (an error that always comes is listed); other comparisons with `nil`; constant `switch` cases; conditions behind these; and conditions in functions no caller came to, as one that fits a callback but is never passed.

Each part shows at most ten places or conditions and counts any missing. `GO2TLA_ONE_WAY=all` shows every line, also those otherwise only counted or left out. If the checker's answer is missing or unreadable, the log says so. When the checker stops with an error or go2tla panics while the log is on, the check may run once more without the log. If that run finishes without the same stop, the log says that the check ran again without it, and how the first run stopped. A rule that loops over pairs of objects takes longer with the log. In our runs with 30 objects it took two to three times as long.

### Calls outside the package

A call of a function or method of another package is read in this order:

1. A [stub](#stubs) the scenario gives stands in for it.
2. For the standard library calls listed below, the check uses the rules given there.
3. Otherwise the outside call policy samples the results and takes the call to leave shared state alone where the [source of the function](#what-a-library-call-may-write) shows that. It refuses the call where the source does not, and for the writes listed below. Go evaluates what the call is made on and given first, and so does the check, so an index out of range there stops the program. An operand the check cannot read, such as an element of a `[]complex128`, is refused.

#### Sampled results

The policy tries combinations of the following results, subject to the rules for paired results below.

- Booleans take both values.
- Signed integers take −1, 0 or 1. Unsigned integers take 0 or 1.
- Strings take the empty string or one other text. A value held whole takes its zero value or one other value. An array takes its zero value, or one with another first element, or with every element made up where they hold a time or a duration. A `time.Duration` [may have any length](#durations), and a `time.Time` is zero or [compares either way](#times-and-the-clock).
- An `error` is `nil` or an error of another package.
- A struct is one of two values: its zero value, or one whose every field takes the set's other value, as `{"{text}", 1, ...}`; a pointer to such a struct is `nil` or a new object made that way. Two values, however many fields, keep the states few. A field of a type the check cannot make up, such as a slice, a map or a pointer, keeps its zero value in both. Its fields do not vary on their own, so a rule such as `cfg.TTL <= 0 || cfg.Enabled` passes for a decoded `cfg`, where Go breaks it.
- A slice is `nil` or a new slice of one element, made up as the set makes a value of its element type; a slice of pointers or of slices is `nil` only.
- A map is `nil` or has one entry. The key and value take the nonzero sample, so a lookup of any other key misses. Where the values hold a time or a duration, reading such a key as `m[k]` ends the check, since the zero it gives would be exact, and that holds for every map of the type in the scenario. `v, ok := m[k]` reads it, with `ok` false. A slice value has one element. An empty interface value holds a value of another package. The check refuses maps with a key or value it cannot make up.
- A pointer to a boolean, an integer, a string or a value held whole other than a `time.Time`, as the `*int64` `proto.Int64` gives, is `nil` or a new cell that holds the set's value other than the zero one: -1 for a signed integer.
- Where a call gives `nil`, or a decoder leaves a pointer, a slice or a map `nil`, the model makes no object, as in Go. `go2tla.All` and `GoObjects` then list none.
- A `context.Context` is a context that is never done. It may hold values the check does not know, since `r.Context()` gives back the context a request was made with. `Value` finds what your package added to it afterwards. For any other key it ends the check with an `*Unfinished`, which asks for a stub for the call that gave the context. Another interface, as an `os.FileInfo`, is `nil` or a value of another package whose methods follow the policy, `nil` only beside a non-`nil` error, as a library object is.
- A returned function that gives nothing back, or only booleans, integers, strings, durations and errors, such as a release function, does nothing when called. A call that gives it memory your package reads, a function, or a value in an interface other than a context is refused, since nothing says what it does with that: give the call that returned it a stub that returns a function. Where it is given a function, call it from a function of the package instead, and give that one a stub. The cancel function of `context.WithCancelCause` is taken to keep its cause. Calling a method on a nil library object ends the check with an `*Unfinished`.
- A generic function of another package that the check does not read exactly follows the policy too, and a stub for a generic function takes the call's types: a stub for `cmp.Compare(1, 2)`, which runs in place of the exact comparison, is a `func(a, b int) int`.

**Fields a decoder leaves out**

A struct a decoder fills has every field unset, or every field set that the check can make a value for. The check does not explore an input that sets some of them and leaves out others:

```go
type window struct {
	Start, End time.Time
	Grace      *time.Duration
}

func decode(raw []byte) (window, error) {
	var w window
	err := json.Unmarshal(raw, &w)
	return w, err
}

func (s *schedule) load() {
	w, err := decode(s.raw)
	s.endless = err == nil && !w.Start.IsZero() && w.End.IsZero()
	s.grace = err == nil && w.Grace != nil
}
```

Go sets `endless` for `{"Start": "2024-01-02T00:00:00Z"}`. The check never finds a `Start` with no `End`, so a rule that `endless` stays false passes. `Grace` is `nil` in every run it explores. To check such an input, give the function that decodes a stub, or have `Setup` set the fields:

```go
check.Stubs = map[string]any{"decode": func([]byte) (window, error) {
	return window{Start: time.Unix(1000, 0)}, nil
}}
```

With this stub the check finds the state that breaks the rule.

**Object identity**

The model tracks an opaque library pointer such as a `*regexp.Regexp` by identity. These functions give each new object its own identity.

- `regexp.Compile`, `regexp.MustCompile` and their POSIX forms
- `os.Open`, `os.Create`, `os.OpenFile`, `os.CreateTemp`, `os.Pipe` and `os.NewFile`
- `sql.Open`, `sql.OpenDB`, `slog.New`, `strings.NewReader`, `bytes.NewReader`, `bytes.NewBuffer` and `bytes.NewBufferString`
- `pgxpool.New` and `pgxpool.NewWithConfig` from `github.com/jackc/pgx/v5`

The following rules apply to comparisons and map keys.

- Two newly allocated objects compare unequal and occupy distinct map entries, even for repeated calls at one site or both ends of an `os.Pipe`. A caller that makes a seventeenth object at the same site exhausts its pool and gets an `*Unfinished`.
- A package variable initialized by one of these constructors or by `&T{...}` has its own identity. Other calls, including methods and cached getters such as `slog.Default()`, can return an existing object. Their results have unknown identity.
- Comparing an object of unknown identity with another non-nil object or using it as a map key ends the check with an `*Unfinished` naming the expression. This includes comparisons through struct fields. Rules can compare such an object only with `nil`.

**Paired results**

- For a library object returned beside an error, a `nil` object requires a non-`nil` error.
- Beside a `bool` and no error, a pointer or an interface the policy makes either `nil` or a value follows the comma-ok idiom, as `v, ok := lookup(k)`: it is `nil` only with `false`, and a value only with `true`. A context, which the policy makes only as one that is not `nil`, keeps both answers of the `bool`.
- A pointer to a struct the policy makes is `nil` or a new object: beside an `error` result, `nil` only where the error is not, and with no error result, either, as an optional result is. A call that returns two such pointers, or a `*time.Time`, is refused.

**Branches the sample misses**

- A check that passes covers the values listed above, not every result the call could give in Go: a branch that needs another value, as `n > 5`, `s == "ready"`, or a struct with one field set and another not, is not taken.
- A field of a made-up struct that the check cannot make up is always its zero value, so code that ranges over its slice never sees an element.
- A made-up slice never has more than one element, so code that needs two never runs.

#### Writes to shared memory

A call the check has no rule for is read from its source. See [what a library call may write](#what-a-library-call-may-write). [Calls from a helper in your module](#writes-through-a-helper) have additional checks.

- A method on a fresh library struct literal can pass. Each field set in the literal must be nil, constant or independent of shared state. It rejects non-nil entries in interface, function or channel fields and values of module types with methods. For example, a fresh `&net.ListenConfig{}` can pass where an `http.Client` with a custom transport cannot.
- A library can keep an interface value for later use. Examples include `With...` functions, functions returning an option of their package as an interface or function, and `slog.New` wrapping a handler.
- The check does not run those later calls. It checks that the [methods the library could call](#methods-a-library-can-call) only read. The handlers and processors kept by `log/slog` and the OpenTelemetry SDK are exceptions.
- A writer that fills what it is given, as a decoder or a reader does, writes a made-up value, chosen as a result's is. What a pointer points to keeps its value, as where the input sets none of it, or takes its zero value or the one other value above.
- A `[]byte`, or another slice of integers, keeps what it held, or every element takes one made-up value, so a read never gives two different bytes and never fills part of the buffer.
- A sort keeps the elements and gives one order, as described below.
- Where the code depends on a specific value of an outside call, give the call a [stub](#stubs) that returns it, and a stub covers a call that writes.

#### What a library call may write

```go
b.own.Inc()                 // a method of another module that sets a private field
b.same = b.own == dep.Own{} // compares the field
```

The check reads `Inc` in the library's source, and refuses the call:

```text
b.own.Inc (dep.Own.Inc) is outside the package the check reads, and is called on b.own, a dep.Own, which dep.Own.Inc may write: it writes the field n of a dep.Own at dep/dep.go:22: add a stub for it, "dep.Own.Inc", to the scenario's Stubs
```

No test can write a private field of another package. A stub that assigns a value the library makes says that the call may change it, and one that does nothing says that it does not:

```go
Stubs: map[string]any{"dep.Own.Inc": func(o *dep.Own) { *o = dep.New(1) }},
```

For each function called, the check works out which memory the function writes that its receiver and arguments lead to, where it keeps them, and which of their methods it runs. It follows the calls the function makes, into any module. It reads only the packages a call needs, and only the functions those reach.

- **A write matters only where your package reads the memory.** The results of the call are made up whatever it did, so a write to memory no code of the package reads changes no outcome. A write is known by the field or the type of location written, and a write of a whole struct or array counts as one to all in it. A library that updates fields of its own costs nothing. Code that converts a library value to an interface, compares it, prints it, sends it or uses it as a map key reads all of it.
- **A TLA+ contract may read any field**, and the check does not read the contract. So with a `.tla` contract, and for `Generate`, a write to any memory the scenario holds counts, whether or not Go code reads it. Rules in Go refuse fewer calls.
- **A reference the call keeps** is refused where a later call of the scenario may write through it. `bytes.NewBuffer(b.data[:0])` alone can pass. With a call of `WriteByte` on the buffer it is refused.
- **An interface, an error or a context** is judged by the value it holds where the call runs, including the errors it wraps and the values the context carries. The check ends there with an `*Unfinished`: `failureOf(b) holds a value of type *dep.Failure, which helper.Mutate may write: it writes the field N of a dep.Failure at helper/helper.go:32`.
- **What the check cannot follow** counts as a possible write: a method of an interface no value tells the type of, a function value it cannot trace, code with no Go source, and a function that makes more than 400 objects. A pointer made with `unsafe` is taken to write any type.
- **Objects are told apart only inside one function.** Once a library puts an argument in an object and calls a method on it, a write to a buffer of that object counts as one to the argument. Common wrappers, such as those of `bufio` and `encoding/csv`, are in the table below. Give another one a stub.
- **Types with the same fields count as one**, since Go converts a pointer to one into a pointer to the other.
- **A write into a result you use in place**, as `w.Header().Set("a", "b")`, is judged by what the inner call was given, since the check makes the result up. A result you store counts as memory you hold.
- **Some calls come from a table**, since they go through reflection, assembly or a pool every caller shares. Each entry in [readers.go](../internal/effects/readers.go) names one function and what its source does, and a test runs it. They include functions of `fmt`, `log`, `encoding/json`, `encoding/asn1`, `reflect`, `regexp`, `context`, `sync` and `crypto/ecdsa`. The queries of `database/sql` read the list of arguments, but what a driver does with a `[]byte` or a pointer in it is not known.
- **Asking an error of `encoding/json` for its text changes your data only through a method of your own.** Where nothing the type of the value leads to has a method such as `MarshalJSON`, `MarshalJSONTo`, `MarshalText` or `AppendText`, the methods of the error only read, so a library may wrap it with `fmt.Errorf` or print it. The error can still hold a part of the value: `UnsupportedValueError` gives back a value that leads to itself, and a write through that counts. An `any` or another interface, a type parameter and a function in `json.WithMarshalers` may bring such a method, and count as if they did. `time.Time` and `json.RawMessage` do not. Decoders follow the same rule, and so do the reader and the writer they work on: those of `bytes` and `strings` give no error of your own.
- **Documented promises hold for every implementation.** `Write` of an `io.Writer` neither changes nor keeps the slice, and `Read` of an `io.Reader` changes only the slice.
- **Handles and known readers.** A method of a `*sql.DB`, a `*slog.Logger` or a similar handle, and a listed getter such as `Header.Get`, leaves the value it is called on as it was. What it does to its arguments and to package variables counts as for any call.

These rules only add to the others, so a call one of them refuses stays refused. They apply with `FollowLibrarySource` on and off. A stub takes precedence.

The analysis is tested against Go: a generator writes library functions, runs them, and fails where one did something the analysis rules out. It writes no cgo or assembly, no pointer arithmetic, no functions made by reflection, no finalizers and no `goto`. The analysis can still miss a write that no such function makes. The kinds below are known. In 22 scenarios built to hit them, the check proves 9 wrong rules with `FollowLibrarySource` off and none with it on.

- A callback the library keeps and runs after the call that gave it returns, as from a goroutine.
- A change the library makes to memory it gave you, in a call that is not given that memory. The memory may be an object, a slice, a map or a number behind a pointer, which a call returned or a `Scan` filled in. After `r := dep.Shared()`, a `dep.Bump()` may change the same row. So may a method of another value of the library, the `Error` method of its error, or a function it gave back. Two calls may also give you one object, which the check takes for two.
- What a function the library gave back does with a value that a context carries or that an object of the library keeps, as with a buffer over your bytes.
- An `Error` method of your own module that changes something, where `fmt.Errorf` calls it to write the text. The check misses this one with `FollowLibrarySource` on too. It reads the `Error` method of a library.
- A method of your own module that the check does not see run (see [below](#methods-the-check-does-not-see-run)).
- A change to what a value the call gives back in place shares with one you stored: after `saved := c.All()`, a `c.All().Set("a")` where `c` keeps the map in a private field. `FollowLibrarySource` refuses this one.
- In the library's own code:
  - a method that changes a package variable, called through a helper on a value without pointers whose type the source does not show,
  - a function in the options of `jsontext.NewEncoder` or `jsontext.NewDecoder`, which `encoding/json/v2` runs on a value it is given later,
  - an error of a reader whose `Error` method changes something, where `Decode` of `encoding/json` compares its text,
  - an `elliptic.Curve` of another library whose `ScalarMult` changes the coordinates `ecdsa.Verify` gives it.
- Some writes through a reference the library kept from an earlier call. With `FollowLibrarySource` on, the check refuses most of them by type. With it off it misses them where:
  - the reference was kept from an `any` or an `error`, as by `dep.Keep(v)`,
  - the object that keeps it is given to a listed function, as in `io.CopyBuffer(buf, r, nil)` on a buffer over your bytes,
  - the call that writes is a method of an interface that holds the object,
  - the call gave you a function that writes it, or a struct with a pointer to it that your code writes through.

#### When the check refuses a call

The refusal names the [stub](#stubs) to add when a stub can stand in for the call.

- **Shared arguments and receivers.** The call [may write](#what-a-library-call-may-write) through a slice, map or pointer the scenario shares. See [writers and destinations](#writers-and-destinations).
- **Shared receivers.** A pointer method of a type in the module takes the address of a value the scenario holds. In a helper, an [unlisted method on a library struct](#writes-through-a-helper) counts as a possible write if the struct shares the caller’s memory.
- **Callbacks and channels.** A library can [reach code or a channel](#callbacks-and-channels-in-helpers) through an argument, a field, the receiver, a type parameter or a `reflect.Value`. The policy handles [some callbacks](#callbacks-passed-to-library-calls) explicitly.
- **Interface methods.** A library may call a [method that changes shared state](#methods-a-library-can-call).
- **Results.** The code keeps a result the policy cannot make up, such as a channel. A result assigned to `_` or dropped by a call written as a statement needs no value.
- **Synchronization.** The call is a sync operation, including one through `sync.Locker`.
- **Termination.** The call stops the program or goroutine, as `log.Fatal`, `log.Panic`, `os.Exit` and `runtime.Goexit` do.

#### Writers and destinations

- Listed writers such as `slices.Reverse` and `io.CopyBuffer` can change shared storage. An outside call may also write through a pointer to a value of the scenario’s package, or through `&x` unless the type of `x` belongs to a package outside the module.
- A function named as a decoder, whose name starts with `Unmarshal`, `Decode`, `Scan` or `Read`, given `&x` is refused also where `x` is of another package's type.
- A pointer to a value of the package given to an interface with methods, as `slog.NewLogLogger(h, level)` given a `*handler`, is refused unless the library only keeps it as described above.
- The check can model [some writes](#writes-the-policy-can-model) by sampling the new contents of a destination.
- A library call that returns a slice with the same element type as its first slice parameter may grow that destination in place. Another slice can see writes past the original length. The check distinguishes the destination from a later source argument and exempts known readers and fresh results.
- The caller can grow a local slice it owns. Start from `nil`, a literal, `make`, a byte conversion from a string or an append to one of these. Keep the result in the same variable. The check allows reads, nil comparisons and use as a source.
- Grow it with `append` or a recognized grower such as `strconv.AppendInt`, `binary.LittleEndian.AppendUint64`, `base64.StdEncoding.AppendEncode` or `protowire.AppendVarint`. An unlisted grower loses this exception.
- A reslice of it, as `buf[:4]`, a result of such a call put in another name, as `out = strconv.AppendInt(buf, 55, 10)`, or a value set to it from elsewhere, as `buf = b[:0]`, is refused.

#### Writes through a helper

When a scenario calls another package in its module, the check looks for writes through the helper’s parameters. It reports where it found the write. For example, `lib.Fill` changes the caller’s slice at [lib.go:73](../internal/scenarios/outside/lib/lib.go#L73).

- **Library methods.** An unlisted method on a library struct that shares the caller’s memory counts as a possible write. Copying an `http.Request` still shares its `Header` map, so calling `SetBasicAuth` on the copy is refused. A method known to read its receiver, such as `http.Header.Get`, can pass.
- **Copies and handles.** Calling a method on a plain local copy with no shared references can pass. A pointer method on a field of the caller’s object can update the field itself. The check treats some handles, including `*sql.DB` and `*slog.Logger`, as opaque. A store can start with `&store{db: &sql.DB{}}`. Each `&sql.DB{}` or `&sql.Tx{}` gives a fresh identity. The model does not run SQL or infer writes. In the [transaction check](../internal/scenarios/queryargs/transaction_test.go), the `sql.DB.Begin` stub records a new transaction in a shared map and the `sql.Tx.Commit` stub removes it. A second commit fails.
- **Library results.** A result can still refer to the argument. A [buffer built over the caller’s bytes](../internal/scenarios/libwrites/helper/helper.go#L28) can write them through `WriteByte`. A fresh allocation such as a clone of bytes separates the storage, but a shallow copy of pointers still shares their targets.
- **Receivers.** The check follows the embedded fields and the implicit address or dereference Go uses to call the method. A value receiver gets a copy, but writing an element of a slice in that copy can change the original array.
- **Conversions.** Converting a slice to an array copies the elements. A write through a copied pointer still changes its target. Converting to a pointer to an array shares the array itself.
- **Local aliases.** After `p := &r`, storing a pointer through `p` also puts it in `r`. The check follows [a later write through the local](../internal/scenarios/libreads/keys/scanrows.go#L397), including when the helper copied `p` first.
- **Package storage.** Another function may change a shared value once the helper copies it into a package slice, appends it into spare capacity there, or sends it on a package channel. A local alias for that storage makes no difference. A slice or channel made by the helper keeps the value local unless it escapes.
- **Closures.** Returning a shared pointer from a closure hands it to whoever calls the closure. Returning a number read through the pointer makes a copy. The check can follow a helper’s own return value separately.

The check first looks for writes by name. It then follows Go variables and their types to catch writes through aliases. The second check cannot reverse a refusal from the first.

#### Callbacks and channels in helpers

When a helper passes shared data to a library, the check also asks whether the library can run code on it. The declared parameter types alone do not answer that question.

- It checks the actual arguments, including variadic arguments, and the receiver. A function can be behind a pointer, in a field, in an array, slice, map or channel, or in a `reflect.Value`.
- A type parameter can carry a function through its underlying type or expose methods through its constraint.
- For a promoted method the check looks at the embedded receiver. A method known to read its receiver skips this receiver check. The arguments are still checked.
- The check can inspect a function literal written in the call. A literal that writes shared data is refused. A `nil` callback supplies no code.
- When looking for a function, the check follows exported and embedded fields of library types. It skips other private fields. If a library constructor stores a callback in one and the library later runs it, the model can miss both its writes and a panic.
- The check refuses a channel the library could send on, receive from or close, even through a pointer, a collection key or element, or an exported or embedded field. It also checks the common underlying type allowed by a type parameter’s constraint.

**What an interface can hold**

- The check follows values put into an interface by a literal, an append or a conversion in the call. For a local, it starts with the initializer and follows uses as a library argument or receiver, nil checks and appends back to the same slice.
- Giving the library the local’s address can also pass when the other operands carry no module code. Other stores, copying, aliasing, slicing, converting the local or passing it to module code can leave its contents unknown.
- A function inside an interface can be called after a type assertion, so the check refuses it. A library value with no function, such as an `*ecdsa.PublicKey` passed as `any`, carries no module code.
- For a module value, the check examines the methods of the interface. It names the method if it can write the shared argument or write through a receiver holding that data.
- For `any`, the methods considered are `Write`, `Read`, `WriteTo`, `ReadFrom`, `String`, `GoString`, `Format`, `MarshalJSON`, `UnmarshalJSON`, `MarshalText`, `UnmarshalText`, `Error`, `Value` and `Scan`.
- An interface the function cannot bound, as a parameter or a call's result, is judged by every type of the module, in the packages the load reaches, that implements it; an `any` it cannot bound is refused: `dep.Describe, given v, an any the check cannot tell the contents of`.
- A local whose address the function gives only to a library whose other operands carry no code of the module, as `json.UnmarshalDecode(dec, &v)` given `var v any`, holds only what the library makes.

#### Writes the policy can model

- The policy also fills fields when a function of the module only reads through a pointer and stores values that hold no reference into fields reached through it by value, as when it sets an outcome and a count in a result. Those fields keep their values, or each takes its zero value, or each takes the policy's other value. The other fields keep theirs.
- A call given the pointer, a closure that holds it, and a store through a pointer, a slice or a map it reaches are refused.
- These library calls fill their destinations.
  - `io.ReadFull`, `io.ReadAtLeast`, `crypto/rand.Read`, and `Read` or `ReadAt` methods given a `[]byte`.
  - `encoding/binary.Read` and `PutUint16`, `PutUint32` and `PutUint64` on `binary.BigEndian` and `binary.LittleEndian`.
  - `Unmarshal` and `Decoder.Decode` in `encoding/json` and `encoding/xml`, and `encoding/gob.Decoder.Decode`.
  - `Unmarshal`, `UnmarshalDecode` and `UnmarshalRead` in `encoding/json/v2`, and `DecMode.Unmarshal` through the `github.com/fxamacker/cbor/v2` interface.
  - The `fmt` scanners, `Scan` on a `database/sql` row and an interface method `Scan(dest ...any) error` such as `pgx.Row.Scan`.
- Reading from `bytes.NewReader` or `strings.NewReader` advances only the reader. The check also recognizes decoders and buffered readers from `encoding/json`, `encoding/json/jsontext`, `encoding/csv` and `bufio` built on them.
- A local initialized with one of those readers must never be reassigned or have its address taken. A call such as `json.NewDecoder(bytes.NewReader(raw)).Decode(&v)` can still fill its destination.
- A destination passed by pointer must hold a struct or another value the policy can sample.
- A decoder can reuse storage behind a slice or write through a value inside an interface. The check refuses a pointer to either unless it can establish that the variable is nil.
- One that is nil where the call runs is filled: `&x` of a local declared with `var x []T` or `var x any` and no value in the same block as the statement of the call, with no statement between that names `x`, as `var raw []byte` before `row.Scan(&raw)` or `var trailing any` before a check for trailing data. A block or a `case` of a `switch` or a `select` counts.
- A call in a loop's condition or post statement, a deferred call, a `go` statement, and a variable whose `var` declaration also declares something that names it, as `alias = &names`, are refused.
- The slice stays nil or holds one made-up element, and the `any` stays nil or holds a value of another package. A variable declared before a loop that the call is in is refused, since a later turn finds what the last one wrote.
- A map declared the same way, as `var raw map[uint64]any` before `dec.Unmarshal(data, &raw)`, is filled as a result is: it stays nil or takes a new map of one made-up entry. A pointer to a map that is not nil is refused, since the decoder adds its entries to that map, which other code may hold.
- A row scan can fill a pointer declared nil just before the call. The result is nil or a new cell holding a sampled value. A pointer that already has a target may let the decoder overwrite shared data.
- An `any` whose contents the check cannot tell, and a slice of anything but integers, such as the `[]any` that `Scan(dest...)` is given, are refused too: `json.Unmarshal is outside the package the check reads, and is given v, a any, which json.Unmarshal writes into, and the check cannot tell what the any holds: pass a pointer of its own type`.
- A helper can pass on an `any` parameter it never assigns if each caller supplies a pointer to a struct or a local map, directly or through another such parameter. Different callers can supply different types. The check fills the type the argument holds.
- A call through a value of such a function, whose callers the check cannot list, ends the check where it runs, and so does one where the `any` holds another type after all, as through a call on an interface, which the check does not count.
- The struct then keeps its value, or takes its zero value or one whose every field takes a made-up value, as a struct given by pointer does. In [`readColumns`](../internal/scenarios/cborfill/cborfill.go), the map passed to `decodeCBOR(data, &columns)` stays nil or gets one made-up entry. If a map is already non-nil when the decoder runs, the check ends because Go adds entries to the existing map.
- A nil pointer is not written through, since these functions report it as an error.
- The check does not run the `Read` of the reader they read from. A reader given as an interface that holds a type of the package, or a value of another package that reaches the scenario's values, as an `io.LimitedReader` around one, ends the check with an `*Unfinished`. A reader of the package given as its own type is refused.

#### How the check recognizes reads

- The check follows parameter uses through declarations, assignments and range variables. It looks for stores, `append`, `copy`, `clear`, `delete`, calls to writers or readers that fill a buffer, and methods it cannot resolve.
- A known receiver type lets the check apply the rules of its package. A local declared once with a known type and never reassigned also qualifies. If the scan cannot resolve a use, the check can still accept the helper when it can establish that every use reads.
- Where it passes the parameter on to a function or a method of the module, or calls a method of the module with a pointer receiver on it, the check reads that callee only to see that it reads the parameter, as `keys.Fingerprint(key)` passes `key` to `Valid`, which compares it with `nil` and calls `key.Bytes()` of `crypto/ecdsa`.
- The callee can copy out a string, number or struct of those, compare values, test a condition, use `len` or `cap`, copy values out, or convert to a string or number. A range must use its variables only for reads.
- It can return an error or library handle such as an `*sql.DB`. Calls it makes must themselves pass the read check.
- Listed writers, fillers, decoders, synchronization operations and calls that can run a function on the value fail the read check. So can an interface method whose implementation is unknown, or an interface argument whose methods the module supplies.
- Keeping a result that may still share memory can fail the check. A slice from `buf.Bytes()` shares storage. A clone from `slices.Clone`, `maps.Clone`, `bytes.Clone` or `strings.Clone` can share only what its elements hold.
- The read test also refuses a helper it is already reading or a chain more than six calls deep. The diagnostic names the use it could not verify.
- Passing strings, integers or a struct of them by value copies them. A struct with a pointer, slice or map can still share storage. A value method that changes a slice element writes through the copy.
- A call of a func value taken from what the parameter reaches and kept in a local, as `run := b.Mark` then `run()`, is a write, even where the method only reads: the scan does not tell which value the local holds where it is called.
- A method of `sync`, `sync/atomic` or `reflect`, or a library's decoder, called on what the parameter reaches is a write, as `c.N.Add(1)` on an `atomic.Int64` field is; a method of the module is read for what it does, whatever its name.
- A composite literal, a map key, a conversion or an append can retain the parameter. The check follows later writes through the fields and elements of those values.
- Comparisons, arithmetic, strings and numbers read from a parameter, and a digest such as `sha256.Sum256(xs)` carry no reference to it.
- A `time.Time` given by value is a copy too: code outside package `time` cannot write through the `*Location` it holds.
- A struct literal passed directly by value to a parameter of its own type can pass even if the call keeps it. Each field must be nil, contain no references, channels, functions or interfaces, or be a `*slog.Logger` or `*log.Logger` from a variable never reassigned. Other literals, pointers, interface arguments and variables use the ordinary rules.
- A store into a field of a struct the function was given by value, as `session.Expiry = t` for a parameter `session` of a struct type, changes the function's own copy and is no write either, unless it goes through a pointer, a slice or a map the struct holds, or the function also passes the struct on to another function of the module, which may write through a pointer the copy holds.

##### Functions stored in fields

- For an unexported function field, the check considers each function the package stores there. Uses must be calls, nil checks or assignments of top-level functions or literals, including stores in struct literals. A library function such as `os.RemoveAll` follows the outside-call policy.
- A module function or literal must be self-contained. It cannot capture local state, call module code, or use a value of a module type with methods or a type parameter. It may read a library’s basic or error variable such as `io.EOF`.
- It can call a library interface method on a parameter only when no type of its package implements the interface. It cannot ask a context for a value.
- The check excludes goroutines, deferred calls, channel operations and nested literals. It rules out unchecked assertions, non-map indexing, slicing, dereferencing, slice-to-array conversions, variable sizes in `make`, and integer division or shifts by a variable. These checks cannot exclude every panic.
- A module function or literal in the field cannot receive anything the tracked parameter reaches. Arguments, including variadic arguments and multiple results passed together, must carry no module code. This rules out functions, channels, interfaces other than contexts, and module types with methods, even inside other values.
- A function of a library is given what the outside call policy accepts, and is none that stops the program, waits as `sync` and `sync/atomic` do, reads through `reflect`, decodes, or takes a func.
- A field whose address the package takes, that it copies or passes on, or that it sets to anything else, as a constructor's parameter, makes the call a write.
- A nil check alone does not establish which function the field holds. An exported struct type, a construction that leaves the field unset, or a use of the struct by value that can produce a zero value can all prevent the check from ruling out nil.

#### Methods a library can call

When a library takes an interface with methods, the check examines the methods it could run on values of the module. For instance, `io.WriteString` can call `Write` on an `io.Writer`. The model does not run those methods just because the library could.

- A kept value such as a handler passed to `http.TimeoutHandler` follows the same rule, with the exceptions for logging and telemetry above. Its methods may forward to an interface it holds only if every type that implements it, in this package and in the packages of the module it imports, reads without writing.
- The check reads each method's body with the types of its package, loaded from source for the build the check reads, once per process for each package.
- A method can store into its own variables and copies. It cannot write through a shared pointer, slice, map or embedded pointer. It may append to a slice it made itself.
- A library method on shared storage must be known to read. Calling `Get` on a shared header reads it. Calling `Set` writes the map, even through a local copy. Growing a shared slice with `strconv.AppendInt` may overwrite bytes beyond its length.
- A method can use a fresh local or literal holding only data it made itself. A library object made in the call from strings and numbers can also qualify. The method must pass only plain values or slices it made.
- Methods cannot send, receive, select, start goroutines, create function literals or range over a channel or function. Calls into the module must themselves only read, up to six calls deep.
- Calls to libraries cannot pass on a function, an interface with methods or shared storage to fill or grow. This also covers a tuple passed as a whole or a slice spread into the call.
- This method check refuses generic functions. Asking a `context.Context` for information or passing it on counts as a read.
- A local name changes none of this: a store, an append or a range is judged by what it reaches, not by how it is spelled. A struct of no name that gets such a method from a field is judged the same way.
- Libraries may call optional methods even on an argument passed as `any`.
  - `io.WriteString` can call `WriteString`. `io.Copy` can call `WriteTo` on its source or `ReadFrom` on its destination.
  - The `fmt` functions can call `String`, `Error`, `Format` and `GoString`. `encoding/json` can call `MarshalJSON` and `MarshalText`.
  - `errors.Is` and `errors.As` can call `Is`, `As` and `Unwrap`. `database/sql` can call `Value` on a `driver.Valuer`.
- A value of the module that has one of these must have it only read too, and so must the values its fields and elements hold, which `fmt` and `encoding/json` reach. A value given as itself has only the methods of its type, not those of a pointer to it.
- The `fmt` functions also reach a value in a list, a map or a field of an interface type. So `fmt.Sprint([]any{v})` and `fmt.Sprint(box{v})`, where the field of `box` is an `any`, are refused where the `String` of `v` changes something. The check still misses what a library reaches behind a second interface or through JSON: see [the kinds it misses](#methods-the-check-does-not-see-run).
- An interface given to a library is judged by the value it holds where the call runs. The type may be of this package, of another package of the module, or one a function declares. If it has a method the library may run that does not only read, the check ends with `*Unfinished`. The message names the value, its type, the method and what to do: `at queryargs.go:139:12, s.heldValue() holds a value of type *soldOutError. sql.DB.ExecContext may run soldOutError.Error, which calls Error on an interface, which may hold anything at queryargs.go:22. The check does not run it there. Pass a value whose methods only read, or call sql.DB.ExecContext from a function of the package with fixed parameters and give that function a stub`.
- A slice of interfaces spread into the call, as `db.ExecContext(ctx, query, parts...)`, is judged by each element. It does not matter what put the element there. The message gives the first one that stops the check, as `parts[1]`.
- The operand can be written in any form the check reads: a variable, a field, an index, a literal, an append or the result of a call. A query given `nullableID(s.bin)`, a [function of the package](../internal/scenarios/queryargs/queryargs.go) that returns `nil` or a `uuid.UUID` as `any`, is read.
- A value that a call outside the package gives back in an interface is of a type the check does not know. The check asks what the value may keep.
  - A function of another package of the module may give back a value that keeps a pointer it was given, as [`far.Wrap(&s.n)`](../internal/scenarios/anyheld/far/keep.go) does. The check reads the function's body to tell. Where the value may keep one and is given to a library, the check ends with `*Unfinished`: `at keep.go:13:6, far.Wrap(&s.n) holds a value another package of the module made, which may keep a pointer it was given. fmt.Sprint may run a method that writes through it, and the check does not know its type. Give the function that made it a stub, or call fmt.Sprint from a function of the package with fixed parameters and give that function a stub`.
  - The same holds for an error, a field of a struct, an element of a slice, a method's result that may keep what its receiver does, and a value such a function only passes on.
  - A value in an entry of a map, or behind a slice or a pointer that the policy leaves out of a struct or a slice, is not made up. In a scenario that gives a library an interface, the check ends at the call that may keep the pointer there, and asks for a stub: `far.Table may keep a pointer it was given in an entry of what it gives back, which the check does not make up, and a library may run a method that writes through it`.
  - A value of a library outside the module, and one whose function keeps nothing it was given, is taken to have only methods that read.
- A deferred call is judged by the values its `defer` statement read. A later store to the same variable changes nothing.
- Except for forwarding by a kept value as described above, a method that calls a method of an interface does not count as one that only reads.
- A store to a shared variable is also refused: `sort.Sort is outside the package the check reads, and is given order{}, a order, whose Swap sort.Sort may call as sort.Interface, and order.Swap stores into swaps at ifacemethods.go:58, which the check does not follow`.

#### Methods the check does not see run

A method of your module may change something, as an `Error`, a `String` or a `MarshalJSON` that counts its calls. Where one of the following runs it, the check misses the change and can prove a rule that Go breaks. `FollowLibrarySource` makes no difference unless the entry says so.

- **A logger.** `log.Println(err)`, `slog.Info("failed", "err", err)` and the methods of a `*slog.Logger` run the `Error` or `String` of what they print. The check takes a logging call to do nothing.
- **A printer that looks behind a second interface.** Take a variable of type `any` or `error` that holds a list or a map of `any`, or a struct with an `any` or `error` field, such as a `*fs.PathError`. `fmt.Sprint` of the variable runs the methods of the values inside. `FollowLibrarySource` ends the check there.
- **JSON.** `json.Marshal` runs the `MarshalJSON` of a value in a `[]any`, in a map of `any` or in an `any` field. It also runs a `MarshalJSON` with a pointer receiver on each element of a slice, as of a `[]Price`.
- **Another package of your module that keeps the value or the pointer it writes through.** The check misses a method that runs:
  - inside that package, as where `bag.New(v)` keeps `v` and its `Show` method prints it,
  - on an error that a function of the package passes on from a helper, or gives in a slice, in a field or wrapped in another error,
  - because your code calls it itself on what the package gave you, as `h.Named().String()`,
  - on a value the package took out of a context for you.
- **A library that uses what your method gives it.** `fs.ReadFile(files, name)` runs the `Close` of the file that your `Open` returns. `FollowLibrarySource` refuses this call where `files` holds a pointer to what the scenario shares.

#### Callbacks passed to library calls

Some calls run the callback in the model. Others only sample the call’s results. For the latter, the model does not execute the callback body and cannot report a panic from it.

- `pgx.BeginFunc` and `pgx.BeginTxFunc` of `github.com/jackc/pgx/v5`, `sql.Conn.Raw`, `trace.WithRegion` and `pprof.Do` run the function they are given once, before they return, as the check runs a function given to `slices.ContainsFunc`.
  - Before the function, `BeginFunc` runs the `Begin` of the database it is given, and after it the `Commit` or `Rollback` of the transaction. The check runs neither. Where the database is of a type of your module, its `Begin` must only read, and so must the methods of every `pgx.Tx` your module declares, if `Begin` is a method of your module. Otherwise the check ends with an `*Unfinished` or refuses the call: `s.db holds a value of type countingDB. pgx.BeginFunc may run countingDB.Begin, which stores into *d.begun`. The same holds for `BeginTxFunc` and `BeginTx`.
  - Each of its parameters takes a value the policy makes up that is not `nil`, as the transaction `BeginFunc` begins, except a context, which is the context the call is given, so a value it holds is found.
  - Where the call returns an error, it may also fail before it runs the function, as a transaction that cannot begin or a closed connection does: it then gives an error of another package and runs nothing.
  - Where it runs the function, the error is the function's, or, where that is `nil`, `nil` or an error of another package, as a commit may fail. `trace.WithRegion` and `pprof.Do` always run it.
- `pgx.CollectRows(rows, f)` of `github.com/jackc/pgx/v5` is read as pgx writes it where the rows are of a type of the package, as the rows a fake database's `Query` gives. The slice then holds what the fake's own `Next` and `Scan` yield, in order, and nothing the check makes up.
  - The call asks `Next` for each row, runs `f` on it and appends what `f` gives. It stops at the first error `f` returns, without asking `Err`. With no row left it asks `Err`. It calls `Close` once before it returns, on every way out. The check makes only these calls on the rows, in pgx's order, so a fake that counts calls or takes a lock in one of them sees the same calls as under Go.
  - Each of these is the method of the type the rows hold, read as [a method called on an interface](#calling-a-method-through-an-interface) is, so a lock the fake takes or a field it writes there is taken or written in the model.
  - When no row fails and `Err` returns `nil`, the slice is not `nil`, even with no rows. When a row or `Err` fails, the call gives `nil` and the error.
  - `f` is `pgx.RowTo[T]`, `pgx.RowToStructByPos[T]`, a function literal, or a function of the package with no stub. Function literals and package functions run as for `slices.ContainsFunc`. Any other function is refused, as one a variable holds: `a scenario check runs pgx.RowTo, pgx.RowToStructByPos, a function literal or a function of the package with no stub, and this is scan: make this call in a function of the package that an actor or Setup calls, and give that function a stub`.
  - `pgx.RowTo[T]` gives `Scan` a pointer to a new `T`: a boolean, an integer, a string or a value held whole, as a `uuid.UUID`.
  - `pgx.RowToStructByPos[T]` gives `Scan` a pointer to each field of a new `T`, in order, for a struct of such fields, also one declared inside the function. As pgx does, it asks `RawValues` first. Where the row has more values than the struct has fields, it asks `RawValues` a second time, does not call `Scan`, and gives an error of another package. pgx makes that second call to put the value count in its error text.
  - Each row takes an array for what `Scan` is given, and the slice one more, from the [16 objects](#limits-of-the-tool) a caller may make at the call. So one call collects at most 15 rows, fewer where the caller runs the call again, and a row past that ends the check with an `*Unfinished`. The cells `pgx.RowToStructByPos[T]` makes for a field are counted apart from those of the other fields, so the most is 15 rows for a struct of any number of fields.
  - Other forms are refused: a struct with an embedded, unexported, or `db:"-"` field; a `T` of another kind such as a slice or pointer; and other pgx row functions such as `pgx.RowToStructByName[T]`. The message says what was read: `a scenario check reads pgx.RowTo of a boolean, an integer, a string or a value held whole, as a uuid.UUID, and this is a []string: make this call in a function of the package that an actor or Setup calls, and give that function a stub`.
  - The check refuses a stub for `pgx.RowTo` or `pgx.RowToStructByPos` whenever it reads a `pgx.CollectRows` call passed that function: `the stub for pgx.RowTo stands in for no call: pgx.CollectRows runs pgx.RowTo, and a scenario check reads pgx.CollectRows without the stub. Remove the stub, or make this call in a function of the package that an actor or Setup calls, and give that function a stub`. Because pgx calls the row function itself, the stub would never run, and the check would read `pgx.CollectRows` without it.
  - A panic in a method of the rows stops the program. Where a deferred `recover` could stop it, Go closes the rows on the way out, which the model does not follow, so the check ends with an `*Unfinished`.
  - Rows that are `nil` stop the program, as in Go. Rows the fake does not make its own methods for, as a `RawValues` that comes from a `pgx.Rows` it embeds, end the check with an `*Unfinished` where the call reaches that method.
  - Rows of a type outside the package end the check with an `*Unfinished`, also where no type of the package implements `pgx.Rows`. The check runs none of their methods: `pgx.CollectRows is given rows of a type outside the package, whose Next, Scan, Err and Close a scenario check does not run, so it cannot know what they give or change: declare the rows' type in the package the check reads, or make this call in a function of the package that an actor or Setup calls, and give that function a stub, at rows.go:12`.
- `pgx.ForEachRow(rows, scans, f)` of `github.com/jackc/pgx/v5` is read over the same rows as `pgx.CollectRows`, as pgx writes it.
  - For each row the call asks `Next`, gives `scans` to `Scan` and runs `f`. It stops at the first error `Scan` or `f` returns, without asking `Err`, and gives that error. With no row left it asks `Err`, and where that gives `nil` it asks `CommandTag`, whose value it gives. It calls `Close` once before it returns, on every way out.
  - `f` is a function literal or a function of the package with no stub, and runs as for `slices.ContainsFunc`. It can write the caller's variables and what the scenario shares, and take locks. Any other function is refused: `a scenario check runs a function literal or a function of the package with no stub on each row, and this is elsewhere.Note: make this call in a function of the package that an actor or Setup calls, and give that function a stub`.
  - Rows that are `nil`, rows of a type outside the package, rows that do not make a method of their own, and a panic in a method of the rows or in `f` are treated as for `pgx.CollectRows`.
- `backoff.Retry` of `github.com/cenkalti/backoff/v7`, and `strings.ContainsFunc`, `IndexFunc` and `LastIndexFunc` run the function they are given any number of times before they return, and never after.
  - A module helper can qualify when it only invokes the callback, checks it for nil, supplies a default literal or forwards it to another qualifying call in its package. It cannot retain the callback, start a goroutine with it or refer to it in a closure.
  - A logging literal can call `Debug`, `Info`, `Warn`, `Error`, `Print`, `Printf` or `Println` under a nil check on a captured `*slog.Logger` or `*log.Logger` that is never reassigned. Its arguments must be basic constants or the literal’s own basic or error parameters.
  - The call must be given no error or other interface but a `context.Context`, since the error it passes the literal might be one of the scenario's, whose `Error` method the logger would run.
  - The call reads the same way when it is given a predicate of a rune that only compares the rune: `unicode.IsControl` or another `unicode.Is` function of one rune, or a function of the package or a function literal whose body is one `return` of the rune and constants joined by `==`, `!=`, `<`, `<=`, `>`, `>=`, `&&`, `||` and `!`, calls of such predicates given the rune or a constant, and `strings.ContainsRune` of a constant string and the rune. A predicate a stub stands in for is refused.
  - A self-contained literal can also pass, such as one that scans a row into its own local. It must meet the [rules for functions stored in fields](#functions-stored-in-fields). It cannot call a stubbed function. It may inspect a parameter that can hold module code by a method call, comparison, checked assertion or type switch without binding a name. It cannot return, store or forward that parameter.
  - Any other function such a call is given is refused.
- A call outside the package given a clock, a function value of type `func() time.Time` that a library may keep and read when it likes, as `cache.NewManager(id, store, now)` does, reads as a call outside the package where every function the value may hold only reads the time: `time.Now`, a function of the package whose body is `return time.Now()`, or the method of an interface of the package each of whose types in the package has such a method or embeds the interface.
  - A value the code never sets is `nil`, and so is a clock given as `nil`, so the callee must be a function of another package of the module whose source first gives the parameter `time.Now` or a function literal of its own where it is `nil`. A method value of an interface written at the call, as `c.Now`, is refused, as it is everywhere.
  - The value is read where the call is made, and one that holds a function the check did not see the code set, as through a pointer to the field, ends the check with an `*Unfinished`. Any other function a library keeps is refused.
- `context.AfterFunc` registers a function to run when a context is done. A context in a scenario is never done, as the calls of `context` listed under [Stubs](#stubs) say, so the function never runs, and the check does not read it. The `stop` function it gives returns either answer.
- `time.AfterFunc(d, f)` runs `f` on a goroutine of its own, read as a `go` statement's function is, which the call starts: it may run at any later step, as no clock says when `d` has passed.
  - The timer it gives is an object of the check's.
  - The goroutine runs `f` only where the timer is armed when it starts, and disarms it. `Stop` disarms it and gives whether it was armed, so `true` means `f` does not run.
  - `Reset` gives the same and arms it again; where it was not armed, it starts another goroutine of the same function, given what the first was. A `Reset` that would start more goroutines than a `go` statement may ends the check with an `*Unfinished`.
  - In such a package, a call outside the package given a `*time.Timer`, as itself or inside a struct, a slice, a map or a channel, is refused unless a stub stands in for it, since it may stop or reset a timer `AfterFunc` made. In a package that calls `time.AfterFunc`, `Stop` and `Reset` on a timer it did not make, as one `time.NewTimer` made, give either answer; in any other package they stay calls outside the package.
- An option a library outside the module makes, as `sdktrace.WithMaxQueueSize(n)` of OpenTelemetry, is a func the library runs to configure what it is given. The check takes it to change nothing the scenario shares, and reads what the option is made from as it reads what any call is given. An option the package makes, and a function literal, are refused: `sdktrace.WithBatcher (trace.WithBatcher) is outside the package the check reads, and is given ownOption(t), a trace.BatchSpanProcessorOption, which the call may run, and the check does not follow`.
- A function of another package that the policy makes up, as one a call returns, does nothing, and returns a made-up boolean, integer, string or error where it returns one.

#### Calling a method through an interface

- An interface holding a type of the package runs that type's own method.
- For a type of another package, the check uses the stub if given, otherwise the policy.
- A method of an interface that no type of the package implements is refused only where the policy refuses it.
- One such method the policy could not make up a result for is read: a method named `Done` whose parameters are booleans, numbers, strings, or arrays or structs of those, given one argument each, and that gives a `<-chan struct{}`, alone or with a `bool`, as `Done(journeyID) (<-chan struct{}, bool)`.
- The check makes the channel up, one for each receiver and each set of arguments, the same on every call, and the model may close it at any step, or never; every caller waiting to receive from it then goes on, as `close` has it.
- With a `bool`, the call gives `false` with a nil channel, as for a key it does not know, or `true` with the channel.
- A nil interface stops the program, as in Go.
- A value of another package is held as one placeholder for its type, so two receivers of one type of another package share their channels: the model does not reach a state where one has closed and the other, for the same arguments, has not.
- A model that makes no such channel has no step that closes one.
- Where the interface holds a value of another package that reaches the scenario's values, as a `sort.IntSlice` of its slice, the method may change them, and the check ends with an `*Unfinished` there.

#### Errors from library calls

- An error the policy gives is an error of another package: the check does not know its text or what it wraps.
- `errors.Is` on it may give either answer.
- Where `errors.As` or `errors.AsType` reaches one before it finds the type it asks for, a type of another package may be in it or not, and one that is in it is made up as the policy makes a value of that type.
- A type of the package ends the check there with an `*Unfinished`.
- A type of another package that the policy cannot make up, such as a slice, is refused.
- `Error` on it gives any text, as the policy gives for a string.
- `==` or `!=` between it and an error other than `nil`, as `err == io.EOF`, ends the check with an `*Unfinished`, because the check does not know which error it is: compare with `errors.Is`, or give the call a stub.

### Loading the packages

A scenario runs `go list -export` once for its directory. The packages of its own module are read from source. The standard library and other modules are read from export data, which holds their exported declarations and no function bodies. A package that Go cannot build has no export data, so it and the packages that import it are read from source.

Later checks of the same package in the test process use the same load. It is read again when a file of the module, or of a module replaced with a directory, changes. The standard library and the module cache are not looked at again. A load with an import that Go cannot find is not kept.

### Durations

A `time.Duration` counts nanoseconds, and the checker computes in 32 bits, which 2.2 seconds of nanoseconds already pass. So the model holds a duration as `<<days, seconds, nanoseconds>>` and computes it exactly, over the whole range Go has, about 292 years either way. `10 * time.Minute` is `<<0, 600, 0>>` and `-1` is `<<-1, 86399, 999999999>>`: only the days are negative. A contract in TLA+ reads and writes a duration this way, and [one of unknown length](#times-and-the-clock) with two more parts.

No operation on a duration is sampled: a sample such as -1, 0 or 1 could leave out what Go gives. Each one is computed, or gives [an unknown value](#unknown-values). A function of package `time` that these tables do not name is refused.

| Operation | What the check does |
| --- | --- |
| `+`, `-`, `*`, `/`, `%`, `<<`, `>>`, `++`, `--`, `==`, `<` and the other comparisons, `min`, `max`, `cmp.Compare`, `slices.Sort`, in rules too | Computed. |
| `&`, <code>&#124;</code>, `^`, `&^` | Refused. |
| `Round`, `Truncate`, `Abs` | Computed. |
| `String` | Computed, and unknown beside [made-up values](#numbers-a-call-makes-up). |
| `Nanoseconds`, `Microseconds`, `Milliseconds`, and an integer conversion of `d` or of `d.Seconds()` | Computed. A number past 32 bits is unknown, and so is one of a duration of unknown length, and any beside [made-up values](#numbers-a-call-makes-up). |
| `Seconds`, `Minutes`, `Hours` | A `float64`, which is zero or a value of its own. Comparing that value ends the check, ordering a float is refused, and its text is unknown. |
| `time.Duration(n)`, and a shift by `n` | Computed. Beside [made-up values](#numbers-a-call-makes-up), a duration that compares either way. So does `time.Duration(n)` of an unknown `n`, and a shift by one ends the check. Of a float, refused. |
| `time.ParseDuration` | Computed for a constant. Any other text gives a duration that compares either way, or zero and an error. |
| `fmt` with `%v`, `%s`, `%q` and `%d`, and `Sprint` or `Sprintln` of one | The text Go prints, and unknown beside [made-up values](#numbers-a-call-makes-up). With `%x`, for a pointer or a type that embeds a duration, and for `Sprint` of several values with a duration among them or of an interface that may hold one, unknown. |
| A method called through an interface that holds a duration | A number or a text it gives is unknown. Any other result ends the check. |
| A method kept as a value, as `count := d.Milliseconds` | Ends the check. |

A method reads a duration the same way through a pointer and from a struct that embeds it.

A duration a call of another package gives, as `rand.N(time.Hour)`, or that a decoder fills, as a timeout read from a file, may be of any length. What the code has learned of it stays true: after `if cfg.TTL <= 0 { return }`, `cfg.TTL > 0` holds. One made in a loop compares either way each time, and so does what arithmetic, `min` or `max` makes of one. A map a call gives whose keys are durations, or arrays or structs that hold one, ends the check, since no lookup could find an entry. A type defined from `time.Duration`, as `type interval time.Duration`, is an integer.

While the scenario holds such a duration, a call on an interface value of another package that gives a number or a text, as `res.RowsAffected()` on a `sql.Result`, ends the check. The number may come from anything the value can reach, and the check does not work out what that is. Give the call a stub: `"sql.Result.RowsAffected": func(sql.Result) (int64, error) { return 1, nil }`.

#### Numbers a call makes up

An integer the [outside call policy](#sampled-results) makes up is one of a few samples, and a text one of two. A time or a duration is exact. Compared with each other they would give one answer where Go gives two. The check does not follow a made-up number through the code. Once a call gives a scenario a made-up value that a number or a text can come from, no conversion between the two is known:

- `time.Duration(n)` and `time.Unix(n, 0)` of an `n` that is not a constant compare either way. So `time.Duration(cfg.Seconds) * time.Second` is not exact there, even where `Setup` gives `cfg.Seconds`.
- A number or a text taken from a time or a duration, as `d.Milliseconds()`, `int(d / time.Second)`, `t.Unix()` or `d.String()`, is [unknown](#unknown-values).

A made-up value counts unless every part of it is a boolean, a time, a duration, an error, another interface than `context.Context`, or a pointer to an object with no exported field, such as a `*strings.Reader`. So a number, a text, a slice and a map count, also in a field of a struct at any depth. A context counts, since Go may find a number in it that the check does not know. An error, an interface or such an object counts once the code calls a method of it that gives a number or a text, or prints it. After `_, err := db.ExecContext(ctx, query)`, `err != nil` leaves `d.Milliseconds()` exact, and `err.Error()` does not. A result the code drops does not count, and nor does a call of an interface's method where the interface holds only types of the package. A check that stops there names the calls. Give each a stub, or give one to the function it is in:

```go
func (p *poll) late() bool {
	n, _ := strconv.Atoi(p.text)
	return p.timeout.Milliseconds() < int64(n)
}
```

```text
the code or a rule reads time.Duration.Milliseconds at poll.go:16:9, which the check does not know beside numbers or texts it made up, since it makes up what a call outside the package gives (strconv.Atoi in poll.late): add a stub for each of those calls, or for the function it is in, to the scenario's Stubs. Where it depends on the machine's clock too, give time.Now a stub that returns a time of your own, as time.Unix(1000, 0), or give that call a stub. Nothing was proven.
```

Comparing times and durations needs no stub. `now.After(time.Unix(c.Exp, 0))` explores both answers, where `now.Unix() > c.Exp` ends the check.

#### What ends the check

Where the model cannot hold a result, the check ends with an `*Unfinished` that says why, and never with a pass:

- A duration that leaves its range, where Go wraps around, and a product of two durations that are both above 2.147483647s.
- An integer conversion of `Seconds()` for a duration of 194 days or more that is less than a microsecond short of a whole second. Go computes `Seconds()` as a `float64`, which can round up there.

An integer of a duration above 2.147483647s, as `int(10 * time.Minute)` of a variable, and more than 24 days in `Milliseconds()`, are [unknown](#unknown-values). Convert to a coarser unit first: `int(d / time.Second)` gives the whole seconds, up to 68 years of them.

### Times and the clock

No operation on a time is sampled. Each one gives what Go gives, takes every answer Go can give, or gives [an unknown value](#unknown-values).

| Operation | What the check does |
| --- | --- |
| `time.Time{}`, `time.Unix`, `time.UnixMilli`, `time.UnixMicro`, and `time.Date` of constants in `time.UTC` | Computed. Where a number is unknown, or stands beside [made-up values](#numbers-a-call-makes-up), a time that compares either way. |
| `time.Date` of anything else, `time.Parse`, `time.ParseInLocation`, `ZoneBounds`, and `AddDate` | A time that compares either way with any time, also where the time `AddDate` moves is exact. `t.UTC().AddDate(0, 0, 0)` is `t`. Elsewhere even a shift by nothing may move a time the clocks went over twice. `Date` stops the program on a nil location, as Go does. `ParseInLocation` may stop on one or go on, since Go looks at the text first. So the check can report a stop for a text that names its own zone, where Go needs no location. One from `time.LoadLocation` may be nil where the code drops its error. |
| `time.Now`, `time.Since`, `time.Until` | Every answer some clock gives, as below. |
| `Before`, `After`, `Equal`, `Compare`, `Sub`, `Add` | Computed for times the program makes. For readings of the machine's clock, every answer some clock gives. `Sub` gives the longest or the shortest duration where two times are more than 292 years apart, as Go does. |
| `IsZero` | Computed. After a shift by the calendar that could reach the zero time, either answer. |
| `Round`, `Truncate` | Computed for times the program makes. A reading of the machine's clock gives a time that compares either way. |
| `UTC`, `Local`, `In` | The same time without its monotonic reading. `In` stops the program on a nil location. |
| `Unix`, `UnixMilli`, `UnixMicro`, `UnixNano`, `Nanosecond` | Computed for times the program makes. A number past 32 bits is unknown, and so is that of any other time, and any beside [made-up values](#numbers-a-call-makes-up). |
| `IsDST`, `Location` | Either answer, and a location the check does not know. |
| `Year`, `Hour` and the rest of the calendar, `Format`, `String`, and the `String` of a `Month`, a `Weekday` or a `Location` | Unknown. |
| `NewTicker`, `Ticker.Reset`, `Tick` | `NewTicker` and `Reset` stop the program on a period that is not positive, as Go does, and explore both where the check does not know it. `Tick` is refused where the code keeps its channel: use `NewTicker`. |
| `NewTimer`, `After`, `AfterFunc`, `LoadLocation`, `FixedZone`, `Timer.Stop`, `Timer.Reset`, `Ticker.Stop` | An object the code can pass on, or either answer. `Stop` and `Reset` of a `Timer`, and `Reset` of a `Ticker`, stop the program on one the code made itself, as a zero `time.Timer`, as Go does. |
| `UnmarshalText`, `UnmarshalJSON`, `UnmarshalBinary`, `GobDecode` | The time keeps its value, is zero, or compares either way, as one `json.Unmarshal` fills. Through an interface or an embedded time, they end the check. |
| The `Marshal` and `Append` methods | End the check, unless Go drops what a `Marshal` method returns. |
| `fmt` with `%v`, `%s` or `%q` | Unknown, as any text that holds it is. `Errorf` makes an error whose text the check does not know. |
| `==`, `!=` and a map keyed by a time, even inside a struct | Refused, since Go compares the location and the monotonic clock reading too: use `Equal`. A comparison of interfaces that reaches a time, as in `errors.Is` or a context lookup, ends the check. |

A method reads a time the same way through a pointer and from a struct that embeds it.

#### Unknown values

`time.Now().Unix()` is a number the check does not know, and `now.Format(time.RFC3339)` a text. The code can keep one, log it, give it to a database call and make a time or a duration of it again. The code may also return one, store it, send it, put it in a text or wrap it in an error, which is then unknown too. Every other use ends the check with an `*Unfinished`: a comparison, a sum, an index, a length, a map key. So may a variable or a field that holds an unknown number on one path and a known one on another. So does a call of another package that gets one and gives back a number or a text the code keeps, as `strings.TrimSpace(now.Format("2006"))`. Where such a call gets a pointer, a slice, a map, an interface or an error, the check does not look for what it leads to, and ends if any object of the scenario holds one. An object, an interface or an error of another package forgets that what it was given is unknown. What it gives back is made up, as any [sampled result](#sampled-results) is, so a rule about `strings.NewReader(now.Format("2006")).Len()` can pass where Go breaks it. A contract in TLA+ can read the whole state, so there the check ends once any variable holds one, a local one too. The message names what gave it:

```go
func (t *token) check() {
	t.live = time.Now().Unix() < t.expires
}
```

```text
the code or a rule reads time.Time.Unix at token.go:11:11, which the check does not know: give time.Now a stub that returns a time of your own, as time.Unix(1000, 0), or give that call a stub. Nothing was proven.
```

So `exp := time.Now().Add(time.Hour).Unix()` followed by `time.Unix(exp, 0).After(now)` runs, and both answers are explored. `time.Now().Unix() > exp` ends the check. Compare times in place of numbers, which works beside [made-up values](#numbers-a-call-makes-up) too. Where nothing is made up, a stub for `time.Now` makes the numbers exact.

**The machine's clock.** The model does not know what `time.Now()` reads, so it explores every answer some clock gives. A deadline may pass between two readings, and it may not. The answers of one run agree with each other: after `now.Before(expires)`, a deadline that is later than `expires` is ahead of `now` too, for every caller.

- A later reading is equal or later, never earlier. One caller's reading comes after another's where a synchronization point parts them, as an `Unlock` and the `Lock` after it do, and a goroutine's readings come after those its caller took before the `go` statement. Otherwise Go may take them in either order, and so does the model.
- That holds while both times keep their monotonic reading. `UTC`, `Local`, `In`, `Round` and `Truncate` drop it, as in Go, and the wall clock then decides. `Add` drops it too where it leaves the years 1885 to 2157. The model does not know the machine's year, so a time shifted 47 years ahead or 75 years back compares either way. A machine may set its wall clock back, so the model explores that too: `time.Now().UTC()` may be before an earlier `time.Now().UTC()`.
- The wall clock reads a time from 1970 to October 2243, so `time.Now().Before(time.Date(2300, 1, 1, 0, 0, 0, 0, time.UTC))` always holds. Two readings are less than 274 years apart.
- The model tells readings apart by the call that took them. A reading in a loop compares either way with every time but those before 1970, also with itself.
- After `time.Sleep(d)`, a caller's next reading is at least `d` after those before it. Sleeps of more than a year in all end the check. A `Sleep` in a loop does not count: after it, the model may find that less time passed than Go does.
- The end of a function `sync.Once` runs is no synchronization point of the model. A caller that finds the work done may read the clock before what that function read, so `time.Since(s.started)` may be negative there, which Go does not give. A lock around both orders them. `Timer.Reset` does not order the readings of its function after those of its caller either.
- A goroutine `Setup` starts runs beside the rest of `Setup`. Only what `Setup` read before the `go` statement comes before what the goroutine reads.

**The cost of stored readings.** Each reading the code keeps is compared with the others in every order, so code that stores several is expensive to search. A sliding-window limiter called twice by each of two callers takes 438 states, and one called three times 10,634. With a stub for `time.Now` it takes 64 and 168. A reading passed to a function that then calls `UTC` counts too, since the model keeps the order of both of its clocks. One check of a service that installs packages fell from 6,040 states to 407 with such a stub, and from about three seconds to under one.

This limiter admits one request a minute:

```go
func (l *limiter) allow() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	if now.Sub(l.started) >= time.Minute {
		l.started, l.used = now, false
	}
	if l.used {
		return false
	}
	l.used = true
	return true
}
```

The rule that one of two callers is admitted does not hold, because a minute may pass between them. The counterexample ends with the window `Second` started:

```text
final state:
      limiter {mu: unlocked, started: <the clock reading of Second at limiter.go:18:9>, used: true, first: true, second: true}
```

**A clock of your own.** To check what happens inside one minute, say what the clock reads. A stub for `time.Now` stands in for every reading, `time.Since` and `time.Until` included. With this one the rule holds:

```go
check.Stubs = map[string]any{"time.Now": func() time.Time { return time.Unix(1000, 0) }}
```

Code that is given its clock, as a field `now func() time.Time`, needs no stub: `Setup` gives it a function that returns a time. A clock that moves is a field the scenario writes, with a caller that writes it, as [`TestAScenarioMovesItsClock`](../internal/scenarios/times/times_test.go) does. Such times are exact, so the check can also [follow library source](#following-library-source). The machine's clock is a guess, and a check that follows library source refuses it.

**The time between two readings.** `now.Sub(start)`, `time.Since` and `time.Until` of the machine's clock give a duration the model does not know. It compares it, negates it, adds a duration to it, and adds it back to `start`. Two such durations with one end in common, as two `time.Since(start)` in a row, compare as their other ends do; any other two compare either way. That sum is `now` by the monotonic clock only: Go moves the wall clock of `start` by what passed, so after `UTC()` the two may differ. Other arithmetic, `min` and `max`, as `min(left/2, time.Minute)`, give a duration that compares either way, and a time one is added to, as `now.Add(left / 2)`, does too. A use that needs its length ends the check with an `*Unfinished`: a divisor, a map key, a sort, a comparison inside a struct, an array or an interface, and a rule that compares it. Compare it in the code and keep the answer for the rule, or give the check a clock of its own.

A contract in TLA+ reads a time as `[at |-> <<days, seconds, nanoseconds>>, by |-> origin]`: `at` is a [duration](#durations) after the origin, and the origin of a time the program computed is the start of year 1, `<<"", 0, "wall">>`. The unknown time between two readings is a duration with five parts, the origins of both readings after the three numbers, and those numbers are then not its length. `GoDurationKnown(d)`, which `GoData` defines, is false for one, so a rule can say what it means there:

```text
EXTENDS GoData
Elapsed == goHeap[goRoot]["elapsed"]
Known == GoDurationKnown(Elapsed) /\ Elapsed = <<0, 3600, 0>>
```

### Following library source

Set `check.FollowLibrarySource = true` before `check.Verify(t)` to read calls such as Go 1.27's `uuid.Nil()` from source. Its body returns `UUID{}`, so the result equals `uuid.UUID{}`. With the option off, the checker can also choose a nonzero UUID. A stub for the call takes precedence either way.

The option covers three kinds of function in another package.

- **A closed leaf** has no receiver, type parameters or arguments. Its only statement returns an integer or string literal, an empty array literal or an empty struct literal. Array elements and exported struct fields must be booleans, integers other than `uintptr`, or strings. Private fields, calls and global reads leave the function on the usual outside-call path.
- **A constructor or value method of a sealed scalar struct**, such as `pgconn.NewCommandTag` and `pgconn.CommandTag.RowsAffected`. Every field of the struct must be unexported and hold a boolean, an integer or a string. The function may take and return only values of those types and such structs. A constructor returns the struct alone and belongs to its package. The struct can be generic when its type arguments are booleans, integers or strings. The check follows a constructor only when the scenario also calls a value method of the struct that has no stub. With every such method stubbed, nothing looks into the struct, and the constructor stays an ordinary outside call.
- **The cache of `github.com/hashicorp/golang-lru/v2`**: `lru.New`, `Cache.Add` and `Cache.Get`, for keys and values that are booleans, integers or strings.

For a struct of private scalars, the check reads or refuses the constructor or method. It never samples one. The body may use local variables, private fields, `len` and an index of a string, conversions between integers, arithmetic, comparisons, `if`, `for` and `break`. It may call functions of any package whose bodies keep to the same list, including generic ones, and a stub can stand in for such a call. A package variable, a map, a slice, a pointer or a call through a function value refuses the check. So does a method kept in a value, as in `rows := tag.RowsAffected`: call the method where it is used. The message gives the calls that led there and the position in the library:

```text
(github.com/jackc/pgx/v5/pgconn.CommandTag).Insert -> strings.HasPrefix -> internal/stringslite.HasPrefix: body outside the admission list: it evaluates s[:len(prefix)]
```

With the option on, the check also looks at the types a library call is given, whatever its [source](#what-a-library-call-may-write) says. A call into another module that the check neither follows nor knows is refused if it can reach memory the scenario holds, through what it is called on or given. Booleans, numbers, strings and structs or arrays of them are copies and stay allowed. So does a pointer to an object only the library made, such as a `*strings.Reader`. Give any other call a stub.

`RowsAffected` reads a count of up to nine digits. It multiplies by ten once more after the last digit, so a tenth digit takes the checker past 32 bits and ends the check with an `*Unfinished`.

The cache needs no stubs:

```go
func cacheRoundTrip(b *cached) {
	c, _ := lru.New[int, string](1)
	first := c.Add(1, "first")
	second := c.Add(2, "second")
	_, old := c.Get(1)
	value, ok := c.Get(2)
	b.ok = !first && second && !old && ok && value == "second"
}
```

A capacity of two keeps the first key, and the rule that `b.ok` holds fails. Callers that share a cache take its lock as Go does, so the check explores their calls in every order.

The capacity must be a constant in the call. Any other function that takes or returns a cache, such as `Cache.Contains` or `NewWithEvict`, needs a stub:

```text
b.size is not a constant, and the check reads lru.New for one size at a time: write the number in the call, or give the call a stub
c.Contains (lru.Cache[int, string].Contains) takes or returns a type the check reads field by field, and is no function it follows: add a stub for it, "lru.Cache[int, string].Contains", to the scenario's Stubs
```

The check leaves out a branch of the library that the call rules out, as the one for a callback that `lru.New` does not pass. The model still tests the condition there, and ends with an `*Unfinished` if the branch would run.

A sample can miss a counterexample. When any setup, actor, goroutine or rule of the scenario uses a sample or an approximation beside a followed value, generation stops with a message at the first such call or variable. It names that one and the first followed call. This happens even when the two values touch unrelated state. For example, one actor may store a followed value in one field, and another actor may store a sample in a field no rule reads. Bind a call the message names to continue. For `b.ok = library.Two() == 2 && library.Other() == 2`, it says:

```text
check_test.go:10:50: cannot combine a followed value with a sampled or approximate value: library.Other is approximate, and the check follows library.Two at check_test.go:10:28: bind one of the calls
```

A call through a function value counts every function the package's code gives that value. A package variable that another package's call initializes counts as an approximation, because the call may return `nil`. So does an imported pointer or interface variable, except a standard library error the check knows.

A caller can use `context.Background`, `context.TODO` and the methods of the context they give, exclusive mutex locking, `sync.Once.Do` and `sync.OnceFunc` without introducing a sample. A context from any other call, as `context.WithCancel` or `context.WithTimeout`, is an approximation. The check reads the wrapped function and refuses an explicit panic in it.

Bind the other call in `Stubs` to give it a result the checker can read. If the message names a variable or a call no stub can replace, bind the followed call. The check considers all branches, including ones that the setup may prevent at run time. The option applies only to `Scenario` checks with Go rules. A TLA+ contract, `Generate`, `SourceScenario` and `Model` keep their usual call handling.

Following costs time and memory. When a call may be such a function, the check reads its library, and every package that imports the library, from source. The process keeps what it read, so later checks of the package do not repeat it. For a package whose build has 779 packages, the load took 0.6 seconds and 250 MB. With a body from `github.com/google/uuid` it took 1.0 second and 600 MB.

### Stubs

A call outside the package that the policy refuses gives the name a stub takes, and a stub also stands in for a call the policy reads. `Stubs` maps that name to a function of the test that stands in for the call. The tool reads the stub as it reads the package's code, in place of the call:

```go
// roll calls rand.Intn(10).
go2tla.Scenario[*box]{
	Setup:  fresh,
	Actors: map[string]func(*box){"a": (*box).roll},
	Rules:  rules,
	Stubs:  map[string]any{"rand.Intn": func(n int) int { return n - 1 }},
}.Verify(t)
```

- **The name** is the call's, as the refusal spells it: `rand.Intn` for a function, `time.Time.Unix` for a method, `Clock.Now` for a method of the interface `Clock`, `interface{Now() int}.Now` for a method of an interface a field writes out as `interface{ Now() int }` and gives no name, with the type as Go prints it.
- **Two packages with one name** need the import path in the key, as `example.com/app/client.Read`. The short key is refused when the package calls `Read` from two packages named `client`. It is also refused when the package imports the standard `strings`, never calls its `Index`, and calls `Index` from another package named `strings`. The refusal names both: `ambiguous stub "strings.Index" may stand for example.com/app/strings.Index or strings.Index: use the package import path`. A key that is the import path of a standard function the package calls, such as `strings.Count`, stubs that function only.
- **Generic functions** can take a separate stub for each instance. For example, `feed.Identity[int]` and `feed.Identity[string]` select different stubs even when Go infers the arguments. Write the types in declaration order, separated by a comma and space. An exact name takes precedence. A bare function name can cover one instance only, even if two instances have the same signature. An unused instance key must name an instance in the package. If you stub one instance, cover the others the scenario calls too. Where two packages of one name each declare a type argument, write the type with its import path, as `library.Same[example.com/left.Item]`. Package initialization follows the same precedence. If the checker cannot determine which instance stub could change package state before setup, it refuses the check.
- **Methods of generic types** are named with the receiver's type arguments, as `crate[event].get`. The name is the same in generic code: `c.get()` in `func taken[E any](c *crate[E]) E` runs the stub for `crate[event].get` when `c` is a `*crate[event]`. The arguments are read as Go types. An alias among them stands for its type, `crate[[]byte].get` and `crate[[]uint8].get` name one call, and a constant can give an array's length, as in `crate[[sha256.Size]byte].get`. A stub for an instance the package does not use is kept when the generic type takes those arguments. The check refuses two names for one call: `the stubs "crate[[]byte].get" and "crate[[]uint8].get" name one call, and only one of them could run: keep one`. It also refuses one name that could mean two instances, and gives both names: `the stub for library.Slot[client.Item].Get names more than one instance: give each a stub of its own, named "library.Slot[example.com/left.Item].Get" and "library.Slot[example.com/right.Item].Get"`. Two types of one name that functions declare inside their bodies cannot be told apart, so rename one of them.
- **A name no call has** is refused. A method is named by the type that declares it and not by one that embeds that type or by an alias of it, a function of the package without the package's name, and a method of a generic type with the call's type arguments, as `feed.Stream[event].Recv`. A stub under any other spelling would run nowhere, and the check would read the call it was written for by the code or by the policy. The refusal gives the name of the call where the check reads one like it, or finds the function the name leads to: `the stub "feed.Stream.Recv" names no function, method or function variable of the package or of a package it uses, so it stands in for no call: name a stub as a refusal names the call; the check reads a call of "feed.Stream[event].Recv"`.
- **An operation the check reads itself** takes no stub. These are the operations of `sync`, `sync/atomic`, `errgroup.Group` and `semaphore.Weighted`, `Seconds` of a duration that the code converts to an integer, `slices.Backward` in a `range`, and a call that gives a package variable its first value, as `errors.New` does in `var ErrMissing = errors.New("missing")`, unless it is a call of a function of the package. The check refuses a stub for one that the scenario calls, or whose variable it reads: `the stub for atomic.Int64.Load would not run: the check gives atomic.Int64.Load a meaning of its own. Remove the stub, or make this call in a function of the package that an actor or Setup calls, and give that function a stub`.
- **A stub the scenario does not reach** is kept where its name is that of a function, a method or a function variable there is, so one map of stubs can serve several scenarios of a package. A method of a type with no name is one there is where the package's code calls it. The check does not say that such a stub ran. To see that a stub runs, give it a result that breaks a rule and expect the violation.
- **The stub** is a function, not a method. It takes what a method is called on, as Go passes it to the method, then the call's arguments, and returns what the call returns. `Clock.Now` takes a `Clock`. A stub of a method with a pointer receiver can change what the method is called on, also where the scenario holds it by value, as `b.own` for `b.own.Inc()`. A stub of another shape is refused with the shape it needs: `the stub for rand.Intn must take (int) and return what rand.Intn returns`.
- **A method of an interface** runs the method of the type of the package the interface holds. Where it holds a type of another package, the stub runs instead. A `nil` interface runs the stub too, which stands in for a value the scenario did not set, where Go would stop the program. Without a stub, a type of another package follows the policy, and a `nil` interface stops the program, as in Go.
- **A function of the package** takes a stub too, and its body is then not read. A call that takes a variable number of arguments has no stub: where the policy refuses one, the refusal says to call it from a function of the package with fixed parameters and to give that function one.
- **A variable of another package that holds a function**, as `var OpenFile = func(...)`, a seam that package's tests replace, takes a stub by the variable's name, `files.OpenFile`. Without one, a call through it is refused.
- **A callback passed to a stub** can run during a synchronous call to the stub. This support does not extend to launching the stub as a goroutine or calling the callback later from a returned closure. Each call passes its own function, including the variables a function literal captures. Reassigning the parameter changes which function the stub runs. An imported callback that the checker cannot run exactly needs its own stub, even when the caller copies it before calling it.
- **A function a stub returns**, as the release in `return func() {}, nil`, is followed through the stub's `return` statements, as one a function of the package returns is.
- **A stub keeps no state of its own.** It reads only what it is given, so a stub for `time.Now` returns the same time on every call. For one that moves, see [the clock](#times-and-the-clock).

The check uses the following rules for standard library calls.

- `errors.New` makes an error. Each one is an object of its own, so two errors of one text are not equal, and its `Error` gives back the text.
- `fmt.Sprintf` with a constant format and the verbs `%s`, `%d`, `%v`, `%t`, `%q`, `%x`, `%X`, `%c`, `%T`, `%p` and `%%`, with a fixed width from 1 to 1024 and optional zero padding for integers printed with `%d`, `%x` and `%X`. For example, `fmt.Sprintf("chunk-%06d.frag.zst", 3)` gives `chunk-000003.frag.zst`. Padding counts the sign and never truncates digits. Other flags, dynamic widths and precision are refused. `%q` quotes a string, `%x` and `%X` print an integer in hex, `%c` prints an integer as a character, and `%T` prints the type's name as Go's runtime names it, as `uint8` for a `byte`. `%c` of a character outside printable ASCII ends the check with an `*Unfinished`. With `%v`, `%s` and `%q`, a value whose `Error` or `String` method the package declares prints what that method returns: the check calls it, as `fmt` does, in `fmt.Errorf` too. `%x` and `%X` of that text are refused. A nil pointer whose method `fmt` would call ends the check with an `*Unfinished`. An `error` prints its text, and a nil one prints `<nil>` with `%v` and `%!s(<nil>)` with `%s`, as in Go. One whose text the check does not know, as one made from an error whose `Error` the model does not run, ends the check with an `*Unfinished`. A value whose `String` method is of another package, as a `uuid.UUID`, and a value the model holds whole, as an array of bytes, print text the check does not read. That text is made up as the [outside call policy](#calls-outside-the-package) makes up a string: the empty string or one other text, a free choice each time. A branch that compares two such texts takes both ways. One that compares such a text with a text the code writes, as `"*fmt.wrapError"`, finds them unequal unless the code writes one of the made-up texts, as for a string any outside call returns. `%T` of an error or a value another package gave, or of an error `fmt.Errorf` or `errors.Join` made, is made up the same way, since the model does not keep which of Go's types it is. `%T` of a type with no name the check can spell, as `[2]int`, is refused. `%p` prints an address made from the object, so one pointer prints one text and two pointers print two. A type with a `Format` method, a value of another kind, such as a struct, and another verb are refused with the verb and the type. A named type with no `String`, `Error` or `Format` method prints as what it is made of.
- `strconv.Itoa`.
- `fmt.Errorf` with a constant format and the verbs `fmt.Sprintf` reads, and `%w`: an error whose text is the format's, which wraps the error `%w` names. With two or more `%w`, it wraps each that is not `nil`, as `errors.Join` does: `errors.Is` finds any of them, `errors.Unwrap` gives `nil`, and the error is never `nil` itself. An error it prints, with `%v`, `%s` or `%w`, prints its text, and a value of a type that implements `error` is printed and wrapped as one. `errors.Is`, `errors.As` into a variable of a named type, `errors.AsType` of a named type that is not an interface, `errors.Unwrap` and `errors.Join` follow the errors these wrap, in Go's order. `errors.Is` also follows a wrapper declared in the package when its value receiver's entire `Unwrap() error` body returns a direct field of type `error`. The wrapper must be a non-generic value with no custom `Is` method. Other calls to an error's own `Is`, `As` or `Unwrap` during these searches end the check with an `*Unfinished`. A match found before that, as in a join whose first error is the target, needs none. `Error` on an error made from one whose `Error` the model does not run, such as a type of the package, ends the check with an `*Unfinished`, because its text would be a guess.
- `log` and `log/slog`: a call that writes does nothing more. So a handler `slog.New` keeps is not judged by the rule for the methods a library calls: `log/slog` runs it only from such calls. Nor is a processor or a reader that a package of the OpenTelemetry SDK keeps, which are `go.opentelemetry.io/otel/sdk/log`, `go.opentelemetry.io/otel/sdk/trace` and `go.opentelemetry.io/otel/sdk/metric`: the SDK runs it only from its own calls, which the model takes to change nothing the scenario shares, as it takes any call outside the package. What it is called on and what it is given are evaluated as for any call, so a call of the package among its arguments runs. A method of a nil logger stops the program, as in Go. `slog.Default` is a logger, `Logger.With` gives back its logger, and an attribute such as `slog.String` is a value the check does not look into.
- `context`: `Background` and `TODO` make a context that is never done. The model does not hold which call made a context, so comparing one with anything but nil, a lookup of a value by one, or printing one with `%T`, ends the check. `WithCancel`, `WithTimeout` and `WithDeadline` give back their parent with a cancel that does nothing. So a timeout never passes, also where the clock says it did, and a check may pass where Go sees `context.DeadlineExceeded`. In a scenario that also calls `time.Sleep`, asking any context for `Err`, `Done`, `Deadline` or its cause ends the check. `context.Cause` gives `nil` where the scenario gives no context a cause. Where it gives one other than a literal `nil` to a cancel function, `WithTimeoutCause` or `WithDeadlineCause`, a call of `context.Cause` ends the check with an `*Unfinished`, which asks for a stub for `context.Cause` or for the function that calls it. After `cancel(nil)`, as after a cancel with no cause, Go gives `context.Canceled` and the check still gives `nil`. A cancel is a function value, so a call of one a caller passed in is read as a call through any function value is, and `WithValue` adds a value that `Value` finds. `WithValue` with a nil key stops the program with `panic: nil key`. With a key whose type Go cannot compare, as a struct that holds a slice, it stops the program with Go's `panic: key is not comparable`. A struct key with an interface field passes that test. If the field holds a slice, looking up the same key panics when `Value` compares that field. It looks at the newest key first and stops at the first match. `Done` is a channel that never closes, `Err` is nil, and a nil parent stops the program, as in Go. A context of another type ends the check where it is used. A [stub](#stubs) for a method of `context.Context` takes its place.
- `slices.Clone` gives `nil` for a `nil` slice, and otherwise a new array with the same elements, so a change to the clone leaves the original. `slices.Equal` compares the lengths and then each element, for slices of booleans, integers and strings. `slices.Contains` says whether a slice holds a value, and `slices.Index` gives the first place it does, or -1, for the same slices: `slices.Index([]int{3, 1, 4, 1, 5}, 1)` is 1. `maps.Clone` gives `nil` for a `nil` map, and otherwise a new map with the same entries. `maps.Copy` puts every entry of one map in another, and stops the program where that map is `nil` and the other holds an entry, as `m[k] = v` does. `slices.Collect`, `slices.Sorted` and `slices.SortedFunc` of `maps.Keys(m)` or `maps.Values(m)` give a new slice of the map's keys or values, or `nil` where the map holds no entry. Go does not fix the slice's capacity, so two appends to it may share one array, as for `slices.Clone`. Go gives the entries in any order, and so does the check: `Collect` gives each order, and `Sorted` and `SortedFunc` then sort as a sort does, so `Sorted` of the keys of a map of strings gives them in the order Go does. Outside the supported forms of `range`, other iterators follow the policy, so code that passes one to a function that reads it, such as `slices.Collect(maps.Keys(m))` written in two statements, is refused: `slices.Collect is outside the package the check reads, and is given keys, which the check cannot read (a scenario check does not read generic types)`.
- `slices.ContainsFunc` and `slices.IndexFunc` run the function they are given on each element in order, and stop at the first one it returns `true` for. `IndexFunc` gives that element's index, or -1. They read the slice once, before the first element, and each element when its turn comes, as a `range` loop does. The function is run as a call through a function value is, so it may be a function literal, which may read and change what it captures, or a function or method of the package. A function of another package given to them is refused: `slices.ContainsFunc is given unicode.IsUpper, and the check runs a function given to slices.ContainsFunc only where it is a function literal or a function of the package with no stub: wrap it in a function literal, or add a stub for it, "slices.ContainsFunc", to the scenario's Stubs`.
- `slices.Delete(s, i, j)` removes elements in `[i, j)`, shifts the suffix in the same array and clears the vacated elements. Other slices of that array see the writes. An empty range leaves the slice unchanged, including a nil slice. The bounds are checked against the length of `s`.
- `slices.DeleteFunc` runs the function on each element in order and keeps the ones it returns `false` for, moved to the front of the same array in order; as in Go, an element before the first one deleted is not written, so what the function wrote into it stays. As Go does, it sets the elements past the last kept one to their zero value, so another slice of that array sees them change, and gives the slice of the kept ones, of the same array and capacity; a `nil` slice gives `nil`. `maps.DeleteFunc` runs the function on each entry, in any order, as a `range` over a map takes them, and deletes the entries it returns `true` for; a `nil` map holds none. An entry created in the map while it runs, which Go may visit or skip, ends the check with an `*Unfinished`, as in a `range`. The function is run as for `slices.ContainsFunc`, and one of another package is refused as there.
- A sort keeps the elements of the slice and gives one order. `slices.SortFunc`, `slices.SortStableFunc`, `sort.Slice` and `sort.SliceStable` run the comparison they are given, as `ContainsFunc` runs its function, and `slices.Sort`, `sort.Ints` and `sort.Strings` compare the elements. The model sorts by insertion, so the slice ends sorted, and elements that compare equal stay in the order they had, one of the orders Go may give. Go makes other comparisons than the model does, so a comparison that counts its calls or changes what it reads sees others. Integers compare as numbers, and strings by their bytes, as Go compares them: `sort.Strings` of `"é"`, `"ab"`, `"b"`, `"B"` and `"a"` gives `"B"`, `"a"`, `"ab"`, `"b"`, `"é"`. `cmp.Compare` and `cmp.Less` compare two integers or two strings, and `strings.Compare` compares two strings. `slices.SortFunc(names, strings.Compare)` orders the names as `slices.Sort` does. A sort with a stub for `cmp.Compare` or `strings.Compare` is refused. Write the replacement as a comparison function in the package. A method expression such as `netip.Addr.Compare` follows the outside call policy, so the sort can give any order. A sort the check cannot order is refused, since keeping the order the elements had would hide the branches the sorted order takes: a sort of floats, which the model holds only to tell equal from not, and a comparison that is a function of another package the check does not follow, as `strings.Index`.
- `time`: times and durations are computed, as [Times and the clock](#times-and-the-clock) and [Durations](#durations) say. A [stub](#stubs) for any call takes its place.

### The state a contract reads

`Check` writes a module `GoData` beside the generated one. The contract extends it, defines the rules its config names, and declares no variables and no `Init`.

The generated module does not extend the contract. It reads it under a name of its own, `GoContract`, so the two share no names. A contract may define a name that only the generated module defines, as `GoFollows`: it keeps its meaning in the contract and changes nothing in the model. A name that `GoData` defines, as `goStop` or `GoDone`, is refused in a contract that extends `GoData` (see [Limits of the tool](#limits-of-the-tool)). A broken rule is reported by the contract's name for it.

| Name | What it is |
|---|---|
| `goHeap` | Every object made so far, by its identity. An object is a function from the name of each field to its value, as in `goHeap[goRoot]["n"]`. |
| `goRoot` | What `Setup` returned. |
| `goLocals` | Each caller's local variables. |
| `goFatal` | `""`, or Go's message once the program has stopped. |
| `goData` | The tuple of every variable, for the subscript of a rule over one step: `[][...]_goData`. |
| `GoDone(actor)` | True once that caller has returned. |
| `GoTypeOf(x)`, `GoValueOf(x)` | The type an interface holds and its value, as in `GoTypeOf(goHeap[goRoot]["err"]) = "*interfaces.fault"`. The type of `nil` is `""`. |
| `GoDurationKnown(d)` | False for a `time.Duration` [of unknown length](#times-and-the-clock). |
| `GoObjects(type)` | The objects of a Go type made so far, as in `GoObjects("counter")`. An alias is another name of its type. A name no struct type of the package has is an error, and not the empty set. |

| Go | In the model |
|---|---|
| `bool` | `TRUE` or `FALSE` |
| An integer type | The integer |
| `string` | A string |
| A pointer to a struct | The identity of an object, or `""` for `nil` |
| A `sync.Mutex` | The name of the caller that holds it, or `""` |
| A struct held by value | A function from the name of each field the check holds to its value, as an object is: `goHeap[goRoot]["seg"]["to"]["x"]`. It has no identity, and `GoObjects` does not list it. |
| A map | The identity of a map object, or `""` for `nil`. The object is a function from the keys the map holds to their values, as in `goHeap[goHeap[goRoot]["byKey"]]["a"]`. |
| An array, as a `uuid.UUID` | The sequence of its elements, `<<1, 2, 3, 4>>`. A pointer to one, and a local variable a slice is taken of, is an object `[e \|-> elements, c \|-> length]`, the shape of a slice's array, which the slice shares. |
| A slice | A record of the identity of its array, how many elements of the array come before it, and its length, `[a \|-> "[]array@slices.go:252#A.1", o \|-> 0, n \|-> 1]`. `nil` is `[a \|-> "", o \|-> 0, n \|-> 0]`. The array is an object `[e \|-> elements, c \|-> capacity]`, so the elements of the slice are `goHeap[goHeap[goRoot]["list"].a].e`, from the one after `o`, for its length. `c` is `-1` where Go leaves the capacity open. `GoObjects` does not list arrays, also where a struct type is named `array`. |
| An interface | A pair of the type it holds, named as Go prints it with `%T`, and its value: `goHeap[goRoot]["err"]` is `<<"*interfaces.fault", "fault@interfaces.go:50#A.1">>`. `nil` is `<<"", "">>`. `GoTypeOf` and `GoValueOf` read the two. |
| A field whose address the code keeps | Not in its object's record but in a cell of its own named after the object: the field `N` of `goHeap[goRoot]` is `GoField(goRoot, "N")`, which is `goHeap[GoCell(goRoot, "N")]["v"]`, or the cell's `["e"]` for an array, as `GoField(goRoot, "Arr") = <<7, 0>>`, and `GoCell(goRoot, "N")` is the cell's identity, `goRoot \o "/N"`. `GoData` gives both, and `Sequences`, where a scenario has such a field. A field `B` of a struct `A` held by value in it is `GoField(goRoot, "A.B")`. A pointer the code keeps to it is that cell, so `goHeap[goHeap[goRoot]["p"]]["v"]` reads it too. A struct field's cell holds the struct, as `goHeap[GoCell(goRoot, "Org")]["Done"]`, so `GoField` does not read it, and a field of it that lives in a cell is `GoField(GoCell(goRoot, "Org"), "ID")`. The cell is an object `GoObjects` lists for its type. The record leaves the field out, so a contract that reads it there, as `goHeap[goRoot]["N"]`, stops the checker with its error that `"N"` is not in the domain of the function, or that the record has no field `N`. A limit: a struct held by value in the object, read whole, leaves the field out too, so `goHeap[goRoot]["A"] = [B \|-> 4, C \|-> ""]` is FALSE where Go's `A` is that, and `#` against such a record holds where Go's equals it. Compare the fields one by one. See [the address of a field, kept](#limits-of-the-tool). |
| A function value | A tuple of the function's name and what it carries, the objects of a literal's captured variables or a method value's receiver. `nil` is `<<"">>`. |

An object's identity is the place that made it and a count, such as `counter@counter_test.go:11#1`. An object a caller makes has the caller's name in it. The place is the allocation's file and line, as Go reports it, with its column where two allocations of one type share a line. A place that makes objects holding values of several types, as `[]T{v}` in a generic function called with an `int` and a `string`, has the type in the identity too, as in `[]array@gen.go:9[string]#A.1`. Two allocations of one type that a `//line` directive gives one position are refused.

### What a scenario reads

- **Values:** booleans, integers, strings and their `+`, named constants, pointers to structs, the fields of the objects they point to, and `&T{...}`.
- **Values held whole:** an array of booleans, integers or strings, such as a `uuid.UUID`, an array of structs whose fields are all booleans, integers or strings, as `[2]artifact` for `type artifact struct{ os, url string; size int }`, whose element `a[i]` and its field `a[i].url` are read and written as Go does, with Go's stop on an index out of range, while `&a[i]`, a method with a pointer receiver called on `a[i]`, `&a[i].size` where `i` is not a constant, and a range over it are refused, an array of no elements of any type, which holds nothing, such as the `[0]func()` that `jsontext.Token` embeds so Go cannot compare it, and a struct of another package whose fields no other package can name, which the model does not hold field by field, such as a `netip.Addr`: one with no exported field, whose embedded fields, if any, are of unexported types of the same kind. One Go cannot compare, as a `slog.Value`, is held whole too where its package is outside the module, since Go keeps code from comparing it; a package of the module may keep a value of the scenario in one. One that holds a sync value, as an `expvar.Map` does, is not held whole, since a copy would copy the lock. A package variable of such a type that Go cannot compare, declared with a call of its own package, as `var code = slog.StringValue("server")`, reads as a value of its own. A pointer to a struct of the same kind, as an `*os.File`, which embeds `*file`, is a library object, and so is one to an instance of a generic struct of the same kind, as `*core.Stream[T]` of an event stream client. So is `&x` of a variable or a field that holds one Go cannot compare, as `&buf` for a `bytes.Buffer` given to a function of the package that writes to an `io.Writer`: code reads such a value only through its package's methods, and the model follows none of what they change in it, as for any library object. `&x` of one Go can compare, as a `netip.Addr`, is refused, except given to a writer that fills it, as `json.Unmarshal(data, &a)`, which writes a made-up value into it as into any value given by address. Such a value is compared, keys a map, is copied, and is kept in a variable or a field. Its zero value and an array literal of constants are read, also where one is written as a call's argument, as `w.Dispatch(ctx, uuid.UUID{1}, uuid.UUID{2})`, and `ID{}` and `ID{0}` are one value. An array element such as `id[0]` can be read and written. A method of another package's type follows the [outside call policy](#calls-outside-the-package).
- **Pointers to values:** a pointer to a boolean, an integer, a string, a value held whole, a slice, a map, an interface or a pointer, as `*bool`, `*uuid.UUID`, `*[]int`, `*map[string]int`, `*error` or `**uuid.UUID`, is `nil` or a cell of its own. A writer the policy fills, as a row's `Scan`, given `&p` of a pointer `p` declared nil just before, sets `p` to `nil` or to a new cell of a made-up value, as a row with a column that may be NULL does. So `push(&xs, 1)` of a function that does `*q = append(*q, v)` appends to `xs`, and `fail(&err)` sets `err`; `&b.queue` of a slice field given to such a function is that field. `new(T)`, `new(value)` and `&x` of a local variable or a named result make one; after `&x` the variable lives in that cell, so a write through the pointer is a write to it. `*p` reads and writes the cell, and stops the program where `p` is `nil`, as in Go. A struct holding such a pointer is copied whole. `&x` of a local struct the model follows through a pointer makes `x` live in an object of its own too, so a function given `&x` writes to `x`. A pointer to a field or an element, `&s.f` or `&rows[i]`, kept in a local assigned it once or given to a function of the package, is another name for that place: `r.Name` is `rows[i].Name`, with the slice's array and the index as they were at the `&`, and an index out of range stops the program there. Such a pointer to a field that is stored, compared, returned, captured or assigned again is the field's cell, as [the address of a field, kept](#limits-of-the-tool) describes; one to an element is refused. A record in a local variable, or behind a pointer the model follows, can have field cells even when another package declares its type. A local implementation of an imported interface, such as `sql.Scanner`, can write through a field address. Later reads of the field see that write. A pointer to a field of a local struct the model does not give an object is a new cell holding a copy of the field where nothing reads the struct after the `&` runs. The struct is declared in a block that leads to the `&` only through blocks and `if`s, with no loop, `switch`, `select` or label between. Every other mention of the struct is in a statement before the one that holds the `&`, or in the condition of an `if` whose branch holds it, and none is in a closure, a `defer` or a `go` statement. It is no named result, nothing else takes the address of it or a part of it or calls a method with a pointer receiver on it, and the assignment that holds the `&` stores into no part of it. Otherwise it is refused, as a write through the pointer would change the field the code reads. `*p` of a pointer to a struct reads the object whole, as a copy that keeps its value when the object changes after, and `*p = v` replaces it; it stops the program where `p` is `nil`, and a struct the check cannot copy whole, as one that holds a lock, is refused. Of a struct the model follows, also one with no name, `new(T)` makes an object that holds the zero value and `new(value)`, as Go 1.26 allows, one that holds a copy of the value, as `&T{...}` makes one: `new(p.directory())` copies what `p.directory()` gives.
- **Addresses of a named result, of a field behind a pointer, and of a local's fields that a method returns** are read wherever the code takes them. A row scan is where they are common: a `Scan` called through an interface that a fake of the package implements, as `pgx.Row`, runs the fake's method. The method writes through the pointers it is given, and the code then reads what it wrote.
  - **A named result.** `&x` of a named result makes it live in a cell, as `&x` of a local does. A `return` stores into the cell. The deferred calls read and set it there, also once they have stopped a panic. The caller gets what the cell holds when they have run, and each call has a cell of its own. A slice of a named result that is an array shares the array in the same way, and a named result whose field's address is kept lives in an object. So does one whose field's array is sliced for a call that may write into the slice or keep it, as `r.accessID[:]` given to a query: the caller gets a copy of what the object holds, which a callee that kept the slice does not share.
  - **A field behind a pointer.** `&p.a.f`, where `p` is a pointer to a struct the model follows, is the cell of that field, as [the address of a field, kept](#limits-of-the-tool) describes, also where another package declares the struct the field is in. After `scope := &work.scope`, a scan given `&scope.Actor.ID` writes `work.scope.Actor.ID`.
  - **A local's fields that a method returns.** A local struct lives in an object of its own where a method with a pointer receiver called on it keeps the address of a field of its receiver, or calls such a method on its receiver, as `scanner.destinations()` that returns `[]any{&scanner.a, &scanner.b}`. The addresses are those of the local's fields, so a scan given `scanner.destinations()...` writes what `scanner.a` reads after it. A scanner declared in a loop's body is a new one on each turn.
  - **Without a fake.** Where no type of the package implements the interface, the [policy](#writes-the-policy-can-model) fills `&x` of a named result as it fills any `&x`. It still refuses the `[]any` of `Scan(dest...)`.
- **`len`, `min` and `max`:** `len` of a string counts its bytes, as Go does: for `s := "é"`, `len(s)` is 2. `min` and `max` take integers and durations. An integer conversion of `d.Seconds()` of a `time.Duration`, as `int64(d.Seconds())`, counts the whole seconds of `d`, toward zero, as Go drops the fraction: 1.9s gives 1 and -1.5s gives -1. `d.Seconds()` anywhere else is a `float64`, which the check holds whole as floats below are, and does no arithmetic on.
- **Bit operators:** `&`, `|`, `^`, `&^`, `<<`, `>>` and `^x` of integers read the bits as Go does, in two's complement, so `-6 & 7` is 2 and `-9 >> 1` is -5. A shift count at or past the width of the type gives 0, or -1 for a negative number shifted right. A negative count stops the program with Go's message, `panic: runtime error: negative shift amount`. A `<<` that shifts a bit out of its type, as `x << 1` of a `byte` that holds `0x81`, ends the check with an `*Unfinished`, as a sum that wraps does. `^x` of a `uint64` or a `uint` is refused, because the result is above the largest integer the model holds for every value the model holds. `^x` of a `uint32` is computed.
- **Floats** are held whole: a `float64` or a `float32` is stored, copied, kept in a field, a slice or behind a `*float64`, passed to calls and compared with `==` and `!=`, and a constant is its exact value, so `Multiplier = 2` and `Multiplier == 2.0` agree. A float a call outside the package gives is 0 or a value other than 0 whose number the check does not know: `f == 0` takes both answers, and comparing it with anything else, or keying a map with it, ends the check with an `*Unfinished`. Arithmetic on floats, ordering them with `<` and the like, and conversions between floats and integers, are refused.
- **Text and bytes:** a string constant may hold any character, a NUL or a `\r` too, where it is UTF-8. The model writes NUL as U+E000, so a constant that holds U+E000 itself is refused. `[]byte(s)` makes a new array of the bytes of `s`, whose capacity Go does not say, so a later `append` takes both outcomes, as after an `append` that moves. `string(b)` of a `[]byte` is the text its bytes are, and `string(r)` of an integer is the character with that code, or U+FFFD where it is none, as in Go. Each works also for a named type of a string or of a `[]byte`. `s[i]` of a string is its byte at `i`, `s[lo:hi]` is the text of its bytes from `lo` to `hi`, and `append(b, s...)` appends the bytes of `s` to a `[]byte`, as in Go: `s[1]` of `"héllo"` is 195, the first byte of `é`, and `s[:3]` is `"hé"`. An index or a bound past the bytes stops the program with Go's message, as `panic: runtime error: index out of range [5] with length 2`. A slice that cuts a character of several bytes, as `s[:2]` of `"héllo"`, makes text that is not UTF-8, so it ends the check with an `*Unfinished`. The model knows the bytes of every ASCII character and of every other character the package's constants hold; text it cannot make, as bytes that are not UTF-8, ends the check with an `*Unfinished` that names the conversion. A `[]byte(s)` given to a call outside the package can be made twice in the model, once where the call's operands are evaluated and once where the call reads them. It then counts twice toward the [16 objects](#limits-of-the-tool) one place may make: nine calls of `slices.Equal([]byte(s), b)` in a loop of one caller end the check. `<`, `<=`, `>` and `>=` of two strings compare their bytes, as Go does: a prefix first, upper case before lower case, and a character of several bytes after every ASCII one. A rule orders strings the same way.
- **Package variables** of a boolean, integer, string or `error` type that nothing in the package assigns read as their first value: the zero value, a constant, `strconv.Itoa` of a constant, `errors.New` of a constant, `fmt.Errorf` of a constant whose one `%w` names another such error of the package, which it wraps as Go does, or the name of another such error. Such an error is one object for the whole run, so `err == errTaken` holds where `err` came from `errTaken`, and its `Error` gives its text. A string declared as `strconv.Itoa` of a constant, as `var batchLimit = strconv.Itoa(batchSize)`, holds the text Go gives it. `strconv.Itoa` of a value that is not a constant is refused. An `error` declared as the name of an error variable of another package, as `var ErrNotFound = store.ErrNotFound`, is that package's error, and reads as a variable of another package does, below. `errors.Is` finds it under either name, and so does `==` where the check reads the other package's declaration. One that the other package may set is refused at this package's declaration. A second name of this package for it, as `var errGone = ErrNotFound`, is refused, and so is a `fmt.Errorf` that wraps it. A package variable that holds a function, as a seam a test replaces, runs what it is declared with: a function's name, of the package or another, or a function literal, or a method value of an object a function of another package makes from constants alone, as `runner.NewLocal().Busy`; one declared another way, as a method value of another object, is refused. A package variable that holds a map written as a literal with constant keys, as a set of valid codes, reads as that map, an object made before `Setup`, on the same terms as such a table: every use of it is a `range`, an index read, `len`, or an argument to a function of the package that only does those with it, and its values make no map or pointer. A value may be a slice of booleans, integers or strings written as a literal of constants, as in `map[Shape][]Side{Square: {SideTop, SideBottom}}`, which is an array made before `Setup` too, where the package only reads those slices. The map itself is then only ranged over, indexed or given to `len` where it is named, and each value read out of it is ranged over, indexed, given to `len`, compared with `nil` or given to `slices.Contains`, `slices.Index`, `slices.Equal`, `slices.ContainsFunc` or `slices.IndexFunc`, or kept in a variable that nothing assigns again and that is only ranged over, indexed, given to `len` or to those functions of `slices`. One whose slices the package may change, as through `values[0] = 3`, `slices.Sort(table[k])` or a function the map is handed to, is refused, naming the place, and so is one whose slices hold structs, or a named type with a method that has a pointer receiver, since a method may change an element.

- **Package slices.** A package variable that holds a slice written as a literal, as a table of codes, reads as that table, an array made before `Setup`, where every use of it in the package is a `range`, an index read, `len`, an argument to `slices.Contains`, `slices.Index`, `slices.Equal`, `slices.ContainsFunc`, `slices.IndexFunc` or `slices.Clone`, an argument to `strings.Join`, a single argument in the variable part of a call taking `...any`, or an argument to a function of the package whose parameter is used only those ways and never assigned, as `validateEnum(name, value, validLevels)`, with no method called on an element, and its elements are written from constants, package variables and literals of those that make no slice, map or pointer. Explicit and inferred type arguments work alike. A constrained element can have several underlying types, such as `~int | ~string`, when all of them hold only numbers, strings, booleans, or arrays and structs of those values. The predicate gets a copy of each element, and a clone gets its own backing array. The check refuses these table uses where the copy could still share mutable storage through an element, such as a slice field. For a slice passed as one `any` argument, the check uses the literal only if no `init` function or other package initializer mentions the slice, including through a helper. Passing the slice shares its array. If the method the check runs writes an element, later reads see the write.

- An assignment or other use in a `_test.go` file, as a test that replaces a seam, does not count: the check reads the package's code, and a scenario gives a seam another function with a stub. A scenario's `Setup` or actor that assigns a seam itself is refused, so the check never reads the declared function where the scenario runs another. A package variable whose type is another package's and that the model does not look into, as a `*regexp.Regexp`, reads as a value of its own where nothing in the package assigns it and a function of another package gives it, as `regexp.MustCompile` does, or a function of the package that is only `return pkg.Make(...)`, or `x, err := pkg.Make(...)`, then `if err != nil { ...; panic(...) }` with nothing before the panic that returns, then `return x`, as [`newEncoder`](../internal/scenarios/cborfill/cborfill.go) returns `cbor.EncOptions.EncMode`'s mode. A `*template.Template` of `html/template` or `text/template` is read so only where it is declared as `template.Must(template.New(name).Parse(text))` with `text` a constant, as ``var page = template.Must(template.New("page").Parse(`<p>{{.}}</p>`))``: it is a value of its own, its methods follow the policy, so `page.Execute(w, data)` may fail and may not, and a read of its field `Tree`, also one a struct that embeds it promotes, is refused. It is read only through `Execute` and `ExecuteTemplate`: another of its methods, as `Lookup`, whose template may be one the program holds, is refused unless a stub stands in. `Execute` and `ExecuteTemplate` given data whose type has methods of the package, an interface, or a function, as a field `{{call .F}}` runs, are refused, since the template's text may call them, and so is a writer of a type of the package, whose `Write` the template runs. One declared another way, as with `ParseFiles`, a text that is not a constant or a template's own `New` method, is refused, and so is a template variable of another package. A call of `sync` or `sync/atomic`, whose value the model holds, does not count: it is not `nil`, and a method called on it follows the [outside call policy](#calls-outside-the-package), so `pattern.MatchString(s)` may give either answer. One of an interface type, as `io.Reader`, holds a value of another package, as one a call outside the package returns. A struct of another package whose fields are all unexported and that Go cannot compare, as a `diagnostics.Code` that holds a map, reads as its zero value: code outside its package can neither look into one nor tell two apart. One a function of the package gives is refused, since it may be `nil` or hold one of the package's own values, and so is a value held whole, as a `netip.Addr`: the check does not know which two such variables Go finds equal, as two parsed from one text. A package variable of the package that the package assigns, as a counter, or that holds a lock, an atomic, a `sync.WaitGroup`, a `sync.Once`, an `errgroup.Group`, a map or a struct of the package or with no name, as `var writes sync.Mutex` or `var admissions = struct{ sync.Mutex; entries map[string]int }{entries: make(map[string]int)}`, is state every caller shares, as a field of what `Setup` returned is. It lives in an object of its own, `goHeap["var &writes"]`, made before `Setup` with the value it is declared with: a constant, `nil`, `make` of a map, a map literal of constants, or a struct literal of those. A map the package only reads is a table, as above. A struct is the object, as `goHeap["var &admissions"]["entries"]`, an array is its `"e"`, and any other value is its `"v"`, as `goHeap["var &count"]["v"]`. A map it is declared with is an object of its own, as `"var &seen map"`. `GoObjects` does not list these objects. One declared another way that calls nothing of the package and that the check does not read, an assignment to it that the scenario's own `Setup` or actors make, and a table that reads it are refused. A package variable whose initializer calls a function or a method of the package, as `var defaultLog = New()`, `var derived = plusTwo(base)` or `var paired, _ = pair2()`, holds what Go gives it: the model runs those initializers first in `Setup`'s routine, in the order Go initializes the package, so one that reads another runs after it, and the variable lives in an object of its own from then on. A call in an initializer is read as any call is, so one outside the package gives a made-up value. An initializer whose result nothing the scenario reads runs too where it may change, on the terms below, a variable the scenario reads, as `var _ = register()` that changes one, and that variable then holds what initialization leaves in it, also one declared with a constant. An initializer that runs keeps every result it gives a variable of the package that is not a function, as `second` in `var first, second = pair()` or `alias` in `var alias = owned`, since the two may hold one object, and what may change that variable runs too. A function such an initializer gives may close over that object, so code that names it runs too, and the check refuses the call: `func init() { drop() }` after `var held, drop = makeState()` stops a scenario that reads `held`. Code that changes a result of another package's type runs too: after `var headers = http.Header{}` and `var defaults = headers`, `func init() { defaults["X"] = []string{"42"} }` runs for a scenario that reads `headers`, and the check refuses `defaults`, a variable the package changes whose first value is another variable. A variable of another package's type that lives in an object of its own, as a lock, an atomic, a `sync.WaitGroup` or a `time.Duration` the package assigns, holds what initialization leaves in it, as `func init() { started.Store(42) }` or `func init() { wait = 42 * time.Second }` does. A goroutine started while the package initializes is refused, since the model starts `Setup`'s goroutines once `Setup` ends. Only the initializers of variables that `Setup`, the callers and the functions they reach read, and those those initializers read, run: one elsewhere in the package that the check cannot read refuses only a scenario that reads its variable. The search reads a stub in place of the function it stands in for, as a call does, follows a call on an interface to the methods of the types of the package that implement it, as the call runs them, reads what a package variable that holds a function is declared with, and reads the stub for a function variable of another package, as `hooklib.Hook`, where the scenario gives one. A read of such a variable that this search did not find is refused, so no variable is read before its initializer ran. An initializer of a test file runs only where the scenario reads its variable: what it does to the package's variables is not the package's code. Initialization that may change a variable of another package's type that an initializer gives with one the scenario reads is refused, since the two may share what they hold: after `var stock = &bag{items: []int{1}}` and `var view sort.IntSlice = stock.items`, `func init() { view[0] = 42 }` stops a scenario that reads `stock.items[0]`. An `init` function that may change such a variable, or a variable it may change, runs after the initializers, as Go runs it: `func init() { mode = pickMode() }` leaves `mode` holding what `pickMode` gives. Code may change a variable that holds values alone, as a boolean, a number, a string or a struct or array of those, where it, or a function of the package it calls or names, as a callback it hands to a call, assigns it or a part of it, takes its address or a slice of an array in it, or calls a method with a pointer receiver on it or takes such a method as a value; handing it to a call copies it, so code that only reads it does not run for it. The same test applies to a fixed error such as `errors.New` of a constant. Comparing or wrapping that error only reads it. Other errors may hold a pointer. Code may change a variable that holds a pointer, a map, a slice, a channel, a function or an interface wherever it, or a function of the package it calls or names, names it, since a copy of it reaches the same object: `func init() { c := aliased; c.add(41) }` runs for `aliased`. Init functions run in the order Go runs them, by the names of their files and as written, and only those that may change a variable the scenario reads. A package variable of another type, one of a basic type that nothing assigns but whose type has a method that can change it in place, one whose address is taken, and one declared with the results of a call outside the package are refused where they are read. Of other packages' variables, a scenario reads those of type `error` from their declaration in the other package's source: `errors.New` of a string literal, as `store.ErrNotFound`, is one object of its own with that text, so `==` and `errors.Is` compare it exactly; `fmt.Errorf` of a string literal whose one `%w` names another of that package's errors wraps it, and the name of another is that error, as the name of one of the standard library errors below is that error. One whose value the check cannot read from its declaration, as one a function makes, is an error of another package, as one a call outside the package returns, that keeps its name: `errors.Is` finds it in itself and in what wraps it, and takes both answers for any other target, since it may wrap one; `==` and a type assertion on it end the check with an `*Unfinished`. So does an interface of another package that is an error, as `var ErrFailed Failure`. One declared with no value or as `nil`, which its package may set, is refused. Variables of other packages whose type the model does not look into read as such a package variable does: a library object as `base64.RawURLEncoding`, a struct with no fields as `binary.BigEndian`, and an interface as `rand.Reader`. A pointer or an interface is read only where the other package's source declares it with a value other than `nil`; one declared with none is refused. `net.DefaultResolver` is an object of its own made before `Setup`, which holds a `Resolver`'s zero value, as `net` declares it: its fields read as Go has them, also through the address of one, as `&net.DefaultResolver.PreferGo`, and a method value of it can be kept, though a call through that value ends the check with an `*Unfinished`. It is on a short list of such objects, not a rule for every `&T{}` of another package, because the model would have to read the declaring package to know the object keeps its zero value: that package's own `init` may set a field, a call into it may write one at run time, and a function of it may return the object, so that a pointer the code was given equals it. `net` does none of these to `DefaultResolver`. Code the scenario's package runs while it initializes that names it, as `func init() { net.DefaultResolver.PreferGo = true }` or `func init() { r := net.DefaultResolver; r.PreferGo = true }`, is refused, naming the place. Any other pointer of another package, as `flag.CommandLine`, is refused. These errors of the standard library also equal their aliases: `io.EOF`, `io.ErrUnexpectedEOF`, `context.Canceled`, `context.DeadlineExceeded`, `sql.ErrNoRows`, `fs.ErrNotExist`, `fs.ErrExist` and `fs.ErrPermission` (which `os` names too), `net.ErrClosed`, `http.ErrServerClosed` and `errors.ErrUnsupported`. Another package's variable of any other type is refused.
- **Structs held by value:** in a local variable, in a field, in another struct or in a map. A struct literal, a zero struct, a field read and written where it is, as in `b.seg.to.x = 5`, a copy on assignment, on a call and on a return, and `==` and `!=`, which compare field by field. A struct that holds an interface is not compared: compare its fields one by one. A field or a method of an embedded struct is used by its own name, also where a pointer is embedded: `x.n` is read as `x.Inner.n`. A struct literal may name such a field too, as `target{generation: 7}` does for a `lease` that `target` embeds: the value goes into the embedded struct, at any depth, also in a package variable's literal. Go allows no embedded pointer on the way. A literal that names a field of an embedded struct the check does not read, as a `sync.Pool`, is refused. A method with a value receiver gets a copy. Called through a pointer, it gets a copy of what the pointer points to, and a nil pointer stops the program at the call though the method never reads its receiver. A `sync.Mutex` embedded in a struct is locked as `g.Lock()`. Taking the address of a local struct, also one with no name, as `var body struct{ N int }` given to a decoder as `&body`, puts the variable in an object of its own from where it is declared, so a write through the pointer is a write to it; the object of a struct with no name is one no type names, so `GoObjects` does not list it.
- **A struct the check holds in part.** A struct with a field the check does not hold, such as a `complex128` or a `[8]uintptr`, is kept without that field, as an object is, and its other fields are read one by one. It is copied without that field, by assignment, as an argument or a result, since every read and write of the field is refused where it is and no code the model reads can tell the copy from the struct. It is not compared as a whole: `==` is refused, and the refusal names the field. It is not put in an interface either, where `==`, `errors.Is`, a key of a map or a key of `context.WithValue` would compare it by the fields the model holds: that is refused too, also where Go could not compare it and would panic. A struct with a `sync.Mutex`, an atomic or a `sync.WaitGroup` in it, also an `atomic.Value` the model does not hold, is not copied either, because a copy of a lock is another lock and Go says not to copy the others.
- **Slices:** `nil` and `[]T(nil)`, a literal, `make` with a length and with a capacity, `append` of values and of `s...`, `copy`, `clear`, `len`, an element read, a store into an element, as `s[i] = v`, `s[i]++` or `rows[i].state = v`, comparison with `nil`, `range`, and a slice of a slice, `s[lo:hi]`. Two slices of one array see each other's appends and stores, as in Go, and a store past the end stops the program with Go's message. A literal and `make` fix the capacity. Go does not say how much room `append` leaves when it moves a slice to a new array, so a later `append` that may or may not fit takes both: it writes into that array, or moves again. After `x = append(x, 1); y := x; x = append(x, 2); y = append(y, 3)` on a `nil` slice, `x[1]` is 2 or 3. An `append` of nothing returns the slice it was given, so it is `nil` for a `nil` slice. `s[lo:hi]` shares the array of `s` from `lo` elements into it, so an `append` to `s[:1]` writes over `s[1]` where the array has room, as in Go. A bound below zero, a `hi` past the capacity of `s` and a `lo` past `hi` stop the program with Go's message, as `panic: runtime error: slice bounds out of range [:6] with capacity 4`. Where an `append` moved the slice to an array whose capacity Go does not say, a `hi` past the elements the model knows that array has room for ends the check with an `*Unfinished`. `s[lo:hi:max]` is refused. A slice of a local array, an array parameter or a named result shares the array. A slice of an array in a field or element can be given to an outside call that only reads it, but cannot be kept. One of an array in a field can also be given to a call that writes into it or keeps it, as the next item says. Only an `append` that moves takes an array from its place's pool of 16. An index out of range and a `make` with a length below zero or above its capacity stop the program, with Go's message: `panic: runtime error: index out of range [1] with length 1`. `copy(dst, src)` writes the first `min(len(dst), len(src))` elements of `src` over those of `dst`, in the array `dst` shares, and gives how many. It reads every value before it writes one, as Go does, so `copy(h[1:], h)` of `[1 2 3 4]` gives `[1 1 2 3]`. `src` may be a string where `dst` is a `[]byte`. `clear(s)` gives each element of `s` its zero value, in the array `s` shares, and `append([]T(nil), s...)` is a copy of `s` in a new array, or `nil` where `s` is empty. A slice of `sync.Mutex` is refused, and so is a copy out of a slice of an element that holds one. Several stores in one statement, as `s[0], s[1] = s[1], s[0]`, read every value and find every element first, then store from left to right, as Go does; one whose element another store of the statement helps find, as `i, s[i] = 1, 2`, is refused.
- **A slice of an array in a field**, as `binding.Thumbprint[:]`, given to a call. Where the call is outside the package and only reads the slice, as `slices.Equal` does, the slice is a copy of the array. Given to any other call, the slice shares the field's array, as in Go: a method of an interface that a type of the package implements, as a query of a `pgx.Tx` the test fakes, `tx.QueryRow(ctx, sql, binding.Generation, binding.Thumbprint[:])`, where the slice is one of the `...any`; a function or a method of the package; the built-in `copy`, as `copy(receipt.accessID[:], raw)`; and a call outside the package that fills the slice, as `io.ReadFull` does, or runs a function while it reads it, as `slices.ContainsFunc` does. The callee may write into the slice or keep it, as a fake row that keeps its query's arguments until `Scan` reads them does, and the field and the slice stay one array. The field then lives in a cell of its own, as [a field whose address is kept](#limits-of-the-tool) does, so a contract reads it with `GoField`. A local struct, a parameter or a named result whose field is sliced so lives in an object of its own, as one whose address is taken does, and so does each turn's range variable: `GoObjects` and `go2tla.All` list that object for its type. A call outside the package follows the [outside call policy](#calls-outside-the-package) for the slice as for any slice the scenario shares, so one the policy finds to write into it is refused with the stub to add. A slice of the array a pointer points to, as `p[:]` of a `*[32]byte`, shares that array wherever it is used, also kept in a variable, and stops the program where `p` is `nil`. Refused, each as a limit of the tool: a slice of an array in a field that is kept, as in a variable or by a conversion to another slice type; one given to such a call where the struct has no object to name the cell after, as an element of a slice or a variable of a `for` loop with no post statement; and one of an array that is itself an element of a slice, as `ids[i][:]`, given to such a call.
- **Interfaces:** a value is put in an interface where Go puts it: in an assignment, a call, a return, a struct, a slice, a map and a conversion such as `any(5)`. `==` and `!=` compare the types first and then the values, as Go does. A nil pointer in an interface is not a `nil` interface. Two interfaces that hold a type Go cannot compare, such as `[]int`, stop the program with Go's message, `panic: runtime error: comparing uncomparable type []int`. `errors.Is` does not compare a target of such a type with `==`, as Go does not, so a struct error that holds a slice does not match itself. A struct error with an interface field is comparable, but if that field holds a slice, comparing the error with itself panics when `errors.Is` reaches that field. An alias is the type it names. An interface holds a named type, a basic type, the empty interface `any`, a struct with no name of those, or a pointer, a slice or a map of those, so a `map[string]any` and a `*map[uint64]any` go in one, by the name `%T` prints, `map[string]interface {}`. A struct with no name goes in by its fields, tags too, as `%T` prints it, `*struct { ID int "json:\"id\"" }`, so two such types Go finds identical are one type, a type assertion to one with another tag fails, and `struct{}{}` equals `struct{}{}`. Two types Go tells apart that print the same are refused, and so is a struct with no name that embeds a type of the package and so promotes one of its methods, which a call on the interface would run. Any other value put in an interface is refused, as is a function value. A `syscall.Errno` is held as its number, so `errors.Is(err, syscall.EAGAIN)` compares the numbers, as `Errno`'s own `Is` matches no other errno; asked whether it is an error of `io/fs`, which that `Is` answers, the check ends with an `*Unfinished`. A struct that holds an interface goes in one, and two such structs in interfaces compare field by field in order, as Go compares them: a pair of interface fields that hold a type Go cannot compare stops the program, unless a field before it differs. A comparison that reaches, in such a field before any field that differs, an error or a value a call outside the package returned ends the check with an `*Unfinished`, as it does for two interfaces that hold one. The two-value type assertion `v, ok := x.(T)`, where `T` is not an interface, reads whether `x` holds a `T`: `v` is its value, or the zero value of `T` where `ok` is false, as for a `nil` interface. Where the check does not know the type, as for an error from an outside call, the assertion ends the check with an `*Unfinished`. For an interface type `T`, both a two-value assertion and a type switch case ask whether the held type implements `T`. A one-value assertion `x.(T)` is refused.
- **A method called on an interface** runs the method of the type the interface holds. For a stored interface, the model includes methods only for types the scenario can put in interfaces. That includes a type installed on a later loop iteration or defined in another test file. For a call directly on an interface returned by another call, the model keeps all implementations in the package. If the receiver has the same printed name as a package implementation but a different Go type, the call ends the check with an `*Unfinished` that names the type and method. A pointer to a type with a value receiver gives the method a copy, and a nil pointer stops the program there. A nil interface stops the program, as in Go, unless a [stub](#stubs) stands in for the method. For a type of another package, or where no type of the package implements the interface, the check uses the stub or the [outside call policy](#calls-outside-the-package). One that holds a type of the package whose method the check cannot read, such as a production type that calls `time.After`, ends the check with an `*Unfinished` whose `Reason` names that call, and a fake beside it still runs.
- **Function values:** a function, a method value such as `s.bump`, a method expression such as `(*store).bump`, or a function literal, kept in a variable or a field, passed or returned, and its comparison with `nil`. A call through a value runs the function it holds: the check gives the call one branch for each function the code sets the value to, found from where it sets it (the assignments and struct literals that set a variable or a field, what the callers of a function pass a parameter, and what a function returns), as an interface call has one for each type. So `unlock := s.lock(); defer unlock()`, a callback passed to a helper, and a field a constructor set all run. A method value of a typed atomic held in a field, as `set := w.reporting.Store` of an `atomic.Bool` or an `atomic.Pointer`, of `Load`, `Store`, `Add`, `Swap` or `CompareAndSwap`, carries the field, which then lives in a cell of its own, and a call through it is that operation on the field, one step as a direct call is. So is one made on a pointer to a typed atomic, and one made on a nil pointer stops the program where it is called. One of an atomic an embedded field promotes, or of a local variable held by value, is refused. A value the check cannot follow to where it was set, as one taken out of a map, is refused, naming the call. A value the package's code sets to no function, as an optional hook `if s.Now != nil { return s.Now() }` that only a caller outside the package sets, is `nil` in every run: code that checks for `nil` first takes the other branch, and a call through it stops the program, as in Go. A literal shares the variables it captures with the function around it, as Go's closures do. A nil value stops the program, as in Go. A function value keeps its type arguments, including those inferred from its destination, when stored in a variable or returned by a generic helper. A bound method keeps its receiver’s type arguments too. For an instantiated function of another package used as a value, or an imported function a stub calls through its callback parameter, give the function a stub unless the check reads the call itself. Other functions of another package held in a value follow the same policy as direct calls. So is a method value of an object a function of another package makes from constants alone, which the package reaches only through the value: what the call is given follows the [outside call policy](#calls-outside-the-package), and its results are made up. Where a stub stands in for the method, or one value may also hold the method of an object the scenario holds, it is not such a value. A literal that reaches itself through a value ends the check with an `*Unfinished`.
- **Functions in a slice:** a call of the variable a `range` gives each element, as `for _, hand := range []func(*store) error{handFirst, handSecond} { if err := hand(s); err != nil { return err } }`, runs the function of each turn, in order, and a `return` in the body ends the loop. So does one over `slices.Backward` of the slice, and a call of an element, as `runs[i]()`. The elements may be functions, method values, method expressions and function literals, and a `nil` one stops the program where it is called.
  - The call runs what the slice holds when the turn reads its element, so a store made before then, also by another caller, is seen.
  - The check finds the functions in the slice literals: one written in the `range`, one a variable or a field is set to, one a caller passes as a parameter, or one a function of the package returns. A function that reaches the slice another way, as through `append`, a store of a function no such literal lists, or a list of variadic arguments, ends the check with an `*Unfinished` where the call runs it. A call of an element, as `runs[2]()`, where the check cannot follow what the slice is set to, is refused. [When a scenario refuses a function](refusals.md#list-a-function-in-the-literal-of-its-slice) shows the change to make.
  - A method of an object another package gave, as `runner.NewLocal().Busy`, ends the check where it is called out of a slice.
  - A slice of functions in a package variable is read where the package only reads the variable and the literal lists functions by their names. One that lists a method expression with a pointer, as `(*store).one`, is refused.
- **Method expressions:** `T.M` and `(*T).M` are the method as a function that takes what it is called on first. `(*box).add(b)` is read as `b.add()`, so a lock, a stub, a call on an interface and the [outside call policy](#calls-outside-the-package) apply as they do there, and `netip.Addr.IsValid(a)` follows the policy as `a.IsValid()` does. Kept in a value, as `apply: (*box).add` in a struct literal, it is a function value whose call passes its first argument as the receiver, and a method expression given to `slices.SortFunc`, as `item.compare`, is the comparison the sort runs. One of another package, as `netip.Addr.Compare`, is answered by the policy, so the sort takes every order. Kept as a value, one of a method an embedded field brings along, one of a value method through the pointer type, as `(*tally).sum`, and one of a generic type are refused; called directly, the first two are read. A method expression of an interface's method, as `io.Closer.Close`, is refused.
- **Maps** whose keys are booleans, integers, strings, pointers, channels, values held whole, or structs of those that Go can compare: a literal, `make`, a read, the two-value read `v, ok := m[k]`, a write, `delete`, `clear`, `len` and comparison with `nil`. A key the map does not hold reads as the zero value. Two variables that hold one map see each other's writes. A write to a `nil` map stops the program, as in Go. A map may hold maps of its own type. Where a literal's keys are not constants and two of them are equal, Go does not say which value the map keeps, and the check ends with an `*Unfinished` that names the literal.
- **Statements:** assignments, `:=`, `var`, several values in one assignment or declaration, the operator assignments `+=`, `-=`, `*=`, `/=`, `%=`, `&=`, `|=`, `^=`, `&^=`, `<<=` and `>>=`, `++` and `--`, `if`, `for` with a condition, `for` with `range` over a map, a slice, `slices.Backward` of a slice, an integer, a string, a channel, or `strings.SplitSeq` or `strings.FieldsSeq` of a string, `switch` on a value or on conditions, a type switch, `fallthrough`, `break`, `continue`, labels, `return`, `defer`, a send, and `select`.
- **`defer`** runs its call when the function returns, on every way out, the last one deferred first, as `defer c.mu.Unlock()` after `c.mu.Lock()` does. A `defer` that did not run arms nothing. As in Go, the function, the receiver and the arguments are read at the `defer` statement, so what changes after it does not reach the call. The calls in them run in the order they are written: in `defer b.pick()(b.arg())` `pick` runs before `arg`. A field or an element is read after those calls, so where `arg` sets `hook`, `defer b.hook(b.arg())` defers the new function. The check reads only some forms of a callee [where an argument makes a call](#the-order-of-a-statement). A method of a nil interface stops the program at the `defer` statement, and a nil function where the call runs. A deferred function literal reads the variables around it when it runs, its parameters are given at the `defer`, and it can set a named result after a `return` gave it a value. A `defer` inside a loop is refused, with a message that says to move the loop's body into a function of its own where each deferred call belongs to one turn, and so are a deferred literal that returns values and a `defer` inside a deferred literal.
- **`range` over a map** takes every order. Go does not say in which order a loop produces the keys, so each turn takes any key the map holds that the loop has not produced, and a rule that names one key as always first fails. A key deleted before its turn is not produced. What the loop ranges over is read once, before the first turn. An entry created in the map while the loop runs may be produced or skipped in Go, and the model does not guess: the check ends with an `*Unfinished` that names the loop. A store under a key the map holds creates nothing.
- **`range` over a slice** reads the slice once, before the first turn, so an `append` to the variable in the body adds no turn. Each turn reads its element when it starts, so a write that an `append` through another slice of the same array makes before then is seen. `for i, v := range slices.Backward(s)` is read the same way, from the last element: it reads `s` once and gives each element with its index.
- **`range` over a string** produces each character, as Go does: the index of its first byte and its code, so `for i, r := range "héllo"` gives the indexes 0, 1, 3, 4 and 5, and `r` is 233 for the `é`. The string is read once, before the first turn.
- **`range` over `strings.SplitSeq` or `strings.FieldsSeq`** produces the parts Go gives, in Go's order, worked out from the text before the first turn: `strings.SplitSeq(",a,", ",")` gives `""`, `"a"` and `""`, `""` as the separator splits between characters, and empty text gives one empty part, or none where the separator is `""`. `strings.FieldsSeq` splits around runs of ASCII whitespace and gives no empty part. A separator that is not a constant is refused, and text in which `FieldsSeq` would find whitespace other than ASCII, as a no-break space, ends the check.
- **A type switch** takes the first case whose type the interface holds, as `switch e := err.(type) { case *fault: ... }`, or `case nil` where it holds none, or `default`. In a case of one type the variable holds the value as that type, and in any other case it holds the interface. A case of an interface type, as `case error:`, is taken where the type the interface holds has its methods, as a type assertion to it says. Where the value came from a call outside the package, whose type the check does not know, the check ends with an `*Unfinished` that says so, as a type assertion does.
- **`range` over an integer** has that many turns, counted from 0. The number is read once, and what the body stores in the loop's variable changes no later turn.
- **Calls:** a call of a function or method of the package is read in place, to any depth, with its results. A call of another package is read as [Calls outside the package](#calls-outside-the-package) says. A generic function of the package is read for each call with that call's type arguments, so a `func await[T any](reply <-chan T) (T, bool)` given a `chan result` in one call and a `chan other` in another is read once with each, also where another generic function passes its own type parameter on. A function literal keeps the types of its enclosing call and shares the variables it captures, including after the call returns and when started by `WaitGroup.Go`. A call of a method through a type parameter and a struct or interface type that names a type parameter, as `struct{ v T }`, are refused. A generic type of the package is read for each instance whose type arguments name no type parameter: `cache[string]` and `cache[int]` are two struct types, each with its fields' types as its arguments make them, so a `*cache[string]` is made by `&cache[K]{...}` in a generic constructor, locked, written, copied and compared as any struct of the package. Each instance's objects are named by the instance, as `cache[string]@types.go:15#1`. A method of a generic type is read for each instance it is called on, with that instance's type arguments, also through its type, as `(*cache[string]).size(c)`, and a `go` statement can start one, as `go c.reset(done)`. A method a generic method calls on its own receiver takes that receiver's arguments, and one promoted from an embedded instance takes the embedded instance's. A `go` statement in generic code that calls reach with different type arguments starts a goroutine of each instance, also of an explicit instance, as `go invert[T](out)`, named with its arguments, as `go c.reset[int] at types.go:268 #1`. An instance put in an interface is refused. A function of the package with a variable number of arguments gets those past its fixed parameters in a new slice, `nil` where there are none, and a call with `xs...` passes `xs` itself. A method with a pointer receiver called on a value Go takes the address of, a field held by value, an element of a slice or a local, as `x.gate.acquire()`, changes that value where it is: its receiver is another name for the place, as a pointer `&rows[i]` kept in a local is. That holds where the method uses its receiver only to reach the place, through its fields, `*p`, a lock in it, or a call that passes it on to a function or to another such method of the package. A local whose address is taken elsewhere lives in an object of its own, and the method gets that object. Refused for now: such a method that uses its receiver any other way, as one that stores, returns or compares it, such a call in a `defer`, a lock taken through the receiver where it is an element of a slice, as any sync operation on an element is, one that an embedded struct brings along, a call through a func value, a goroutine or a stub that passes a variable number of arguments, and a function that reaches itself.
- **A call given another call's results:** in `recoveryHandOff(hand(ctx, f, w))`, where `hand` returns a `bool` and an `error` and `recoveryHandOff` takes one of each, `hand` runs first and each result goes to the parameter in its place, as in Go. A result is put in its parameter's type as an argument is, so a nil `*denied` given to an `error` parameter is an error that is not `nil`. The call that takes the results is a function or a method of the package, one with a variable number of arguments included, or a call a [stub](#stubs) stands in for. The call that gives them is one of the package, one a stub stands in for, or one of another package, whose results the [policy](#calls-outside-the-package) makes up. A function among the results is followed into a function of the package, as one passed by name is. Refused for now: the results given to a function of another package with no stub, to a call through a func value, to a method called through its type, or to the call of a `go` or `defer` statement, and a function among the results given to a stub: `the stub for run is given a function among the results of twice, which a scenario check does not follow into a stub yet: give the results names first, and pass those`.
- **`recover`** in a function the `defer` statement names, as `defer func() { if r := recover(); r != nil { ... } }()` or `defer s.recoverPanic()`, stops a panic of the function that deferred it, or of a call it reads in place. The calls deferred after it run first, as on a return, so a deferred `Unlock` lets the lock go, and then the function returns as Go's does, with the named results its deferred calls set. Where the panic comes from a call, the deferred calls of each function it leaves run first, the innermost function's first. `recover` there gives a value that is not `nil` and that the model makes up, not the value of the panic. So where a `recover` could stop a panic of a value with a method that does not only read, as an `Error` that counts its calls, or of an error that wraps or holds one, the check ends with an `*Unfinished` that names the method. Outside a panic, and in a function the deferred function calls, it gives `nil`, and the panic goes on. The check ends with an `*Unfinished` that names the place where a `recover` could stop a panic the model does not follow there: one that would leave a function `sync.Once` runs, on the way to the `recover`; one that would leave a call with deferred calls of its own, where the `recover` is deferred through an interface or a function value; one in a deferred call; and one from code that changed what the model holds before it panicked, as a send on a closed channel or a `sync.WaitGroup` counter below zero. Unlocking a mutex nobody holds is a fatal error in Go, and no `recover` stops it.
- **What stops a Go program stops the model**, with Go's message: a read or write through a `nil` pointer, a division by zero, an index out of range, a `make` Go refuses, a comparison of values Go cannot compare, and `panic` of a string or of an error, as `panic("no config")`, `panic(err)` or `panic(&fault{})`. Where the check does not know an error's text, the message says `(an error whose text the check does not know)`. A `panic` of another type is refused. An unrecovered panic ends the check with a `*Violation` whose `Status` is `panic`. It has no `Name`, and a crash meets no `ExpectViolation`: not one that names a rule, and not one with the empty name, which waits for a deadlock. A test that expects the stop reads the result of `Check`. When the state the program stopped in breaks a rule, `Broke` names the rule. A stop in `Setup` names the statement it is in.

Anything else is refused before the checker runs, with every refused line in one error:

```text
go2tla: the scenario cannot be read:
  shown.go:10:12: time.After is outside the package the check reads, and returns a <-chan time.Time, which the check cannot make up: add a stub for it, "time.After", to the scenario's Stubs
  shown.go:11:2: field ratio: a scenario check does not read values of type complex128
  shown.go:12:8: a scenario check does not read the built-in cap of a []int yet
```

That includes `s[lo:hi:max]`, a slice of an array that is kept where it would share a field, `cap`, a slice literal with an index before an element, a type assertion other than `v, ok := x.(T)`, a call outside the package that the [policy](#calls-outside-the-package) refuses and no stub stands in for, a call through a function value the check cannot follow to where the package's code sets it, `range` over anything but a map, a slice, `slices.Backward` of a slice, an integer, a string, a channel, or `strings.SplitSeq` or `strings.FieldsSeq` of a string, a `range` that assigns to variables declared before the loop, a deferred function literal that returns values, a `defer` in a loop, a receive inside a larger expression, `select {}`, a `go` statement that starts a method of an interface or a function held in a value, and the other sync types. Later parts of the plan read most of these.

**Integers.** Go wraps an integer that leaves the range of its type. In a type narrower than 64 bits the model does not follow the wrapped value: the check ends with an `*Unfinished` that names the expression. The checker computes in 32 bits. In a scenario where neither the code nor a rule names an integer constant past 32 bits, a sum, difference or product outside them ends the check with an `*Unfinished`, `2147483647 + 1` for one, though Go computes it. Once the code or a rule in Go names an integer constant past 32 bits, as `math.MaxInt64` or `1 << 40`, also only to compare with it, the model holds every integer of the scenario exactly in 64 bits and computes with it as Go does: comparisons, `==`, `+`, `-`, `*`, `/` and `%`, the bit operators and shifts, `min`, `max`, `slices.Sort`, `slices.Contains`, `switch`, atomics, conversions, decimal text (`strconv.Itoa`, `%d`), a `time.Duration` made from one, and `time.Unix`, `time.UnixMilli` and `time.UnixMicro` of one within a billion days of 1970. So `blocks*4096 >= 1<<32` has Go's answer. A `range` over such an integer works, and so does the size of a `semaphore.NewWeighted`. A signed 64-bit `+`, `-` or `/` wraps around as in Go: `math.MaxInt64 + 1` is `math.MinInt64`. Such a check takes about twice as long: 2.5 s in place of 1.25 s for 137,697 states in one measurement. These end the check with an `*Unfinished` that names the number or the expression and its position: a product or a left shift past `int64`; an unsigned 64-bit value above 9223372036854775807; and an integer past 32 bits used as an index, a size in `make`, the key of an entry a map stores, or in hexadecimal text. A contract in TLA+ cannot read an integer past 32 bits: a check with a contract ends with an `*Unfinished` in the first state that holds one. A rule in Go can compare one. A constant above the largest signed 64-bit integer, as `math.MaxUint64`, has no number in the model. It is read where it is compared with an integer, as `d.generation == math.MaxUint64`. `min(k, math.MaxUint64 - n)`, the step of a sum that stops at the top, is `k`: the model holds no integer above 9223372036854775807, so `math.MaxUint64 - n` is above every integer it holds, and `n` is still read with its checks. Anywhere else, as `max(k, math.MaxUint64 - n)` or `math.MaxUint64 - n` alone, it is refused.

### The order of a statement

The model follows the order gc gives a statement: the calls run in the order they are written, and every other operand is read where it is used, after them. `return b.n, b.bump()` returns `n` as `bump` left it. A field a method is called on is read after the calls among the method's arguments too: where `pair(s)` puts another object in `s.ptr`, `s.ptr.apply(pair(s))` calls `apply` on that new object. The Go specification leaves this order open, so code that must run on the object from before the call keeps it in a variable first. Where an argument makes a call, the check reads what is called, or what a method is called on, only in these forms, for which gc and the model agree:
- a name, and a field, an element or a pointer's target that names and constants lead to, as `b.hook`, `s.jobs[i].run`, `b.hooks[1]` and `b.sinks["a"]`,
- a function or an interface that a call gives itself, as `b.pick()(b.arg())`,
- a constant or an empty literal, as `(&net.ListenConfig{}).Listen(b.ctx(), "tcp", addr)`,
- for a method of a concrete type, also what calls help to reach, as `b.get().next.run(b.arg())` and `jobs[next()].run(b.arg())`.

Any other form is refused, as `b.get().hook(b.arg())`, `b.hooks[1:][0](b.arg())`, `runs[len(runs)-1](next())`, a literal with something in it or an index such as `i+1`. gc reads some of those before the argument's calls, which may change them, or which do not run where the place does not exist. The message says what to do: `Go does not fix whether it reads b.hooks[1:][0] before the call in the argument b.arg() or after it: put b.hooks[1:][0], or the argument, in a variable first`.

An `&&` or `||` stands among the calls where it is written: its right side, calls included, runs only when the left side leaves the value open, so `ok := c.ready() && c.open()` runs `open` only when `ready` returned true. The assignments then happen left to right, each with its own check for a `nil` pointer: a store that stops the program leaves the stores before it, and the calls on the right, done. With several values, every right side is read and the object of every place on the left is found before the first assignment, so `x, y = y, x` trades the two. The `len` of a map is the exception: gc reads it where it is written among the calls, as if it were one. In `counts{before: s.fill(), at: len(m), after: s.drop()}` it counts what `fill` stored and not what `drop` took out, and the model reads it there too.

A loop over a map takes every order of its keys. A step that can be in more than 1,000 different states ends the check with an `*Unfinished` whose `Reason` says so, with the place the step had reached, and the loop when it was in one.

### Limits of the tool

These are limits of the tool as it is now. None of them asks for a change in the code under check.

- **An object made on the right of `&&` or `||`.** `ok := t.n > 0 && (&part{}).n == 0` is refused, with a message that says it is a limit of the tool.
- **Integers past 32 bits.** Counting past 2147483647 where neither the code nor a rule names a constant past 32 bits ends the check with an `*Unfinished`, and so do the uses of an integer past 32 bits listed under [What a scenario reads](#what-a-scenario-reads). A check never passes on a value it could not compute. For a `time.Duration`, the model [computes it exactly](#durations).
- **Clock readings from 1970 to October 2243.** The model takes `time.Now()` for a time in those years, so a rule about a later date, as `time.Now().Before(time.Date(2300, 1, 1, 0, 0, 0, 0, time.UTC))`, always holds. See [the machine's clock](#times-and-the-clock).
- **32 active calls and 32,768 instructions in followed library code.** Generation counts only the selected calls and their callees, across all branches and callers before it combines private steps. It refuses a deeper call or a larger expansion. In a run over 879 functions, the models that generated reached depth 14 and at most 5,480 instructions with zero values or 6,720 with constructors.
- **1,000 instructions in one step, and 1,000 states.** Past either, the check ends with an `*Unfinished` that says where the step was, and names the loop when it was in one.
- **16 objects for each caller at one place in the source.** The seventeenth ends the check with an `*Unfinished` that names the place.
- **A `CONSTANT` in a contract.** A contract that declares one does not load, and the config takes no value for one.
- **`TryLock` in a check written with `Model`.** That generator takes a free mutex on every `TryLock`, `RWMutex.TryLock` and `TryRLock`, where Go may return false. A rule that holds only when the call succeeds passes there. A check written as a scenario takes both results. A change to have `Model` do the same is planned.
- **Names that start with `Go` or `go`.** They belong to the generated modules. A contract that extends `GoData` and defines one of its names, as `GoDone` or `goStop`, is refused with the checker's error `Operator GoDone already defined or declared`. `GoData` extends the standard module `TLC`, so the same holds for the names of that module, as `Any` or `Print`.
- **A rule that something eventually happens.** The model takes no fairness, so a caller may stay where it is for ever. `<>GoDone("A")` fails for a caller that always returns.
- **Names a contract shares with the model, in a check written with `Model`.** That generator's module extends the contract, and TLA+ refuses two definitions of one name there. A contract that defines `GoInit`, `GoNext`, `GoActors` or `Actor1Step1` is refused with the checker's error that names it, `Operator GoInit already defined or declared` for one. A variable the contract declares as `goPC` or `goDeferred` is the generated module's own. A check written as a scenario keeps the two apart.
- **The address of a field or of an element, kept as a pointer.** `&s.f`, `&p.f` and `&xs[i]` are read where the pointer only names its place, as `pop(&b.queue)` given to a function of the package or `r := &t.lines[i]` read and written through. Where the address of a field is kept, as in a field, a literal, a result or a slice, or given to a typed atomic pointer, the field lives in a cell of its own in every object of its struct that the scenario makes, named after the object: the field `f` of the object `o` is the object `o \o "/f"`, and the field `b` of a struct `a` held by value in it is `o \o "/a.b"`. `&o.f` is that cell, so a write through the pointer is a write to the field, two addresses of one field are equal, and a copy of the struct gets fields of its own. A cell of a struct field holds the struct, as an object made by `&T{}` does, and a field of it that lives in a cell is named after it in turn. A local struct whose field's address is kept lives in an object of its own, as one whose own address is taken does, and so does each turn's range variable. The object's record leaves such a field out: a contract reads the field from its cell, as `GoField(goRoot, "N")`, and one that reads it from the record stops the checker with an error (see [the state a contract reads](#the-state-a-contract-reads)). The address of a field of an element of a slice, kept, is refused, since an element has no object to name a cell after, and so is `&xs[i]` kept.

## Checking a model against real runs

`Verify` checks the model against its rules. `Conform` tests the model against the code. It runs the real functions, records what they did, and asks `everystate conform` whether the model allows that run. A model that cannot take a step the code just took is wrong, and a check of it proves nothing.

### What it checks, and what it does not

A recording can only refuse what one of its lines states. Its lines state:

- **Control flow:** which step each caller took and in what order, which way each branch went, which case of a `switch` or a `select` and which of a case's values, and which function a followed call entered.
- **Blocking:** a step the model cannot take where the code took it, such as a `Lock` on a mutex the model has held.
- **Four facts about the run:** the program has not stopped, a deferred call ran or did not at a `return`, what a `TryLock` or `TryRLock` returned, and the run ended.

They state no other value: not who holds a lock, and nothing of the contract's state. So `Conform` checks an effect on state only where a line states it, or through a later step of the same run that depends on it. A model that loses an `Unlock` is refused when another caller locks or tries the lock afterwards, and not otherwise. **A run of a single caller checks at its end only what a line states:** an `Unlock` of a free mutex stops the program in the model and is caught, and a mutex the model leaves held is not. Give a model that uses a lock at least two callers, and keep the default runs, in which each caller goes first. For a read lock that is still not enough: a lost `RUnlock` shows only when a later caller takes the write lock.

[`internal/conformance/counter`](../internal/conformance/counter/counter_test.go) has the smallest one:

```go
func callers() map[string]func() {
	c := &counter{}
	return map[string]func(){"First": c.add, "Second": c.add}
}

func TestAddConforms(t *testing.T) {
	go2tla.Conform(t, model(), "StaleWrite.tla", callers)
}
```

```sh
go test -count=1 -v -run '^TestAddConforms$' ./internal/conformance/counter
```

```text
=== RUN   TestAddConforms
--- PASS: TestAddConforms (0.29s)
PASS
```

### How it runs

- `Conform` writes a copy of each source file the model reads, with calls to [`probe`](../probe/probe.go) added, into a temporary directory. The files on disk do not change.
- It runs the calling test again with `go test -overlay`, which builds the copies in place of the originals. That second run is built as the first was, with the same build tags, `-race` setting and cgo setting. It does not run `go vet`, which the first run did or was told not to. It is not a coverage build: `go test -cover` covers the first run, and a coverage build would compile the files on disk and not the copies with the probes. It is started with `-short` when the first run was, so a test that chooses its runs by `testing.Short` records the runs it chose. No other flag is passed on: not a flag of `go test` such as `-timeout` or `-cpu`, and not a flag of the test's own or an argument after `-args`. A test that chooses its runs, or what `callers` builds, by a flag of its own has the recording made with that flag's default. Use an environment variable for such a choice: the second run has the environment of the first.
- In the second run `Conform` calls `callers`, lets the actors run, records them, and ends the test. Nothing after the call runs there. Each run is recorded in a process of its own, so it starts from the state the program starts in: what `callers` builds, and the package's own variables, such as a package-level `sync.Once`. The first of these processes lists the runs and the others record from its list, so a test may build its runs in an order that changes, as by ranging over a map.
- The first run gives each recording to `everystate conform`, with the same generated module, contract and config that `Check` gives the checker.

A test or subtest calls `Conform` once, because the second run finds its callers by the test's name. A second call in one test fails with a message that says to give each call a subtest. A test may call `Conform` after its subtests have, and not before a subtest that calls it: in the second run a call that is not the one being recorded ends its test, so the subtest is never reached, and the error says so.

Like `Verify`, `Conform` skips the test when no checker is available, and fails it when `CI` or `GO2TLA_REQUIRE_EVERYSTATE` is set.

### Runs

`Conform` lets one actor run at a time. An actor waits for its turn only before a call on a `Model.Sync` value. A turn runs that call and the code after it, up to the actor's next such call. So no run can put another actor between a call's return and the code that follows it: with `c.mu.Unlock()` followed by `c.n = n + 1`, a run in which the other caller runs between the two cannot be recorded, and a model that is wrong only about that window conforms to every run that can.

- With no `Run`, there is one run for each actor going first. The others follow in the order of `Model.Actors`, each finishing before the next starts.
- `OneAtATime("Second", "First")` is one such run, in the order given.
- `Interleave("First", "First", "Second", "First", "Second", "Second")` is a run of turns. A turn lets the named actor run from where it waits to its next call on a `Sync` value, or to its end. An actor's first turn takes it to its first such call. Actors left unfinished then finish one at a time.

In that interleaving of `counter.add`, `First`'s two turns take it to its `Lock` and then past it, to its `Unlock`. `Second` then reaches its own `Lock` while `First` holds the mutex, and takes it after `First` has unlocked. A caller that waits takes no step, so the recording reads as one caller after the other. Each line names the generated action and gives every actor's program counter. With `Sync` in the model it also says the program has not stopped, as `goFatal` unset. The last line names no action: the run ended, and only the model's own way of ending a run fits it.

```json
{"state":{"goFatal":"","goPC":{"First":1,"Second":1}}}
{"action":"Actor1Step1","state":{"goFatal":"","goPC":{"First":2,"Second":1}}}
{"action":"Actor1Step2","state":{"goFatal":"","goPC":{"First":3,"Second":1}}}
{"action":"Actor1Step3","state":{"goFatal":"","goPC":{"First":4,"Second":1}}}
{"action":"Actor1Step4","state":{"goFatal":"","goPC":{"First":5,"Second":1}}}
{"action":"Actor1Step5","state":{"goFatal":"","goPC":{"First":0,"Second":1}}}
{"action":"Actor2Step1","state":{"goFatal":"","goPC":{"First":0,"Second":2}}}
{"action":"Actor2Step2","state":{"goFatal":"","goPC":{"First":0,"Second":3}}}
{"action":"Actor2Step3","state":{"goFatal":"","goPC":{"First":0,"Second":4}}}
{"action":"Actor2Step4","state":{"goFatal":"","goPC":{"First":0,"Second":5}}}
{"action":"Actor2Step5","state":{"goFatal":"","goPC":{"First":0,"Second":0}}}
{"state":{"goFatal":"","goPC":{"First":0,"Second":0}}}
```

A script shows in the trace when a caller has steps between two of another's. [`TestPostConformsInterleaved`](../internal/conformance/followed/ledger_test.go) puts `Second`'s whole `post` between two entries of `First`, and its `Lock` steps come in the order `First`, `Second`, `First`, `First`.

A turn the program cannot take is an error, and no verdict on the model. `Interleave("First", "Second", "First", "Second")` asks `Second` to lock the mutex `First` holds:

```text
go2tla: the run "interleaved: First, Second, First, Second" was not recorded: Second at broken.go:14:2 (c.mu.Lock / Mutex.Lock): did not reach its next synchronization point or return within 200ms of passing this. It waits for something the run does not give it, such as a lock another actor holds, so the program cannot take the turns this run asks for
```

The wait is 30 seconds. The test that printed this lowers it.

### What a run records

A probe sits on each Go node whose execution shows a step of the model:

| Go node | What the probe shows |
|---|---|
| A call on a `Model.Sync` value | The steps that complete the call. Before it, the actor waits for its turn. |
| A call `Follow` names | The step that enters the function. The types must say the call runs the function the model follows, and the next thing the actor does must be to enter it. |
| A deferred call the model runs at the return | The step that runs it. |
| An `if` or `for` condition, or one operand of `&&` or `\|\|` when the model reads them one at a time | The true step or the false step. |
| A `range` loop, or a `for` with no condition | The step that starts another trip. The probe is the first thing in the body. |
| A case of a `switch` on a value, or of a `select` | The step that takes the case. The probe is the first thing in the case's body. |
| A case with several values, as `case "a", "b":` | The step of the value that matched. The copy keeps the value the switch is on, as `switch kept := x; kept {`, and the probe compares it with each value in turn, as the switch did. |
| The function given to `Once.Do` | The step that starts running it. The probe wraps the function, as `once.Do(probe.Ran(id, f))`, so a `Do` that finds the function done shows nothing here. |

Every other step has no probe: a bound call or assignment, a channel operation, a `defer` statement, a return, and the steps that pass a case by. The recording writes each one out. They are the one path of such steps from the actor's last probe to its next, so every line of a trace names its step and the checker is given nothing to fill in.

That needs every choice the code makes to show. Where the probes leave two paths open, the run fails at that place as one they do not decide. It is not a pass, and not a `*Mismatch`.

A probe that fires where the model has no step for that actor is left out and does not fail the check:

- in a function entered by a call the model does not follow, or by the function calling itself;
- at a node the model reads another way for that actor, such as a mutex one actor's model knows as `c.mu` and another's does not know;
- on any goroutine but the actor's own, such as one the code starts.

### A run the model does not allow

`Conform` fails with a `*Mismatch`. This one is from [`TestCounterConformance/forgets_the_unlock`](../internal/engine/conform_internal_test.go), which deletes what `Unlock` does from the generated module's text. The model then leaves the mutex held, so `Second`'s `Lock`, which the code did take, is a step it cannot take:

```text
go2tla: the model does not allow what the code did in the run "one at a time: First, then Second"
  Second at internal/conformance/counter/counter.go:15:2 (c.mu.Lock / Mutex.Lock): The spec allows no further step from the state the trace has reached.
recorded before it:
   1  First  internal/conformance/counter/counter.go:15:2  c.mu.Lock / Mutex.Lock
   2  First  internal/conformance/counter/counter.go:16:2  n = ... / Read
   3  First  internal/conformance/counter/counter.go:17:2  c.n = ... / Write
   4  First  internal/conformance/counter/counter.go:18:2  c.mu.Unlock / Mutex.Unlock
   5  First  internal/conformance/counter/counter.go:19:1  return
```

These fail the check too, and are not a `*Mismatch`:

- **A caller that never runs the function the model reads for it.** The check ran nothing: `First at broken.go:13:25 (counter.add): its call returned without running the function the model reads for it, so nothing was checked`.
- **A caller that panics.** The second run dies, and the error shows what it printed.
- **A second run that fails after it recorded,** as when a cleanup of the test fails or the race detector reports a race. The error shows what it printed.
- **An invariant of the contract broken on the model's own account of the run.** The error names the invariant. It does not say which is wrong, the code, a binding or the translation, because the recording does not include the contract variables.
- **No verdict from the checker,** for any reason.

### Limits

- **No contract variable or lock value is observed,** as [What it checks, and what it does not](#what-it-checks-and-what-it-does-not) says. A recording has the order of the steps and each actor's program counter, and no value of a contract variable or of a lock. It also states four things the run itself showed: at every line, that the program has not stopped, which the model can do for an `Unlock` of a free mutex; on a last line of its own, that the run ended; on the line of a `return` in a function with one deferred call, whether that call ran; and on the line of a `TryLock` or `TryRLock`, what it returned. A wrong effect is caught when a later step depends on it: a branch the model then cannot take, or a `Lock` it cannot make. An effect nothing later depends on is not caught.
- **A `range` over a function is refused,** and so is one over something whose type could not be read: `range b.each ranges over a function, and Go runs the loop body inside that function, where a recording does not look`. A recording leaves out what happens inside a function the model does not follow, and that would take the loop body with it.
- **A call of a function made by `sync.OnceFunc`, `OnceValue` or `OnceValues` is refused.** Its function was given where the variable was made, and no probe goes there: `a recording cannot tell whether the call load ran its function or found it done`. `Once.Do` is recorded.
- **A case with several values is refused when one of its values is written over several lines,** because the probe repeats each value on the line of the case's colon and the copy keeps every line where it is: `cannot repeat the value 3 + 4 in a probe: it is written over several lines`. A list with each value on a line of its own is recorded.
- **A case with several values is refused when a value cannot be read a second time,** which the probe has to do to say which matched: `the probe would have to read b.limit() a second time, and only a constant or a plain name reads the same twice with nothing else happening`. So is a switch that has a statement before its value, as `switch scale := 2; n * scale {`, which leaves the copy no place to keep the value. Give such a value a case of its own.
- **A followed call is refused unless the types say it runs the function followed.** A recording sees that function entered, and not who entered it, so a call that really ran something else, which then called it, would pass for it: `the model follows the call b.wrapper into box.target, and the types say the call runs (*unseen.box).wrapper`. A followed call through an interface, a function value or a field is refused for the same reason: `the followed call b.fn calls a function held in b.fn`. `Verify` still follows such calls.
- **A `TryLock` or `TryRLock` is refused where nothing in the function reads its result,** as in `return g.mu.TryLock()`. The model keeps such a result only for a condition, a switch or a local of its own, and without one a recording has nothing to state: `a recording cannot check what g.mu.TryLock returned`. A deferred `TryLock` or `TryRLock` keeps no result, so it is refused too.
- **A run in which a panic passes through a function the model reads is not recorded.** It fails where the panic left the function: `this function was left by a panic, which a recording cannot follow`. A panic that a deferred call of the function itself recovers fails the run too, before that call runs: `a panic reached a deferred call of this function, which a recording cannot follow: the call may recover it, and recovering from a panic in a function the model reads is not supported`. It fails there whether or not anything recovers. Such a function returns like any other, and the steps the panic skipped would be taken for run. So code that panics and recovers on purpose inside a function the model reads cannot be recorded on a run where it does so. A run with no panic is recorded as before.
- **A caller that `runtime.Goexit` ends is not recorded.** `t.Fatal`, `t.FailNow` and `t.Skip` call it, and a caller runs on a goroutine of its own, where a test must not call them. The run fails with what the test printed: `its goroutine was ended by runtime.Goexit before its call returned`, or, inside a function the model reads, `this function was left because runtime.Goexit ended the goroutine`. Report with `t.Error` in a caller.
- **The probes read the Go runtime's frames** to tell a return from a panic and from `Goexit`: the runtime runs a deferred call from `runtime.gopanic` or `runtime.Goexit`. They are tested on the Go version in `go.mod`. On a runtime that runs deferred calls another way, a run fails with `cannot tell how the function ended` and the frame it saw, and never passes for a return.
- **A `range` over a value of a type parameter is refused,** with the loops whose type could not be read, also where the type parameter allows no function.
- **Goroutines a `go` statement starts are not recorded.** A model whose `Go` names actors is refused: `go2tla: Conform does not record a goroutine that a go statement starts yet`.
- **A channel operation is not a place where callers switch.** A run that blocks on one ends as a turn the program cannot take.
- **A followed call with another call between its probe and its entry is refused,** as in `b.use(b.index())` with `b.use` followed: `the followed call b.use runs b.index() first, which could enter the followed function before it does, and a recording could not tell the two entries apart`. A conversion or a call of a built-in in that place is accepted, and so is a deferred call.
- **A call whose probe must be a statement, where none can go, is refused.** A probe wraps a call whose one result is used, where it stands, as in `if c.mu.TryLock() {`. A call that is a statement of its own, or that has several results, needs a statement beside it instead, so its statement must stand directly in a block or a `case`. A call on a `Sync` value that is the post statement of a `for` does not: `cannot put a probe on this call: it is a statement, and its statement is not directly in a block or a case, so no statement can go beside it`.

The refusals narrow what `Conform` can check, not what `Verify` can check.

## Supported Go

This table covers `Model` and the lint plugin, which share one definition in [`internal/process`](../internal/process/process.go). [What a scenario reads](#what-a-scenario-reads) covers `Scenario`.

| Construct | Status |
|---|---|
| Statements, assignments, calls, `return` | Supported |
| `if`, `else if`, `else`, with or without an initializer | Supported |
| `switch` with or without a value, `fallthrough` | Supported |
| `for` and `range` loops, `break`, `continue`, labels | Supported |
| `defer` | Supported, any number in a function. In a loop, a bound deferred call needs the loop's condition bound. |
| A function literal called in place, `func() {...}()`, or deferred, `defer func() {...}()` | Supported. Its body is part of the function. It is rejected inside a larger expression, such as `x := 1 + func() int {...}()`. |
| A function literal stored in a variable or passed as an argument | Its body is skipped. A later call through the variable can be bound. |
| Channel sends and receives, `close` | Supported. Bind the channel in `Sends`, `Receives` or `Closes`. Unbound, the operation never waits. |
| `select`, with or without `default` | Supported. `select {}` with no cases is rejected. |
| `for x := range ch` | Supported. It is a receive on each turn when the loop's own key, `range ch`, is bound in `Receives`, and a loop that never waits otherwise. |
| `go` statements | Supported. Bind the callee in `Go` to start actors, or give it an empty list to start nothing. An unbound one whose callee may run a function or method of this package, as the type check resolves it, or a function literal that does bound work, is an error. One that starts a function of an imported package, or a function value, starts nothing. The body of a function literal it starts must be in this subset too. `g := func() {...}; go g()` is rejected, and so is a field the function gives a literal (`h.run = func() {...}; go h.run()`), because no key can give that body to an actor. The callee is matched as written, so a copy of the variable (`h := g; go h()`) is not seen. |
| Type switches | Rejected. A type case has no condition to bind. |
| `goto`, `panic`, `recover` | Rejected, in a function literal called in place as well. A deferred literal that calls `recover` therefore keeps its function out. |

An error for a rejected function lists every rejected construct with its position.

The generator reads the function each actor runs, the function literal a `go` statement starts, the function literals it calls in place, and the functions `Follow` names. It follows no other call.

A loop whose condition is unbound has no limit, so a contract action that counts upward without a limit gives the checker a search that does not end. `Check` stops that search at its limit on states and lists the loops, the unbound ones first. See [A search that is stopped](#a-search-that-is-stopped). Bind the loop's condition, or stop the counter at the first value the rule forbids, as `tries' = IF tries < 4 THEN tries + 1 ELSE tries` does in [`loops_test.go`](../internal/engine/loops_test.go).

## Contract and config

### Contract module

The generated module starts with `EXTENDS <Contract>` and adds the variables `goPC` and `goDeferred`. `goDeferred` holds each actor's deferred calls. A counterexample leaves both out. When `Go` names at least one actor it also defines `EveryGoStatementStartsANamedActor`. The contract must define:

- `Init`, the initial values of its variables.
- `vars`, a tuple of all its variables.
- An action `Name(self)` for every action a binding names. It must say what happens to every variable.
- The invariants and properties the config names.

With `Model.Sync` the generated module also extends `GoSync`, which declares one variable per declared object, named `goSync1`, `goSync2` and so on, `goResult` when a caller branches on what a call returned, and `goFatal`. Every generated step says what happens to them.

The module name must match the file name and cannot be `GoFlow` or `GoProbe`, which `Check` writes beside it, or `GoSync` while the model has `Sync`. `Check` copies every `.tla` file in the contract's directory into a temporary directory, so modules the contract extends are found.

### Config

The config has the contract's name with the extension `.cfg`. `Check` accepts only these lines, one directive each, so an empty or mistyped config cannot pass.

- `INIT GoInit`, once.
- `NEXT GoNext`, once.
- `INVARIANT <Name>` or `PROPERTY <Name>`, at least once. A `PROPERTY` must be a temporal or action formula. The checker tests a plain state predicate under `PROPERTY` in the initial state only, so `Check` asks the checker about each `PROPERTY` first and rejects a state predicate; write it as an `INVARIANT`. The question is a one-step run from no initial state, so it costs a few milliseconds however large `Init` is. A run that gives no answer fails the check.
- `\*` starts a comment.

Any other directive is an error, including `CHECK_DEADLOCK`, `CONSTANT` and `SPECIFICATION`. Deadlock checking is therefore always on.

When `Go` names at least one actor, `Check` adds `INVARIANT EveryGoStatementStartsANamedActor` to the config it gives the checker.

### Running the checker

`Check` selects the Everystate executable in this order:

1. The executable `EVERYSTATE_BIN` names, if it is set.
2. An `everystate` on `PATH`, if it is exactly the release `go2tla` is tested with (`0.4.14`). `Check` passes over another version on `PATH`, because an older one may miss a violation.
3. `go2tla`'s own copy.

The first check on a machine that needs `go2tla`'s own copy downloads it from Everystate's GitHub release (about 2 MB) into the user's cache directory: `~/.cache/go2tla` on Linux, `~/Library/Caches/go2tla` on macOS, or `%LocalAppData%\go2tla` on Windows. Later runs use that copy and need no network. `go get` and `go build` download nothing. `go2tla` honors `HTTPS_PROXY` and `NO_PROXY`, and compares the download with a checksum in its source before it unpacks or runs it. A download that does not match fails the test, also on a developer's machine. When `go2tla` downloads the checker, it prints one line, which `go test` shows with `-v` or when a test fails.

Everystate publishes releases for Linux and macOS on `amd64` and `arm64`, and Windows on `amd64`. On any other platform, build Everystate and set `EVERYSTATE_BIN`.

`go tool go2tla doctor` says which checker a check runs, its version, and where it came from. It fetches the copy if there is none. It fails only if there is no checker or it does not run, and prints a warning for another version in `EVERYSTATE_BIN`.

Without a checker (no network on the first run, a cache directory that cannot be written, or a platform Everystate has no release for), `Verify` and `ExpectViolation` skip the test and say why and what to do. With `CI` or `GO2TLA_REQUIRE_EVERYSTATE` set, they fail instead. A CI job needs no install step, only access to `github.com` on its first run or a cached directory.

`Check` runs `everystate -json -config GoFlow.cfg GoFlow.tla` in a new process for each call. A result of `ok` with no reachable states is an error, so an `Init` that nothing satisfies cannot pass. When the checker cannot load the model, the error gives the checker's message and the directory where the generated module is kept.

Everystate 0.4.14 has no option that limits a search, so the limit on states is part of the model. `Check` adds an invariant to the generated module and config. After the initial states it is always true, and it asks the checker to stop once the count of distinct states passes the limit. The checker reports a search stopped this way as `ok` with states left on its queue, and `Check` returns that as an `*Unfinished`. The checker builds every initial state before it reads such a request, so while it builds them the invariant is false once the count passes the limit. That stops the checker at once, and `Check` returns that failure of its own invariant as an `*Unfinished` too. The invariant's definition is in a module of its own, so the standard modules it uses add no names to the contract. The checker refuses two definitions of one name, so the module's name is `GoLimit` followed by characters chosen at random on every run, and the names of its instance and the invariant add a suffix to that. A contract cannot define one of them by chance, and a rule in the contract keeps its own definition whatever it is called. The checker evaluates the invariant in every state: on the 180,009-state model above it added about a fifth to a 0.13 s run. A verdict that reports `ok` without the count of states left on the queue is an error while a limit is in force, because that count is how `Check` tells a stopped search from a finished one.

## `golangci-lint` plugin

[`lint/plugin.go`](../lint/plugin.go) registers a module plugin named `go2tla`. It reports every rejected construct in a function marked `//tla:process`, and every [sync value the checker cannot follow](#sync-values-the-checker-cannot-follow) in all of a package's code other than its test files, so it loads the Go types. It does not run the checker and does not look at functions selected only by `Model.Function`. `go2tla scan` and `go2tla inspect` report the same constructs for any function, with no marker, and `scan` lists the same sync values. [Setup](getting-started.md#step-3-catch-unsupported-syntax-in-golangci-lint)

## Relation to `experiments/`

The experiments are not part of this package. [`experiments/ordering/`](../experiments/ordering/) uses an external extractor for goroutines and channel closes. [`experiments/delivery/`](../experiments/delivery/) enumerates a deterministic handler over finite inputs. [`experiments/equivalence/`](../experiments/equivalence/README.md) compares the model this package generates for two examples with specs written by hand.
