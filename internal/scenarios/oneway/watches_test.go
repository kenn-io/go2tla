package oneway

import (
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

func gauged(setup func() *gauge, call func(*gauge), rule func(*gauge) bool) go2tla.Scenario[*gauge] {
	return go2tla.Scenario[*gauge]{
		Setup:  setup,
		Actors: map[string]func(*gauge){"a": call},
		Rules:  map[string]func(*gauge) bool{"R": rule},
	}
}

func bare() *gauge { return &gauge{} }
func fitted() *gauge {
	return &gauge{level: &atomic.Int64{}, child: &entry{n: 2}, byN: map[int]int{2: 0}}
}

func levelOK(g *gauge) bool { return g.level == nil || g.level.Load() >= 0 }

func keyOK(g *gauge) bool { return g.child == nil || g.byN[g.child.n] == 0 }

func childOK(g *gauge) bool {
	if g.child == nil {
		return true
	}
	n := g.child.n
	return n >= 0
}

// A rule asks whether a pointer is nil before it reads through it. The log
// follows what the rule reads in every state, and must not read through it
// either: a check that passes has to pass.
func TestWhatARuleGuardsIsNotReadWithoutTheGuard(t *testing.T) {
	for name, rule := range map[string]func(*gauge) bool{
		"an atomic behind a pointer": levelOK,
		"the key of a map entry":     keyOK,
		"a variable of the rule":     childOK,
	} {
		t.Run(name, func(t *testing.T) {
			for _, setup := range []func() *gauge{bare, fitted} {
				// A read that stopped the check would show as a second run.
				if got := text(t, gauged(setup, (*gauge).read, rule)); strings.Contains(got, "ran again") || strings.Contains(got, "cannot be read") {
					t.Errorf("got %s", got)
				}
			}
		})
	}
	// Control: the rule breaks once there is something to read.
	gauged(bare, (*gauge).fill, childOK).ExpectViolation(t, "R")
}

func newHalls() *halls {
	return &halls{left: &pool{limit: 2}, right: &pool{limit: 2}, east: counter{max: 2}, west: counter{max: 2}}
}

// A change of one count is none of another one with the same name.
func TestACountIsThatOfItsObject(t *testing.T) {
	check := go2tla.Scenario[*halls]{
		Setup:  newHalls,
		Actors: map[string]func(*halls){"a": (*halls).busyRight},
		Rules: map[string]func(*halls) bool{
			"Left":  func(h *halls) bool { return h.left.running <= h.left.limit },
			"Right": func(h *halls) bool { return h.right.running <= h.right.limit },
			"East":  func(h *halls) bool { return h.east.n <= h.east.max },
			"West":  func(h *halls) bool { return h.west.n <= h.west.max },
		},
	}
	want := untested + `  h.right.running  is 0 wherever the rule reads it here, though the code writes it at  X, X | Right  X  h.right.running <= h.right.limit
  h.west.n  is 0 wherever the rule reads it here, though the code writes it at  X, X | West  X  h.west.n <= h.west.max
`
	if got := text(t, check); got != want {
		t.Errorf("got\n%swant\n%s", got, want)
	}
}

// What Setup chose and nobody changes is no news.
func TestRulesOnValuesNobodySets(t *testing.T) {
	check := go2tla.Scenario[*halls]{
		Setup: func() *halls {
			h := newHalls()
			h.right.paused = true
			return h
		},
		Actors: map[string]func(*halls){"a": func(h *halls) {}},
		Rules: map[string]func(*halls) bool{
			"Left":  func(h *halls) bool { return !h.left.paused },
			"Right": func(h *halls) bool { return h.right.paused },
		},
	}
	want := untested + "  h.left.paused  is false wherever the rule reads it here, and no caller sets it | Left  X  h.left.paused\n"
	if got := text(t, check); got != want {
		t.Errorf("got\n%swant\n%s", got, want)
	}
}

// A loop that asks which pool it has before it reads the count did not read
// that of the other one.
func TestACountALoopSkipsIsNotTheOneThatChanges(t *testing.T) {
	check := go2tla.Scenario[*halls]{
		Setup:  newHalls,
		Actors: map[string]func(*halls){"a": (*halls).busyRight},
		Rules:  map[string]func(*halls) bool{"Left": leftInLoop, "Right": rightInLoop},
	}
	want := untested + "  p.running  is 0 wherever the rule reads it here, though the code writes it at  X, X | Right  X  p.running > 1\n"
	if got := text(t, check); got != want {
		t.Errorf("got\n%swant\n%s", got, want)
	}
}

func leftInLoop(h *halls) bool {
	for _, p := range go2tla.All[*pool]() {
		if p == h.left && p.running > 1 {
			return false
		}
	}
	return true
}

func rightInLoop(h *halls) bool {
	for _, p := range go2tla.All[*pool]() {
		if p == h.right && p.running > 1 {
			return false
		}
	}
	return true
}

// Two pools that both change have a line each, also where the rules give them
// one name.
func TestTwoPoolsOfOneNameDoNotShareALine(t *testing.T) {
	check := go2tla.Scenario[*halls]{
		Setup:  newHalls,
		Actors: map[string]func(*halls){"a": (*halls).busyRight, "b": func(h *halls) { h.left.run() }},
		Rules: map[string]func(*halls) bool{
			"Left": func(h *halls) bool {
				p := h.left
				return p.running <= 1
			},
			"Right": func(h *halls) bool {
				p := h.right
				return p.running <= 1
			},
		},
	}
	want := untested + `  p.running  is 0 wherever the rule reads it here, though the code writes it at  X, X | Left  X  p.running <= 1
  p.running  is 0 wherever the rule reads it here, though the code writes it at  X, X | Right  X  p.running <= 1
`
	if got := text(t, check); got != want {
		t.Errorf("got\n%swant\n%s", got, want)
	}
}

// A field is told by where it is declared.
func TestValuesOfOneNameDoNotShareALine(t *testing.T) {
	counts := go2tla.Scenario[*halls]{
		Setup: func() *halls {
			h := newHalls()
			h.meter = &meter{}
			return h
		},
		Actors: map[string]func(*halls){
			"a": func(h *halls) { h.left.run() },
			"b": func(h *halls) { h.meter.tick() },
		},
		Rules: map[string]func(*halls) bool{
			"Pools": func(h *halls) bool {
				for _, x := range go2tla.All[*pool]() {
					if x.running > 1 {
						return false
					}
				}
				return true
			},
			"Meters": func(h *halls) bool {
				for _, x := range go2tla.All[*meter]() {
					if x.running > 1 {
						return false
					}
				}
				return true
			},
		},
	}
	each := "  x.running  is 0 wherever the rule reads it here, though the code writes it at  X, X | "
	if got, want := text(t, counts), untested+each+"Meters  X  x.running > 1\n"+each+"Pools  X  x.running > 1\n"; got != want {
		t.Errorf("got\n%swant\n%s", got, want)
	}
}

// A limit that changes may come below the count, so the rule was tried.
func TestALimitThatChangesTestsTheRule(t *testing.T) {
	check := jobs((*pool).run, plain)
	check.Actors["c"] = func(p *pool) {
		p.mu.Lock()
		p.limit = 1
		p.mu.Unlock()
	}
	if got := text(t, check); got != "" {
		t.Errorf("got %s", got)
	}
}

type step struct {
	mu              sync.Mutex
	n, delta, by    int
	name, stamp     string
	active, swapped bool
	m               map[string]int
}

func (s *step) both() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.n++
	s.n--
	s.delta++
}

