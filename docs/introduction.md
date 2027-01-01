# Introduction to go2tla

The concurrency bugs that hurt most in Go services usually aren't data races. You lock and unlock every mutex cleanly, you run every SQL query inside a transaction, `go test -race` comes back clean, and your whole test suite passes. Production still breaks when two requests interleave in the one order nobody ever tested: two nodes both become leader for one term, a merge queue's background worker enqueues a pull request after a user already merged it, or a tunnel opens on a lease an administrator is revoking.

Bugs like these cost a lot because they hide behind rare timing. You almost never hit them on your laptop or in CI, you can't easily reproduce them from logs, and customers usually find them first.

We built `go2tla` to catch them inside an ordinary `go test`. You write a `Scenario` in plain Go: setup, concurrent callers, and the rule they can't break. It checks your real Go functions across every interleaving of those callers and, if any order breaks your rule, fails the test with the exact Go lines that caused it.

You write Go, and it checks your real Go. You don't need to learn a new language.

## See it work in 30 seconds

Two nodes campaigning for leadership should never both think they lead the same term. Here's the full leader election from [`examples/leaderelection/election.go`](../examples/leaderelection/election.go). Every read and write happens under `e.mu.Lock()`, so `go test -race` stays quiet even when a bug lets split brain happen.

```go
type election struct {
	mu     sync.Mutex
	term   int
	leader string
}

type candidate struct {
	id       string
	election *election

	// leading and term are what this node believes: that it leads term.
	leading bool
	term    int
}

func newCandidate(id string, e *election) *candidate {
	return &candidate{id: id, election: e}
}

func (e *election) read() (int, string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.term, e.leader
}

func (e *election) claim(read, next int, id string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.term != read {
		return false
	}
	e.term = next
	e.leader = id
	return true
}

func (c *candidate) campaign() {
	e := c.election
	term, leader := e.read()
	if leader != "" {
		return // someone already leads; follow them
	}
	next := term + 1
	if e.claim(term, next, c.id) {
		c.leading = true
		c.term = next
	}
}
```

Next, here's the check in [`examples/leaderelection/election_test.go`](../examples/leaderelection/election_test.go): the setup function, the two rules, the `rules` map, and the test itself.

```go
func newElection() *election { return &election{} }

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

func someoneLeads(e *election) bool {
	if !(go2tla.Done("a") && go2tla.Done("b") && go2tla.Done("c")) {
		return true
	}
	for _, c := range go2tla.All[*candidate]() {
		if c.leading {
			return true
		}
	}
	return false
}

var rules = map[string]func(*election) bool{
	"NoSplitBrain": noSplitBrain,
	"SomeoneLeads": someoneLeads,
}

func TestNoSplitBrain(t *testing.T) {
	go2tla.Scenario[*election]{
		Setup: newElection,
		Actors: map[string]func(*election){
			"a": func(e *election) { newCandidate("a", e).campaign() },
			"b": func(e *election) { newCandidate("b", e).campaign() },
			"c": func(e *election) { newCandidate("c", e).campaign() },
		},
		Rules: rules,
	}.Verify(t)
}
```

Here's what each piece does:

- `Setup` builds the shared `*election` each run starts from (`newElection`).
- `Actors` are the concurrent callers (`a`, `b`, and `c`), each running your real Go code.
- `Rules` are named Go functions (`NoSplitBrain` and `SomeoneLeads`) that must return `true` in every state the checker reaches.
- `Verify(t)` runs the check.
- `go2tla.All[*candidate]()` returns every `*candidate` created so far in the run. The rules use it because `election` doesn't hold pointers back to the candidates, so `noSplitBrain` and `someoneLeads` need a way to inspect each candidate's `leading` and `term`.
- `go2tla.Done("a")` is `true` once caller `a` has returned. Without `SomeoneLeads`, an election that nobody ever wins would still pass `NoSplitBrain`.

To prove the check actually catches a bug, [`examples/leaderelection/election_test.go`](../examples/leaderelection/election_test.go) also defines a control: `campaignWithoutRecheck` calls `claimAnyway`, which drops the `if e.term != read` recheck while still locking `e.mu`. `TestSplitBrainWithoutRecheck` runs three callers on it, uses `ExpectViolation(t, "NoSplitBrain")` to require a failure on `NoSplitBrain`, and logs the returned counterexample.

