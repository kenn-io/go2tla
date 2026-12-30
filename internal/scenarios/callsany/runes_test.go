package callsany

import (
	"fmt"
	"strings"
	"testing"
	"unicode"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

// A predicate that only compares its rune with constants, and asks
// unicode or another such predicate of the package, reads: the call's
// result is made up, so either answer may come back.
func TestARunePredicateReads(t *testing.T) {
	for _, run := range []func(*words){(*words).hasControl, (*words).hasOther, (*words).firstControl, (*words).lastOther} {
		w := newWords()
		run(w)
		if !w.found || !w.done {
			t.Fatalf("Go finds no rune in %q", w.name)
		}
		scenariotest.Verify(t, newWords, run, "Done", func(w *words) bool { return !modelcheck.Done("a") || w.done })
		// Go finds one here, but the check reads no rune of the name.
		scenariotest.Breaks(t, newWords, run, "NotFound", func(w *words) bool { return !modelcheck.Done("a") || !w.found })
		scenariotest.Breaks(t, newWords, run, "Found", func(w *words) bool { return !modelcheck.Done("a") || w.found })
	}
}

// A predicate that writes to the box or to the package, reads a value the
// box holds, as a set of runes to look in, or may stop the program, is refused, and so is one of the
// package a stub stands in for.
func TestARunePredicateThatDoesMoreIsRefused(t *testing.T) {
	const want = "which the call may run, and the check does not follow"
	for _, run := range []func(*words){(*words).countRunes, (*words).countVia, (*words).hasBelow, (*words).hasListed, (*words).hasDivided} {
		scenariotest.Refused(t, scenariotest.One(newWords, run, "Any", func(*words) bool { return true }), want)
	}
	// A literal that wraps a function a stub stands in for is refused too:
	// the check would run neither the literal nor the stub.
	wrapped := scenariotest.One(newWords, (*words).hasControlWrapped, "Any", func(*words) bool { return true })
	if _, err := wrapped.Generate("X"); err != nil {
		t.Fatalf("without a stub, want the wrapped predicate read, got: %v", err)
	}
	wrapped.Stubs = map[string]any{"unicode.IsControl": func(rune) bool { return true }}
	scenariotest.Refused(t, wrapped, want)
	// So is one that names the function with its type argument.
	zero := scenariotest.One(newWords, (*words).hasZero, "Any", func(*words) bool { return true })
	if _, err := zero.Generate("X"); err != nil {
		t.Fatalf("without a stub, want the generic call read, got: %v", err)
	}
	zero.Stubs = map[string]any{"cmp.Compare": func(rune, rune) int { return 0 }}
	scenariotest.Refused(t, zero, want)
	stubbed := scenariotest.One(newWords, (*words).hasOther, "Any", func(*words) bool { return true })
	stubbed.Stubs = map[string]any{"alphanumeric": func(rune) bool { return true }}
	scenariotest.Refused(t, stubbed, want)
}

func (w *words) nextName() string {
	w.seen++
	return w.name
}

func TestRunePredicatesAgreeWithGo(t *testing.T) {
	scenariotest.AsGo(t, newWords, map[string]func(*words){
		"ContainsFunc evaluates the name once": func(w *words) {
			_ = strings.ContainsFunc(w.nextName(), unicode.IsControl)
		},
		"IndexFunc skips the name after a failed guard": func(w *words) {
			w.found = w.done && strings.IndexFunc(w.nextName(), control) >= 0
		},
		"LastIndexFunc evaluates the name once per call": func(w *words) {
			for range 2 {
				_ = strings.LastIndexFunc(w.nextName(), func(r rune) bool { return !alphanumeric(r) })
			}
		},
	}, func(w *words) string {
		return fmt.Sprintf(`Box["seen"] = %d`, w.seen)
	})
}
