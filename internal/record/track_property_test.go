//go:build (linux && !android && (amd64 || arm64)) || (darwin && !ios && arm64) || (windows && (amd64 || arm64))

package record

import (
	"slices"
	"strconv"
	"testing"

	"hegel.dev/go/hegel"
)

func TestEveryLineGivesEachActorsCounter(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		text := hegel.Text().Alphabet("ABC123 \"\\\n☃").MaxSize(16)
		checkTrace(ht, "A"+hegel.Draw(ht, text), "B"+hegel.Draw(ht, text), hegel.Draw(ht, text))
	}, hegel.WithDatabase(t.TempDir()))
}

// Count ways forward in topological order, independently of the tracker's
// search from the last probe. Parallel edges are distinct executions.
func TestProbeDeterminesOnePath(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		n := hegel.Draw(ht, hegel.Integers(1, 10))
		var steps []Step
		var ways [11]int
		var paths [11][]string
		ways[1] = 1
		for from := 1; from < n; from++ {
			for _, to := range hegel.Draw(ht, hegel.Lists(hegel.Integers(from+1, n)).MaxSize(4)) {
				name := "step" + strconv.Itoa(len(steps))
				steps = append(steps, Step{Action: name, From: from, To: to})
				ways[to] += ways[from]
				if ways[from] == 1 {
					paths[to] = append(slices.Clone(paths[from]), name)
				}
			}
		}
		plan := unlockPlan(n, steps...)
		check := func(op string, count int, path []string, step string) {
			switch count {
			case 0:
				checkUnlock(ht, plan, op, "mismatch")
			case 1:
				checkUnlock(ht, plan, op, "", append(path, step)...)
			default:
				checkUnlock(ht, plan, op, "ambiguous")
			}
		}
		check("before", ways[n], paths[n], "Unlock")

		// A single probe can stand for steps at different counters or
		// distinct steps at the same counter. Duplicate IDs add no path.
		pc := hegel.Draw(ht, hegel.Integers(1, n))
		a := &plan.Actors[0]
		a.Marks[0].Steps = []int{len(steps), len(a.Steps), len(steps)}
		a.Steps = append(a.Steps, Step{Action: "other", From: pc, To: 0})
		if ways[n] == 0 {
			check("after", ways[pc], paths[pc], "other")
		} else {
			check("after", ways[n]+ways[pc], paths[n], "Unlock")
		}
	}, hegel.WithDatabase(t.TempDir()))
}

// A fallthrough reaches the same body without evaluating any of its
// comparisons, even if one of them would have matched.
func TestSwitchProbePaths(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		n := hegel.Draw(ht, hegel.Integers(2, 20))
		checkCasePaths(ht, n, hegel.Draw(ht, hegel.Integers(1, n)))
	}, hegel.WithDatabase(t.TempDir()))
}

func TestOnlyRootEntryCounts(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		checkRootEntry(ht, hegel.Draw(ht, hegel.Integers(0, 20)))
	}, hegel.WithDatabase(t.TempDir()))
}

func TestLoopProbePaths(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		checkLoop(ht, hegel.Draw(ht, hegel.Integers(0, 32)))
	}, hegel.WithDatabase(t.TempDir()))
}

func TestProbesFollowTheirCallFrame(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		checkFrames(ht, hegel.Draw(ht, hegel.Lists(hegel.Booleans()).MinSize(1).MaxSize(12)))
	}, hegel.WithDatabase(t.TempDir()))
}