```go
func (e *election) claimAnyway(next int, id string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.term = next
	e.leader = id
}

func (c *candidate) campaignWithoutRecheck() {
	e := c.election
	term, leader := e.read()
	if leader != "" {
		return
	}
	next := term + 1
	e.claimAnyway(next, c.id)
	c.leading = true
	c.term = next
}

func TestSplitBrainWithoutRecheck(t *testing.T) {
	failure := go2tla.Scenario[*election]{
		Setup: newElection,
		Actors: map[string]func(*election){
			"a": func(e *election) { newCandidate("a", e).campaignWithoutRecheck() },
			"b": func(e *election) { newCandidate("b", e).campaignWithoutRecheck() },
			"c": func(e *election) { newCandidate("c", e).campaignWithoutRecheck() },
		},
		Rules: rules,
	}.ExpectViolation(t, "NoSplitBrain")
	t.Log(failure)
}
```

Because `read` lives in `election.go` and `claimAnyway` lives in `election_test.go`, steps 2 through 5 in the trace point at `election.go` and steps 6 through 9 point at `election_test.go`. The first check [fetches Everystate](reference.md#running-the-checker). To see both pass and fail in your terminal, run the package tests from the root of this repo:

```sh
go test -count=1 -v ./examples/leaderelection
```

Here's the real output (leaving out the package's third test for space):

```text
=== RUN   TestNoSplitBrain
--- PASS: TestNoSplitBrain (0.35s)
=== RUN   TestSplitBrainWithoutRecheck
    election_test.go:94: go2tla: invariant NoSplitBrain violated after 9 steps
           0  Initial state
           1  a  election_test.go:88:9  starts; b  election_test.go:89:9  starts; c  election_test.go:90:9  starts
                  new candidate#a.1 {id: "a", election: election}  (election.go:26)
                  new candidate#b.1 {id: "b", election: election}  (election.go:26)
                  new candidate#c.1 {id: "c", election: election}  (election.go:26)
                  a enters function literal(e: election)
                  a enters candidate.campaignWithoutRecheck(c: candidate#a.1)
                  a's e in candidate.campaignWithoutRecheck: nil -> election  (election_test.go:71)
                  a enters election.read(e: election)  (election_test.go:72)
                  b enters function literal(e: election)
                  b enters candidate.campaignWithoutRecheck(c: candidate#b.1)
                  b's e in candidate.campaignWithoutRecheck: nil -> election  (election_test.go:71)
                  b enters election.read(e: election)  (election_test.go:72)
                  c enters function literal(e: election)
                  c enters candidate.campaignWithoutRecheck(c: candidate#c.1)
                  c's e in candidate.campaignWithoutRecheck: nil -> election  (election_test.go:71)
                  c enters election.read(e: election)  (election_test.go:72)
           2  a  election.go:31:2  e.mu.Lock
                  election.mu: unlocked -> locked by a
                  a defers e.mu.Unlock() with e = election  (election.go:32)
           3  a  election.go:32:8  e.mu.Unlock
                  election.mu: locked by a -> unlocked
                  a's next in candidate.campaignWithoutRecheck: 0 -> 1  (election_test.go:76)
                  a enters election.claimAnyway(e: election, next: 1, id: "a")  (election_test.go:77)
           4  b  election.go:31:2  e.mu.Lock
                  election.mu: unlocked -> locked by b
                  b defers e.mu.Unlock() with e = election  (election.go:32)
           5  b  election.go:32:8  e.mu.Unlock
                  election.mu: locked by b -> unlocked
                  b's next in candidate.campaignWithoutRecheck: 0 -> 1  (election_test.go:76)
                  b enters election.claimAnyway(e: election, next: 1, id: "b")  (election_test.go:77)
           6  a  election_test.go:62:2  e.mu.Lock
                  election.term: 0 -> 1  (election_test.go:64)
                  election.leader: "" -> "a"  (election_test.go:65)
                  election.mu: unlocked -> locked by a
                  a defers e.mu.Unlock() with e = election  (election_test.go:63)
           7  a  election_test.go:63:8  e.mu.Unlock
                  candidate#a.1.leading: false -> true  (election_test.go:78)
                  candidate#a.1.term: 0 -> 1  (election_test.go:79)
                  election.mu: locked by a -> unlocked
                  a returns
           8  b  election_test.go:62:2  e.mu.Lock
                  election.leader: "a" -> "b"  (election_test.go:65)
                  election.mu: unlocked -> locked by b
                  b defers e.mu.Unlock() with e = election  (election_test.go:63)
           9  b  election_test.go:63:8  e.mu.Unlock
                  candidate#b.1.leading: false -> true  (election_test.go:78)
                  candidate#b.1.term: 0 -> 1  (election_test.go:79)
                  election.mu: locked by b -> unlocked
                  b returns
        final state:
              candidate#a.1 {id: "a", election: election, leading: true, term: 1}
              candidate#b.1 {id: "b", election: election, leading: true, term: 1}
              candidate#c.1 {id: "c", election: election}
              election {term: 1, leader: "b"}
--- PASS: TestSplitBrainWithoutRecheck (0.01s)
```