func (s *step) more() {
	s.both()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.delta++
}

func (s *step) adds() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.n += s.by
}

func (s *step) alias() {
	s.mu.Lock()
	defer s.mu.Unlock()
	m := s.m
	m["active"]++
	m["active"]--
}

func (s *step) stamps() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stamp = time.Now().Format(time.RFC3339)
}

func stepping(call func(*step), rules map[string]func(*step) bool) go2tla.Scenario[*step] {
	return go2tla.Scenario[*step]{
		Setup:  func() *step { return &step{name: "GoReached", m: map[string]int{"active": 0}} },
		Actors: map[string]func(*step){"a": call},
		Rules:  rules,
	}
}

type stepRules = map[string]func(*step) bool

// The log speaks of the condition that was not tried, and not of the other.
func TestAPartOfARuleIsNamedAsAPart(t *testing.T) {
	both := func(s *step) bool { return s.n < 2 && s.delta < 2 }
	const n = "  s.n  is 0 wherever the rule reads it here, though the code writes it at  X, X | "
	if got, want := text(t, stepping((*step).both, stepRules{"R": both})), untested+n+"R  X  s.n < 2\n"; got != want {
		t.Errorf("got\n%swant\n%s", got, want)
	}
	// It was put to the test: with one step more it breaks.
	stepping((*step).more, stepRules{"R": both}).ExpectViolation(t, "R")

	early := func(s *step) bool {
		if s.delta > 1 {
			return false
		}
		if !s.active {
			return true
		}
		return s.n < 2
	}
	if got, want := text(t, stepping((*step).both, stepRules{"R": early})), untested+"  s.active  is false wherever the rule reads it here, and no caller sets it | R  X  never came to  s.n < 2 (L)\n"; got != want {
		t.Errorf("got\n%swant\n%s", got, want)
	}
	stepping((*step).more, stepRules{"R": early}).ExpectViolation(t, "R")
}

