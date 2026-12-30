# Generated TLA+ against hand-written TLA+

Is the TLA+ that go2tla generates from Go the same as the spec a person would write by hand? This experiment answers that with the checker. Each workload has an example's Go code, the model the tool generates for it, and a small spec of the same code written by hand.

**Answer: yes, on the projection, for both examples.** The generated model refines the hand spec. Both reach the same set of projected states. The generated model has one state more than the hand spec: the state `Setup` ends in, before the step in which every caller runs to its first mutex call. That step changes nothing the hand spec sees. The generated model is still slower per state, about 6 times at five candidates.

## Workloads

- **leaderelection** is [`examples/leaderelection`](../../examples/leaderelection) with its test `TestNoSplitBrain`: three candidates, a mutex, and the rules `NoSplitBrain` and `SomeoneLeads`. Hand spec: [`LeaderHand.tla`](leaderelection/LeaderHand.tla). Mapping: [`LeaderRefines.tla`](leaderelection/LeaderRefines.tla).
- **transactions** is [`examples/transactions`](../../examples/transactions) with `TestTransfersLoseNoUpdate`. It is the row-locking example: a map of rows, a lock on each row, and the rule `NoLostUpdate`, whose control reads without the lock. Hand spec: [`BankHand.tla`](transactions/BankHand.tla). Mapping: [`BankRefines.tla`](transactions/BankRefines.tla).
- **leaderelection-5** is the same election with five candidates. `run.sh` builds it from a copy of the package with one more test, so its times are not mostly the checker's startup.

The hand specs take one step per mutex call, and the plain code after a call runs in that step. That is PlusCal with a label at each `Lock` and `Unlock`. The generated model has the same steps, so the comparison is about what the steps do, not about where they are cut. A hand spec that takes a separate step to move the money while it holds both locks would reach states the generated model does not. Those states would differ only in when another caller could see the balances, and no caller can, since the code holds both locks.

## What `run.sh` checks

1. It runs the example's test with [`capture-everystate.sh`](capture-everystate.sh) as `EVERYSTATE_BIN`. The stand-in copies the modules and the config that `Verify` wrote, then runs the real checker. So the generated model is the one `Verify` checks. No generator code changes.
2. **Refinement, generated ⇒ hand.** The mapping module extends the generated `GoFlow` and defines `Hand == INSTANCE LeaderHand WITH term <- …, pc <- …` from the generated heap, program counters and locals. everystate checks `PROPERTY Hand!Spec` on the generated `GoInit`/`GoNext`. The hand spec has no fairness, so `Hand!Spec` is `Init /\ [][Next]_vars` and nothing more. everystate checks the `Init` part on the initial states (an error would be `implied-init`) and `[][Next]_vars` as an action property on every step (`action-property`). Both kinds of failure were seen: a wrong `Init` fails `implied-init`, and the controls below fail `action-property`.
3. **Control.** The same check against a broken hand spec must fail. For leaderelection the claim skips the re-check of the term. For transactions the transfer never credits the receiving row. Both fail with `action-property Hand!Spec`, so the refinement check reads the code it should.
4. **Same reachable states.** Each spec prints its projection in every distinct state with `PrintT` in an invariant. `run.sh` sorts both lists, compares them, and lists every state that is in one but not the other. The projection for leaderelection is the election's `term` and `leader`, the lock holder, and for each candidate whether it is done, `leading` and `term`. For transactions it is both balances, both rows' lock holders, and whether each transfer is done.
5. **One generated state for each hand state.** Every generated state is mapped onto all of the hand spec's variables. `run.sh` checks that no two generated states map onto one hand state, except the state `Setup` ends in, which maps onto the hand spec's initial state as the state after `GoStarts` does, and that there is exactly one such state.
6. **Time.** The median of 11 runs of `everystate -json -config <cfg> <spec>`, the command `Verify` runs. The generated model is timed with the config `Verify` wrote, including the rules, `GoFollows`, `GoSetUp` and the `MaxStates` limit. "Startup" is a run with `-simulate num=1 -depth 1`: parsing, the initial states and one step.

