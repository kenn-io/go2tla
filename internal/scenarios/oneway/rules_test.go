package oneway

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"sync"
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

const (
	untested = "go2tla: the rules hold, but these parts of them read the same values in every state, or were never reached:\n"
	oneWay   = "go2tla: the rules hold, but these conditions only ever went one way:\n"
)

// text runs Verify, which has to pass, and returns what it logged without the
// positions. The places of a cause are on its line, with | between them.
func text[T any](t *testing.T, check go2tla.Scenario[T]) string {
	t.Helper()
	scenariotest.Checker(t)
	l := verified(t, check)
	if l.failed {
		t.Fatalf("want a pass, got %s", l.why)
	}
	got := l.text.String()
	got = at.ReplaceAllString(position.ReplaceAllString(got, "$1"), "X")
	return strings.ReplaceAll(inFile.ReplaceAllString(got, "(L)"), "\n    ", " | ")
}

// The positions change with every edit here, and oneway_test.go has some.
var (
	position = regexp.MustCompile(`(?m)^  \w+\.go:\d+:\d+(  )`)
	inFile   = regexp.MustCompile(`\(\d+:\d+\)`)
	at       = regexp.MustCompile(`\w+\.go:\d+:\d+`)
)

func jobs(run func(*pool), rule func(*pool) bool) go2tla.Scenario[*pool] {
	return go2tla.Scenario[*pool]{
		Setup:  func() *pool { return &pool{limit: 2} },
		Actors: map[string]func(*pool){"a": run, "b": run},
		Rules:  map[string]func(*pool) bool{"R": rule},
	}
}

func idleFirst(p *pool) bool {
	if p.running == 0 {
		return true
	}
	return p.running <= p.limit
}

func afterACheck(p *pool) bool {
	if p.limit < 0 {
		return false
	}
	if p.running == 0 && p.peak == 0 {
		return true
	}
	return p.running <= p.limit
}

func idleOr(p *pool) bool { return p.running == 0 || p.running <= p.limit }

func ifClosed(p *pool) bool { return !p.closed || p.running == 0 }

func afterClose(p *pool) bool {
	if p.closed {
		if p.running > 0 {
			return false
		}
	}
	return true
}

func closedAndBusy(p *pool) bool { return !(p.closed && p.running > 0) }

func onceDone(p *pool) bool { return !go2tla.Done("a") || p.running <= 1 }

func plain(p *pool) bool { return p.running <= p.limit }

func notNil(p *pool) bool { return p == nil || p.running <= p.limit }

func allowed(p *pool) bool { return p.running == 0 || p.running == 1 || p.running == 2 }

func allowedOneByOne(p *pool) bool {
	if p.running == 0 {
		return true
	}
	if p.running == 1 {
		return true
	}
	return p.running == 2
}

func eitherIsFine(p *pool) bool { return p.running == 0 || p.limit == 2 }

func busyAndClosed(p *pool) bool {
	if p.limit > 0 && p.running > 0 && p.closed {
		return false
	}
	return true
}

func inLocals(p *pool) bool {
	running := p.running
	limit := p.limit
	if running < limit && running > 0 && p.closed {
		return false
	}
	return true
}

func everyDesk(p *pool) bool {
	if p.closed {
		return true
	}
	for _, d := range go2tla.All[*desk]() {
		if d.left < 0 {
			return false
		}
	}
	return true
}

func byCase(p *pool) bool {
	if p.running == 0 {
		return p.limit > 0
	}
	return p.running <= p.limit
}

func atMostNone(p *pool) bool { return p.running <= 0 }

func neverPaused(p *pool) bool { return !p.paused }

func neverBroken(p *pool) bool { return !p.broken }

func openPool(p *pool) bool { return !p.closed && p.limit > 0 }

func peakToo(p *pool) bool { return p.running <= p.limit && p.peak <= p.limit }

