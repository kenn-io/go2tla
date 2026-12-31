package oneway

import (
	"strings"
	"sync/atomic"
	"testing"

	"go.kenn.io/go2tla"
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
			gauged(bare, (*gauge).read, rule).Verify(t)
			gauged(fitted, (*gauge).read, rule).Verify(t)
		})
	}
	// A pointer on the way to a value is not named beside it.
	want := untested + "  g.level.Load()  is 0 wherever a rule reads it, and no caller sets it:  R\n"
	if got := text(t, gauged(fitted, (*gauge).read, levelOK)); got != want {
		t.Errorf("got\n%swant\n%s", got, want)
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
	want := untested + `  h.right.running  is 0 wherever a rule reads it, though the code changes it at  X, X:  Right
  h.west.n  is 0 wherever a rule reads it, though the code changes it at  X, X:  West
`
	if got := text(t, check); got != want {
		t.Errorf("got\n%swant\n%s", got, want)
	}
}

// Two values that nobody sets have a line each, though their fields have one
// name.
func TestTwoCausesDoNotShareALine(t *testing.T) {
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
	want := untested + `  h.left.paused  is false wherever a rule reads it, and no caller sets it:  Left
  h.right.paused  is true wherever a rule reads it, and no caller sets it:  Right
`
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
	want := untested + "  p.running  is 0 wherever a rule reads it, though the code changes it at  X, X:  Right\n"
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
	want := untested + `  p.running  is 0 wherever a rule reads it, though the code changes it at  X, X:  Left
  p.running  is 0 wherever a rule reads it, though the code changes it at  X, X:  Right
`
	if got := text(t, check); got != want {
		t.Errorf("got\n%swant\n%s", got, want)
	}
}

// A field is told by where it is declared, and an entry of a map by its key.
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
	each := "  x.running  is 0 wherever a rule reads it, though the code changes it at  X, X:  "
	if got, want := text(t, counts), untested+each+"Meters\n"+each+"Pools\n"; got != want {
		t.Errorf("got\n%swant\n%s", got, want)
	}
	entries := gauged(fitted, (*gauge).read, nil)
	entries.Setup = func() *gauge { return &gauge{byN: map[int]int{}} }
	entries.Rules = map[string]func(*gauge) bool{
		"First":  func(g *gauge) bool { return g.byN[0] <= 1 },
		"Second": func(g *gauge) bool { return g.byN[1] <= 1 },
		"Third":  func(x *gauge) bool { return x.byN[1] <= 1 },
	}
	want := untested + `  g.byN[0]  is 0 wherever a rule reads it, and no caller sets it:  First
  g.byN[1]  is 0 wherever a rule reads it, and no caller sets it:  Second, Third
`
	if got := text(t, entries); got != want {
		t.Errorf("got\n%swant\n%s", got, want)
	}
}

// A limit that starts at 0 and is raised allows a count above 0.
func TestALimitThatIsRaisedIsNoConstant(t *testing.T) {
	check := jobs((*pool).run, plain)
	check.Setup = func() *pool { return &pool{} }
	check.Actors["c"] = func(p *pool) {
		p.mu.Lock()
		p.limit = 2
		p.mu.Unlock()
	}
	want := untested + "  p.running  is 0 wherever a rule reads it, though the code changes it at  X, X:  R\n"
	if got := text(t, check); got != want {
		t.Errorf("got\n%swant\n%s", got, want)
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
	const idle = "p.running  is 0 wherever a rule reads it, though the code changes it at  X, X:  R"
	for name, tc := range map[string]struct {
		limit int
		run   func(*pool)
		rule  func(*pool) bool
		want  string
	}{
		"in variables of the rule": {2, (*pool).run, byVariables, idle},
		"n = n + 1":                {2, (*pool).spelled, plain, idle},
		"the limit first":          {2, (*pool).run, func(p *pool) bool { return p.limit >= p.running }, idle},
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
