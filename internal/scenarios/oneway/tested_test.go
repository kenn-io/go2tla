package oneway

import (
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"go.kenn.io/go2tla"
)

func oneLeft() *shop {
	s := &shop{limit: 1, open: true, byN: map[int]int{}, level: &atomic.Int64{}}
	s.flag = &s.strict
	return s
}
func twoLeft() *shop { return &shop{limit: 2} }
func soldOut() *shop { return &shop{sold: 1, limit: 1} }

func shops(setup func() *shop, run func(*shop), rule func(*shop) bool) go2tla.Scenario[*shop] {
	return go2tla.Scenario[*shop]{
		Setup:  setup,
		Actors: map[string]func(*shop){"a": run, "b": run},
		Rules:  map[string]func(*shop) bool{"R": rule},
	}
}

func overAndOpen(s *shop) bool {
	if s.sold > s.limit && s.open {
		return false
	}
	return true
}

func overThenOpen(s *shop) bool {
	if s.sold > s.limit {
		if s.open {
			return false
		}
	}
	return true
}

func inLimit(s *shop) bool { return s.sold <= s.limit }

func between(s *shop) bool { return s.sold >= 0 && s.sold <= s.limit }

func onlyOneHolds(*leases) bool {
	for _, a := range go2tla.All[*lease]() {
		for _, b := range go2tla.All[*lease]() {
			if a != b && a.id == b.id && a.held && b.held {
				return false
			}
		}
	}
	return true
}

func bothTake(run func(*leases)) go2tla.Scenario[*leases] {
	return go2tla.Scenario[*leases]{
		Setup:  func() *leases { return &leases{} },
		Actors: map[string]func(*leases){"a": run, "b": run},
		Rules:  map[string]func(*leases) bool{"R": onlyOneHolds},
	}
}

func gates(b func(*gate), rule func(*gate) bool) go2tla.Scenario[*gate] {
	return go2tla.Scenario[*gate]{
		Setup:  func() *gate { return &gate{ch: make(chan struct{}, 1), strict: true} },
		Actors: map[string]func(*gate){"a": (*gate).opens, "b": b},
		Rules:  map[string]func(*gate) bool{"R": rule},
	}
}

// inOrder and sameAnswer rest on which callers are done, which changes, and on
// a flag that does not.
func inOrder(g *gate) bool { return !(g.strict && go2tla.Done("b") && !go2tla.Done("a")) }

func sameAnswer(g *gate) bool { return !go2tla.Done("b") || g.lax != go2tla.Done("a") }

// Each rule here is at work: a small mistake in the code breaks it. The log
// must not name it.
func TestARuleThatIsAtWorkIsNotNamed(t *testing.T) {
	for name, tc := range map[string]struct{ holds, breaks go2tla.Scenario[*shop] }{
		// The first condition is what the lock is there to prevent.
		"what is forbidden comes first":  {shops(oneLeft, (*shop).sell, overAndOpen), shops(oneLeft, (*shop).sellInTwoSteps, overAndOpen)},
		"what is forbidden is around":    {shops(oneLeft, (*shop).sell, overThenOpen), shops(oneLeft, (*shop).sellInTwoSteps, overThenOpen)},
		"a count that starts at a limit": {shops(soldOut, (*shop).try, inLimit), shops(soldOut, (*shop).tryAndKeep, inLimit)},
	} {
		t.Run(name, func(t *testing.T) {
			if got := text(t, tc.holds); strings.Contains(got, untested) {
				t.Errorf("got %s", got)
			}
			tc.breaks.ExpectViolation(t, "R")
		})
	}
	t.Run("two that hold one number", func(t *testing.T) {
		if got := text(t, bothTake((*leases).take)); got != "" {
			t.Errorf("got %s", got)
		}
		bothTake((*leases).takeInTwoSteps).ExpectViolation(t, "R")
	})
	t.Run("callers that are done", func(t *testing.T) {
		if got := text(t, gates((*gate).waits, inOrder)); got != "" {
			t.Errorf("got %s", got)
		}
		gates((*gate).hurries, inOrder).ExpectViolation(t, "R")
	})
	t.Run("a flag beside a caller that is done", func(t *testing.T) {
		if got := text(t, gates((*gate).waits, sameAnswer)); got != "" {
			t.Errorf("got %s", got)
		}
		gates((*gate).hurries, sameAnswer).ExpectViolation(t, "R")
	})
}

func brokenAtTheEnd(p *pool) bool { return !(p.broken && go2tla.Done("a")) }

func soldOnce(s *sale) bool { return !(s.ann && s.bob) }

