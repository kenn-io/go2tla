# Replay a frontend bug

Forge's Chromium test records what a reviewer sees before and after a background refresh. Each observation includes an action name and two values read from the page. `everystate conform` checks whether the hand-written TLA+ action can produce the observed values. The browser integration calls Everystate directly. [Example files](../examples/forge/review-draft/)

## The rule under test

A reviewer opens **Request changes** on a pull request and optionally starts typing a comment. While the form is open, a background sync finishes and refreshes the **same** pull request. The form must stay open and preserve the reviewer's text.

[`examples/forge/review-draft/ReviewDraft.tla`](../examples/forge/review-draft/ReviewDraft.tla) defines the actions.

```tla
---- MODULE ReviewDraft ----
VARIABLES open, hasDraft

Init == /\ open = FALSE /\ hasDraft = FALSE

OpenForm == /\ ~open /\ open' = TRUE /\ hasDraft' = FALSE
TypeDraft == /\ open /\ UNCHANGED open /\ hasDraft' = TRUE

\* A background refresh of the same pull request preserves the editor.
Refresh == UNCHANGED <<open, hasDraft>>

Next == OpenForm \/ TypeDraft \/ Refresh
====
```

Its companion config [`ReviewDraft.cfg`](../examples/forge/review-draft/ReviewDraft.cfg) sets `INIT Init` and `NEXT Next`.

---

## How traces are recorded

[`ReviewDraft.browser.svelte.ts`](../examples/forge/review-draft/ReviewDraft.browser.svelte.ts) runs inside Forge's Vitest Browser (Playwright Chromium) environment:

