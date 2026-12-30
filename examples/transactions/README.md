# Row locking: no lost update, no deadlock

[`bank.go`](bank.go) is row locking in plain Go, as a database does it. A `bank` is a table of rows by id, and each `row` has a balance and a `sync.Mutex`. `transfer` moves an amount from one row to another. It locks both rows before it reads them, select-for-update style, and holds the locks to its end with `defer`. Every transfer locks rows in the order of their ids, so two transfers never wait for each other in a circle.

[`bank_test.go`](bank_test.go) checks it with a `modelcheck.Scenario`. Two transfers run at once between the same two accounts in opposite directions, and the checker tries every order of their steps. The rule is a Go function in the test, with no TLA+ file:

- **`NoLostUpdate`** (`noLostUpdate`): once both transfers are done (`modelcheck.Done`), account 1 holds 120 and account 2 holds 80.

It has two controls:

- `TestAReadWithoutTheLockLosesAnUpdate` reads the balances before it takes the locks, as a plain `SELECT` before an `UPDATE` does, and fails on `NoLostUpdate`.
- `TestOppositeLockOrdersDeadlock` locks the row it takes from first, so the two transfers lock the rows in opposite orders. It expects a deadlock: `ExpectViolation(t, "", "")`, where the empty rule name asks for one.

## Run it

```sh
mise install
go test -count=1 -v ./examples/transactions
```

## What it does not cover

- **Isolation levels and rollback.** A transfer always commits. There are no aborts, retries or read-only transactions.
- **Data races.** The checker switches transfers only at a call on a mutex and assumes the code has no data race.