// The pool changes and restores its count in one step, so no state has a job
// running. Nobody closes it.
func TestARuleThatIsNeverPutToTheTest(t *testing.T) {
	// What the rules read, with the places that change the count.
	idle := "p.running  is 0 wherever the rule reads it here, though the code writes it at  X, X | R  X"
	limit, early := idle+"  p.running <= p.limit", idle+"  never came to  p.running <= p.limit (L)"
	closed := "p.closed  is false wherever the rule reads it here, and no caller sets it | R  X"
	for name, tc := range map[string]struct {
		rule        func(*pool) bool
		step, apart string
	}{
		"a count under a limit":    {plain, limit, ""},
		"an early return":          {idleFirst, early, ""},
		"an early return as an or": {idleOr, early, ""},
		"a guard against nil":      {notNil, limit, ""},
		// The peak changes, so the return in front hides states from the count.
		"after a check of the peak":   {afterACheck, "", ""},
		"a rule for each case":        {byCase, early, ""},
		"a second count that changes": {peakToo, limit, "p.peak  is 0, p.limit  is 2 wherever the rule reads them here, and no caller sets them | R  X  p.peak <= p.limit"},

		"a condition that never holds": {ifClosed, closed + "  never came to  p.running == 0 (L)", closed + "  never came to  p.running == 0 (L)"},
		"an if that is never entered":  {afterClose, closed + "  never came to  p.running > 0 (L)", closed + "  never came to  p.running > 0 (L)"},
		"a state that never begins":    {closedAndBusy, closed + "  never came to  p.running > 0 (L)", closed + "  never came to  p.running > 0 (L)"},

		"a flag no caller sets": {
			neverPaused, "p.paused  is false wherever the rule reads it here, and no caller sets it | R  X  p.paused",
			"p.paused  is false wherever the rule reads it here, and no caller sets it | R  X  p.paused",
		},
		// That Setup gave the pool a limit is no news.
		"a flag and a limit no caller sets": {openPool, closed + "  p.closed", closed + "  p.closed"},
		// The code would set it if something went wrong, and nothing did.
		"a flag that marks a fault": {neverBroken, "", ""},
		// It is about nobody seeing a job run, and nobody does. Where the lock
		// is let go it breaks.
		"no job may be seen": {atMostNone, "", "breaks"},

		// It reads the count only once a caller is done, and may see then what
		// the caller left.
		"once a caller is done": {onceDone, "", ""},
		// No state has a job running, so the rule never gets past the first.
		"a list of values":           {allowed, idle + "  never came to  p.running == 2 (L)", ""},
		"a list of values, by an if": {allowedOneByOne, idle + "  never came to  p.running == 2 (L)", ""},
		"two states that are fine":   {eitherIsFine, idle + "  never came to  p.limit == 2 (L)", ""},
		// That nothing runs may be what the code is for. The rest of the rule
		// is about a pool that nobody closes.
		"a forbidden state that begins":   {busyAndClosed, "", closed + "  p.closed"},
		"a forbidden state, by variables": {inLocals, "", closed + "  p.closed"},
		// The pool is open, so the early return is not what kept the rule from
		// a desk. There is none.
		"an early return before an empty loop": {
			everyDesk, "go2tla.All[*desk]()  is empty wherever the rule reads it here | R  X  never came to  d.left < 0 (L)", "go2tla.All[*desk]()  is empty wherever the rule reads it here | R  X  never came to  d.left < 0 (L)",
		},
	} {
		t.Run(name, func(t *testing.T) {
			for run, want := range map[string]string{"step": tc.step, "apart": tc.apart} {
				call := (*pool).run
				if run == "apart" {
					call = (*pool).runApart
				}
				check := jobs(call, tc.rule)
				if want == "breaks" {
					check.ExpectViolation(t, "R")
					continue
				}
				if want != "" {
					want = untested + "  " + want + "\n"
				}
				if got := text(t, check); got != want {
					t.Errorf("%s: got\n%swant\n%s", run, got, want)
				}
			}
		})
	}
}

// Rules with one cause share a line, whatever they call their parameter.
func TestRulesOfOneCauseShareALine(t *testing.T) {
	check := jobs((*pool).run, nil)
	check.Rules = map[string]func(*pool) bool{
		"Most":   func(p *pool) bool { return p.running <= 1 },
		"Limit":  func(q *pool) bool { return q.running <= q.limit },
		"Open":   ifClosed,
		"Paused": neverPaused,
	}
	want := untested + `  q.running  is 0 wherever the rule reads it here, though the code writes it at  X, X | Limit  X  q.running <= q.limit | Most  X  p.running <= 1
  what these read never changed, and no caller sets it | Open  X  never came to  p.running == 0 (L), where  p.closed  is false | Paused  X  p.paused, where  p.paused  is false
`
	if got := text(t, check); got != want {
		t.Errorf("got\n%swant\n%s", got, want)
	}
}

type order struct {
	mu                    sync.Mutex
	price, quote, charged int
}

func (o *order) ask() {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.quote = o.price
}

func (o *order) charge() {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.charged = o.quote
}

func (o *order) chargeMuch() {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.quote > 100 {
		o.charged = o.quote
	}
}

