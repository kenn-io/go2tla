package oneway

import (
	"os"
	"runtime"
	"strings"
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

type states = map[string]func(*sale) bool

func bobRefused(s *sale) bool { return go2tla.Done("Bob") && !s.bob }
func bothServed(s *sale) bool { return s.ann && s.bob }

const neverRefused = head + "  shelf.go:27:5  s.left == 0  is never true\n"

// Reached and the conditions that went one way each ask the checker for an
// answer of their own after one search. Each has to be right whatever the
// other says.
func TestBesideTheStatesACheckHasToReach(t *testing.T) {
	for name, tc := range map[string]struct {
		setup   func() *sale
		reached states
		logged  string
		fails   bool
	}{
		"reached, both ways": {one, states{"BobRefused": bobRefused}, "", false},
		"reached, one way":   {five, states{"BothServed": bothServed}, neverRefused, false},
		"missed, both ways":  {one, states{"BothServed": bothServed, "BobRefused": bobRefused}, "", true},
		// The list says why no order refuses Bob.
		"missed, one way": {five, states{"BobRefused": bobRefused, "BothServed": bothServed}, neverRefused, true},
	} {
		t.Run(name, func(t *testing.T) {
			check := reserving(tc.setup)
			check.Reached = tc.reached
			if got, failed := verify(t, check); failed != tc.fails || got != tc.logged {
				t.Errorf("want failed %v and %q, got %v and %q", tc.fails, tc.logged, failed, got)
			}
		})
	}
}

// Losing one answer must not hide or change the other.
func TestOneOfTwoAnswersIsMissing(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in for the checker is a shell script")
	}
	real := scenariotest.Checker(t)
	check := reserving(five)
	check.Reached = states{"BothServed": bothServed}
	for marker, tc := range map[string]struct {
		logged string
		fails  bool
	}{
		"GoOneWay":  {"missing or cannot be read", false},
		"GoReached": {"s.left == 0  is never true", true},
	} {
		t.Run(marker, func(t *testing.T) {
			fake := t.TempDir() + "/everystate"
			script := "#!/bin/sh\nout=$('" + real + "' \"$@\")\ncode=$?\nprintf '%s\\n' \"$out\" | grep -v '^<< *\"" + marker + "\"'\nexit $code\n"
			if err := os.WriteFile(fake, []byte(script), 0o700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("EVERYSTATE_BIN", fake)
			if got, failed := verify(t, check); failed != tc.fails || !strings.Contains(got, tc.logged) {
				t.Errorf("want failed %v and %q, got %v and %q", tc.fails, tc.logged, failed, got)
			}
		})
	}
}
