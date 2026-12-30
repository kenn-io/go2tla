# Leader election through a store: no split brain

[`election.go`](election.go) is a leader election in plain Go where the candidates share no memory. Each one talks to a `Store` interface, as it would to etcd or a database row. A candidate reads the leader of its group under the key `fmt.Sprintf("%s/leader", group)`, and when nobody leads it claims the place with `CompareAndSet(key, "", id)`. That only succeeds while the place is still empty. Otherwise the store returns an error, and the candidate keeps its text.

[`election_test.go`](election_test.go) checks it with a `modelcheck.Scenario`. The test gives the candidates a `memStore`: a map behind a `sync.Mutex`, as a fake of a real store would be. It turns a candidate away with `errors.New(key + " is taken")`. Three candidates campaign through it at once, and the checker tries every order of their steps. Each call through the `Store` interface runs `memStore`'s method, because that is what the interface holds. The rules are Go functions in the test, with no TLA+ file:

- **`NoSplitBrain`** (`noSplitBrain`): two candidates never both lead.
- **`SomeoneLeads`** (`someoneLeads`): once all three have campaigned (`modelcheck.Done`), one of them leads.
- **`LoserKnowsWhy`** (`loserKnowsWhy`): a leader keeps no reason, and a candidate the store turned away keeps `jobs/leader is taken`.

Three controls each fail on one rule:

- `TestABlindStoreSplitsTheBrain` gives the candidates a `blindStore` whose `CompareAndSet` sets the value without comparing. It fails on `NoSplitBrain`: two candidates that both saw nobody leading both lead.
- `TestAStuckStoreElectsNobody` gives them a `stuckStore` that takes no write. It fails on `SomeoneLeads`: every candidate campaigns and none leads.
- `TestACurtStoreHidesTheReason` gives them a `curtStore` that turns a candidate away with `errors.New("taken")`. It fails on `LoserKnowsWhy`.

## Run it

```sh
mise install
go test -count=1 -v ./examples/leasestore
```

## What it does not cover

- **Leases that expire.** The leader holds the place for good. A lease needs a clock that moves. A [stub](../../docs/reference.md#stubs) for `time.Now` is read, but it keeps no state, so it gives the same time on every call.
- **A store that is down.** The store turns a candidate away only when another one leads.

## What the tool refused

The code is written the way the tool reads it today. A natural form was refused:

- A rule that reads the candidate's `error` is refused with `a rule compares booleans, integers, strings and pointers to structs, and x.err is of type error`. The candidate keeps the error's text in a string.
