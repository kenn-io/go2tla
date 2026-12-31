package goroutines

import (
	"strings"
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

func two(b *box) bool   { return !go2tla.Done("a") || b.n == 2 }
func six(b *box) bool   { return !go2tla.Done("a") || b.total == 6 }
func three(b *box) bool { return !go2tla.Done("a") || b.total == 3 }

// Two goroutines a caller starts run beside it and beside each other, and
// it waits for both on a channel.
func TestGoroutinesRunBesideTheirCaller(t *testing.T) {
	scenariotest.Verify(t, fresh, (*box).twice, "Two", two)
	scenariotest.Breaks(t, fresh, (*box).twiceRacy, "Two", two)
}

// A worker pool: three workers range over a jobs channel and add up what
// they get.
func TestAWorkerPool(t *testing.T) {
	scenariotest.Verify(t, fresh, (*box).pool, "Six", six)
	scenariotest.Breaks(t, fresh, (*box).pool, "Five", func(b *box) bool { return !go2tla.Done("a") || b.total == 5 })
}

// A goroutine started in a loop gets that turn's variable.
func TestAGoroutineGetsItsTurnsVariable(t *testing.T) {
	scenariotest.Verify(t, fresh, (*box).given, "Three", three)
	scenariotest.Breaks(t, fresh, (*box).given, "Four", func(b *box) bool { return !go2tla.Done("a") || b.total == 4 })
}

func isReady(b *box) bool  { return !go2tla.Done("a") || b.ready }
func notReady(b *box) bool { return !go2tla.Done("a") || !b.ready }

// A goroutine Setup starts runs once the callers can.
func TestSetupStartsAGoroutine(t *testing.T) {
	scenariotest.Verify(t, background, (*box).waitReady, "Ready", isReady)
	scenariotest.Breaks(t, background, (*box).waitReady, "NotReady", notReady)
}

// One go statement starts at most a few goroutines, and a fifth ends the
// check.
func TestTooManyGoroutinesEndTheCheck(t *testing.T) {
	scenariotest.UnfinishedBecause(t, scenariotest.One(fresh, (*box).tooMany, "Any", func(b *box) bool { return true }), "",
		"this go statement started 4 goroutines")
}

// A goroutine shares the variables it captures with the function that
// starts it, as a Go closure does: what the goroutine writes, the function
// reads, also into a struct, through an atomic function, and through each
// turn's own loop variable.
func TestACapturedVariableIsShared(t *testing.T) {
	zero := func(b *box) bool { return !go2tla.Done("a") || b.n == 0 }
	for _, run := range []func(*box){(*box).writesBack, (*box).fieldWrite, (*box).stored} {
		scenariotest.Verify(t, fresh, run, "One", one1)
		scenariotest.Breaks(t, fresh, run, "Zero", zero)
	}
	scenariotest.Verify(t, fresh, (*box).ranged, "Three", three)
	scenariotest.Breaks(t, fresh, (*box).ranged, "Four", func(b *box) bool { return !go2tla.Done("a") || b.total == 4 })
	five := func(b *box) bool { return !go2tla.Done("a") || b.n == 5 }
	scenariotest.Verify(t, fresh, (*box).nested, "Five", five)
	scenariotest.Breaks(t, fresh, (*box).nested, "Zero", zero)
	scenariotest.Refusals(t, fresh, "Any", func(b *box) bool { return true }, []scenariotest.Refusal[*box]{
		{(*box).callsNamed, "the goroutine uses r, a named result of the function that starts it"},
		{(*box).noPost, "the goroutine uses i, a variable of a for loop with no post statement"},
		{(*box).deferredParameter, "the goroutine uses n, a parameter of a deferred function literal"},
	})
}

func one1(b *box) bool { return !go2tla.Done("a") || b.n == 1 }
func two1(b *box) bool { return !go2tla.Done("a") || b.n == 2 }

// A goroutine still waiting when every caller has returned is no deadlock:
// the run ends there.
func TestAGoroutineLeftWaitingIsNoDeadlock(t *testing.T) {
	scenariotest.Verify(t, fresh, (*box).leaves, "One", one1)
	scenariotest.Breaks(t, fresh, (*box).leaves, "Two", two1)
}

// A go statement starts a package function.
func TestAGoroutineRunsAPackageFunction(t *testing.T) {
	scenariotest.Verify(t, fresh, (*box).plainFunction, "Two", two)
	scenariotest.Breaks(t, fresh, (*box).plainFunction, "One", one1)
}

// Goroutines of one go statement wait on a sync.Cond each on their own:
// Broadcast wakes both, and one Signal wakes one, so the caller that waits
// for both waits for good.
func TestGoroutinesWaitOnACondEachOnTheirOwn(t *testing.T) {
	both := func(g *gate) bool { return !go2tla.Done("a") || g.passed == 2 }
	scenariotest.Verify(t, closedGate, (*gate).openAll, "Both", both)
	scenariotest.Breaks(t, closedGate, (*gate).openAll, "One", func(g *gate) bool { return !go2tla.Done("a") || g.passed == 1 })
	scenariotest.One(closedGate, (*gate).openOne, "Any", func(g *gate) bool { return true }).ExpectViolation(t, "", "")
}

// Go reads what a goroutine's method is called on at the go statement,
// once.
func TestAGoroutinesReceiverIsReadOnce(t *testing.T) {
	once := func(b *box) bool { return !go2tla.Done("a") || b.total == 1 && b.n == 1 }
	scenariotest.Verify(t, fresh, (*box).throughChild, "Once", once)
	scenariotest.Breaks(t, fresh, (*box).throughChild, "Twice", func(b *box) bool { return !go2tla.Done("a") || b.total == 2 })
}

// stubWork stands in for box.work: it says it is done and adds nothing.
func stubWork(b *box) { b.done <- true }

// A stub stands in for the function a goroutine runs.
func TestAStubStandsInForAGoroutine(t *testing.T) {
	zero := func(b *box) bool { return !go2tla.Done("a") || b.n == 0 }
	check := func(stubs map[string]any, name string, rule func(*box) bool) go2tla.Scenario[*box] {
		return go2tla.Scenario[*box]{Setup: fresh, Actors: map[string]func(*box){"a": (*box).stubbedWork}, Rules: map[string]func(*box) bool{name: rule}, Stubs: stubs}
	}
	check(map[string]any{"box.work": stubWork}, "Zero", zero).Verify(t, "")
	check(nil, "Zero", zero).ExpectViolation(t, "", "Zero")
}

// Goroutines of one go statement make objects of their own.
func TestGoroutinesMakeObjectsOfTheirOwn(t *testing.T) {
	scenariotest.Verify(t, fresh, (*box).twoMade, "Apart", isReady)
	scenariotest.Breaks(t, fresh, (*box).twoMade, "Same", notReady)
}

// A goroutine on a method of an interface is refused, also where a stub
// for the method is given, and so is one that assigns a variable of
// another package.
func TestWhatAGoroutineCannotStart(t *testing.T) {
	_, err := go2tla.Scenario[*holderOf]{
		Setup:  func() *holderOf { return &holderOf{} },
		Actors: map[string]func(*holderOf){"a": (*holderOf).startGet},
		Rules:  map[string]func(*holderOf) bool{"Any": func(h *holderOf) bool { return true }},
		Stubs:  map[string]any{"Getter.Get": func(g Getter) {}},
	}.Generate("X")
	if want := "h.g.Get starts a method of an interface"; err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("want %q, got: %v", want, err)
	}
	_, err = scenariotest.One(fresh, (*box).setsLocal, "Any", func(b *box) bool { return true }).Generate("X")
	if want := "time.Local is not a field the check can read"; err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("want %q, got: %v", want, err)
	}
}

