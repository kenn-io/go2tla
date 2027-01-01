package anyfill

import (
	"testing"

	"go.kenn.io/go2tla/internal/scenariotest"
)

// The any decode is given always holds a *config, so json.Unmarshal fills
// the config: it keeps its value, or takes its zero value or one whose
// every field takes a made-up value, which may be any number.
func TestAnAnyOfOneTypeIsFilled(t *testing.T) {
	small := func(s *store) bool { return s.conf.Port == 5 || s.conf.Port == 0 || s.conf.Port == -1 }
	scenariotest.Breaks(t, fresh, (*store).load, "Small", small)
	kept := func(s *store) bool { return !s.done || s.conf.Port == 5 }
	scenariotest.Breaks(t, fresh, (*store).load, "Kept", kept)
	notMinus := func(s *store) bool { return s.conf.Port != -1 }
	scenariotest.Breaks(t, fresh, (*store).load, "NotMinus", notMinus)
}

// An any that two callers give pointers of two types is filled as the
// type it holds where the call runs: each struct keeps its value, or takes
// its zero value or a made-up one.
func TestAnAnyOfTwoTypesIsFilled(t *testing.T) {
	small := func(s *store) bool {
		return (s.conf.Port == 5 || s.conf.Port == 0 || s.conf.Port == -1) && (s.other.Size == 0 || s.other.Size == -1)
	}
	scenariotest.Breaks(t, fresh, (*store).loadBoth, "Small", small)
	otherKept := func(s *store) bool { return !s.done || s.other.Size == 0 }
	scenariotest.Breaks(t, fresh, (*store).loadBoth, "OtherKept", otherKept)
	confKept := func(s *store) bool { return !s.done || s.conf.Port == 5 }
	scenariotest.Breaks(t, fresh, (*store).loadBoth, "ConfKept", confKept)
}

// An any one caller gives a value that is no pointer is refused, and so is
// one the function assigns.
func TestAnAnyTheCheckCannotTellIsRefused(t *testing.T) {
	for _, run := range []func(*store){(*store).loadByValue, (*store).loadRedirected} {
		scenariotest.Refused(t, scenariotest.One(fresh, run, "Any", func(*store) bool { return true }),
			"json.Unmarshal is outside the package the check reads, and is given dst, a any, which json.Unmarshal writes into, and the check cannot tell what the any holds")
	}
}

// A function used as a value has callers the check cannot list. A call
// through the value ends the check where it runs the function, as for any
// function a call through a value cannot read.
func TestAnAnyOfAFunctionValueEndsTheCheck(t *testing.T) {
	scenariotest.UnfinishedBecause(t, scenariotest.One(fresh, (*store).loadThroughValue, "Any", func(s *store) bool { return true }),
		"the check cannot tell what the any holds")
}

// Where the any holds another type than every call the check found gives
// it, as through an interface the check does not count, the check ends.
func TestAnAnyOfAnotherTypeEndsTheCheck(t *testing.T) {
	scenariotest.UnfinishedBecause(t, scenariotest.One(fresh, (*store).loadDispatched, "Any", func(s *store) bool { return true }),
		"holds a type other than *anyfill.config")
}
