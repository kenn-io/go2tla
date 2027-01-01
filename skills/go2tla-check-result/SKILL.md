---
name: go2tla-check-result
description: Act on the output of a go2tla model check. Use when a `TestGo2tla...` test or a test that calls `go2tla.Verify` or `ExpectViolation` fails, skips or stops, or when output says "violated after N steps", "deadlock after", "no order of the callers reaches", "the scenario cannot be read", "Nothing was proven" or "go2tla has no Everystate checker to run".
---

# Act on a go2tla result

Only a finished search says anything about the code. Sort the output first:

| Output | What it is | Go to |
|---|---|---|
| `invariant X violated after N steps` | An order of the callers breaks the rule | [Violation](#violation) |
| `deadlock after N steps` | Every caller left is stuck. The `waits at` lines say where | [Violation](#violation) |
| `the program stopped after N steps` | A panic or a fatal error in Go, such as an unlock of an unlocked mutex | [Violation](#violation) |
| `no order of the callers reaches X` | The rules hold, but the scenario never gets to a state it names in `Reached` | [Unreached](#unreached) |
| `expected X to fail` | A control did not fail as it must | [Control](#control) |
| `the scenario cannot be read` | A refusal. Nothing ran | [Refusal](#refusal) |
| `Nothing was proven` | The search stopped early | [Unfinished](#unfinished) |
| `--- SKIP`, `go2tla has no Everystate checker to run` | No checker. Nothing ran | [Checker](#checker) |

The rule, the control and the code under test are the evidence. Keep all three as strong as you found them, and so the states in `Reached`. If the only way you see to a pass is to loosen a rule, delete a control, drop a state from `Reached`, or stub the function whose order is being checked, stop and tell the user what the check says.

## Violation

Run the one test:

```sh
go test -count=1 -v -run '^TestGo2tlaReserve$' ./shop
```

A numbered line is one step: the caller, the position, and the lock, atomic or channel operation the step **starts** at. The code from there to that caller's next such operation ran in the same step. The indented lines under it say what that code changed and where, as in `shelf.left: 1 -> 0  (shelf.go:19)`. Where it names several lines, each gave a part, and the value is what it was after the last. A slice written as `[]int#1[0:2]` names a part of an array that the step wrote to later: the writes have lines of their own. `(line not known)` says that the code can get to the same state on more than one line, as from two cases of a `select` that do the same: look at each of them. A change with no position was made at the step's own line, unless the end of the final state says that some steps name no line. Read it in this order:

1. The last step. The rule became false there.
2. The step where that caller read what it acted on, as in `Bob's left: 0 -> 1`, or `Bob's full is false` where it read a zero value.
3. The step between them where another caller changed it.

Then open those lines and decide which of these it is:

- **The code allows it.** This is a bug. Fix the code: hold the lock across the read and the write, or check again after taking it. Keep the check as it is. If you were asked only for a check, leave the test failing, report the three steps, and `Verify` a repaired copy in a second test to show that the scenario can pass. `ExpectViolation` is for a weakened copy, never a way to make the real code's failure green.
- **The scenario allows what production cannot do**, such as a start that no constructor makes or a library value that never comes. Correct `Setup` or add a stub, and name the code that rules it out.
- **The rule says something the code never promised.** Tell the user before you change it, with the line that shows what is promised.

## Unreached

The search finished and no rule broke, but it says nothing about the states the message names. Find out what keeps the callers away, in this order:

- **The setup**: the callers do not compete. Give them one item, not five.
- **A sampled result**: a branch that needs `n >= 10` is never taken, because the check made up -1, 0 or 1. Add a stub that returns the value that matters.
- **The code**: the state cannot happen, such as a refusal the code never gives. Then the test expects something the code does not do. Tell the user before you take the state out.

## Control

- `every interleaving satisfies`: the control is no weaker than the real code, or the scenario never gets to the race. Code with no lock is one step, so the control has to give up the lock after the look and take it back for the write. Then look at the setup: the callers must compete for the last item.
- `expected X to fail, got: ... no order of the callers reaches Y`: the rule holds because the control never gets to the state. Treat it as [Unreached](#unreached).
- `expected X to fail, got: ... Y violated`: another rule broke first. Give the control only the rule it is about.

## Refusal

The message gives the position, and its last part says what to do.

- **"add a stub for it"**: use the quoted name as the key in `Stubs`, with a function of the same parameters and results. Keep the writes, errors and results that the rule depends on.
- **"call it from a function of the package with fixed parameters"**: move the one call into a small helper and stub the helper.
- **Something else**: it is outside the Go that go2tla reads. Point the actor at a smaller function that still holds the whole race, or tell the user that this code is not checked.

If a check starts to refuse after a change to the code, it no longer covers that code. Repair it in the same change.

`docs/refusals.md` has an example of each. It is in the directory this prints:

```sh
go list -m -f '{{.Dir}}' go.kenn.io/go2tla
```

## Unfinished

`Nothing was proven` is neither a pass nor a failure, and the message names the place.

- **Stopped after 100,001 states**: a loop makes a new state on every turn, or there are too many callers. Let the actor run one turn of a worker's loop, make the numbers in `Setup` smaller, or drop a caller that does not take part. Raise `go2tla.MaxStates` only for a search that you know ends.
- **1,000 instructions in one step**: a loop with no lock or channel operation in it. Give it less to do in `Setup`, or stub the helper that holds it.
- **A value the check does not know**: stub the call that made it.

## Checker

```sh
go tool go2tla doctor
```

go2tla fetches the checker on the first check, from github.com into the user's cache directory. The message says what stopped it: no network, a directory it cannot write, or a platform without a release. `doctor` tries again and says which checker a check runs. Remove the cause, or set `EVERYSTATE_BIN` to an Everystate the user has, and run the test again. A sandbox without network needs one run outside it first.

`the checksum does not match` is a failure, not a missing checker. Something changed the file on its way. Tell the user, and do not set `EVERYSTATE_BIN` to get past it.

A package that skipped its checks still ends in `ok`, so read `-v` output for `--- SKIP`, or make a missing checker fail:

```sh
GO2TLA_REQUIRE_EVERYSTATE=1 go test -count=1 -run '^TestGo2tla' ./shop
```

If there is still no checker, report the check as not run.
