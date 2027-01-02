# Agent Instructions

`go.kenn.io/go2tla` turns a Go function's control flow into TLA+ and checks it with the [Everystate](https://github.com/mattzcarey/everystate) CLI from an ordinary `go test`. A check is a Go test, a TLA+ contract and a config that sit beside the code they read.

**If you came to use go2tla in another repository**, read these instead of this file: [`skills/go2tla-write-check/SKILL.md`](skills/go2tla-write-check/SKILL.md) to write a check and prove that it can fail, and [`skills/go2tla-check-result/SKILL.md`](skills/go2tla-check-result/SKILL.md) to act on a violation, a refusal or a search that stopped. The rest of this file is for changing go2tla itself.

## Releases

Never make a release on your own. A release, which includes a version tag, requires explicit instructions from a user.

## Tools and tests

- `mise install` puts the pinned Go and `everystate` on `PATH`. `go run ./cmd/go2tla doctor` says which checker a check runs. Without the pinned release on `PATH`, go2tla fetches its own copy into your cache directory, as it does for a user.
- Use the inherited `PATH` for Go and Everystate, including in scratch copies. If a tool is missing, tell the user which command needs it. Do not locate another executable, change `PATH`, or override `EVERYSTATE_BIN` to run the check.
- [`.github/workflows/ci.yml`](.github/workflows/ci.yml) defines the checks a pull request must pass. Run the same commands before you push.
- A test that needs the checker skips when there is none and it cannot be fetched. With `CI` set it fails instead. To confirm that your change ran the checker, run `CI=true go test -count=1 -v ./...` and read the output for `--- SKIP`.
- `examples/forge` and `examples/t3code` skip unless `FORGE_DIR` names a Forge checkout that has the commits the tests in `examples/t3code` name. The `Fetch the Forge source the examples read` step in `ci.yml` makes one. CI fails when any test skips.
- After you add or change a `uses:` line in a workflow, run `make actions-lock` and commit `.github/workflows/actions.lock`.
- In a new clone, run `roborev init` once. It installs the Git hook that reviews each commit.

## Where things live

