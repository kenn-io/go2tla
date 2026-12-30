# Lease revocation and new tunnels

A client opens a tunnel while an administrator revokes its lease. In [lease.go](lease.go), the gateway holds one mutex from the lookup through the increment. Revocation clears the current lease under that same mutex.

[The test](lease_test.go) starts with one lease and one caller of each method. [OnlyCurrentLease](Admission.tla) compares consecutive states. A lease can gain a connection only if it was current at the start of the step. Existing connections can survive revocation.

The control saves a pointer, unlocks and locks again before counting. Each access is synchronized, but the administrator can revoke the lease while the client still has the old pointer.

## Run it

```sh
mise install
go test -count=1 -v ./examples/leasetunnel
```

The test passes when the original check succeeds and each control produces its expected failure. Excerpt from a run with Everystate 0.4.6:

```text
=== RUN   TestLease
    lease_test.go:31: modelcheck: action-property OnlyCurrentLease violated after 6 steps
--- PASS: TestLease (0.17s)
```
