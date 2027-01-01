# Leader election: no split brain

[`election.go`](election.go) is a small leader election in plain Go. Candidates share one `election` record guarded by a `sync.Mutex`. Two helpers hold the lock with `e.mu.Lock(); defer e.mu.Unlock()`: `read` returns the term and the leader, and `claim` takes the next term only when the term has not moved since the candidate read it. Each candidate reads, lets go of the lock, and decides. If nobody leads, it claims the next term. Then it records that it believes it leads that term.

[`election_test.go`](election_test.go) checks the code with a `go2tla.Scenario`. Three candidates, `a`, `b` and `c`, campaign at once, and the checker tries every order of their steps. The rules are Go functions in the test, read and never run, with no TLA+ file:

- **`NoSplitBrain`** (`noSplitBrain`): two candidates never both believe they lead the same term. It ranges over every candidate the program made, with `go2tla.All[*candidate]()`, though no candidate is reachable from the election.
- **`SomeoneLeads`** (`someoneLeads`): once all three have campaigned (`go2tla.Done`), one of them leads. Without it, an election nobody wins would pass too.

Each rule has a control, a broken variant of `campaign` that must fail on that rule:

- `campaignWithoutRecheck` claims the term without the second look at it, and fails `NoSplitBrain`.
- `campaignWrongTerm` compares the record with the term it wants, not the one it read, so it never wins, and fails `SomeoneLeads`.

## Run it

```sh
go test -count=1 -v ./examples/leaderelection
```

The control without the re-check fails like this:

```text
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

A deferred unlock is shown at its `defer` statement. `a` and `b` both read term 0 with no leader (steps 2 to 5). `a` claims term 1 (step 6), and `b` claims term 1 over it (step 8). Both end believing they lead term 1. With the re-check in `campaign`, `b` sees that the term moved to 1 and gives up.

## What it does not cover

- **Data races.** The checker switches candidates only at a call on the mutex and assumes the code has no data race. These tests read `campaign` as source and never run it, so `go test -race` on them checks nothing. A race needs a test that runs the candidates in goroutines under `-race`, and this example has none.
- **Time and the network.** There are no timeouts, leases that expire, crashes, lost messages or partitions. The shared record and its mutex stand in for a store with an atomic compare-and-set.
- **More than one round.** Each of three candidates campaigns once, so terms never go past 1, and a leader never steps down.

## What the tool refused

The code is written the way the tool reads it today. One natural form was refused:

- A test helper that takes the method to run as a parameter, such as `func three(campaign func(*candidate))` called as `campaign(newCandidate("a", e))`, is refused with `campaign is a call through a value that holds a function, and the check cannot tell which function it runs`. Each test spells out its three callers instead.