- The root package declares the public API and its documentation, and nothing else. `internal/engine` does the work: it is the generator, the search and the test helpers. Keep new files out of the root.
- A public type is declared twice, in the root with its comments and in `internal/engine`, because an alias shows no fields on pkg.go.dev. Go converts most of them as a whole, so a field one side lacks does not compile. `Model.inner`, `unfinished` and `declared` convert the others by hand, and `TestEveryFieldCrossesTheBorder` fails for a field they leave out. A new error type that a user may match goes in `declared`.
- `internal/process` defines the Go constructs a model supports. The generator and the `golangci-lint` plugin in `lint/` share it.
- `scenario.go` in `internal/engine` is the check written in Go, `go2tla.Scenario`. `internal/extract` turns the functions it names into the modules the checker runs. It refuses, with the position, whatever it does not read.
- `internal/reach` is `Scenario.Reached`: the lines it adds to the generated module and config, and the reader of the checker's answer. An answer that is missing or has another form is an error, since it would look like a state that was met. The checker also answers after a violation and after a search that stopped, so the answer is read only after a pass. Its registers start at 1,000,001; another use of `TLCSet` in the model takes other numbers.
- `internal/steptext` writes the steps of a scenario's counterexample in the words of its Go code, from what `internal/extract/trace.go` says each part of a state stands for. A new kind of value in the model needs its words there. Until it has them, the checker's text shows. `internal/extract/replay.go` has the checker take each step of the trace again, one instruction at a time, on every way through it, so a line of the text names the instruction that made the change. Where two ways end in one state and disagree, the line is not known. Never work out from the code which one it may have been: that named wrong lines. `internal/scenarios/pathmix/` holds the lines and their values to real Go: twins of two generated callers note what each line changed, over every order and `select` case that Go may take, and a line may be `not known` only where two of those runs disagree. `make pathmix` writes the programs again after a change to `gen`, and `-seed` and `-n` write others to try. `TestAStepHidesNoChange` undoes one change at a time in generated states, and the text has to differ each time. The text may leave out a value of the model's own that a variable or an object gets as well, and then counts it.
- `internal/effects` reads library source for what a call may write, keep or run. `readers.go` lists the functions it cannot follow. An entry names one function, gives its reason from the source, and has a line in `uses` of `rows_test.go` that runs it on values it could change. Leave out a function whose source does not show what it does. `internal/extract/effects.go` applies the summaries to a scenario. `TestGeneratedFunctions` runs generated library functions and fails where Go did something their summary rules out. After a change to the analysis or the table, add a statement to it that uses the new rule and run more seeds: `go test ./internal/effects -run TestGenerated -effects.seed 100 -effects.runs 50`. Keep every generated program bounded, and cap the memory of a large run.
- `internal/scenarios/<name>/` holds fixtures for scenario checks with their tests. They are built and run, which a fixture under `testdata` is not, so a test can run a function for real and hold the model to what Go did.
- `internal/oneway` says, after a search in which the rules hold, which parts of the rules were never put to the test and which conditions of the code went only one way. `Verify` logs it. `internal/extract/marked.go` marks the conditions and the functions chosen for a call, `rulemarks.go` the conditions of a rule, `watches.go` records each value a rule reads, only in the place where the rule reads it, so that the log can end no check (`TestTheLogReadsNothingTheRuleDoesNot`), and `behind.go` finds what runs only through a condition, to shorten the list. `TestOneWayChangesNoVerdict` holds that the marks change no verdict and no state count. The report must stay true: a mark goes on the condition itself, where Go would evaluate it, never on a value the checker may compute early. A rule is evaluated in the same way with the log and without: where `rangeExists` moves a condition, the log records nothing of it. A line on a rule rests on facts: what each read gave, and whether the code of a caller stores into the field (`place.written`, called for each store). It speaks of one place in a rule at a time, never guesses from the form of a rule, and is silent in doubt: a condition in front that went both ways hides states from what is behind it. A defect in the log costs the log and not the check, which then runs again without it. `TestANamedPartWasNotPutToTheTest` runs generated programs on its own and holds each line to them. After a change to what is named, run more: `go test ./internal/engine -run TestANamedPart -parts.count 1500 -parts.seed 7`.
- `internal/scenarios/clockmix/` compares checks with Go: programs that mix clock readings, durations, counts and library values run over a clock the test drives, and a check must not pass where a run in Go breaks its rule. `make clockmix` writes them again after a change to `gen`. When you change how times or durations are read, write a few thousand with `gen -seed` and run them too. Add a run with `gen -after`, whose programs also start timers.
- `internal/scenarios/intmix/` does the same for integers near the limits of 32 and 64 bits. `make intmix` writes the programs again after a change to `gen`. When you change how integers are read or computed, write a few thousand with `gen -seed` and run them too. No place may decide from a constant that a value is inside 32 bits: the checker has to compute it. That mistake made a check pass wrongly.
- A use of a number or a text the check does not know ends the check in one place, `lowerer.expr`. A use that only moves one calls `carry`. Add to those with care: a missing guard there is a check that passes wrongly.
- `cmd/go2tla` is the `scan`, `inspect`, `init` and `doctor` command.
- `internal/everystate` finds the checker a check runs and fetches it. `release.go` holds the version and the checksum of each file. `install.go` is what test processes run at the same time, without a lock between them. `install_go2tla_test.go` in `internal/engine` checks it with go2tla, and `everystate_test.go` with real processes.
- `skills/<name>/SKILL.md` are the skills users give to their coding agents. `.claude-plugin` and `.codex-plugin` point at the same directory. `cmd/go2tla/skills_test.go` runs their `go` and `sh` blocks and provokes each message they quote, so a Go block starts with a comment that is its path. Update them when a message, a command or a limit they name changes.
- `internal/engine/testdata/<name>/` holds the Go fixtures that the tests of that package read as source. Its external tests call the public API, since the documentation links to them as examples.
- `lint/testdata/src/` holds the plugin's fixtures. A `// want` comment marks each line that must get a diagnostic.
- `examples/` holds checks that read Forge's source. `examples/forge/review-draft` holds recorded browser traces that a test replays against a contract.
- `experiments/` holds research code that is not part of the package. `experiments/ordering` is its own module, so `./...` leaves it out and CI vets it in its own step.
- `conform.go` in `internal/engine` is `Conform`, which checks a model against real runs of its code. `marks.go` ties the model's steps to Go nodes, `internal/instrument` rewrites a copy of the source to call `probe/`, and `internal/record` runs the callers and writes the trace.
- `internal/conformance/<name>/` holds fixtures that run: a package with a test of its own that calls `Conform`. `go test ./...` skips `testdata`, so they cannot live there. The tests under `internal/conformance/testdata/broken` fail on purpose, and the tests of `internal/engine` run them by name. Do not give `Conform` hidden steps (`everystate conform -hidden`): the flag applies to the whole run, and let a model that had lost an assignment pass.
- `record_go2tla_test.go`, `bodies_go2tla_test.go` and `install_go2tla_test.go` in `internal/engine` check go2tla's own concurrent code: the turns of the recorder in `internal/record/session.go`, the cache of loaded packages in `bodies.go`, and `internal/everystate/install.go`. A package that go2tla imports cannot import it, so the functions of the recorder's check are in `internal/record/session_go2tla_test.go`, and `namedScenario` reads them by name.
- `docs/reference.md` is the API and the table of supported Go.

