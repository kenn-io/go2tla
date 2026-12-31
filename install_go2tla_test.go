package go2tla

import "testing"

// installer is two processes that install the checker into one directory and
// run it. Their code is internal/everystate/install.go, over a file system in
// which another process can act between any two calls. As for the recorder, a
// fault in go2tla could hide one there, so internal/everystate runs the same
// code with real processes.
func installer(setup string, rules map[string]string) namedScenario {
	return namedScenario{
		SourceScenario: SourceScenario{
			File: "internal/everystate/install_go2tla_test.go", Setup: setup,
			Actors: map[string]string{"First": "installAndRun", "Second": "installAndRun"},
		},
		rules: rules,
		stubs: map[string]string{
			"copyOf.fetch": "fetchStub", "archive.matches": "matchesStub", "unpack": "unpackStub",
			"bytes.Equal": "equalStub", "copyOf.file": "fileStub",
		},
	}
}

// No process runs a file that is not the whole checker, whatever was in the
// directory.
func TestGo2tlaInstall(t *testing.T) {
	rules := map[string]string{"OnlyTheCheckerRuns": "onlyTheCheckerRuns"}
	for _, setup := range []string{"emptyShelf", "damagedArchive", "damagedChecker"} {
		t.Run(setup, func(t *testing.T) {
			installer(setup, rules).verify(t)
			installer(setup, map[string]string{"NothingRuns": "nothingRuns"}).expectViolation(t, "NothingRuns")
		})
	}
	for _, control := range []struct{ setup, fn string }{
		{"emptyShelf", "installInPlace"},
		{"damagedChecker", "installTrusting"},
	} {
		t.Run(control.fn, func(t *testing.T) {
			check := installer(control.setup, rules)
			check.Actors["First"], check.Actors["Second"] = control.fn, control.fn
			check.expectViolation(t, "OnlyTheCheckerRuns")
		})
	}
}
