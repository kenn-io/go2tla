package engine

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"go.kenn.io/go2tla/internal/everystate"
)

// The checker looks for the Go lines of an expected violation when somebody
// prints it, and once.
func TestTheLinesOfAnExpectedViolationAreFoundOnce(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the wrapper around the checker is a shell script")
	}
	found, err := everystate.Find(t.Context(), os.Stderr)
	Report(t, err)
	dir := t.TempDir()
	runs, wrapper := filepath.Join(dir, "runs"), filepath.Join(dir, "everystate")
	WriteTestFile(t, wrapper, "#!/bin/sh\ncase \"$*\" in *go2tla-steps-*) echo lines >> '"+runs+"' ;; *) echo search >> '"+runs+"' ;; esac\nexec '"+found.Path+"' \"$@\"\n", 0o700)
	t.Setenv("EVERYSTATE_BIN", wrapper)
	count := func(kind string) int {
		said, err := os.ReadFile(runs)
		if err != nil {
			t.Fatal(err)
		}
		return strings.Count(string(said), kind+"\n")
	}
	broken := recorder("anyTimer", map[string]string{"AllOrAFailure": "allOrAFailure"})
	broken.Actors["Recorder"] = "playTurnsAlone"
	v := expectScenarioViolation(t, broken, "", "AllOrAFailure", nil)
	if count("search") == 0 || count("lines") != 0 {
		t.Errorf("want a search and no run for the lines, got %d and %d", count("search"), count("lines"))
	}
	var all sync.WaitGroup
	for range 4 {
		all.Go(func() { _ = v.Error() })
	}
	all.Wait()
	_ = v.Error()
	if count("lines") != 1 {
		t.Errorf("want one run for the lines, got %d", count("lines"))
	}
}