// A flag that never held is named only where no caller has code that sets it.
func TestAFlagThatNeverHolds(t *testing.T) {
	check := reserving(func() *sale { return &sale{shelf: newShelf(0)} })
	check.Rules = map[string]func(*sale) bool{"SoldOnce": soldOnce}
	if got := text(t, check); strings.Contains(got, untested) {
		t.Errorf("got %s", got)
	}
	delete(check.Actors, "Ann")
	got := text(t, check)
	if want := untested + "  s.ann  is false wherever the rule reads it here, and no caller sets it | SoldOnce  X  never came to  s.bob (L)\n"; !strings.HasPrefix(got, want) {
		t.Errorf("got\n%swant\n%s", got, want)
	}
	// A flag that marks a fault is what the rule is about.
	if got := text(t, jobs((*pool).runApart, brokenAtTheEnd)); got != "" {
		t.Errorf("got %s", got)
	}
}

// A count that is 0 is at the edge of >= 0, and far from the limit.
func TestALowerBoundIsAtItsEdge(t *testing.T) {
	want := untested + "  s.sold  is 0 wherever the rule reads it here, though the code writes it at  X, X | R  X  s.sold <= s.limit\n"
	if got := text(t, shops(twoLeft, (*shop).sellAndRefund, between)); got != want {
		t.Errorf("got\n%swant\n%s", got, want)
	}
	shops(twoLeft, (*shop).refundTwice, between).ExpectViolation(t, "R")
}

// The code would set each of these with another argument, so the log does not
// say that nobody does, however the code writes it.
func TestWhatTheCodeWouldSetIsNotNobodys(t *testing.T) {
	for name, tc := range map[string]struct {
		small, large func(*shop)
		rule         func(*shop) bool
	}{
		"through a copy of a map": {
			func(s *shop) { s.copies(1) },
			func(s *shop) { s.copies(9) },
			func(s *shop) bool { return s.byN[1] == 0 },
		},
		"through a copy of a pointer": {
			func(s *shop) { s.copies(1) },
			func(s *shop) { s.copies(9) },
			func(s *shop) bool { return s.level.Load() == 0 },
		},
		"through a pointer to it": {
			func(s *shop) { s.through(1) },
			func(s *shop) { s.through(9) },
			func(s *shop) bool { return !s.strict },
		},
		"with all of its struct": {
			func(s *shop) { s.resize(1) },
			func(s *shop) { s.resize(9) },
			func(s *shop) bool { return s.size.hits < 4 },
		},
	} {
		t.Run(name, func(t *testing.T) {
			if got := text(t, shops(oneLeft, tc.small, tc.rule)); strings.Contains(got, untested) {
				t.Errorf("got %s", got)
			}
			shops(oneLeft, tc.large, tc.rule).ExpectViolation(t, "R")
		})
	}
	// Control: with code that sets none of them, the log does say it.
	got := text(t, shops(oneLeft, (*shop).sell, func(s *shop) bool { return s.size.hits < 4 }))
	if want := untested + "  s.size.hits  is 0 wherever the rule reads it here, and no caller sets it | R  X  s.size.hits < 4\n"; got != want {
		t.Errorf("got\n%swant\n%s", got, want)
	}
}

// The log follows no duration, so it cannot say that a condition that reads
// one had only fixed values.
func TestAConditionWithAValueNotFollowedIsLeftOut(t *testing.T) {
	rule := func(s *shop) bool { return s.strict == (s.wait > time.Second) }
	if got := text(t, shops(oneLeft, func(s *shop) { s.waits(time.Millisecond) }, rule)); got != "" {
		t.Errorf("got %s", got)
	}
	shops(oneLeft, func(s *shop) { s.waits(time.Second) }, rule).ExpectViolation(t, "R")
}

// Of two pools the busy one has no room and the idle one has. The log cannot
// tell which limit goes with which count, so it says nothing.
func TestALimitOfAnotherObjectIsNotTheLimit(t *testing.T) {
	check := go2tla.Scenario[*halls]{
		Setup: func() *halls {
			h := newHalls()
			h.right.limit = 0
			return h
		},
		Actors: map[string]func(*halls){"a": (*halls).busyRight},
		Rules: map[string]func(*halls) bool{"R": func(*halls) bool {
			for _, p := range go2tla.All[*pool]() {
				if p.running > p.limit {
					return false
				}
			}
			return true
		}},
	}
	if got := text(t, check); got != "" {
		t.Errorf("got %s", got)
	}
}

// Two rules that read the count of different pools do not share the places
// that write it.
func TestLoopsOverDifferentObjectsDoNotShareALine(t *testing.T) {
	check := go2tla.Scenario[*halls]{
		Setup:  newHalls,
		Actors: map[string]func(*halls){"a": (*halls).busyRight, "b": func(h *halls) { h.left.run() }},
		Rules:  map[string]func(*halls) bool{"Left": leftInLoop, "Right": rightInLoop},
	}
	each := "  p.running  is 0 wherever the rule reads it here, though the code writes it at  X, X | "
	if got, want := text(t, check), untested+each+"Left  X  p.running > 1\n"+each+"Right  X  p.running > 1\n"; got != want {
		t.Errorf("got\n%swant\n%s", got, want)
	}
}

