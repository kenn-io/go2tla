package stubs

import (
	"strings"
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenarios/stubs/feed"
	"go.kenn.io/go2tla/internal/scenariotest"
)

func seven(r *reader) bool { return !modelcheck.Done("a") || r.got == 7 }
func timed(r *reader) bool { return !modelcheck.Done("b") || r.at == 5 }

func recvSeven(*feed.Stream[event]) (event, error) { return event{n: 7}, nil }
func recvEight(*feed.Stream[event]) (event, error) { return event{n: 8}, nil }
func nowFive(Clock) int                            { return 5 }
func watchFive(interface{ Now() int }) int         { return 5 }
func watchSix(interface{ Now() int }) int          { return 6 }

// reading is a scenario of the reader. The caller named a has the rule
// Seven, and the one named b the rule Timed.
func reading(actors map[string]func(*reader), stubs map[string]any) modelcheck.Scenario[*reader] {
	rules := map[string]func(*reader) bool{}
	if actors["a"] != nil {
		rules["Seven"] = seven
	}
	if actors["b"] != nil {
		rules["Timed"] = timed
	}
	return modelcheck.Scenario[*reader]{Setup: freshReader, Actors: actors, Stubs: stubs, Rules: rules}
}

// A stub for a method of a generic type has the call's type arguments in
// its name, and runs: the rule holds with the value it gives, and fails
// with another.
func TestAStubForAMethodOfAGenericType(t *testing.T) {
	next := map[string]func(*reader){"a": (*reader).next}
	reading(next, map[string]any{"feed.Stream[event].Recv": recvSeven}).Verify(t, "")
	reading(next, map[string]any{"feed.Stream[event].Recv": recvEight}).ExpectViolation(t, "", "Seven")
}

// A method of an interface with no name is named by the interface as Go
// prints it. Its stub runs where the scenario reads the call: the rule holds
// with the value it gives, and fails with another. Where the scenario reads
// no such call the stub is kept, as one of a shared map is, and the stub the
// scenario does reach still runs.
func TestAStubForAMethodOfAnInterfaceWithNoName(t *testing.T) {
	const now = "interface{Now() int}.Now"
	watched := map[string]func(*reader){"b": (*reader).watched}
	reading(watched, map[string]any{now: watchFive}).Verify(t, "")
	reading(watched, map[string]any{now: watchSix}).ExpectViolation(t, "", "Timed")

	next := map[string]func(*reader){"a": (*reader).next}
	reading(next, map[string]any{"feed.Stream[event].Recv": recvSeven, now: watchFive}).Verify(t, "")
	reading(next, map[string]any{"feed.Stream[event].Recv": recvEight, now: watchFive}).ExpectViolation(t, "", "Seven")
}

// A stub under a name no call has is refused, with the name the call has
// where the check reads one or finds one: the stub would run nowhere, and
// the check would read what it was written to stand in for.
func TestAStubUnderANameNoCallHasIsRefused(t *testing.T) {
	const refused = " names no function, method or function variable of the package or of a package it uses, so it stands in for no call"
	for _, test := range []struct {
		why  string
		run  func(*reader)
		stub string
		want string
	}{
		{"a generic type without the call's type arguments", (*reader).next, "feed.Stream.Recv", `; the check reads a call of "feed.Stream[event].Recv"`},
		{"the same where the scenario reads no such call", (*reader).timed, "feed.Stream.Recv", `; the check names that call "feed.Stream[T].Recv", with the call's types between the brackets`},
		{"a misspelt method", (*reader).timed, "Clock.Noww", `; the check reads a call of "Clock.Now"`},
		{"a function of the package under the package's name", (*reader).timed, "stubs.describe", `; the check names that call "describe"`},
		{"a method under the type that embeds its own", (*reader).measured, "panel.read", `; the check names that call "dial.read"`},
		{"a type under a name of it in another package", (*reader).timed, "feed.Address.String", `; the check names that call "url.URL.String"`},
		{"a name of nothing", (*reader).timed, "nosuch.Thing", "name a stub as a refusal names the call"},
		{"a method an interface with no name does not have", (*reader).timed, "interface{Now() int}.Noww", "name a stub as a refusal names the call"},
		{"an interface with no name that no call of the package is on", (*reader).timed, "interface{Later() int}.Later", "name a stub as a refusal names the call"},
		{"an interface with no name spelled as the source spells it", (*reader).timed, "interface{ Now() int }.Now", `; the check names that call "interface{Now() int}.Now"`},
	} {
		t.Run(test.why, func(t *testing.T) {
			_, err := reading(map[string]func(*reader){"a": test.run}, map[string]any{test.stub: nowFive}).Generate("X")
			if err == nil || !strings.Contains(err.Error(), `the stub "`+test.stub+`"`+refused) || !strings.HasSuffix(err.Error(), test.want) {
				t.Errorf("want the stub %q refused, ending %q, got: %v", test.stub, test.want, err)
			}
		})
	}
}

