package oneway

import (
	"fmt"
	"os"
	"runtime"
	"strings"
	"testing"

	lru "github.com/hashicorp/golang-lru/v2"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

// logged keeps what a check writes to the log of its test.
type logged struct {
	testing.TB
	text   strings.Builder
	failed bool
	why    string
}

func (l *logged) Helper()           {}
func (l *logged) Log(args ...any)   { fmt.Fprintln(&l.text, args...) }
func (l *logged) Fatal(args ...any) { l.failed, l.why = true, fmt.Sprint(args...); runtime.Goexit() }

// verify runs Verify and returns what it logged, and whether it failed.
func verify[T any](t *testing.T, check go2tla.Scenario[T], opts ...go2tla.Option) (string, bool) {
	t.Helper()
	l := verified(t, check, opts...)
	return l.text.String(), l.failed
}

func verified[T any](t *testing.T, check go2tla.Scenario[T], opts ...go2tla.Option) *logged {
	t.Helper()
	scenariotest.Checker(t)
	l := &logged{TB: t}
	done := make(chan bool)
	go func() {
		defer close(done)
		check.Verify(l, opts...)
	}()
	<-done
	// The result is the same after a second run, so only this shows a defect of
	// the log.
	if strings.Contains(l.text.String(), "ran again without it") {
		t.Errorf("the log stopped the check: %s", l.text.String())
	}
	return l
}

func one() *sale  { return &sale{shelf: newShelf(1)} }
func five() *sale { return &sale{shelf: newShelf(5)} }

func inStock(s *sale) bool { return s.shelf.left >= 0 }

func reserving(setup func() *sale) go2tla.Scenario[*sale] {
	return go2tla.Scenario[*sale]{
		Setup: setup,
		Actors: map[string]func(*sale){
			"Ann": func(s *sale) { s.ann = s.shelf.reserve() },
			"Bob": func(s *sale) { s.bob = s.shelf.reserve() },
		},
		Rules: map[string]func(*sale) bool{"InStock": inStock},
	}
}

func calling(callers ...func(*sale)) go2tla.Scenario[*sale] {
	check := reserving(one)
	check.Rules = map[string]func(*sale) bool{"Any": func(*sale) bool { return true }}
	check.Actors = map[string]func(*sale){}
	for i, call := range callers {
		check.Actors[string(rune('A'+i))] = call
	}
	return check
}

const head = "go2tla: the rules hold, but these conditions only ever went one way:\n"

// With five items nobody is refused, so the check says nothing about a
// refusal. With one item both ways are taken, and there is nothing to say.
func TestAConditionNoCallerMakesTrue(t *testing.T) {
	if got, failed := verify(t, reserving(five)); failed || got != head+"  shelf.go:27:5  s.left == 0  is never true\n" {
		t.Errorf("failed: %v, got %s", failed, got)
	}
	if got, failed := verify(t, reserving(one)); failed || got != "" {
		t.Errorf("failed: %v, got %s", failed, got)
	}
}

func TestWhatIsListed(t *testing.T) {
	for name, tc := range map[string]struct {
		check go2tla.Scenario[*sale]
		want  string
	}{
		"callers that go different ways": {
			calling(
				func(s *sale) { s.order(3) },
				func(s *sale) { s.order(12) },
			), "",
		},
		"callers that go the same way": {
			calling(
				func(s *sale) { s.order(3) },
				func(s *sale) { s.order(4) },
			),
			"  shelf.go:42:5  n >= 10  is never true\n",
		},
		"one caller with two calls": {
			calling(func(s *sale) { s.order(3); s.order(12) }), "",
		},
		"an error that never comes": {
			calling(func(s *sale) { s.checkout(5) }),
			"  shelf.go:50:5  price > 100  is never true\n  shelf.go:64:19  price > 50  is never true\n  not listed (GO2TLA_ONE_WAY=all lists every line): 2 comparisons of an error with nil that never saw an error, 1 condition in the code behind these\n",
		},
		"an error with a type of its own": {
			calling(func(s *sale) { s.refund(5) }),
			"  not listed (GO2TLA_ONE_WAY=all lists every line): 1 comparison of an error with nil that never saw an error\n",
		},
		"an error that always comes": {
			calling(func(s *sale) { s.checkout(500) }),
			"  shelf.go:50:5  price > 100  is never false\n  shelf.go:58:5  err != nil  is never false\n  shelf.go:59:6  errors.Is(err, errSoldOut)  is never false\n",
		},
		"cases of a switch": {
			calling(func(s *sale) { s.sort(large, small) }),
			"  shelf.go:84:7  k == own  is never true\n  not listed (GO2TLA_ONE_WAY=all lists every line): 2 constant cases of a switch\n",
		},
		"a constant condition": {
			calling(func(s *sale) { s.unlimited() }), "",
		},
		"conditions of the test": {
			calling(func(s *sale) {
				if s.shelf.left == 7 {
					s.big = 7
				}
			}), "",
		},
	} {
		t.Run(name, func(t *testing.T) {
			want := tc.want
			if want != "" {
				want = head + want
			}
			if got, failed := verify(t, tc.check); failed || got != want {
				t.Errorf("failed: %v, got\n%swant\n%s", failed, got, want)
			}
		})
	}
}

// The check reads the cache's own source here, whose conditions nobody who
// uses the cache can act on.
func TestLibrarySourceIsNotListed(t *testing.T) {
	scenariotest.Checker(t)
	l := &logged{TB: t}
	go2tla.Scenario[*recent]{
		Setup: func() *recent {
			cache, _ := lru.New[int, int](2)
			return &recent{cache: cache}
		},
		Actors:              map[string]func(*recent){"A": func(r *recent) { r.add(1) }},
		Rules:               map[string]func(*recent) bool{"HasCache": func(r *recent) bool { return r.cache != nil }},
		FollowLibrarySource: true,
	}.Verify(l)
	if got := l.text.String(); got != "" {
		t.Errorf("got %s", got)
	}
}

// A search that stopped did not see every order, and a rule that broke ended
// it early, so neither says what was not reached.
func TestOnlyAPassSaysAnything(t *testing.T) {
	if got, failed := verify(t, reserving(five), go2tla.MaxStates(2)); !failed || got != "" {
		t.Errorf("a stopped search: failed: %v, got %s", failed, got)
	}
	broken := reserving(five)
	broken.Rules = map[string]func(*sale) bool{"NothingSold": func(s *sale) bool { return s.shelf.left == 5 }}
	if got, failed := verify(t, broken); !failed || got != "" {
		t.Errorf("a broken rule: failed: %v, got %s", failed, got)
	}
}

// A checker that leaves the answer out must not look like a check whose
// conditions all went both ways, and must not fail it either.
func TestAMissingAnswerIsSaid(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in for the checker is a shell script")
	}
	real := scenariotest.Checker(t)
	fake := t.TempDir() + "/everystate"
	script := "#!/bin/sh\nout=$('" + real + "' \"$@\")\ncode=$?\nprintf '%s\\n' \"$out\" | tail -n 1\nexit $code\n"
	if err := os.WriteFile(fake, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("EVERYSTATE_BIN", fake)
	got, failed := verify(t, reserving(one))
	if failed || !strings.Contains(got, "missing or cannot be read") {
		t.Errorf("failed: %v, got %s", failed, got)
	}
}

// The short list counts the comparisons with an error that never came, and
// what lies behind them. The full one has a line for each.
func TestTheFullListLeavesNothingOut(t *testing.T) {
	t.Setenv("GO2TLA_ONE_WAY", "all")
	got, failed := verify(t, calling(func(s *sale) { s.checkout(5) }))
	want := head + `  shelf.go:50:5  price > 100  is never true
  shelf.go:64:19  price > 50  is never true
go2tla: the rules hold, but these went one way too, and the short list leaves them out:
  shelf.go:58:5  err != nil  is never true
  shelf.go:59:6  errors.Is(err, errSoldOut)  is never evaluated
  shelf.go:64:5  err == nil  is never false
`
	if failed || got != want {
		t.Errorf("failed: %v, got\n%swant\n%s", failed, got, want)
	}
}

// So must one that leaves out what a rule read.
func TestAMissingValueIsSaid(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in for the checker is a shell script")
	}
	real := scenariotest.Checker(t)
	fake := t.TempDir() + "/everystate"
	script := "#!/bin/sh\nout=$('" + real + "' \"$@\")\ncode=$?\nprintf '%s\\n' \"$out\" | grep -v GoOneWayValue\nexit $code\n"
	if err := os.WriteFile(fake, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("EVERYSTATE_BIN", fake)
	got, failed := verify(t, reserving(one))
	if failed || !strings.Contains(got, "missing or cannot be read") {
		t.Errorf("failed: %v, got %s", failed, got)
	}
}