// A goroutine shares a local lock it captures with the function that
// starts it and with the other goroutines, as a Go closure does: the
// lock keeps two counts apart. Without it one is lost.
func TestACapturedLockIsShared(t *testing.T) {
	scenariotest.Verify(t, fresh, (*box).localCounter, "Two", two)
	scenariotest.Breaks(t, fresh, (*box).unlockedCounter, "Two", two)
	scenariotest.Verify(t, fresh, (*box).parentAndChild, "Two", two)
	scenariotest.Breaks(t, fresh, (*box).parentUnlocked, "Two", two)
}

// A fake beside a production type whose method starts a goroutine the
// check cannot read still runs. Where the scenario holds the production
// type, the check ends where its method starts that goroutine.
func TestAFakeRunsBesideAGoroutineTheCheckCannotRead(t *testing.T) {
	flush := func(setup func() *flushing, name string, rule func(*flushing) bool) go2tla.Scenario[*flushing] {
		return scenariotest.One(setup, (*flushing).flush, name, rule)
	}
	counted := func(f *flushing) bool { return !go2tla.Done("a") || f.b.n == 1 }
	flush(withFake, "Counted", counted).Verify(t, "")
	flush(withFake, "None", func(f *flushing) bool { return !go2tla.Done("a") || f.b.n == 0 }).ExpectViolation(t, "", "None")
	// The goroutine the production type's goroutine starts halts too,
	// where that goroutine starts it.
	always := func(f *flushing) bool { return true }
	for _, setup := range []func() *flushing{withTick, withDeep} {
		scenariotest.UnfinishedBecause(t, flush(setup, "Any", always), "",
			"the goroutine started here runs code the check cannot read", "time.After is outside the package the check reads, and returns a <-chan time.Time, which the check cannot make up")
	}
}

