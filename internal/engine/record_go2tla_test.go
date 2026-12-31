package go2tla

import (
	"context"
	"fmt"
	"go/ast"
	"maps"
	"slices"
	"testing"

	"go.kenn.io/go2tla/internal/extract"
)

// namedScenario is a SourceScenario whose rules and stubs are named too.
// A package that go2tla imports cannot import go2tla, so its test files
// declare the functions of a check, and a test here names them.
type namedScenario struct {
	SourceScenario
	rules, stubs map[string]string
}

func (n namedScenario) read(ctx context.Context) (*scenario, error) {
	s, err := n.SourceScenario.read(ctx)
	if err != nil {
		return nil, err
	}
	declared := map[string]ast.Node{}
	for _, f := range s.src.files {
		for _, decl := range f.Decls {
			if fn, ok := decl.(*ast.FuncDecl); ok && fn.Recv == nil {
				declared[fn.Name.Name] = fn
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(n.rules)) {
		s.rules = append(s.rules, extract.GoRule{Name: name, Func: declared[n.rules[name]]})
	}
	for _, name := range slices.Sorted(maps.Keys(n.stubs)) {
		s.stubs = append(s.stubs, extract.Stub{Name: name, Func: declared[n.stubs[name]]})
	}
	for _, r := range s.rules {
		if r.Func == nil {
			return nil, fmt.Errorf("%s: no function for the rule %s", n.File, r.Name)
		}
	}
	for _, stub := range s.stubs {
		if stub.Func == nil {
			return nil, fmt.Errorf("%s: no function for the stub of %s", n.File, stub.Name)
		}
	}
	return s, nil
}

func (n namedScenario) verify(t *testing.T) {
	t.Helper()
	verifyScenario(t, n, "", nil)
}

func (n namedScenario) expectViolation(t *testing.T, rule string) {
	t.Helper()
	t.Log(expectScenarioViolation(t, n, "", rule, nil))
}

// recorder is the session that Conform records a run with: play gives two
// actors their turns while another goroutine passes a probe. Here go2tla
// reads its own code, and a fault in it could hide one there, so
// internal/record/session_test.go runs the same code without it.
func recorder(timer string, rules map[string]string) namedScenario {
	return namedScenario{
		SourceScenario: SourceScenario{
			File: "internal/record/session_go2tla_test.go", Setup: "newRecording",
			Actors: map[string]string{"Recorder": "playOrder", "Elsewhere": "probeElsewhere"},
		},
		rules: rules,
		stubs: map[string]string{
			"time.NewTimer": timer, "time.Timer.Stop": "stopStub",
			"session.perform": "performStub", "goroutine": "goroutineStub",
			"Tracker.Event": "eventStub", "Tracker.Returned": "returnedStub", "Tracker.Finish": "finishStub",
			"slices.Clip": "clipStub",
		},
	}
}

// The time a turn may take can run out at any point of it.
func TestGo2tlaRecorderTurns(t *testing.T) {
	rules := map[string]string{
		"OnlyTheTurnRecords": "onlyTheTurnRecords",
		"NothingAfterTheEnd": "nothingAfterTheEnd",
		"AllOrAFailure":      "allOrAFailure",
	}
	recorder("anyTimer", rules).verify(t)

	for claim, fn := range map[string]string{
		"NoStopLosesToTheTimer": "noStopLosesToTheTimer",
		"NoActorOutlivesTheRun": "noActorOutlivesTheRun",
	} {
		recorder("anyTimer", map[string]string{claim: fn}).expectViolation(t, claim)
	}

	for _, control := range []struct{ rule, actor, fn string }{
		{"OnlyTheTurnRecords", "Recorder", "playOnRegardless"},
		{"AllOrAFailure", "Recorder", "playTurnsAlone"},
		{"NothingAfterTheEnd", "Recorder", "playUntaken"},
		{"OnlyTheTurnRecords", "Elsewhere", "probeAsTheActor"},
	} {
		t.Run(control.fn+"/"+control.rule, func(t *testing.T) {
			check := recorder("anyTimer", map[string]string{control.rule: rules[control.rule]})
			check.Actors[control.actor] = control.fn
			check.expectViolation(t, control.rule)
		})
	}
}

// With no limit on a turn, one that could not end would be a deadlock.
func TestGo2tlaRecorderEndsWithoutItsTimer(t *testing.T) {
	check := recorder("neverTimer", map[string]string{"NeverFails": "neverFails", "AllOrAFailure": "allOrAFailure"})
	check.verify(t)

	check.Actors["Recorder"] = "playPastTheEnd"
	check.expectViolation(t, "")

	// Only the timer makes a run of these two fail.
	recorder("anyTimer", map[string]string{"NeverFails": "neverFails"}).expectViolation(t, "NeverFails")
}
