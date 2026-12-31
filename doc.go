// Package go2tla reads concurrent Go functions and tries every order their
// steps can run in, from an ordinary go test. Use it when concurrent callers
// share a mutex, channel, or atomic and a rare interleaving can break a rule
// you depend on. Unlike go test -race, which reports data races only on the
// schedules a test run happens to take, go2tla checks every explored
// interleaving and catches logic races even when every access holds a lock.
//
// # Write a check
//
// Start with a [Scenario] in a test file inside the package under test (not an
// external _test package). Give it a Setup function that builds the shared
// state, an Actors map of concurrent callers, and a Rules map of Go functions
// that must hold in every reachable state:
//
//	type account struct {
//		mu      sync.Mutex
//		balance int
//	}
//
//	func (a *account) withdraw(n int) {
//		a.mu.Lock()
//		defer a.mu.Unlock()
//		if a.balance >= n {
//			a.balance -= n
//		}
//	}
//
//	func TestWithdraw(t *testing.T) {
//		go2tla.Scenario[*account]{
//			Setup: func() *account { return &account{balance: 100} },
//			Actors: map[string]func(*account){
//				"ann": func(a *account) { a.withdraw(80) },
//				"bob": func(a *account) { a.withdraw(80) },
//			},
//			Rules: map[string]func(*account) bool{
//				"NeverOverdrawn": func(a *account) bool { return a.balance >= 0 },
//			},
//		}.Verify(t, "")
//	}
//
// When your rules are in Go, pass "" as the contract. The check reads your
// functions' source and never runs them, so a function literal cannot read a
// variable from the enclosing test. Inside a Go rule, [All] inspects every
// object of a struct type created so far, and [Done] reports whether a named
// caller has returned.
//
// # Prove the check works
//
// A check that has never failed proves little: a wrong setup can pass without
// exercising the race you care about. Pair every check with a control that
// breaks the guard and calls [Scenario.ExpectViolation] to require a failure
// on the named rule. To show that a lock matters, let go of it between the
// read and the write; removing the lock altogether makes the read and the
// write one step, so no rule breaks and ExpectViolation fails the control test
// although the code is wrong:
//
//	func (a *account) withdrawInTwoSteps(n int) {
//		a.mu.Lock()
//		enough := a.balance >= n
//		a.mu.Unlock()
//		if enough {
//			a.mu.Lock()
//			a.balance -= n
//			a.mu.Unlock()
//		}
//	}
//
//	// In a control test, call ExpectViolation(t, "", "NeverOverdrawn") with
//	// withdrawInTwoSteps in Actors.
//
// # Read the result
//
// [Scenario.Check] returns nil when every explored order satisfies every rule.
// Otherwise it returns one of three errors:
//
//   - [*Violation]: a counterexample whose Steps list the actor, Go file and
//     line, and step that broke the rule. Status can also be "deadlock" (a
//     caller is stuck waiting) or "panic" (the code triggered a panic or
//     runtime fatal error).
//   - [*Unfinished]: the search stopped with states left to explore, so
//     nothing was proven. Searches stop after [DefaultMaxStates] (100,000)
//     distinct states unless [MaxStates] changes the limit.
//   - A refusal error naming the file and line of code the check does not
//     read. To replace an outside call the check refuses, add an entry to
//     [Scenario.Stubs].
//
// # What a pass assumes
//
//   - No data races. Callers switch only at synchronization points (calls on
//     sync types, atomic operations, or channel operations). Keep running
//     go test -race on real concurrent runs.
//   - A fixed scenario. A pass covers only the callers and start state you
//     named, and a bounded search.
//   - Sampled library results. For outside calls the check does not read from
//     source, some results are sampled (for example, a signed integer is -1,
//     0, or 1).
//
// # Run the checker
//
// Checks run the Everystate checker (release [Version]), chosen in this order:
// EVERYSTATE_BIN if set, an everystate on PATH matching that exact release, or
// go2tla's own copy. On first use without a matching local binary, go2tla
// downloads that copy (about 2 MB) into your cache directory and verifies its
// checksum; later runs need no network. Prebuilt releases cover Linux and
// macOS on amd64 and arm64, and Windows on amd64. When no checker is found and
// none can be fetched, Verify and ExpectViolation skip the test on a developer
// machine and fail it when CI or GO2TLA_REQUIRE_EVERYSTATE is set (see
// [ErrNoChecker]).
//
// # Models and contracts
//
// A [Scenario] can also take a hand-written TLA+ contract (with a sibling .cfg
// file) instead of Rules. If a function is outside what [Scenario] reads, use
// [Model] with a TLA+ contract, along with [Check], [Verify],
// [ExpectViolation], [Generate], [GenerateSync], [ErrorGuard], and [Conform]
// (which checks a model against real runs). Use [SourceScenario] to name
// scenario functions in files the test binary does not build. The inspection
// API ([Inspect], [InspectFile], [InspectModel], [LoadTypes], [Selector], and
// [SyncHazards]) exists for tooling such as cmd/go2tla.
//
// # Further reading
//
//   - [Introduction] for a walkthrough of logic races and a complete example.
//   - [Reference] for every option, supported Go construct, and limit.
//   - [Refusals] for reading refusal messages and writing stubs.
//   - Coding agent skills: [go2tla-write-check] teaches an agent to write a
//     check and prove that it can fail, and [go2tla-check-result] teaches it
//     what to do with a violation, a refusal, or a search that stopped early.
//     For the version your module pins, both are also under skills/ in the
//     downloaded module directory that go list -m -f '{{.Dir}}'
//     go.kenn.io/go2tla prints.
//
// [Introduction]: https://github.com/kenn-io/go2tla/blob/main/docs/introduction.md
// [Reference]: https://github.com/kenn-io/go2tla/blob/main/docs/reference.md
// [Refusals]: https://github.com/kenn-io/go2tla/blob/main/docs/refusals.md
// [go2tla-write-check]: https://github.com/kenn-io/go2tla/blob/main/skills/go2tla-write-check/SKILL.md
// [go2tla-check-result]: https://github.com/kenn-io/go2tla/blob/main/skills/go2tla-check-result/SKILL.md
package go2tla