// Two branches read one count by two names. What the log records in one may not
// use the variable of the other.
func TestAVariableOfOneBranch(t *testing.T) {
	check := shops(twoLeft, (*shop).sellAndRefund, func(s *shop) bool {
		if s.open {
			p := s
			return p.sold <= 2
		} else {
			return s.sold <= 2
		}
	})
	check.Actors["b"] = func(s *shop) {
		s.mu.Lock()
		s.open = true
		s.mu.Unlock()
	}
	if got := text(t, check); got != "" {
		t.Errorf("got %s", got)
	}
}

// Each condition keeps the value that explains it.
func TestEachConditionHasItsOwnCause(t *testing.T) {
	check := jobs((*pool).run, func(p *pool) bool { return !p.paused && !p.closed })
	want := untested + "  p.paused  is false wherever the rule reads it here, and no caller sets it | R  X  p.paused\n" +
		"  p.closed  is false wherever the rule reads it here, and no caller sets it | R  X  p.closed\n"
	if got := text(t, check); got != want {
		t.Errorf("got\n%swant\n%s", got, want)
	}
}

func anyDeskBelow(p *pool) bool {
	if p.closed {
		return true
	} else if p.limit == 2 {
		return true
	}
	for _, c := range go2tla.All[*pool]() {
		if c.running < 0 {
			return false
		}
	}
	return true
}

// The rule never comes to the loop, so the log does not say that the loop has
// no object. There is one.
func TestALoopBehindAnElseIsNotEmpty(t *testing.T) {
	if got := text(t, jobs((*pool).run, anyDeskBelow)); strings.Contains(got, "is empty") {
		t.Errorf("got %s", got)
	}
}

// A variable that holds a comparison is no flag. Where the shop is wrong the
// rule fails at its first condition.
func TestAComparisonInAVariableIsNoFlag(t *testing.T) {
	rule := func(s *shop) bool {
		over := s.sold > 0
		return !(over && s.open)
	}
	if got := text(t, shops(oneLeft, (*shop).sellAndRefund, rule)); got != "" {
		t.Errorf("got %s", got)
	}
	shops(oneLeft, (*shop).tryAndKeep, rule).ExpectViolation(t, "R")
}

func busyFirst(s *shop) bool {
	if s.strict {
		return true
	}
	return s.sold < 2
}

func soldIfOpen(s *shop) bool { return s.sold <= s.limit || !s.open }

func soldThenOpen(s *shop) bool {
	fits := s.sold <= s.limit
	if fits {
		return true
	}
	return !s.open
}

// A condition in front hides states from the rest of the rule, or is at its
// edge. Each of these rules breaks with a small mistake in the code.
func TestARuleBehindAConditionThatWorks(t *testing.T) {
	for name, tc := range map[string]struct {
		holds, breaks func(*shop)
		rule          func(*shop) bool
	}{
		"a count that moves while it is hidden": {(*shop).stockTake, (*shop).stockTakeLetsGo, busyFirst},
		"a limit in front, at its edge":         {(*shop).sell, (*shop).tryAndKeep, soldIfOpen},
		"a limit in a return, at its edge":      {(*shop).sell, (*shop).tryAndKeep, soldThenOpen},
	} {
		t.Run(name, func(t *testing.T) {
			check := shops(oneLeft, tc.holds, tc.rule)
			broken := shops(oneLeft, tc.breaks, tc.rule)
			if name == "a count that moves while it is hidden" {
				// One caller takes stock.
				delete(check.Actors, "b")
				delete(broken.Actors, "b")
			}
			if got := text(t, check); strings.Contains(got, untested) {
				t.Errorf("got %s", got)
			}
			broken.ExpectViolation(t, "R")
		})
	}
	// At its edge from the start, with a count that goes up and down.
	if got := text(t, shops(soldOutAndOpen, (*shop).sellAndRefund, soldIfOpen)); got != "" {
		t.Errorf("got %s", got)
	}
}

func currentInLoop(b *belt) bool {
	for _, i := range go2tla.All[*item]() {
		if i == b.current && i.n > 1 {
			return false
		}
	}
	return true
}

func currentIsFirst(b *belt) bool {
	if b.first == b.current {
		return b.first.n < 2
	}
	return true
}

func itself(i *item) bool { return i.self != i || i.n < 2 }