// n == 0 || n == m && ... is no list of the values n may have: with nothing
// charged the rule says nothing of the quote.
func TestAComparisonOfTwoValuesIsNoList(t *testing.T) {
	check := go2tla.Scenario[*order]{
		Setup:  func() *order { return &order{price: 7} },
		Actors: map[string]func(*order){"asks": (*order).ask},
		Rules: map[string]func(*order) bool{
			"ChargedAsQuoted": func(o *order) bool {
				return o.charged == 0 || o.charged == o.quote && o.quote == o.price
			},
		},
	}
	if got, want := text(t, check), untested+"  o.charged  is 0 wherever the rule reads it here, and no caller sets it | ChargedAsQuoted  X  never came to  o.charged == o.quote (L), o.quote == o.price (L)\n"; got != want {
		t.Errorf("got\n%swant\n%s", got, want)
	}
	// The code would charge for a high quote.
	check.Actors["charges"] = (*order).chargeMuch
	if got := text(t, check); got != "" {
		t.Errorf("got %s", got)
	}
	check.Actors = map[string]func(*order){"both": func(o *order) { o.ask(); o.charge() }}
	if got := text(t, check); got != "" {
		t.Errorf("got %s", got)
	}
}

// The other tests leave the positions out.
func TestALineNamesThePlacesThatWrite(t *testing.T) {
	source, err := os.ReadFile("rules.go")
	if err != nil {
		t.Fatal(err)
	}
	var places []string
	for i, line := range strings.Split(string(source), "\n") {
		if strings.Contains(line, "p.running++") || strings.Contains(line, "p.running--") {
			places = append(places, fmt.Sprintf("rules.go:%d:2", i+1))
		}
	}
	// The first two are those of run.
	tests, err := os.ReadFile("rules_test.go")
	if err != nil {
		t.Fatal(err)
	}
	before, line, _ := strings.Cut(string(tests), "func plain(p *pool) bool ")
	rule := fmt.Sprintf("%d:%d", strings.Count(before, "\n")+1, len("func plain(p *pool) bool ")+strings.Index(line, "p.running")+1)
	got, _ := verify(t, jobs((*pool).run, plain))
	if want := "  p.running  is 0 wherever the rule reads it here, though the code writes it at  " + strings.Join(places[:2], ", ") + "\n    R  rules_test.go:" + rule + "  p.running <= p.limit\n"; !strings.Contains(got, want) {
		t.Errorf("got\n%swant\n%s", got, want)
	}
}

// What it means: a rule that breaks as soon as it is put to the test holds too.
func TestWhatNeverPutToTheTestMeans(t *testing.T) {
	broken := func(p *pool) bool {
		if p.running == 0 {
			return true
		}
		return false
	}
	jobs((*pool).run, broken).Verify(t)
	jobs((*pool).runApart, broken).ExpectViolation(t, "R")
}

type desk struct {
	left int
	free bool
}

type clerk struct {
	d       *desk
	holding bool
}

func (c *clerk) take() { c.holding = true }

func apart(d *desk) bool {
	for _, a := range go2tla.All[*clerk]() {
		for _, b := range go2tla.All[*clerk]() {
			if a != b && a.holding && b.holding {
				return false
			}
		}
	}
	return true
}

// A rule about two that hold needs one that holds while another is there.
func TestARuleOverObjects(t *testing.T) {
	check := go2tla.Scenario[*desk]{
		Setup:  func() *desk { return &desk{} },
		Actors: map[string]func(*desk){"a": func(d *desk) { d.left++ }},
		Rules:  map[string]func(*desk) bool{"Apart": apart},
	}
	for _, step := range []struct {
		what, want string
		add        func(*desk)
	}{
		{"no clerk", "go2tla.All[*clerk]()  is empty wherever the rule reads it here | Apart  X  never came to  b.holding (L)", nil},
		// The checker reads a.holding before it looks for b, so what it read is
		// not what Go would read, and the log says nothing of it.
		{"one clerk", "", func(d *desk) { (&clerk{d: d}).take() }},
		{"two clerks", "", func(d *desk) { d.free = (&clerk{d: d}).holding }},
	} {
		if step.add != nil {
			check.Actors[step.what] = step.add
		}
		want := step.want
		if want != "" {
			want = untested + "  " + want + "\n"
		}
		if got := text(t, check); got != want {
			t.Errorf("%s: got\n%swant\n%s", step.what, got, want)
		}
	}
}

