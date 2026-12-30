package forge_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.kenn.io/go2tla"
)

func TestDeferredEnqueue(t *testing.T) {
	dir := os.Getenv("FORGE_DIR")
	if dir == "" {
		t.Skip("set FORGE_DIR to a kenn-io/forge checkout")
	}
	pkg := filepath.Join(dir, "internal/server/pullapi")
	callback := modelcheck.ErrorGuard{
		File:     filepath.Join(pkg, "deferred_merge.go"),
		Function: "completeDeferredMerge", Call: "s.mergePRWithBodyAdmitted",
		Conditions: map[string]string{"handle.isSuperseded()": "superseded", "needsQueue && !toQueue": "FALSE"},
		Refused:    []string{"errMergeNotAdmitted", `errors.New("the base branch no longer has a merge queue; merge was not performed")`},
	}
	guard, err := callback.Predicate()
	if err != nil {
		t.Fatal(err)
	}

	// The actor names distinguish the two callers of the same admission path.
	// The fixture fixes one open PR with passing CI and an accepting queue.
	model := modelcheck.Model{
		File: filepath.Join(pkg, "routes.go"), Function: "mergePRWithBodyAdmitted",
		Actors: []string{"Immediate", "Deferred"},
		Calls: map[string][]string{
			"s.mergeLocks.Lock":        {"Acquire"},
			"release":                  {"Release"},
			"enqueue":                  {"Submit", "Accept"},
			"s.supersedeDeferredMerge": {"Supersede"},
		},
		Conditions: map[string]string{
			"admit != nil": `self = "Deferred"`,
			"err := admit(queueMutator != nil); err != nil": guard,
			"queueMutator != nil":                           "TRUE",
			"queueMutator == nil":                           "FALSE",
			"err != nil":                                    "FALSE",
			"result.Queued":                                 "TRUE",
			"result.Merged":                                 "FALSE",
		},
	}
	t.Run("current", func(t *testing.T) { modelcheck.Verify(t, model, "Queue.tla") })
	t.Run("without_final_guard", func(t *testing.T) {
		data, err := os.ReadFile(callback.File)
		if err != nil {
			t.Fatal(err)
		}
		const check = "if handle.isSuperseded() {\n\t\t\t\treturn errMergeNotAdmitted\n\t\t\t}"
		if strings.Count(string(data), check) != 1 {
			t.Fatal("cannot locate the unique final guard for the mutation")
		}
		callback.File = filepath.Join(t.TempDir(), "deferred_merge.go")
		if err = os.WriteFile(callback.File, []byte(strings.Replace(string(data), check, "", 1)), 0600); err != nil {
			t.Fatal(err)
		}
		guard, err := callback.Predicate()
		if err != nil {
			t.Fatal(err)
		}
		model.Conditions["err := admit(queueMutator != nil); err != nil"] = guard
		err = modelcheck.Check(t.Context(), model, "Queue.tla")
		var failure *modelcheck.Violation
		if !errors.As(err, &failure) || failure.Name != "NoStaleSubmission" || len(failure.Steps) == 0 {
			t.Fatalf("expected stale worker submission, got %v", err)
		}
		last := failure.Steps[len(failure.Steps)-1]
		if !strings.HasPrefix(last, "Deferred ") || !strings.Contains(last, "enqueue / Submit") {
			t.Fatalf("unexpected last step: %s", last)
		}
		t.Logf("counterexample ends at %s", last)
	})
}
