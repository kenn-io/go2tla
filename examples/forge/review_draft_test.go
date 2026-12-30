package forge_test

import (
	"cmp"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"testing"
)

// The traces under review-draft/traces were recorded in a browser. This test
// replays them against the contract without one. review-draft/README.md
// states each result: Forge closed the Request changes form on a refresh in
// the first two, at the line given here, and kept it open in the last two.
func TestReviewDraftRecordedTraces(t *testing.T) {
	name := cmp.Or(os.Getenv("EVERYSTATE_BIN"), "everystate")
	bin, err := exec.LookPath(name)
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal(err)
		}
		t.Skipf("%s is not installed; run mise install", name)
	}
	for _, tc := range []struct {
		trace, status string
		exit, line    int
	}{
		{"ci-empty", "mismatch", 20, 3},
		{"ci-draft", "mismatch", 20, 4},
		{"timestamp", "conforms", 0, 0},
		{"ci-keyed", "conforms", 0, 0},
	} {
		t.Run(tc.trace, func(t *testing.T) {
			out, err := exec.CommandContext(t.Context(), bin, "conform", "-json",
				"-trace", "review-draft/traces/"+tc.trace+".jsonl", "review-draft/ReviewDraft.tla").Output()
			exit := 0
			if failed := (*exec.ExitError)(nil); errors.As(err, &failed) {
				exit = failed.ExitCode()
			} else if err != nil {
				t.Fatal(err)
			}
			var got struct {
				Status string
				Line   int
			}
			if err := json.Unmarshal(out, &got); err != nil {
				t.Fatalf("exit %d with no JSON verdict: %v\n%s", exit, err, out)
			}
			if exit != tc.exit || got.Status != tc.status || got.Line != tc.line {
				t.Errorf("got exit %d, status %q, line %d; want exit %d, status %q, line %d",
					exit, got.Status, got.Line, tc.exit, tc.status, tc.line)
			}
		})
	}
}