// An actor written as a function literal shares its parameter with the
// goroutine it starts.
func TestAnActorLiteralSharesItsParameter(t *testing.T) {
	actor := func(b *box) {
		go func() {
			b.mu.Lock()
			b.n = 1
			b.mu.Unlock()
			b.done <- true
		}()
		<-b.done
	}
	scenariotest.Verify(t, fresh, actor, "One", one1)
	scenariotest.Breaks(t, fresh, actor, "Zero", func(b *box) bool { return !go2tla.Done("a") || b.n == 0 })
}

// Two callers run one function whose last statement is a go statement that
// passes a condition read through && and a call. Each goroutine gets the
// condition its caller read.
func TestTwoCallersPassAConditionToTheirGoroutines(t *testing.T) {
	check := func(name string, rule func(*box) bool) go2tla.Scenario[*box] {
		return go2tla.Scenario[*box]{Setup: readyBox, Actors: map[string]func(*box){"a": (*box).gated, "b": (*box).gated, "c": (*box).collect}, Rules: map[string]func(*box) bool{name: rule}}
	}
	check("Both", collectedTwo).Verify(t, "")
	check("One", collectedOne).ExpectViolation(t, "", "One")
}

func collectedTwo(b *box) bool { return !go2tla.Done("c") || b.total == 2 }
func collectedOne(b *box) bool { return !go2tla.Done("c") || b.total == 1 }

// Two go statements on one line start two goroutines, each with locals of its
// own.
func TestTwoGoStatementsOnOneLine(t *testing.T) {
	run := func(b *box) {
		done := make(chan int)
		go func() { x := 1; go func() { done <- 1 }(); done <- x }()
		first := <-done
		second := <-done
		b.n = first + second
	}
	scenariotest.Verify(t, fresh, run, "Two", two)
	scenariotest.Breaks(t, fresh, run, "One", one1)
}

// Goroutines of one go statement share the actions of their code. A step of
// a trace still says which of them took it, and where.
func TestATraceNamesTheGoroutineOfEachStep(t *testing.T) {
	v := go2tla.Scenario[*box]{
		Setup:  fresh,
		Actors: map[string]func(*box){"a": (*box).relay, "b": (*box).add},
		Rules:  map[string]func(*box) bool{"Few": func(b *box) bool { return b.n < 4 }},
	}.ExpectViolation(t, "", "Few")
	for _, step := range v.Steps[1:] {
		label, _, _ := strings.Cut(step, "  [")
		if !strings.Contains(label, "  goroutines.go:") {
			t.Errorf("a step names no place in the source: %s", label)
		}
	}
}