## A new Everystate release

Renovate opens one pull request that changes `release.go`, `mise.toml` and the docs that name the release. It leaves text that reports a run, such as the excerpts in `examples/*/README.md`, so run those examples again on its branch. To move the release by hand, run this from the root of the repository:

```sh
go run ./internal/everystate/pin 0.4.14
mise install
```

The first command fetches every file of that release and writes the version and the checksums into `release.go` and `mise.toml`. Without a version the command changes nothing and fails where a file on GitHub, `release.go` and `mise.toml` disagree. CI runs it so. It does not write the docs: find the old number with `git grep` and change it there.

Read what changed between the two releases before you merge. Look for a missed violation that was fixed, since a user of the older go2tla may have a wrong pass: say so in the pull request. Look for input that is refused now, and run the whole suite.

## Changing behavior

- A new behavior needs a test that runs the checker on a fixture, plus a control. A control is the same check on a variant that breaks the rule, and it must fail on that rule: `ExpectViolation` names the rule it breaks. A call that is not bound changes nothing in the model, so a check without a control can pass while it reads none of the code you meant.
- A construct that `process.Validate` starts or stops rejecting changes three places together: `Validate`, a `// want` line in `lint/testdata/src/unsupported/unsupported.go`, and the table in `docs/reference.md`.
- The checker stops where it has to order values of two kinds, as a text and a number. A place of the model that may hold several kinds holds a tuple whose first element tells them apart (see the comment at the top of `internal/extract/boxes.go`). A new kind of value goes in `mixedKinds` of `internal/engine/labels_internal_test.go`, and a new place in `mixedPlaces` or `layouts`.
- A change to what the generator emits for a sync call, a followed call, a deferred call, a condition or a loop keeps its mark in step. Its fixture under `internal/conformance` must still conform, and its control in `internal/engine/conform_internal_test.go` must still fail. A control there breaks the model by editing the text of the generated module, so the package ships no hook for it.
- A change to the locks, channels or turns in `internal/record/session.go`, to the locks of the cache in `internal/engine/bodies.go`, or to the steps in `internal/everystate/install.go`, keeps its check and the control of each rule. Break the changed line on purpose and see the check fail. Keep the ordinary tests of the same code too, and run them with `-race`: a bug in go2tla could hide a bug in go2tla, and a check assumes there is no data race.
- Check each statement you write in `README.md` and `docs/` against a run. Run the command or the snippet from a clean checkout and copy its output. A statement you did not run stays out.

## Broken windows

- Fix a defect you find in or next to what you change, in the same pull request, with a test. Report it instead only when the fix belongs to other named work or needs a decision only the user can make, and say which.
- A defect the base branch already had is a broken window too. Fix it here when the fix is small and stays within this change's goal. Give it its own pull request when the fix changes behavior beyond that goal, such as what every existing model generates.
- Before you finish, remove what you made on the way: scratch files, build output, temp directories, worktrees and branches.

## Review findings

- A finding from the roborev hook, roborev CI or another model is a claim to check, not an instruction. Weigh it with the `kenn:weigh-review-findings` skill before you change code. Reproduce it, then ask whether it happens in real use, whether this change caused it, and whether the fix is in proportion to the harm.
- Aim to handle the common cases, about 90% of real code. For the rest, fail loudly and say why and what the user can do. Do not chase full coverage of Go.
- Decline in one line a finding that fails only under a setup real code would not have, such as odd environment variables, flags or build settings set to break the tool, or code written only to fool it. Do not fix it, document it as a limit, or escalate it.
- Fix a finding that passes those checks in the same pull request, with a test that fails without the fix.
- Decline the rest with the evidence. For a local review, use `roborev job comment --job <id>`. For a roborev CI comment, reply on its thread.
- When a fix draws new findings round after round, mostly about the previous round's fixes, stop patching. Find the assumption behind them and replace the design with a smaller one.
- List the findings you declined, with the reason, in the pull request body.

## Git in tests

- A test that runs `git` uses `isolatedGit` in `cmd/go2tla/main_test.go`, or does the same thing: it drops every inherited `GIT_` variable, sets `GIT_CONFIG_GLOBAL` to a scratch file and `GIT_CONFIG_NOSYSTEM=1`, and creates the repository in `t.TempDir()`. A Git hook sets `GIT_DIR`, and a test that inherits it acts on the repository being committed or pushed.
