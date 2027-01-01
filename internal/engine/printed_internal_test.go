package engine

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"go.kenn.io/go2tla/internal/everystate"
	"go.kenn.io/go2tla/internal/extract"
	"go.kenn.io/go2tla/internal/steptext"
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

// Where the checker cannot look for the lines when the text is printed, the text
// says why, and what it does not have for that reason.
func TestATextWithoutLinesSaysWhy(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the wrapper around the checker is a shell script")
	}
	found, err := everystate.Find(t.Context(), os.Stderr)
	Report(t, err)
	wrapper := filepath.Join(t.TempDir(), "everystate")
	WriteTestFile(t, wrapper, "#!/bin/sh\ncase \"$*\" in *go2tla-steps-*) exit 9 ;; esac\nexec '"+found.Path+"' \"$@\"\n", 0o700)
	t.Setenv("EVERYSTATE_BIN", wrapper)
	broken := recorder("anyTimer", map[string]string{"AllOrAFailure": "allOrAFailure"})
	broken.Actors["Recorder"] = "playTurnsAlone"
	text := expectScenarioViolation(t, broken, "", "AllOrAFailure", nil).Error()
	if !strings.Contains(text, "(the checker stopped: exit status 9): their changes name no line, their reads of false, 0 and \"\" are missing") {
		t.Errorf("the text does not say why it has no lines:\n%s", text)
	}
}

// The limit on a run of the checker holds for a wrapper too, whose child keeps the
// output open after the wrapper is gone.
func TestAWrapperCannotOutlastItsLimit(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the wrapper is a shell script")
	}
	wrapper := filepath.Join(t.TempDir(), "everystate")
	WriteTestFile(t, wrapper, "#!/bin/sh\nsleep 60\necho done\n", 0o700)
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	if out := invokeChecker(ctx, wrapper); out.err == nil || time.Since(start) > 30*time.Second {
		t.Errorf("want an error soon after the limit, got %v after %v", out.err, time.Since(start))
	}
}

// A run for the lines that failed is made once more, for whoever prints the text
// next. A third is not.
func TestAFailedRunForTheLinesIsMadeOnceMore(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the wrapper around the checker is a shell script")
	}
	found, err := everystate.Find(t.Context(), os.Stderr)
	Report(t, err)
	for failures, want := range map[string][]bool{"1": {false, true, true}, "2": {false, false, false}} {
		dir := t.TempDir()
		runs, wrapper := filepath.Join(dir, "runs"), filepath.Join(dir, "everystate")
		WriteTestFile(t, wrapper, "#!/bin/sh\ncase \"$*\" in *go2tla-steps-*) echo x >> '"+runs+"'; [ $(wc -l < '"+runs+"') -le "+failures+" ] && exit 9 ;; esac\nexec '"+found.Path+"' \"$@\"\n", 0o700)
		t.Setenv("EVERYSTATE_BIN", wrapper)
		broken := recorder("anyTimer", map[string]string{"AllOrAFailure": "allOrAFailure"})
		broken.Actors["Recorder"] = "playTurnsAlone"
		v := expectScenarioViolation(t, broken, "", "AllOrAFailure", nil)
		for i, whole := range want {
			if text := v.Error(); strings.Contains(text, "could not follow") == whole {
				t.Errorf("%s failures, text %d: want it whole: %v\n%s", failures, i+1, whole, text)
			}
		}
	}
}

// Whatever goes wrong while the text is made, the steps stay.
func TestAPanicInTheTextLosesNoStep(t *testing.T) {
	lines := []string{"Initial state", "A  a.go:1:1  starts"}
	fails := func() (map[int][]extract.Ran, string) { panic("no such instruction") }
	empty := func() *steptext.Reader {
		return steptext.New(&extract.Program{}, []map[string]string{{}, {}}, func(text string) string { return text })
	}
	steps, _, whole := told(lines, empty, fails)
	if len(steps) != 2 || !strings.HasPrefix(steps[1], lines[1]) || whole {
		t.Errorf("without the way: got %q, whole %v", steps, whole)
	}
	broken := func() *steptext.Reader { panic("no reader") }
	steps, final, whole := told(lines, broken, fails)
	if !slices.Equal(steps, lines) || len(final) != 1 || !strings.Contains(final[0], "go2tla failed: no reader") || whole {
		t.Errorf("without a text: got %q and %q, whole %v", steps, final, whole)
	}
}