func seated(d *desk) bool {
	for _, a := range go2tla.All[*clerk]() {
		for _, s := range go2tla.All[*seat]() {
			if a.holding && s.taken {
				return false
			}
		}
	}
	return true
}

type seat struct{ taken bool }

func freeDesk(d *desk) bool {
	for _, a := range go2tla.All[*clerk]() {
		for _, b := range go2tla.All[*clerk]() {
			if a.holding && a.d.free && b.holding {
				return false
			}
		}
	}
	return true
}

// The desk is never free, so no state reads the last condition. There is a
// clerk all the same, and one that holds, so no loop is empty.
func TestALoopWithAnObjectIsNotEmpty(t *testing.T) {
	check := go2tla.Scenario[*desk]{
		Setup:  func() *desk { return &desk{} },
		Actors: map[string]func(*desk){"a": func(d *desk) { (&clerk{d: d}).take() }},
		Rules:  map[string]func(*desk) bool{"FreeDesk": freeDesk},
	}
	if got := text(t, check); got != "" {
		t.Errorf("got %s", got)
	}
}

// The loop that is named is the one that has no object.
func TestARuleOverObjectsOfTwoTypes(t *testing.T) {
	check := go2tla.Scenario[*desk]{
		Setup:  func() *desk { return &desk{} },
		Actors: map[string]func(*desk){"a": func(d *desk) { d.left++ }},
		Rules:  map[string]func(*desk) bool{"Seated": seated},
	}
	line := untested + "  go2tla.All[*%s]()  is empty wherever the rule reads it here | Seated  X  never came to  s.taken (L)\n"
	if got, want := text(t, check), fmt.Sprintf(line, "clerk"); got != want {
		t.Errorf("got\n%swant\n%s", got, want)
	}
	check.Actors["b"] = func(d *desk) { (&clerk{d: d}).take() }
	if got, want := text(t, check), fmt.Sprintf(line, "seat"); got != want {
		t.Errorf("got\n%swant\n%s", got, want)
	}
}

func visiting(run func(*lookups)) go2tla.Scenario[*lookups] {
	return go2tla.Scenario[*lookups]{
		Setup:  func() *lookups { return &lookups{shown: &view{}} },
		Actors: map[string]func(*lookups){"a": run},
		Rules:  map[string]func(*lookups) bool{"Hits": func(l *lookups) bool { return l.hits >= 0 && l.shown.hits >= 0 }},
	}
}

// The model has a choice for every function that fits a callback. Those no
// state calls are counted.
func TestFunctionsNoCallerComesTo(t *testing.T) {
	hits := untested + "  l.shown.hits  is 0 wherever the rule reads it here, and no caller sets it | Hits  X  l.shown.hits >= 0\n"
	got := text(t, visiting(func(l *lookups) { l.hit(1) }))
	if want := hits + oneWay + "  n > 5  is never true\n  not listed (GO2TLA_ONE_WAY=all lists every line): 2 conditions in functions no caller came to\n"; got != want {
		t.Errorf("got\n%swant\n%s", got, want)
	}
	// Control: a caller that comes to the other function.
	got = text(t, visiting(func(l *lookups) { l.hit(9); l.hit(1); l.miss(1) }))
	if want := hits + oneWay + "  n > 5  is never true\n  n < 0  is never true\n"; got != want {
		t.Errorf("got\n%swant\n%s", got, want)
	}
}

// What is never true comes first, in the order of the source, and comparisons
// with nil are counted.
func TestTheOrderOfTheConditions(t *testing.T) {
	got := text(t, visiting(func(l *lookups) { l.touch(0) }))
	want := oneWay + `  n > 1  is never true
  n > 2  is never true
  n > 3  is never true
  n > 6  is never true
  not listed (GO2TLA_ONE_WAY=all lists every line): 2 other comparisons with nil
`
	if got != want {
		t.Errorf("got\n%swant\n%s", got, want)
	}
}

func TestAConditionBehindAListedOneIsLeftOut(t *testing.T) {
	// record runs with 4, so its first condition is evaluated and the second
	// is not.
	got := text(t, visiting(func(l *lookups) { l.touch(4) }))
	if !strings.Contains(got, "n > 4  is never true") || strings.Contains(got, "n < 9") {
		t.Errorf("want the condition that explains the other, got %s", got)
	}
	// Control: with 5 the second is evaluated.
	if got = text(t, visiting(func(l *lookups) { l.touch(5) })); !strings.Contains(got, "n < 9  is never false") {
		t.Errorf("got %s", got)
	}
}
