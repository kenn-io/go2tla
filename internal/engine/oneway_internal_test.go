package engine

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"go.kenn.io/go2tla/internal/everystate"
	"go.kenn.io/go2tla/internal/oneway"
)

type tally struct {
	mu                    sync.Mutex
	running, limit, total int
	closed                bool
}

func (c *tally) run() {
	c.mu.Lock()
	c.running++
	c.total++
	c.running--
	c.mu.Unlock()
}

func inLimit(c *tally) bool { return c.running <= c.limit && c.total <= 2 }

func closedAndIdle(c *tally) bool { return !c.closed || c.total == 0 }

// Asking for the conditions that went one way adds to the generated module.
// The checker's verdict has to stay the same to the last number: the result,
// the states it generated and kept, the depth and the trace.
func TestOneWayChangesNoVerdict(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the wrapper around the checker is a shell script")
	}
	found, err := everystate.Find(t.Context(), os.Stderr)
	Report(t, err)
	dir := t.TempDir()
	verdicts := filepath.Join(dir, "verdicts")
	wrapper := filepath.Join(dir, "everystate")
	WriteTestFile(t, wrapper, "#!/bin/sh\nout=$('"+found.Path+"' \"$@\")\ncode=$?\nprintf '%s\\n' \"$out\" | tail -n 1 >> '"+verdicts+"'\nprintf '%s\\n' \"$out\"\nexit $code\n", 0o700)
	t.Setenv("EVERYSTATE_BIN", wrapper)

	runs := map[string]string{"OnlyTheCheckerRuns": "onlyTheCheckerRuns"}
	brokenTurns := recorder("anyTimer", map[string]string{"AllOrAFailure": "allOrAFailure"})
	brokenTurns.Actors["Recorder"] = "playTurnsAlone"
	for _, tc := range []struct {
		name     string
		reader   reader
		contract string
		passes   bool
	}{
		{"recorder", recorder("anyTimer", map[string]string{"OnlyTheTurnRecords": "onlyTheTurnRecords"}), "", true},
		{"recorder that breaks its rule", brokenTurns, "", false},
		{"installer", installer("damagedArchive", runs), "", true},
		{"installer that breaks its rule", installer("damagedArchive", map[string]string{"NothingRuns": "nothingRuns"}), "", false},
		{"cache", Scenario[*loading]{
			Setup: newLoading,
			Actors: map[string]func(*loading){
				"Ann": func(l *loading) { l.ann = l.load("x/a.go", "x", "p") },
				"Bob": func(l *loading) { l.bob = l.load("x/a.go", "x", "p") },
			},
			Rules: map[string]func(*loading) bool{"GetsWhatItAsked": getsWhatItAsked},
			// Both answers are printed after one search.
			Reached: map[string]func(*loading) bool{"ViewIsShared": func(l *loading) bool { return l.ann != nil && l.ann == l.bob }},
			Stubs:   loadStubs,
		}, "", true},
		// The rules read counts and flags that the log follows.
		{"counts", Scenario[*tally]{
			Setup:  func() *tally { return &tally{limit: 2} },
			Actors: map[string]func(*tally){"Ann": (*tally).run, "Bob": (*tally).run},
			Rules:  map[string]func(*tally) bool{"InLimit": inLimit, "Closed": closedAndIdle},
		}, "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			verdict := func(opts ...Option) string {
				t.Helper()
				if err := os.RemoveAll(verdicts); err != nil {
					t.Fatal(err)
				}
				if err := checkScenario(t.Context(), tc.reader, tc.contract, opts); (err == nil) != tc.passes {
					t.Fatalf("want a pass: %v, got %v", tc.passes, err)
				}
				said, err := os.ReadFile(verdicts)
				if err != nil {
					t.Fatal(err)
				}
				return string(said)
			}
			var seen oneway.Report
			without, with := verdict(), verdict(OneWay(&seen))
			if without != with {
				t.Errorf("the verdict changed\nwithout: %s\nwith:    %s", without, with)
			}
			// Without an entry here the marks were never on, and the two
			// verdicts say nothing.
			if tc.passes != (seen.Errors > 0 || len(seen.Rules) == 2) || seen.Unread {
				t.Errorf("want something to say after a pass only, got %+v", seen)
			}
		})
	}
}

// sells has what the log marks in the code: conditions that go both ways, and a
// count that moves within a step and between two.
func (c *tally) sells() {
	c.mu.Lock()
	c.running++
	if c.total < c.limit {
		c.total++
	}
	c.running--
	c.mu.Unlock()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed || c.total > 1 {
		c.running += 2
		c.closed = true
	}
}

// The steps of a violation are found by a second run of the checker, on a module
// with the instructions of the model. With the log on, the marks are in those
// instructions too. The text has to be the same to the last word, and every step
// has to be followed.
func TestTheLogLeavesTheStepsAsTheyAre(t *testing.T) {
	_, err := everystate.Find(t.Context(), os.Stderr)
	Report(t, err)
	brokenTurns := recorder("anyTimer", map[string]string{"AllOrAFailure": "allOrAFailure"})
	brokenTurns.Actors["Recorder"] = "playTurnsAlone"
	sells := func(rule func(*tally) bool) reader {
		return Scenario[*tally]{
			Setup:  func() *tally { return &tally{limit: 2} },
			Actors: map[string]func(*tally){"Ann": (*tally).sells, "Bob": (*tally).sells},
			Rules:  map[string]func(*tally) bool{"Rule": rule},
		}
	}
	for name, r := range map[string]reader{
		"a count":          sells(func(c *tally) bool { return c.running <= 1 }),
		"both conditions":  sells(func(c *tally) bool { return !c.closed || c.total < 2 }),
		"two rule reads":   sells(func(c *tally) bool { return c.running <= c.limit && c.total < c.limit }),
		"the recorder":     brokenTurns,
		"the installation": installer("damagedArchive", map[string]string{"NothingRuns": "nothingRuns"}),
	} {
		t.Run(name, func(t *testing.T) {
			steps := func(opts ...Option) string {
				t.Helper()
				v, ok := errors.AsType[*Violation](checkScenario(t.Context(), r, "", opts))
				if !ok {
					t.Fatal("want a violation")
				}
				return v.Error()
			}
			var seen oneway.Report
			without, with := steps(), steps(OneWay(&seen))
			if without != with {
				t.Errorf("the text changed\nwithout: %s\nwith:    %s", without, with)
			}
			for _, text := range []string{"could not follow", "TLCSet", "GoOneWay"} {
				if strings.Contains(with, text) {
					t.Errorf("the text has %q:\n%s", text, with)
				}
			}
			if seen.Defect != "" {
				t.Errorf("the log stopped the check: %s", seen.Defect)
			}
		})
	}
}
