package clockmix

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"go.kenn.io/go2tla"
)

// program is one text written for the check, and over the test's clock.
type program struct {
	name          string
	stubs         bool
	setup, simSet func() *state
	a, simA       func(*state)
	b, simB       func(*state)
}

func always(b *state) bool { return !modelcheck.Done("a") || !modelcheck.Done("b") || b.ok }
func never(b *state) bool  { return !modelcheck.Done("a") || !modelcheck.Done("b") || !b.ok }
func idle(*state)          {}

var (
	runs    = flag.Int("runs", 400, "runs of each program in Go")
	results = flag.String("results", "", "a file for one line of JSON a program")
	probe   = flag.Bool("probe", false, "run the programs in Go only")
)

// clock is what the programs of the test read, one run at a time.
var clock world

// outcome says what the runs of a program in Go gave.
type outcome struct {
	True, False, Panic bool
	Message            string `json:",omitempty"`
	// Notes are some of the values the program kept.
	Notes []string `json:",omitempty"`
}

func inGo(p program) outcome {
	var out outcome
	for seed := range uint64(*runs) {
		for _, mono := range beginnings {
			clock.begin(seed, mono)
			ran := run(p)
			clock.mu.Lock()
			over := clock.over
			clock.mu.Unlock()
			if over {
				continue
			}
			out.True, out.False, out.Panic = out.True || ran.True, out.False || ran.False, out.Panic || ran.Panic
			if ran.Panic {
				out.Message = ran.Message
			}
			for _, note := range ran.Notes {
				if len(out.Notes) < 12 && !slices.Contains(out.Notes, note) {
					out.Notes = append(out.Notes, note)
				}
			}
			break
		}
	}
	return out
}

// run runs a program once in Go.
func run(p program) outcome {
	var out outcome
	var mu sync.Mutex
	guard := func(run func()) {
		defer func() {
			if r := recover(); r != nil {
				mu.Lock()
				defer mu.Unlock()
				out.Panic, out.Message = true, fmt.Sprint(r)
			}
		}()
		run()
	}
	var b *state
	guard(func() { b = p.simSet() })
	if out.Panic {
		return out
	}
	clock.input(b)
	var group sync.WaitGroup
	for _, actor := range []func(*state){p.simA, p.simB} {
		group.Go(func() { guard(func() { actor(b) }) })
	}
	group.Wait()
	if !out.Panic {
		b.mu.Lock()
		defer b.mu.Unlock()
		out.True, out.False = b.ok, !b.ok
		if b.note != "" {
			out.Notes = []string{b.note}
		}
	}
	return out
}

// check gives what the check says of a rule: pass, violated, stopped, refused,
// or broken where the checker could not run the model.
func check(t *testing.T, p program, rule func(*state) bool) (verdict, message string) {
	scenario := modelcheck.Scenario[*state]{
		Setup: p.setup, Actors: map[string]func(*state){"a": p.a, "b": p.b}, Rules: map[string]func(*state) bool{"Rule": rule},
	}
	if p.stubs {
		scenario.Stubs = stubs
	}
	err := scenario.Check(t.Context(), "")
	switch {
	case err == nil:
		return "pass", ""
	case errors.As(err, new(*modelcheck.Violation)):
		return "violated", ""
	case errors.As(err, new(*modelcheck.Unfinished)):
		return "stopped", err.Error()
	case strings.Contains(err.Error(), "everystate could not"):
		return "broken", err.Error()
	}
	return "refused", err.Error()
}

type result struct {
	Name          string
	Go            outcome
	Always, Never string
	Why           string `json:",omitempty"`
}

// needChecker skips the test where Everystate is not installed, and fails it in
// CI, as Verify does.
func needChecker(t *testing.T) {
	modelcheck.Scenario[*state]{
		Setup: fresh, Actors: map[string]func(*state){"a": idle}, Rules: map[string]func(*state) bool{"Rule": func(b *state) bool { return b.ok }},
	}.Verify(t, "")
}

func TestNoCheckPassesWhereGoFails(t *testing.T) {
	var file *os.File
	if *results != "" {
		var err error
		if file, err = os.OpenFile(*results, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600); err != nil {
			t.Fatal(err)
		}
		defer file.Close()
	}
	if !*probe {
		needChecker(t)
	}
	ran := make([]outcome, len(programs))
	for i, p := range programs {
		ran[i] = inGo(p)
	}
	if *probe {
		for i, p := range programs {
			line, _ := json.Marshal(result{Name: p.name, Go: ran[i]})
			fmt.Fprintf(file, "%s\n", line)
		}
		return
	}
	var mu sync.Mutex
	verdicts := map[string]int{}
	t.Run("programs", func(t *testing.T) {
		for i, p := range programs {
			t.Run(p.name, func(t *testing.T) {
				t.Parallel()
				r := result{Name: p.name, Go: ran[i]}
				var why [2]string
				r.Always, why[0] = check(t, p, always)
				r.Never, why[1] = check(t, p, never)
				r.Why = why[0]
				if r.Why == "" {
					r.Why = why[1]
				}
				mu.Lock()
				defer mu.Unlock()
				verdicts[r.Always]++
				verdicts[r.Never]++
				if file != nil {
					line, _ := json.Marshal(r)
					fmt.Fprintf(file, "%s\n", line)
					return
				}
				if r.Always == "pass" && (r.Go.False || r.Go.Panic) || r.Never == "pass" && (r.Go.True || r.Go.Panic) {
					t.Errorf("the check passes, and Go gives %+v", r.Go)
				}
				if r.Always == "broken" || r.Never == "broken" {
					t.Errorf("the checker cannot run the model: %s", r.Why)
				}
			})
		}
	})
	t.Logf("%d programs, verdicts %v", len(programs), verdicts)
	if file == nil && verdicts["pass"] < len(programs)/20 {
		t.Error("so few checks pass that this test shows little")
	}
}

// The clock the test drives makes readings as time.Now does.
func TestAReadingIsOneOfTimeNow(t *testing.T) {
	a, b := reading(5e9+7, 100), reading(3e9, 1e9+100)
	if a.Round(0).UnixNano() != 5e9+7 || b.Sub(a) != time.Second || !b.After(a) || !b.UTC().Before(a.UTC()) || !strings.Contains(a.String(), "m=") {
		t.Fatalf("%v and %v", a, b)
	}
}
