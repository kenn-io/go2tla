# Optimistic concurrency: no lost update

[`stm.go`](stm.go) is optimistic concurrency in plain Go. A transaction loads the value, computes, and commits with `CompareAndSwap`, which works only if the value is still the one it loaded. Otherwise it runs again. The value is an `atomic.Int64`.

[`stm_test.go`](stm_test.go) checks it with a `modelcheck.Scenario`. Two transactions add 1 and 2 to one cell, and the checker tries every order of their steps, retries included. Each atomic operation is one step. The rule is a Go function in the test, with no TLA+ file:

- **`NoLostUpdate`** (`noLostUpdate`): once both transactions have committed (`modelcheck.Done`), the cell holds 3. The rule reads the atomic with `c.value.Load()`.

Its control, `TestAStoreWithoutTheCompareLosesAnUpdate`, loads and then stores what it computed, and fails on `NoLostUpdate`: one transaction overwrites the other's addition.

## Run it

```sh
mise install
go test -count=1 -v ./examples/stm
```

## What it does not cover

- **More than one value.** A transaction reads and commits one value. A transaction over several would need to lock or validate them all.

## What the tool refused

The code is written the way the tool reads it today. Two natural forms were refused:

- A generic cell, `type tvar[T any] struct`, is refused with `result : a scenario check does not read generic types`.
- A transaction passed as a function, `c.atomically(func(v int) int { return v + 1 })` with `tx(value)` inside, is refused with `tx is a call through a value that holds a function, and the check cannot tell which function it runs`.