// A comparison of two pointers picks an object for as long as the one it asks
// for stays the same. Here it changes, and hides what the count does.
func TestAPointerThatChangesHidesStates(t *testing.T) {
	belts := func(rule func(*belt) bool) go2tla.Scenario[*belt] {
		return go2tla.Scenario[*belt]{
			Setup: func() *belt {
				first := &item{}
				return &belt{first: first, current: first, other: &item{}}
			},
			Actors: map[string]func(*belt){"a": (*belt).loads},
			Rules:  map[string]func(*belt) bool{"R": rule},
		}
	}
	for name, rule := range map[string]func(*belt) bool{"in a loop": currentInLoop, "by two fields": currentIsFirst} {
		if got := text(t, belts(rule)); got != "" {
			t.Errorf("%s: got %s", name, got)
		}
	}
	got := text(t, go2tla.Scenario[*item]{
		Setup: func() *item {
			i := &item{}
			i.self = i
			return i
		},
		Actors: map[string]func(*item){"a": (*item).leaves},
		Rules:  map[string]func(*item) bool{"R": itself},
	})
	if got != "" {
		t.Errorf("the object the rule is about: got %s", got)
	}
}

func soldOutAndOpen() *shop { return &shop{sold: 1, limit: 1, open: true} }

func noneHeldYet(d *leases) bool {
	if d.next > 0 {
		return true
	}
	for _, l := range go2tla.All[*lease]() {
		if l.held {
			return false
		}
	}
	return true
}

// There is a lease once the number is up, which the rule does not look for.
func TestALoopWithAnObjectLaterIsNotEmpty(t *testing.T) {
	check := bothTake((*leases).take)
	check.Rules = map[string]func(*leases) bool{"R": noneHeldYet}
	if got := text(t, check); got != "" {
		t.Errorf("got %s", got)
	}
}

func inTwoPlaces(s *step) bool {
	for _, o := range go2tla.All[*step]() {
		if o.name == "" && s.n > 1 {
			return false
		}
	}
	if s.swapped {
		return s.n < 3
	}
	return s.n < 3
}

// A line is about one place. The same condition may be read in one and never
// reached in the other.
func TestTheSameConditionInTwoPlaces(t *testing.T) {
	want := untested + "  s.name  never changes wherever the rule reads it here, and no caller sets it | R  X  never came to  s.n > 1 (L)\n" +
		"  s.swapped  is false wherever the rule reads it here, and no caller sets it | R  X  never came to  s.n < 3 (L)\n" +
		"  s.n  is 0 wherever the rule reads it here, though the code writes it at  X, X | R  X  s.n < 3\n"
	want = strings.Replace(want, "s.name", "o.name", 1)
	if got := text(t, stepping((*step).both, stepRules{"R": inTwoPlaces})); got != want {
		t.Errorf("got\n%swant\n%s", got, want)
	}
}

func keepsItsHits() *shop {
	s := &shop{}
	s.hits = &s.size.hits
	return s
}

func readsACopy(s *shop) bool {
	size := s.size
	return size.hits < 4
}

// The shop keeps a pointer to the hits, and the rule reads them from a copy.
func TestAFieldWithAnAddressInACopy(t *testing.T) {
	check := shops(keepsItsHits, func(s *shop) { s.hit(1) }, readsACopy)
	if got := text(t, check); strings.Contains(got, untested) {
		t.Errorf("got %s", got)
	}
	check.Actors["b"] = func(s *shop) { s.hit(9) }
	check.ExpectViolation(t, "R")
}

func TestANilPointerIsNil(t *testing.T) {
	want := untested + "  g.child  is nil wherever the rule reads it here, and no caller sets it | R  X  never came to  g.child.n <= 1 (L)\n"
	rule := func(g *gauge) bool { return g.child == nil || g.child.n <= 1 }
	if got := text(t, gauged(bare, (*gauge).read, rule)); got != want {
		t.Errorf("got\n%swant\n%s", got, want)
	}
}

func withALiteral(p *pool) bool {
	if p.closed {
		x := func() int { return 1 }()
		if p.running > x {
			return false
		}
	}
	return true
}

// The log looks at a rule before the check refuses it.
func TestALiteralInARuleIsRefused(t *testing.T) {
	check := jobs((*pool).run, withALiteral)
	want := check.Check(t.Context())
	if got := verified(t, check); want == nil || got.why != want.Error() {
		t.Errorf("got %s\nwant %v", got.why, want)
	}
}

func doneInAVariable(p *pool) bool {
	done := go2tla.Done("a")
	return !(p.paused && done)
}

// Whether a caller is done says nothing of the state, by any name.
func TestDoneInAVariable(t *testing.T) {
	if got := text(t, jobs((*pool).run, doneInAVariable)); got != "" {
		t.Errorf("got %s", got)
	}
}

// A rule the check refuses says so once.
func TestARefusalIsSaidOnce(t *testing.T) {
	shared := &pool{}
	check := jobs((*pool).run, func(*pool) bool { return shared.running <= 1 })
	if got := verified(t, check); strings.Count(got.why, "tested_test.go:") != 1 {
		t.Errorf("got %s", got.why)
	}
}