// An entry of a map can be written through a copy of the map, which names no
// field, so the log does not say that nobody sets it.
func TestAnAliasIsNotNobody(t *testing.T) {
	idle := func(s *step) bool { return s.m["active"] == 0 }
	if got := text(t, stepping((*step).alias, stepRules{"R": idle})); got != "" {
		t.Errorf("got %s", got)
	}
}

// Adding nothing writes the count and does not change it.
func TestAddingNothingWrites(t *testing.T) {
	want := untested + "  s.n  is 0 wherever the rule reads it here, though the code writes it at  X | R  X  s.n <= 1\n"
	if got := text(t, stepping((*step).adds, stepRules{"R": func(s *step) bool { return s.n <= 1 }})); got != want {
		t.Errorf("got\n%swant\n%s", got, want)
	}
}

// Once active is set the rule does not read the count, which is then 1. So the
// log cannot say that the count did not move.
func TestAGuardHidesStates(t *testing.T) {
	check := stepping(func(s *step) {
		s.mu.Lock()
		s.active = true
		s.n++
		s.mu.Unlock()
	}, stepRules{
		"Guarded": func(s *step) bool { return s.active || s.n <= 1 },
		"Other":   func(s *step) bool { return s.n >= 0 },
	})
	check.Reached = stepRules{"Counted": func(s *step) bool { return s.n == 1 }}
	if got := text(t, check); got != "" {
		t.Errorf("got %s", got)
	}
}

// A text of the program may look like an answer of the checker.
func TestATextIsNoAnswer(t *testing.T) {
	named := func(s *step) bool { return s.name != "" && !s.swapped }
	want := untested + "  s.swapped  is false wherever the rule reads it here, and no caller sets it | R  X  s.swapped\n"
	check := stepping((*step).both, stepRules{"R": named})
	if got := text(t, check); got != want {
		t.Errorf("got\n%swant\n%s", got, want)
	}
	check.Reached = stepRules{"Moved": func(s *step) bool { return s.delta == 1 }}
	if got := text(t, check); got != want {
		t.Errorf("got\n%swant\n%s", got, want)
	}
}