Here's what happened in those 9 steps:

1. `a` locks `e.mu`, reads term 0 with no leader, and unlocks (`election.go`, steps 2 and 3).
2. `b` locks `e.mu`, reads that same term 0 with no leader, and unlocks (`election.go`, steps 4 and 5).
3. `a` locks `e.mu`, claims term 1 without rechecking, unlocks, and sets `a.leading = true` (`election_test.go`, steps 6 and 7).
4. `b` locks `e.mu`, overwrites the leader for term 1, unlocks, and sets `b.leading = true` (`election_test.go`, steps 8 and 9).

Both `a` and `b` end up with `leading = true` and `term = 1`, breaking `NoSplitBrain`. The checker found that exact schedule in 0.01 seconds, with no sleeps, no barrier channels, and no lucky timing.

## What problems it solves

Anytime two goroutines, workers, or requests share a lock, a lease, or a database row, each step can look fine on its own while the interleaving between steps breaks a rule you depend on. Here are four kinds of bugs we use `go2tla` for:

- **Check-then-act gaps around locks.** You check a flag or map entry, drop a lock (or check before taking it), and then update shared state assuming nothing changed in between. In [`TestQueuedWorker`](../internal/engine/verify_test.go), moving a single `if deferred && r.superseded` guard outside the lock lets a background worker enqueue a pull request after an immediate merge has already been accepted.
- **Goroutines, channels, and lock order.** Two transfers locking rows in opposite orders deadlock ([`examples/transactions`](../examples/transactions/README.md)). A buffered channel that's off by one lets three holders into a two-slot semaphore ([`examples/semaphore`](../examples/semaphore/README.md)). An optimistic compare-and-swap loop loses an update when it writes blindly ([`examples/stm`](../examples/stm/README.md)).
- **Leases and ownership fencing.** A caller checks that a lease is still valid, stalls while another caller revokes it or takes over, and then goes on using the stale lease. In [`examples/leasetunnel`](../examples/leasetunnel/README.md), a client opens a tunnel while an administrator revokes its lease; the control saves a pointer to the lease, unlocks, and locks again before counting the connection, so the lease can be revoked in between. In [`examples/leasestore`](../examples/leasestore/README.md), candidates share no memory and elect a leader through a `Store` interface with `CompareAndSet`, and a store that writes without comparing splits the brain.
- **Database-backed state machines.** One request reads a row, another updates it, and the first writes back from what it read earlier, quietly overwriting the change. In [`examples/transactions`](../examples/transactions/README.md), two concurrent transfers run between the same two accounts; reading the balances before taking the row locks, like a plain `SELECT` before an `UPDATE`, loses an update. In a `Scenario`, test code stands in for the database, and your real database tests stay.

## Why regular tests miss these bugs

You probably already run unit tests, integration tests, and `go test -race`. They're great at what they do, and they still miss logic races for three reasons.

**A test only runs one schedule.** When you start two goroutines in a test, Go's scheduler picks one order. Usually goroutine A finishes before goroutine B even hits the critical line, so the test stays green on your laptop and in CI for months. The bug hides in the schedule where goroutine A pauses right between two calls. Adding `time.Sleep` or `-count=100` just rolls the dice more times.

