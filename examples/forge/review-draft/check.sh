#!/usr/bin/env bash
set -eu

example=$(cd "$(dirname "$0")" && pwd)
frontend=$(cd "${FORGE_DIR:?Set FORGE_DIR to your Forge checkout}/frontend" && pwd)
checker=${EVERYSTATE_BIN:-everystate}
probe=$(mktemp -d "$frontend/src/modelcheck-review-XXXXXX")
trap 'rm -rf -- "$probe"' EXIT
cp "$example/ReviewDraft.browser.svelte.ts" "$probe/"
(
  cd "$frontend"
  node ../node_modules/vite-plus/bin/vp test run \
    "${probe#"$frontend/"}/ReviewDraft.browser.svelte.ts" --project browser --update=new
)

result=0
for trace in "$probe"/traces/*.jsonl; do
  basename "$trace"
  if "$checker" conform -json -trace "$trace" "$example/ReviewDraft.tla"; then
    continue
  else
    status=$?
    if [[ $status != 20 ]]; then exit "$status"; fi
    result=20
  fi
done
exit "$result"
