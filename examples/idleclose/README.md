# Closing an idle resource while it opens

An idle timer fires while a resource is opening and another request arrives. In [slot.go](slot.go), a request that claims the slot first prevents retirement. If the timer wins, it marks the slot as closing, waits for the open to finish, removes the resource and signals the waiting request.

[The scenario](slot_test.go) checks one open, one timer and one request. It stops before the request retries with a replacement.

- **OpenIsRegistered** keeps an open resource in the slot. Without the wait for the open, the timer can remove the slot before the open completes.
- **ClosingIsIdle** keeps new users off a closing resource. The second control counts a request even after retirement starts.
- **Deadlock** catches a request left waiting when the last control omits the retirement signal.

## Run it

```sh
mise install
go test -count=1 -v ./examples/idleclose
```

The test passes when the original check succeeds and each control produces its expected failure. Excerpt from a run with Everystate 0.4.6:

```text
=== RUN   TestRetirement
    slot_test.go:27: modelcheck: invariant OpenIsRegistered violated after 6 steps
    slot_test.go:30: modelcheck: invariant ClosingIsIdle violated after 4 steps
    slot_test.go:33: modelcheck: deadlock after 12 steps: a caller waits for a step that can never happen
              Request waits at slot.go:46:3  <-s.retired goes on
--- PASS: TestRetirement (0.19s)
```
