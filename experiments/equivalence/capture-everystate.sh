#!/usr/bin/env bash
# Stands in for everystate (EVERYSTATE_BIN) during a modelcheck test. Before it
# runs the real checker, it copies the directory of the spec it was given to
# $CAPTURE_DIR, so the generated modules and config survive the test's cleanup.
set -euo pipefail
spec="${*: -1}"
if [[ "$spec" == *.tla && "$(basename "$spec")" == GoFlow.tla ]]; then
  mkdir -p "$CAPTURE_DIR"
  cp "$(dirname "$spec")"/*.tla "$(dirname "$spec")"/*.cfg "$CAPTURE_DIR"/
fi
exec "$REAL_EVERYSTATE" "$@"
