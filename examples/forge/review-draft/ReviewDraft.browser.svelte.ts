import { Effect } from "effect";
import { tick } from "svelte";
import { expect, it, onTestFinished, vi } from "vite-plus/test";
import { page } from "vite-plus/test/browser";
import { cleanup, render } from "vitest-browser-svelte";
import "../app.css";
import { repositoryIdKey } from "../lib/api/repository-key.js";
import { createAppStores } from "../lib/app-stores.svelte.js";
import { makeAppRuntime } from "../lib/app/runtime.js";
import PullDetailTestHarness from "../lib/components/detail/PullDetailTestHarness.svelte";
import { NAVIGATE_KEY, STORES_KEY } from "../lib/context.js";
import { providerCapabilities, repoOperations } from "../lib/testing/api-fixtures.js";
import { createMockApiFetch, jsonResponse, mockPullFixture } from "../test/mockApiFetch.js";

const draft = "Please revise.";

function observe() {
  const field = document.querySelector<HTMLTextAreaElement>('textarea[aria-label="Requested changes"]');
  return { open: field?.checkVisibility() ?? false, hasDraft: field?.value === draft };
}

it.each(["ci-empty", "ci-draft", "timestamp", "ci-keyed"])("review draft trace %s", async (scenario) => {
  const pr = mockPullFixture(42);
  pr.CIStatus = "pending";
  const repo = {
    ...pr.repo,
    platform_repo_id: 1001,
    capabilities: providerCapabilities({ review_mutation: true, supported_review_actions: ["request_changes"] }),
    operations: repoOperations(),
  };
  let fetchedAt = "2026-08-28T12:00:00Z";
  let reads = 0;
  const api = createMockApiFetch([({ method, url }) => {
    if (method !== "GET" || !url.pathname.startsWith("/api/v1/pulls/") || !url.pathname.endsWith("/42")) return null;
    reads++;
    return jsonResponse({
      merge_request: pr,
      repo,
      repo_owner: pr.repo_owner,
      repo_name: pr.repo_name,
      platform_host: pr.platform_host,
      detail_loaded: true,
      detail_fetched_at: fetchedAt,
      platform_head_sha: pr.platform_head_sha,
      reviewed_head_sha: pr.platform_head_sha,
      events: [],
      worktree_links: [],
    });
  }]);
  vi.stubGlobal("fetch", api.fetch);
  const runtime = makeAppRuntime();
  onTestFinished(async () => {
    cleanup();
    await Effect.runPromise(runtime.disposeEffect);
    vi.unstubAllGlobals();
  });
  const { stores } = createAppStores({ runtime, getPage: () => "pulls" });
  await render(PullDetailTestHarness, {
    props: {
      runtime,
      detailProps: {
        provider: "github",
        platformHost: "github.com",
        owner: "acme",
        name: "widgets",
        repoPath: "acme/widgets",
        number: 42,
        autoSync: false,
        hideTabs: true,
        ...(scenario === "ci-keyed" && { repositoryKey: repositoryIdKey(1001) }),
      },
    },
    context: new Map<symbol, unknown>([[STORES_KEY, stores], [NAVIGATE_KEY, vi.fn()]]),
  });

  const trigger = page.getByRole("button", { name: "Review options" });
  await expect.element(trigger).toBeVisible();
  const originalButton = trigger.element();
  expect(stores.detail.getDetail()?.merge_request.CIStatus).toBe("pending");

  const trace: { action?: string; state: ReturnType<typeof observe> }[] = [{ state: observe() }];
  await trigger.click();
  await page.getByRole("menuitem", { name: "Request changes" }).click();
  const field = page.getByRole("textbox", { name: "Requested changes" });
  await expect.element(field).toBeVisible();
  trace.push({ action: "OpenForm", state: observe() });
  if (scenario !== "ci-empty") {
    await field.fill(draft);
    trace.push({ action: "TypeDraft", state: observe() });
  }

  const beforeTick = stores.detail.getDetailEnvelopeTick();
  const beforeReads = reads;
  const beforeRequests = api.requests.length;
  fetchedAt = "2026-08-28T12:01:00Z";
  if (scenario !== "timestamp") pr.CIStatus = "success";
  stores.sync.setSyncStatus({ running: true });
  stores.sync.setSyncStatus({ running: false });

  // Wait until the real detail store has applied the next response, including a timestamp-only response.
  await vi.waitFor(() => expect(stores.detail.getDetailEnvelopeTick()).toBeGreaterThan(beforeTick));
  expect(reads).toBeGreaterThan(beforeReads);
  expect(stores.detail.getDetail()?.merge_request.CIStatus).toBe(pr.CIStatus);
  await tick();
  trace.push({ action: "Refresh", state: observe() });
  expect(originalButton.isConnected).toBe(true);
  expect(api.requests.slice(beforeRequests).some(request => request.method === "POST")).toBe(false);

  const jsonl = trace.map(step => JSON.stringify(step)).join("\n") + "\n";
  await expect(jsonl).toMatchFileSnapshot(`./traces/${scenario}.jsonl`);
});