**`go test -race` catches data races, not logic races.** Go's race detector looks for unsynchronized memory access. In `campaignWithoutRecheck` above, every read and write to `e.term` and `e.leader` happens under `e.mu.Lock()`. There's no data race, so `go test -race` passes without a peep while two nodes both think they lead term 1. Same thing for a client counted on a lease that was revoked after it looked the lease up (each access holds the lock), or a `SELECT` followed by an `UPDATE` outside a transaction.

**Forced-order tests only check bugs you already thought of.** You can wire channels and barriers into a test to pause goroutine A at line 42 while goroutine B runs. That's a solid regression test once you already know a bug exists. It won't find the interleaving you didn't imagine, and it can quietly stop triggering after a refactor shifts where the work happens.

## Why not write a separate spec or simulator?

Teams sometimes model a protocol in a standalone spec language, or write a custom state-machine simulator in tests. Both run into the same trap: **the model drifts from the code.**

Six months later, someone refactors a handler, extracts a helper, or moves a guard above a lock to tidy up a function. The separate spec never sees that change. CI stays green while production ships a race.

`go2tla` avoids drift by reading your real Go source files every time you run `go test`. Under the hood, it turns your Go code into a TLA+ model (a precise description of every state a system can reach, which a model checker explores exhaustively), runs [Everystate](https://github.com/mattzcarey/everystate) in a subprocess, and maps any counterexample back to your actor names and Go file and line numbers.

You don't write or maintain that model by hand. Move a guard outside a lock in your Go file, and the very next `go test` checks the moved guard and fails.

## What a passing check does and doesn't prove

A green test can give you false confidence if you assume it proved more than you asked it to check. Passing means your rule holds across every explored interleaving of the callers you named, starting from your setup, under the model's assumptions. That's strong evidence, not a complete proof.

Keep six boundaries in mind:

- **You're checking a bounded scenario.** If your test runs two workers on one lease, it doesn't say what happens with three workers, two leases, or a third handler you left out.
- **A `Scenario` assumes no data races.** To keep the state space small, `Scenario` switches callers only at synchronization points like locks, atomics, and channels. Under Go's memory model, that's sound only when your code has no data races. Keep running `go test -race` on real concurrent runs.
- **Fakes only check what you wrote in them.** When test code stands in for PostgreSQL, you're checking your Go code against that fake's rules. Keep your real database and integration tests to check SQL queries, advisory locks, and wire behavior.
- **Outside calls have explicit limits.** For a library call it doesn't know, the checker reads the library's source to see what the call may write and refuses, with the file and line, a call that may write memory your code reads; see [When a scenario refuses a function](refusals.md). Where it goes on, the result is one of a few samples (a signed integer is `-1`, `0`, or `1`). It can still miss some changes and pass wrongly: a callback the library keeps and runs later, a panic inside a skipped callback, or a method of yours that changes something when a logger or `encoding/json` calls it. Read [What a passing check does not prove](reference.md#what-a-passing-check-does-not-prove) and [Methods the check does not see run](reference.md#methods-the-check-does-not-see-run) before you rely on a green check.
- **Name the states the check must reach.** A check passes even when the callers never get to the interesting state, for example because `Setup` leaves enough for everyone, and the pass says nothing about that state. Put those states in [`Reached`](reference.md#states-a-check-must-reach) so the check fails if no order reaches them.
- **Always pair a check with a control.** A broken setup that skips the code you care about passes just like a real pass. Add an `ExpectViolation` control that drops or moves the guard and requires the check to fail on the right rule.

If a function is too large or too tangled for a `Scenario`, there's a lower-level [`Model`](reference.md#type-model) API that binds selected calls to a small hand-written TLA+ contract. See the [reference](reference.md#type-model).

## Where to go next

- **[Write your first check](getting-started.md):** run a check, walk through a counterexample trace, and set up the optional `golangci-lint` plugin.
- **[Add a check to a repository you already have](adopting.md):** run `go2tla scan`, `inspect`, and `init` to find lock-taking functions, generate starter files, and wire checks into pre-commit hooks and CI.
- **[When a scenario refuses a function](refusals.md):** read refusal messages and see how to handle calls the checker won't follow.
- **[API and supported Go syntax](reference.md):** look up every option for `Scenario`, sync types, and what a passing check does not prove.
