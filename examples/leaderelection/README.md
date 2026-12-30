# Leader election: no split brain

[`election.go`](election.go) is a small leader election in plain Go. Candidates share one `election` record guarded by a `sync.Mutex`. Two helpers hold the lock with `e.mu.Lock(); defer e.mu.Unlock()`: `read` returns the term and the leader, and `claim` takes the next term only when the term has not moved since the candidate read it. Each candidate reads, lets go of the lock, and decides. If nobody leads, it claims the next term. Then it records that it believes it leads that term.

[`election_test.go`](election_test.go) checks the code with a `modelcheck.Scenario`. Three candidates, `a`, `b` and `c`, campaign at once, and the checker tries every order of their steps. The rules are Go functions in the test, read and never run, with no TLA+ file:

- **`NoSplitBrain`** (`noSplitBrain`): two candidates never both believe they lead the same term. It ranges over every candidate the program made, with `modelcheck.All[*candidate]()`, though no candidate is reachable from the election.
- **`SomeoneLeads`** (`someoneLeads`): once all three have campaigned (`modelcheck.Done`), one of them leads. Without it, an election nobody wins would pass too.

Each rule has a control, a broken variant of `campaign` that must fail on that rule:

- `campaignWithoutRecheck` claims the term without the second look at it, and fails `NoSplitBrain`.
- `campaignWrongTerm` compares the record with the term it wants, not the one it read, so it never wins, and fails `SomeoneLeads`.

## Run it

```sh
mise install
go test -count=1 -v ./examples/leaderelection
```

Without `everystate` on `PATH` the tests skip. With `CI` set they fail instead.

The control without the re-check fails like this. The test logs each step without the variables it changed:

```text
=== RUN   TestSplitBrainWithoutRecheck
    election_test.go:96: invariant NoSplitBrain violated after 10 steps
           0  Initial state
           1  a  election_test.go:90:9  starts
           2  a  election.go:31:2  e.mu.Lock
           3  a  election.go:32:8  e.mu.Unlock
           4  b  election_test.go:91:9  starts
           5  b  election.go:31:2  e.mu.Lock
           6  b  election.go:32:8  e.mu.Unlock
           7  a  election_test.go:64:2  e.mu.Lock
           8  a  election_test.go:65:8  e.mu.Unlock
           9  b  election_test.go:64:2  e.mu.Lock
          10  b  election_test.go:65:8  e.mu.Unlock
        final goHeap: ("candidate@election.go:26#a.1" :> [election |-> "election@election_test.go:11#1", leading |-> TRUE, term |-> 1, id |-> "a"] @@ "candidate@election.go:26#b.1" :> [election |-> "election@election_test.go:11#1", leading |-> TRUE, term |-> 1, id |-> "b"] @@ "election@election_test.go:11#1" :> [term |-> 1, mu |-> "", leader |-> "b"])
--- PASS: TestSplitBrainWithoutRecheck (0.10s)
```

A deferred unlock is shown at its `defer` statement. `a` and `b` both read term 0 with no leader (steps 2 to 6). `a` claims term 1 (step 7), and `b` claims term 1 over it (step 9). Both end believing they lead term 1. With the re-check in `campaign`, `b` sees that the term moved to 1 and gives up.

## What it does not cover

- **Data races.** The checker switches candidates only at a call on the mutex and assumes the code has no data race. These tests read `campaign` as source and never run it, so `go test -race` on them checks nothing. A race needs a test that runs the candidates in goroutines under `-race`, and this example has none.
- **Time and the network.** There are no timeouts, leases that expire, crashes, lost messages or partitions. The shared record and its mutex stand in for a store with an atomic compare-and-set.
- **More than one round.** Each of three candidates campaigns once, so terms never go past 1, and a leader never steps down.

## What the tool refused

The code is written the way the tool reads it today. One natural form was refused:

- A test helper that takes the method to run as a parameter, such as `func three(campaign func(*candidate))` called as `campaign(newCandidate("a", e))`, is refused with `campaign is a call through a value that holds a function, and the check cannot tell which function it runs`. Each test spells out its three callers instead.