1. **Real frontend code, mocked HTTP:** It mounts Forge's real `PullDetailTestHarness.svelte` with `createAppStores` and `makeAppRuntime` (Effect runtime), stubbing `fetch` via `createMockApiFetch` so the test controls the PR payload returned on initial load and on refresh.
2. **State observation:** After each user or sync step, `observe()` reads two booleans directly from the rendered DOM ([`ReviewDraft.browser.svelte.ts:17-20`](../examples/forge/review-draft/ReviewDraft.browser.svelte.ts#L17-L20)):
   - `open`: whether `textarea[aria-label="Requested changes"]` is visible (`field?.checkVisibility() ?? false`).
   - `hasDraft`: whether its value equals `"Please revise."` (`field?.value === draft`).
3. **Sync trigger:** To trigger a background refresh, the test updates the mock payload (`fetchedAt` and, in CI scenarios, `pr.CIStatus = "success"`), pushes `{ running: true }` then `{ running: false }` into `stores.sync`, waits for `stores.detail.getDetailEnvelopeTick()` to advance, and awaits Svelte's `tick()`.
4. **Sanity assertions:** The test asserts the Review options trigger button stayed connected in the DOM (`originalButton.isConnected === true`) and no `POST` request fired.
5. **JSONL output:** Each step writes one JSON line with the test-supplied `action` name (`OpenForm`, `TypeDraft`, `Refresh`) and observed `state` (`{"open": ..., "hasDraft": ...}`).

For example, [`traces/ci-empty.jsonl`](../examples/forge/review-draft/traces/ci-empty.jsonl) is three lines:

```json
{"state":{"open":false,"hasDraft":false}}
{"action":"OpenForm","state":{"open":true,"hasDraft":false}}
{"action":"Refresh","state":{"open":false,"hasDraft":false}}
```

---

## Replay the recorded traces (no Forge or Chromium required)

From the repository root, run Everystate's `conform` subcommand on all four checked-in traces (captured on Forge `6562622b`). The `everystate` commands below need a shell where [mise is activated](https://mise.jdx.dev/getting-started.html#activate-mise), because `mise install` alone does not change `PATH`.

```sh
mise install
cd examples/forge/review-draft
for trace in traces/ci-empty.jsonl traces/ci-draft.jsonl traces/timestamp.jsonl traces/ci-keyed.jsonl; do
  echo "$trace"
  everystate conform -json -trace "$trace" ReviewDraft.tla
  echo "exit=$?"
done
```

## Capture fresh traces against a Forge checkout

[`examples/forge/review-draft/check.sh`](../examples/forge/review-draft/check.sh) copies `ReviewDraft.browser.svelte.ts` into a temporary directory under `$FORGE_DIR/frontend/src/go2tla-review-XXXXXX` (removed on exit), runs Vitest Browser to record fresh traces, and validates each generated `.jsonl` file with `everystate conform`:

```sh
FORGE_DIR=/absolute/path/to/forge ./check.sh
```

**Prerequisites for `check.sh`:**

- A local `kenn-io/forge` checkout with frontend dependencies installed (`$FORGE_DIR/node_modules/vite-plus/bin/vp`) and Playwright Chromium available.
- Everystate on `PATH`, where an activated mise puts it after `mise install`, or named by `EVERYSTATE_BIN`.

On Forge `d3671044b`, all four freshly recorded traces conformed. The table below describes the pre-fix recordings shipped with this example.

---

## What the four recorded traces establish

| Recorded trace | Scenario on Forge `6562622b` | `everystate conform` verdict | What it isolates |
|---|---|---|---|
| [`traces/ci-empty.jsonl`](../examples/forge/review-draft/traces/ci-empty.jsonl) | CI changes `pending` → `success`, form open & empty, route omits `repositoryKey` | **Mismatch (exit 20, line 3)** — `open` flipped `true` → `false` | The form closes even before the reviewer types anything. |
| [`traces/ci-draft.jsonl`](../examples/forge/review-draft/traces/ci-draft.jsonl) | Same CI change, reviewer typed `"Please revise."`, route omits `repositoryKey` | **Mismatch (exit 20, line 4)** — `open` and `hasDraft` both flipped `true` → `false` | Both the open editor and the typed draft disappear on refresh. |
| [`traces/timestamp.jsonl`](../examples/forge/review-draft/traces/timestamp.jsonl) | Only `detail_fetched_at` advances (`CIStatus` unchanged), route omits `repositoryKey` | **Conforms (exit 0, 4/4)** | A timestamp-only response did not replace the detail payload in a way that fired the reset. |
| [`traces/ci-keyed.jsonl`](../examples/forge/review-draft/traces/ci-keyed.jsonl) | Same CI change, reviewer typed draft, route supplies `repositoryKey: repositoryIdKey(1001)` | **Conforms (exit 0, 4/4)** | Supplying the repository key prevented the reset in this run. |

The source on Forge `6562622b` shows how a changed CI status can close the form.

1. Sync completion calls [`refreshDetailOnly`](https://github.com/kenn-io/forge/blob/6562622b5981f451173b416f88072062885e210b/frontend/src/lib/stores/detail.svelte.ts#L2324) and replaces the detail payload when `CIStatus` changes.
2. When the route omits `repositoryKey`, [`PullDetail.svelte`](https://github.com/kenn-io/forge/blob/6562622b5981f451173b416f88072062885e210b/frontend/src/lib/components/detail/PullDetail.svelte#L617) derives `mutationRef` as a fresh object literal (`const mutationRef = $derived({ ...routeRef, repositoryKey: ... })`) and passes `repositoryKey={mutationRef.repositoryKey}` to `<ApproveButton>`.
3. [`ApproveButton.svelte`](https://github.com/kenn-io/forge/blob/6562622b5981f451173b416f88072062885e210b/frontend/src/lib/components/detail/ApproveButton.svelte#L100) runs a `$effect` tracking `void repositoryKey` that resets `expanded = false`, `reviewMenuOpen = false`, and `body = ""`.

In [Forge PR #2231 (`d3671044b`)](https://github.com/kenn-io/forge/commit/d3671044b57a6669acfa9f6d8f0476326260828a), Forge split `const mutationRepositoryKey = $derived(...)` into its own primitive derivation so same-PR refreshes keep `repositoryKey` stable while switching PRs or replacing the repository (`platform_repo_id` change) still resets the form.

### Limits of trace conformance

A rejected refresh gives a concrete execution that violated the rule on the tested Forge revision. A passing trace covers its recorded sequence, HTTP fixture and observed fields. Other response payloads, editor state and event orderings require their own evidence.

## Which controls were checked?

The TLA+ trace check covers the **Request changes** form. Its two observations are whether the textbox is visible and whether it contains the draft the reviewer typed.

Forge's separate Chromium checks also exercised the approval comment and Review options dropdown. Both closed on refresh before the fix and stayed open afterward. The assignee, reviewer and label pickers, PR conversation comment, merge dialog and compact Actions dropdown stayed open on both tested revisions. Those observations come from browser checks. [Forge PR #2231](https://github.com/kenn-io/forge/pull/2231)
