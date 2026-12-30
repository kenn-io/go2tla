# Semaphore: never more holders than places

[`semaphore.go`](semaphore.go) is a counting semaphore in plain Go: a buffered channel, `make(chan struct{}, size)`, with one place for each holder. `acquire` sends into it, and waits while it is full. `release` receives from it, which frees a place. A `worker` takes the semaphore, records its work in a shared count under a lock while it holds it, and gives it back.

[`semaphore_test.go`](semaphore_test.go) checks it with a `modelcheck.Scenario`. Three workers share a semaphore of two places, so the third waits for a place, and the checker tries every order of their steps. A worker left waiting for good would be a deadlock, which fails the check. The rule is a Go function in the test, with no TLA+ file:

- **`AtMostTwo`** (`atMostTwo`): no three workers hold the semaphore at once. It ranges over every worker the program made, with `modelcheck.All[*worker]()`.

Its control, `TestOffByOneLetsAThirdIn`, gives the semaphore a channel of three places, and fails on `AtMostTwo`: a third worker gets in.

## Run it

```sh
mise install
go test -count=1 -v ./examples/semaphore
```

## What it does not cover

- **Fairness.** When a place frees, any waiting worker may take it.
- **Data races.** The checker switches workers only at a channel operation or a call on a mutex, and assumes the code has no data race.

## What the tool refused

The code is written the way the tool reads it today. One natural form was refused:

- The work itself has to reach a channel operation or a call on a mutex, here the shared count's lock. The checker switches workers only there, so work with neither would run inside one step, and no other worker could see a worker holding the semaphore.
