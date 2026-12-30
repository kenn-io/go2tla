# Sharing a JSON Web Key Set refresh

Two requests miss a signing key for the same issuer during one cooldown. In [refresh.go](refresh.go), the first caller reserves the refresh under a mutex, releases the mutex and fetches the keys. The other caller waits on a channel. If the fetch has already finished, the channel is closed and the caller proceeds immediately.

[The test](refresh_test.go) binds the fetch to a counter in [the contract](Refresh.tla). It models one cooldown window and makes no network requests. Key parsing, fetch errors and the start of the next window are outside the check.

- **SingleRefresh** permits at most one fetch. The first control ignores the reservation, so both callers fetch.
- **UnlockedRequest** checks that the caller making the request does not hold the mutex. The second control moves the modeled fetch to the reservation, before the unlock.

## Run it

```sh
mise install
go test -count=1 -v ./examples/jwks
```

The test passes when the original check succeeds and each control produces its expected failure. Excerpt from a run with Everystate 0.4.6:

```text
=== RUN   TestRefresh
    refresh_test.go:24: modelcheck: invariant SingleRefresh violated after 8 steps
    refresh_test.go:29: modelcheck: invariant UnlockedRequest violated after 4 steps
--- PASS: TestRefresh (0.27s)
```