// One map of stubs serves several scenarios, and each reaches some of its
// calls only. A stub whose call a scenario does not read is kept where
// its name is that of a function there is: of the package, of a package it
// imports, or of a type it names through another package. The stubs the
// scenario does reach run: each rule fails with another value.
func TestAStubAScenarioDoesNotReachIsKept(t *testing.T) {
	shared := func(recv func(*feed.Stream[event]) (event, error), now func(Clock) int) map[string]any {
		return map[string]any{
			"feed.Stream[event].Recv": recv,
			"Clock.Now":               now,
			"describe":                asGo,
			"rand.Intn":               highest,
			"dial.read":               func(dial) int { return 1 },
			"url.URL.String":          func(*feed.Address) string { return "host" },
		}
	}
	next, clock := map[string]func(*reader){"a": (*reader).next}, map[string]func(*reader){"b": (*reader).timed}
	both := map[string]func(*reader){"a": (*reader).next, "b": (*reader).timed}
	for name, actors := range map[string]map[string]func(*reader){"the stream alone": next, "the clock alone": clock, "one caller each": both} {
		t.Run(name, func(t *testing.T) {
			reading(actors, shared(recvSeven, nowFive)).Verify(t, "")
			if actors["a"] != nil {
				reading(actors, shared(recvEight, nowFive)).ExpectViolation(t, "", "Seven")
			}
			if actors["b"] != nil {
				reading(actors, shared(recvSeven, func(Clock) int { return 6 })).ExpectViolation(t, "", "Timed")
			}
		})
	}
}

// Substituting the integer identity must affect exactly its own calls,
// whether the actor calls it directly or passes it through a function value.
func TestInstanceStubs(t *testing.T) {
	const identity = "feed.Identity[int]"
	apply := func(f func(int) int) int { return f(7) }
	copied := func(f func(int) int) int { g := f; return g(7) }
	text := func(s string) string { return s }
	for _, test := range []struct {
		name     string
		run      func(*reader)
		key      string
		stubs    map[string]any
		callback bool
	}{
		{"generic", (*reader).instances, identity, map[string]any{"feed.Identity[string]": text}, false},
		{"concrete", (*reader).concrete, "feed.Number", map[string]any{"feed.Text": text}, false},
		{"named", (*reader).namedIdentity, identity, map[string]any{}, false},
		{"generic callback", (*reader).callback, identity, map[string]any{"feed.Apply": apply}, true},
		{"concrete callback", (*reader).plainCallback, "feed.Number", map[string]any{"feed.Apply": apply}, true},
		{"copied callback", (*reader).plainCallback, "feed.Number", map[string]any{"feed.Apply": copied}, true},
		{"returned callback", (*reader).returnedIdentity, identity, map[string]any{}, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := scenariotest.Run(t, freshReader, test.run).got; got != 7 {
				t.Fatalf("Go returned %d, want 7", got)
			}
			s := reading(map[string]func(*reader){"a": test.run}, test.stubs)
			if test.callback {
				scenariotest.Refused(t, s, "a stub to run it as a callback")
			}
			s.Stubs[test.key] = func(n int) int { return n }
			s.Verify(t, "")
			s.Stubs[test.key] = func(n int) int { return n + 1 }
			s.ExpectViolation(t, "", "Seven")
		})
	}
}

func TestWrongReceiverArgument(t *testing.T) {
	_, err := reading(map[string]func(*reader){"a": (*reader).next}, map[string]any{"feed.Stream[int].Recv": func(*feed.Stream[int]) (int, error) { return 7, nil }}).Generate("X")
	if err == nil || !strings.Contains(err.Error(), "feed.Stream[event].Recv") {
		t.Fatal(err)
	}
}

func TestStubArgumentsDistinguishIdenticalSignatures(t *testing.T) {
	five := func() int { return 5 }
	two := func() int { return 2 }
	for name, run := range map[string]func(*reader){"direct": (*reader).tags, "stored": (*reader).tagValues} {
		t.Run(name, func(t *testing.T) {
			actors := map[string]func(*reader){"a": run}
			reading(actors, map[string]any{"feed.Tag[int]": five, "feed.Tag[string]": two}).Verify(t, "")
			reading(actors, map[string]any{"feed.Tag[int]": five, "feed.Tag[string]": five}).ExpectViolation(t, "", "Seven")
		})
	}
	direct := map[string]func(*reader){"a": (*reader).tags}
	scenariotest.Refused(t, reading(direct, map[string]any{"feed.Tag": five}), "more than one instance")
}

func TestStoredMethod(t *testing.T) {
	r := freshReader()
	r.storedMethod()
	if r.got != 7 {
		t.Fatal(r.got)
	}
	r = freshReader()
	r.storedMethodControl()
	if r.got != 0 {
		t.Fatal(r.got)
	}
	reading(map[string]func(*reader){"a": (*reader).storedMethod}, nil).Verify(t, "")
	reading(map[string]func(*reader){"a": (*reader).storedMethodControl}, nil).ExpectViolation(t, "", "Seven")
}