`PrintT` is printed as text, and everystate prints a set or a function in the order it built it, which differed between the two specs. So `Proj` takes the actors as a sequence and prints a tuple.

## Results

everystate 0.4.6 on Linux amd64, from `RUNS=21 experiments/equivalence/run.sh`. The times are from one run on a shared machine, and the same median moves between runs. The state counts do not move.

| workload | refines hand? | control fails? | projected states (gen / hand) | only in one | generated states | hand states | hand states with two generated |
|---|---|---|---:|---:|---:|---:|---:|
| leaderelection | ok | `action-property` | 31 / 31 | 0 | 96 | 95 | 0, and Setup's end |
| transactions | ok | `action-property` | 16 / 16 | 0 | 17 | 16 | 0, and Setup's end |
| leaderelection-5 | ok | `action-property` | 251 / 251 | 0 | 1,678 | 1,677 | 0, and Setup's end |

| workload | spec | distinct states | depth | wall time (ms) | startup (ms) | states/s after startup |
|---|---|---:|---:|---:|---:|---:|
| leaderelection | generated | 96 | 11 | 10.5 | 8.6 | 50,526 |
| leaderelection | hand | 95 | 10 | 5.9 | 5.8 | within startup |
| transactions | generated | 17 | 10 | 8.1 | 8.2 | within startup |
| transactions | hand | 16 | 9 | 5.7 | 5.9 | within startup |
| leaderelection-5 | generated | 1,678 | 15 | 48.0 | 10.4 | 44,628 |
| leaderelection-5 | hand | 1,677 | 14 | 12.3 | 5.9 | 262,031 |

Before the generator ran every caller's start in one step, the generated model had 177, 27 and 4,893 states, and the five-candidate election took 335 ms.

## The differences, and what they are

**No projected state differs.** Every state one spec reaches on the shared variables, the other reaches too, in all three workloads.

**The generated model has one state more: 96 against 95, 17 against 16, 1,678 against 1,677.** It is the state `Setup` ends in. The step after it, `GoStarts`, runs each caller's Go code up to its first mutex call: `newCandidate` allocates the candidate, and `transfer` binds its arguments and orders the row ids. No other caller can see what that step does, and the refinement maps it to a stutter. `run.sh` checks that this is the only extra state.

**The generated model is slower per state.** At five candidates it explores about 45,000 states/s after startup, against about 262,000 for the hand spec: about 6 times slower per state, so the check takes about 4 times as long (48 ms against 12.3 ms). Part of that is the rules: the generated model tests `NoSplitBrain` and `SomeoneLeads` as `Verify` writes them, over `GoObjects`, in every state. The rest is the encoding: a generated action carries every local of every frame in `goLocals`, and keeps objects in `goHeap` under string keys. At three candidates and two transfers both specs take less than 11 ms, and most of that is startup.

## Limits

- Refinement is checked one way, generated ⇒ hand. The other way is covered only on the projection, by the equal state sets.
- The mappings read generated program counters and local names such as `"5.result"` and `"3.term"`. `run.sh` finds each program counter by the Go position and call in the comment `GoFlow` writes above the step, and fails if it cannot find exactly one. A change to how locals are named makes the refinement check stop with `status: error` and `Attempted to apply function`, and the mapping then needs the new names.
- Each workload is one test's model. Neither example has loops, channels, or more than one round.

## Run it

```sh
mise install
experiments/equivalence/run.sh            # results in a new temp directory
experiments/equivalence/run.sh /tmp/eq    # or in /tmp/eq
RUNS=21 experiments/equivalence/run.sh    # more timed runs per median
```

It prints the results as Markdown and stops with an error when a check does not hold. Each workload's directory keeps the generated modules (`gen/`), the projected states (`generated.proj`, `hand.proj`, `only-*.proj`) and the control (`control/`).
