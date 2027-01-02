# A background refresh closes the Request changes form

A reviewer opens **Request changes** on a pull request. A sync finishes in the background. As long as the reviewer is still on the same PR, the form should stay open and keep whatever they typed. The [TLA+ contract](ReviewDraft.tla) expresses that rule in one line:

```tla
Refresh == UNCHANGED <<open, hasDraft>>
```

The [browser test](ReviewDraft.browser.svelte.ts) mounts Forge's pull detail component in Chromium with its real application stores and Effect runtime. It opens the **Request changes** form, optionally types a known sentence, and delivers running then completed sync statuses to Forge's sync store. Forge handles the subscription, fetches the PR, and applies the response. The test supplies mocked HTTP responses and waits for the store to finish applying one before reading the textbox again.

Each observation records the test-supplied action name and two values from the rendered page: `open` (the **Request changes** textbox is visible) and `hasDraft` (its value matches the sentence the test typed). Everystate checks whether each named action in the contract can produce those values from the preceding state. A passing trace covers only that recorded execution; a single rejected trace disproves the rule for that revision of Forge.

| Refresh after opening the form | Route gets repository ID from | Observed result (Forge `6562622b`) |
| --- | --- | --- |
| CI goes from pending to success, form still empty | PR detail response | [Form closed](traces/ci-empty.jsonl) (`exit 20`) |
| Same CI change, reviewer typed a draft | PR detail response | [Form closed and draft disappeared](traces/ci-draft.jsonl) (`exit 20`) |
| Only the fetch timestamp changes, reviewer typed a draft | PR detail response | [Form and draft survived](traces/timestamp.jsonl) (`exit 0`) |
| Same CI change, reviewer typed a draft | Route itself | [Form and draft survived](traces/ci-keyed.jsonl) (`exit 0`) |

All four runs kept the PR, head SHA, and review button in place. In the failing cases Forge replaced the detail payload. When the route omitted `repositoryKey`, the parent derived `mutationRef` from that payload and passed `mutationRef.repositoryKey` to the child, which tracked `void repositoryKey` in the Svelte `$effect` that closes the form and clears its body. [Forge PR #2231](https://github.com/kenn-io/forge/commit/d3671044b57a6669acfa9f6d8f0476326260828a) derived `mutationRepositoryKey` separately so same-PR refreshes keep the key stable while switching PRs or replacing the repository still clears the draft. [Refresh handler](https://github.com/kenn-io/forge/blob/6562622b5981f451173b416f88072062885e210b/frontend/src/lib/stores/detail.svelte.ts#L2324) · [Key passed by the parent](https://github.com/kenn-io/forge/blob/6562622b5981f451173b416f88072062885e210b/frontend/src/lib/components/detail/PullDetail.svelte#L617) · [Form reset](https://github.com/kenn-io/forge/blob/6562622b5981f451173b416f88072062885e210b/frontend/src/lib/components/detail/ApproveButton.svelte#L100)

## Controls covered

This TLA+ contract and `everystate conform` check cover **only the Request changes form** (`open` and `hasDraft`). Checks on other PR detail controls (Approval comment, Review options dropdown, Assignees, Reviewers, Labels, PR conversation comment, Merge dialog, Compact Actions dropdown) are browser-only evidence and are not modeled in `ReviewDraft.tla`. See [docs/frontend-trace-checking.md](../../../docs/frontend-trace-checking.md) for the full breakdown.

## Run the check

From this directory, replay the shortest recorded counterexample with Everystate 0.4.14. It matches the first two observations and rejects the refresh at line 3 with exit status `20`. The `everystate` commands below need a shell where [mise is activated](https://mise.jdx.dev/getting-started.html#activate-mise), because `mise install` alone does not change `PATH`.

```sh
mise install
everystate conform -json -trace traces/ci-empty.jsonl ReviewDraft.tla
```

To capture and check fresh traces, use a Forge checkout with its frontend dependencies and Playwright Chromium installed. Set `EVERYSTATE_BIN` if the executable is outside your `PATH`:

```sh
FORGE_DIR=/path/to/forge ./check.sh
```

The script runs all four scenarios in a temporary directory inside Forge's frontend source tree so Vitest uses Forge's normal Svelte compiler and browser dependencies, then checks each fresh trace against `ReviewDraft.tla` and exits `20` if any trace violates the rule. On pre-fix Forge `6562622b`, the two CI cases with inferred repository ID exit `20`; on Forge `d3671044b`, all four freshly recorded traces conformed.
