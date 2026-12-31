// Package intmix compares checks with Go: programs that compute with integers
// near 0 and near the limits of 32 and 64 bits run in Go, and a check must not
// pass where a run breaks its rule. gen writes the programs.
package intmix

import (
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"go.kenn.io/go2tla"
)

type state struct {
	ok     bool
	wide   int64
	number int
	size   uint64
	word   uint32
	short  int32
	list   []int64
	pair   [2]int64
	named  map[string]int64
	seen   map[int64]int
	shared atomic.Int64
}

func fresh() *state { return &state{named: map[string]int64{}} }

func same[T any](v T) T { return v }

// program is a function and what it leaves: b.ok for the rules always and never,
// or b.wide for two of its own, of which plain is the first as Go runs it.
type program struct {
	name          string
	run           func(*state)
	holds, breaks func(*state) bool
	plain         func(int64) bool
}

func always(b *state) bool { return !go2tla.Done("a") || b.ok }
func never(b *state) bool  { return !go2tla.Done("a") || !b.ok }

// inGo gives whether the rule holds after a run in Go, or its panic.
func inGo(p program) (holds bool, panicked any) {
	b := fresh()
	defer func() { panicked = recover() }()
	p.run(b)
	if p.plain != nil {
		return p.plain(b.wide), nil
	}
	return b.ok, nil
}

// check gives what the check says of a rule, and why it stopped.
func check(t *testing.T, p program, rule func(*state) bool) (verdict, why string) {
	err := go2tla.Scenario[*state]{
		Setup: fresh, Actors: map[string]func(*state){"a": p.run}, Rules: map[string]func(*state) bool{"Rule": rule},
	}.Check(t.Context(), "")
	if v, ok := errors.AsType[*go2tla.Violation](err); ok {
		if v.Status == "panic" {
			return "panic", ""
		}
		return "violated", ""
	}
	if u, ok := errors.AsType[*go2tla.Unfinished](err); ok {
		return "stopped", u.Reason
	}
	switch {
	case err == nil:
		return "pass", ""
	case strings.Contains(err.Error(), "the scenario cannot be read"):
		return "refused", strings.Split(err.Error(), "\n")[1]
	}
	return "broken", err.Error()
}

// reason drops from a message what differs between two programs.
func reason(why string) string {
	why = regexp.MustCompile(`at \S+\.go:\d+(:\d+)?|\d{2,}|line \d+, col \d+`).ReplaceAllString(why, "_")
	why = regexp.MustCompile(`\ba u?int\d* |\ba _? ?`).ReplaceAllString(why, "a ")
	return why[:min(len(why), 90)]
}

// A program is one caller and leaves one state, so the check has one answer:
// the rule holds, or its opposite does. It may stop or refuse, and says so. The reasons
// are counted, so that a needless one shows.
func TestTheModelComputesWithIntegersAsGoDoes(t *testing.T) {
	// The check comes first, so the test skips or fails where there is none.
	go2tla.Scenario[*state]{
		Setup: fresh, Actors: map[string]func(*state){"a": func(b *state) { b.ok = true }}, Rules: map[string]func(*state) bool{"Rule": always},
	}.Verify(t, "")
	var mu sync.Mutex
	verdicts, reasons := map[string]int{}, map[string]int{}
	t.Run("programs", func(t *testing.T) {
		for _, p := range programs {
			t.Run(p.name, func(t *testing.T) {
				t.Parallel()
				holds, panicked := inGo(p)
				rules := []func(*state) bool{always, never}
				if p.plain != nil {
					rules = []func(*state) bool{p.holds, p.breaks}
				}
				for i, rule := range rules {
					got, why := check(t, p, rule)
					want := "violated"
					if panicked != nil {
						want = "panic"
					} else if holds == (i == 0) {
						want = "pass"
					}
					mu.Lock()
					verdicts[got]++
					if why != "" {
						reasons[reason(why)]++
					}
					mu.Unlock()
					if got != want && got != "stopped" && got != "refused" {
						t.Errorf("rule %d: the check says %s and Go %s: %s", i, got, want, why)
					}
					// An integer has one form. A small one in the form of a
					// large one is no key of a map, and a state of its own.
					if m := regexp.MustCompile(`reads (-?\d+), an integer past`).FindStringSubmatch(why); m != nil {
						if _, err := strconv.ParseInt(m[1], 10, 32); err == nil {
							t.Errorf("rule %d: the check stops at %s as if it were past 32 bits", i, m[1])
						}
					}
				}
			})
		}
	})
	var why strings.Builder
	for _, r := range slices.SortedFunc(maps.Keys(reasons), func(a, b string) int { return reasons[b] - reasons[a] }) {
		fmt.Fprintf(&why, "\n%5d  %s", reasons[r], r)
	}
	t.Logf("%d programs, verdicts %v, stopped by%s", len(programs), verdicts, why.String())
	if verdicts["stopped"]+verdicts["refused"] > len(programs) {
		t.Error("more than half of the checks stop, so this test shows little")
	}
}