// The check does not know the text of a moment. A rule on a flag is judged
// all the same.
func TestAnUnknownTextLeavesFlagsWatched(t *testing.T) {
	check := stepping((*step).stamps, stepRules{"R": func(s *step) bool { return !s.swapped }})
	want := untested + "  s.swapped  is false wherever the rule reads it here, and no caller sets it | R  X  s.swapped\n"
	if got := text(t, check); got != want {
		t.Errorf("got\n%swant\n%s", got, want)
	}
}

type tagged struct {
	name string
	read bool
}

type tags struct {
	mu   sync.Mutex
	made int
}

func (s *tags) add() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.made++
	_ = &tagged{name: time.Now().Format(time.RFC3339)}
}

func noTwoOfOneName(*tags) bool {
	for _, a := range go2tla.All[*tagged]() {
		for _, b := range go2tla.All[*tagged]() {
			if a != b && a.name != "" && a.name == b.name {
				return false
			}
		}
	}
	return true
}

func noneNamedAsRead(*tags) bool {
	for _, a := range go2tla.All[*tagged]() {
		for _, b := range go2tla.All[*tagged]() {
			if a != b && (a.name != "") == a.read {
				return false
			}
		}
	}
	return true
}

// The check does not know the text of a moment, and ends where a rule compares
// it. With one object the rule comes to no text, so the check passes.
func TestALoopReadsNoUnknownTextInFrontOfItsGuard(t *testing.T) {
	scenariotest.Checker(t)
	for name, rule := range map[string]func(*tags) bool{"compared": noTwoOfOneName, "in a comparison of flags": noneNamedAsRead} {
		check := go2tla.Scenario[*tags]{
			Setup:  func() *tags { return &tags{} },
			Actors: map[string]func(*tags){"a": (*tags).add},
			Rules:  map[string]func(*tags) bool{"R": rule},
		}
		if err := check.Check(t.Context()); err != nil {
			t.Errorf("%s: want a pass, got %v", name, err)
		}
		// Control: with two the rule compares them.
		check.Actors["b"] = (*tags).add
		if err := check.Check(t.Context()); err == nil || !strings.Contains(err.Error(), "does not know") {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

func byVariables(p *pool) bool {
	n := p.running
	limit := p.limit
	return n <= limit
}

func noneByVariable(p *pool) bool {
	none := 0
	return p.running <= none
}

// How a count, its limit and its change are written makes no difference.
func TestACountHoweverItIsWritten(t *testing.T) {
	const idle = "p.running  is 0 wherever the rule reads it here, though the code writes it at  X, X | R  X"
	for name, tc := range map[string]struct {
		limit int
		run   func(*pool)
		rule  func(*pool) bool
		want  string
	}{
		"in variables of the rule": {2, (*pool).run, byVariables, idle + "  n <= limit"},
		"n = n + 1":                {2, (*pool).spelled, plain, idle + "  p.running <= p.limit"},
		"the limit first":          {2, (*pool).run, func(p *pool) bool { return p.limit >= p.running }, idle + "  p.limit >= p.running"},
		// These are about no job being seen.
		"no more than a variable of 0": {2, (*pool).run, noneByVariable, ""},
		"no more than a limit of 0":    {0, (*pool).run, plain, ""},
		"less than 1":                  {2, (*pool).run, func(p *pool) bool { return p.running < 1 }, ""},
		// 0 is where this one would break.
		"no less than 0": {2, (*pool).run, func(p *pool) bool { return p.running >= 0 }, ""},
	} {
		t.Run(name, func(t *testing.T) {
			check := jobs(tc.run, tc.rule)
			limit := tc.limit
			if limit == 0 {
				check.Setup = func() *pool { return &pool{} }
			}
			want := tc.want
			if want != "" {
				want = untested + "  " + want + "\n"
			}
			if got := text(t, check); got != want {
				t.Errorf("got\n%swant\n%s", got, want)
			}
		})
	}
	// Control: seen from outside, the counts that say nothing do break a rule.
	if v := jobs((*pool).runApart, noneByVariable).ExpectViolation(t, "R"); !strings.Contains(v.Error(), "R violated") {
		t.Error(v)
	}
}
