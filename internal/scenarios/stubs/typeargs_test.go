package stubs

import (
	"crypto/sha256"
	"maps"
	"regexp"
	"strings"
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenarios/stubs/feed"
	"go.kenn.io/go2tla/internal/scenariotest"
)

// opening is a scenario of the opener, whose caller ends with 7.
func opening(run func(*opener), stubs map[string]any) modelcheck.Scenario[*opener] {
	return modelcheck.Scenario[*opener]{Setup: freshOpener, Actors: map[string]func(*opener){"a": run}, Stubs: stubs, Rules: map[string]func(*opener) bool{"Seven": gotSeven}}
}

func gotSeven(o *opener) bool { return !modelcheck.Done("a") || o.got == 7 }

func getSeven(c *crate[event]) event {
	c.held = event{n: 7}
	return c.held
}

func getEight(c *crate[event]) event {
	c.held = event{n: 8}
	return c.held
}

func nextSeven(supply[event]) event    { return event{n: 7} }
func nextEight(supply[event]) event    { return event{n: 8} }
func sevenBytes(*crate[[]byte]) []byte { return []byte("seven..") }
func eightBytes(*crate[[]byte]) []byte { return []byte("eight...") }

func sevenArray(*crate[[size]byte]) [size]byte             { return [size]byte{7} }
func eightArray(*crate[[size]byte]) [size]byte             { return [size]byte{8} }
func sevenSum(*crate[[sha256.Size]byte]) [sha256.Size]byte { return [sha256.Size]byte{7} }
func eightSum(*crate[[sha256.Size]byte]) [sha256.Size]byte { return [sha256.Size]byte{8} }

// A stub named with the call's type arguments runs wherever the call is:
// also in generic code, which spells the type with a type parameter, and
// under another spelling of the same type. The rule holds with the value the
// stub gives, and fails with another, and the code gives neither.
func TestAStubRunsForTheInstanceACallIsOn(t *testing.T) {
	const get = "crate[event].get"
	for name, test := range map[string]struct {
		run          func(*opener)
		stub         string
		seven, eight any
	}{
		"in a generic function":                    {(*opener).inFunction, get, getSeven, getEight},
		"in one another generic function calls":    {(*opener).inNested, get, getSeven, getEight},
		"in a method of the generic type":          {(*opener).inMethod, get, getSeven, getEight},
		"deferred in a generic function":           {(*opener).inDefer, get, getSeven, getEight},
		"by a method expression in one":            {(*opener).inExpression, get, getSeven, getEight},
		"through a method value in one":            {(*opener).inValue, get, getSeven, getEight},
		"on a type that embeds the instance":       {(*opener).inEmbedding, get, getSeven, getEight},
		"of a generic interface":                   {(*opener).inInterface, "supply[event].next", nextSeven, nextEight},
		"of another package's type":                {(*opener).inStream, "feed.Stream[event].Recv", recvSeven, recvEight},
		"where the code names the type's alias":    {(*opener).openNamed, get, getSeven, getEight},
		"where the stub names the type's alias":    {(*opener).open, "crate[happening].get", getSeven, getEight},
		"where the stub writes byte as uint8":      {(*opener).openBytes, "crate[[]uint8].get", sevenBytes, eightBytes},
		"where a constant gives an array's length": {(*opener).openArray, "crate[[size]byte].get", sevenArray, eightArray},
		"where another package's constant does":    {(*opener).openSum, "crate[[sha256.Size]byte].get", sevenSum, eightSum},
	} {
		t.Run(name, func(t *testing.T) {
			opening(test.run, map[string]any{test.stub: test.seven}).Verify(t, "")
			opening(test.run, map[string]any{test.stub: test.eight}).ExpectViolation(t, "", "Seven")
		})
	}
}

// A stub that only generic code reaches brings the package variables it
// reads, with what an init function left in them, and an init function that
// calls it there runs it.
func TestAStubInGenericCodeUsesPackageVariables(t *testing.T) {
	const get = "crate[event].get"
	opening((*opener).inFunction, map[string]any{get: getWritten}).Verify(t, "")
	opening((*opener).inFunction, map[string]any{get: getNotWritten}).ExpectViolation(t, "", "Seven")
	opening((*opener).count, map[string]any{get: countSeven}).Verify(t, "")
	opening((*opener).count, map[string]any{get: countEight}).ExpectViolation(t, "", "Seven")
}

func getWritten(*crate[event]) event    { return event{n: written["n"]} }
func getNotWritten(*crate[event]) event { return event{n: written["m"]} }

func countSeven(*crate[event]) event {
	counted["n"] = 7
	return event{}
}

func countEight(*crate[event]) event {
	counted["n"] = 8
	return event{}
}

// A method called on a value passes the value's address, which the check
// follows only where no stub gets it.
func TestAStubInGenericCodeTakesNoAddressOfAValue(t *testing.T) {
	_, err := opening((*opener).inBoxed, map[string]any{"crate[event].get": getSeven}).Generate("X")
	if err == nil || !strings.Contains(err.Error(), "o.boxed.again calls a method with a pointer receiver on a value") {
		t.Errorf("want the call refused, got: %v", err)
	}
	opening((*opener).inBoxed, nil).ExpectViolation(t, "", "Seven")
}

// One go statement in generic code starts the stub of each call's type. The
// caller waits for the second goroutine, so it ends only where that one ran
// the stub of its own type.
func TestAGoroutineInGenericCodeRunsTheStubOfItsInstance(t *testing.T) {
	started := func(get func(*crate[event]) event) modelcheck.Scenario[*opener] {
		return opening((*opener).inGoroutines, map[string]any{"crate[event].get": get, "crate[[]byte].get": sevenBytes})
	}
	started(openSeven).Verify(t, "")
	started(openEight).ExpectViolation(t, "", "Seven")
}

func openSeven(c *crate[event]) event {
	c.held = event{n: 7}
	close(c.opened)
	return c.held
}

func openEight(c *crate[event]) event {
	c.held = event{n: 8}
	close(c.opened)
	return c.held
}

// A stub no call of the scenario reaches is kept where its type arguments
// are types its generic type takes. The stub the scenario reaches runs.
func TestAStubWithTypesItsGenericTypeTakesIsKept(t *testing.T) {
	kept := map[string]any{}
	for _, name := range []string{
		"crate[map[string]*event].get",
		"crate[struct{n int}].get",
		"crate[feed.Stream[crate[event]]].get",
		"crate[url.URL].get",
		"crate[*feed.Address].get",
		"ranked[string, ranked[event, any]].value",
		"feed.Stream[*url.URL].Recv",
	} {
		kept[name] = nowFive
	}
	for _, test := range []struct {
		get  any
		want string
	}{{getSeven, ""}, {getEight, "Seven"}} {
		stubs := maps.Clone(kept)
		stubs["crate[event].get"] = test.get
		if test.want == "" {
			opening((*opener).open, stubs).Verify(t, "")
		} else {
			opening((*opener).open, stubs).ExpectViolation(t, "", test.want)
		}
	}
}

// refusalOf gives the line of err that refuses the stub.
func refusalOf(err error, stub string) string {
	if err != nil {
		for line := range strings.Lines(err.Error()) {
			if strings.Contains(line, `the stub "`+stub+`"`) {
				return strings.TrimSpace(line)
			}
		}
	}
	return ""
}

// A stub whose type arguments are no types, or not ones its generic type
// takes, is refused, with the name of a call the check reads or the package
// makes where there is one.
func TestAStubWithOtherTypeArgumentsIsRefused(t *testing.T) {
	const reads, names, declared = `; the check reads a call of "crate[event].get"`, `; the check names that call "crate[event].get"`,
		`; the check names that call "ranked[K, V].value", with the call's types between the brackets`
	for _, test := range []struct {
		why  string
		run  func(*opener)
		stub string
		want string
	}{
		{"a misspelt type", (*opener).open, "crate[evnt].get", reads},
		{"a misspelt type where the call is in generic code", (*opener).inFunction, "crate[evnt].get", reads},
		{"a method the instance does not have", (*opener).open, "crate[event].size", "name a stub as a refusal names the call"},
		{"the type parameter", (*opener).open, "crate[T].get", reads},
		{"the type parameter of the generic code that calls it", (*opener).inFunction, "crate[E].get", reads},
		{"no type argument", (*opener).open, "crate[].get", reads},
		{"a type of the package under the package's name", (*opener).open, "crate[stubs.event].get", reads},
		{"too many", (*opener).open, "crate[event, event].get", reads},
		{"a value", (*opener).open, "crate[7].get", reads},
		{"a type another package does not have", (*opener).open, "crate[feed.Nothing].get", reads},
		{"a type of a package the code does not use", (*opener).open, "crate[nosuch.Thing].get", reads},
		{"where the scenario does not reach the call", (*opener).inStream, "crate[evnt].get", names},
		{"under the type that embeds the instance", (*opener).inStream, "lot[event].get", names},
		{"under an alias of the generic type", (*opener).open, "chest[event].get", names},
		{"too few", (*opener).open, "ranked[string].value", declared},
		{"a type the constraint does not allow", (*opener).open, "ranked[[]byte, event].value", declared},
	} {
		t.Run(test.why, func(t *testing.T) {
			_, err := opening(test.run, map[string]any{test.stub: nowFive, "feed.Stream[event].Recv": recvSeven}).Generate("X")
			if message := refusalOf(err, test.stub); !strings.Contains(message, "names no function") || !strings.HasSuffix(message, test.want) {
				t.Errorf("want the stub %q refused, ending %q, got: %v", test.stub, test.want, err)
			}
		})
	}
}

// Two names that spell one type in two ways name one call, and a map that
// holds both is refused, whether or not the scenario reaches the call. Each
// name alone is accepted, as the tests above show.
func TestTwoStubsForOneInstanceAreRefused(t *testing.T) {
	for _, test := range []struct {
		why           string
		run           func(*opener)
		first, second string
		stub, other   any
	}{
		{"byte and uint8", (*opener).openBytes, "crate[[]byte].get", "crate[[]uint8].get", sevenBytes, eightBytes},
		{"where no call is reached", (*opener).open, "crate[[]byte].get", "crate[[]uint8].get", sevenBytes, eightBytes},
		{"a type and its alias", (*opener).open, "crate[event].get", "crate[happening].get", getSeven, getEight},
		{"a type and its alias in another package", (*opener).open, "crate[feed.Address].get", "crate[url.URL].get", nowFive, nowFive},
		{"a name as the check prints it and one with spaces", (*opener).open, "crate[ event ].get", "crate[event].get", getSeven, getEight},
		{"a length and its constant", (*opener).openArray, "crate[[4]byte].get", "crate[[size]byte].get", sevenArray, eightArray},
	} {
		t.Run(test.why, func(t *testing.T) {
			_, err := opening(test.run, map[string]any{test.first: test.stub, test.second: test.other}).Generate("X")
			if want := `the stubs "` + test.first + `" and "` + test.second + `" name one call`; err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("want %s, got: %v", want, err)
			}
		})
	}
}

// A refusal gives a name to use. A stub under that name runs: the rule holds
// with the value it gives, and fails with another.
func TestTheNameARefusalGivesWorks(t *testing.T) {
	quoted := regexp.MustCompile(`"([^"]+)"$|no stub matches (.+): `)
	for _, test := range []struct {
		why          string
		run          func(*opener)
		stubs        map[string]any
		seven, eight any
	}{
		{"for a misspelt type", (*opener).open, map[string]any{"crate[evnt].get": nowFive}, getSeven, getEight},
		{"for a type parameter", (*opener).inFunction, map[string]any{"crate[E].get": nowFive}, getSeven, getEight},
		{"for no type argument", (*opener).inFunction, map[string]any{"crate.get": nowFive}, getSeven, getEight},
		{"for a type that embeds the instance", (*opener).inEmbedding, map[string]any{"lot[event].get": nowFive}, getSeven, getEight},
		{"for an alias of the generic type", (*opener).open, map[string]any{"chest[event].get": nowFive}, getSeven, getEight},
		{"for another instance", (*opener).inFunction, map[string]any{"crate[[]byte].get": sevenBytes}, getSeven, getEight},
		{"for bytes", (*opener).openBytes, map[string]any{"crate[event].get": getSeven}, sevenBytes, eightBytes},
		{"for an array", (*opener).openArray, map[string]any{"crate[[5]byte].get": nowFive}, sevenArray, eightArray},
		{"for a type of another package", (*opener).inAddress, map[string]any{"crate[url.Url].get": nowFive}, addressSeven, addressEight},
		{"for a method of another package's type", (*opener).inStream, map[string]any{"feed.Stream.Recv": nowFive}, recvSeven, recvEight},
	} {
		t.Run(test.why, func(t *testing.T) {
			_, err := opening(test.run, test.stubs).Generate("X")
			if err == nil {
				t.Fatal("want the stub refused")
			}
			for line := range strings.Lines(err.Error()) {
				match := quoted.FindStringSubmatch(strings.TrimSpace(line))
				if match == nil {
					continue
				}
				name := match[1] + match[2]
				opening(test.run, map[string]any{name: test.seven}).Verify(t, "")
				opening(test.run, map[string]any{name: test.eight}).ExpectViolation(t, "", "Seven")
				return
			}
			t.Fatalf("no name in: %v", err)
		})
	}
	// The name of a method no code calls has its type's parameters, for
	// which the message says to write the types.
	_, err := opening((*opener).open, map[string]any{"ranked[string].value": nowFive}).Generate("X")
	if want := `"ranked[K, V].value", with the call's types between the brackets`; !strings.HasSuffix(refusalOf(err, "ranked[string].value"), want) {
		t.Fatalf("want %s, got: %v", want, err)
	}
	opening((*opener).open, map[string]any{"ranked[string, event].value": nowFive, "crate[event].get": getSeven}).Verify(t, "")
}

func addressSeven(*crate[feed.Address]) feed.Address { return feed.Address{Host: "seven"} }
func addressEight(*crate[feed.Address]) feed.Address { return feed.Address{Host: "eight"} }

// One generic function called with two types runs a stub for each.
func TestEachInstanceInGenericCodeRunsItsOwnStub(t *testing.T) {
	const bytes, events = "crate[[]byte].get", "crate[event].get"
	opening((*opener).inBoth, map[string]any{bytes: sevenBytes, events: getSeven}).Verify(t, "")
	opening((*opener).inBoth, map[string]any{bytes: eightBytes, events: getSeven}).ExpectViolation(t, "", "Seven")
	opening((*opener).inBoth, map[string]any{bytes: sevenBytes, events: getEight}).ExpectViolation(t, "", "Seven")
	scenariotest.Refused(t, opening((*opener).inBoth, map[string]any{events: getSeven}), "no stub matches crate[[]byte].get")
	scenariotest.Refused(t, opening((*opener).inBoth, map[string]any{bytes: getSeven, events: sevenBytes}), "the stub for crate[event].get must take (*crate[event])")
}

// Generic code that calls a method of a generic interface runs the method of
// the package's type the interface holds, also in an init function.
func TestAGenericInterfaceInGenericCode(t *testing.T) {
	for _, run := range []func(*opener){(*opener).inOwn, (*opener).inInit, (*opener).inTally, (*opener).inSink} {
		if got := scenariotest.Run(t, freshOpener, run).got; got != 7 {
			t.Fatalf("Go gave %d, want 7", got)
		}
		opening(run, nil).Verify(t, "")
		opposite := opening(run, nil)
		opposite.Rules = map[string]func(*opener) bool{"NotSeven": func(o *opener) bool { return !modelcheck.Done("a") || o.got != 7 }}
		opposite.ExpectViolation(t, "", "NotSeven")
	}
}

// Two functions each declare a type item. No name tells the two apart.
func TestTwoTypesOfOneNameAreRefused(t *testing.T) {
	scenariotest.Refused(t, opening((*opener).inFunctions, map[string]any{"crate[item].get": nowFive}), "names more than one instance, whose type arguments have one name")
}

func streamSeven(*feed.Stream[int]) (int, error) {
	consumed["n"] = 7
	return 0, nil
}

func streamEight(*feed.Stream[int]) (int, error) {
	consumed["n"] = 8
	return 0, nil
}

func streamText(*feed.Stream[string]) (string, error) { return "", nil }

// One stub may name its package by the name and another by the import path.
// Each still counts where the check looks for what an init function changes.
func TestAStubCountsHoweverAnotherSpellsThePackage(t *testing.T) {
	const path = "go.kenn.io/go2tla/internal/scenarios/stubs/"
	for _, number := range []string{"feed.Stream[int].Recv", path + "feed.Stream[int].Recv"} {
		for _, text := range []string{"feed.Stream[string].Recv", path + "feed.Stream[string].Recv"} {
			opening((*opener).inConsumed, map[string]any{number: streamSeven, text: streamText}).Verify(t, "")
			opening((*opener).inConsumed, map[string]any{number: streamEight, text: streamText}).ExpectViolation(t, "", "Seven")
		}
	}
	same := func(n int) int { return n }
	next := func(n int) int { return n + 1 }
	text := func(s string) string { return s }
	actors := map[string]func(*reader){"a": (*reader).instances}
	reading(actors, map[string]any{"feed.Identity[int]": same, path + "feed.Identity[string]": text}).Verify(t, "")
	reading(actors, map[string]any{"feed.Identity[int]": next, path + "feed.Identity[string]": text}).ExpectViolation(t, "", "Seven")
}

// An init function writes through an interface the check cannot follow: it
// holds an instance of a generic type, or a type that has the method by
// embedding another interface. The check must say so, and not leave the
// variable as it was: Go gives 7.
func TestAnInitFunctionThatWritesThroughAnInterface(t *testing.T) {
	zero := func(run func(*opener)) modelcheck.Scenario[*opener] {
		if got := scenariotest.Run(t, freshOpener, run).got; got != 7 {
			t.Fatalf("Go gave %d, want 7", got)
		}
		s := opening(run, nil)
		s.Rules = map[string]func(*opener) bool{"Zero": func(o *opener) bool { return o.got == 0 }}
		return s
	}
	scenariotest.Refused(t, zero((*opener).inVault), "vault[string]")
	scenariotest.Refused(t, zero((*opener).inDrawn), "lid[int]")
	scenariotest.UnfinishedBecause(t, zero((*opener).inPoured), "", "a stubs.cork")
}

// A method of the same name that takes another type is not the one the init
// function calls, so what that one does is not read.
func TestAnInitFunctionThatCallsAnotherMethodOfTheName(t *testing.T) {
	s := opening((*opener).inPosted, nil)
	s.Rules = map[string]func(*opener) bool{"Zero": func(o *opener) bool { return o.got == 0 }}
	s.Verify(t, "")
	s.Rules = map[string]func(*opener) bool{"Seven": gotSeven}
	s.ExpectViolation(t, "", "Seven")
}

// A type that has a method of the name but does not implement the interface
// is not what the init function calls. One that does implement it is, and so
// is one that a library's value may hold.
func TestAnInitFunctionThatCallsAMethodOnlySomeTypesCanRun(t *testing.T) {
	for _, run := range []func(*opener){(*opener).inCranked, (*opener).inSpilled} {
		s := opening(run, nil)
		s.Rules = map[string]func(*opener) bool{"Zero": func(o *opener) bool { return o.got == 0 }}
		s.Verify(t, "")
		s.Rules = map[string]func(*opener) bool{"Seven": gotSeven}
		s.ExpectViolation(t, "", "Seven")
	}

	opening((*opener).inPrimed, nil).Verify(t, "")
	s := opening((*opener).inPrimed, nil)
	s.Rules = map[string]func(*opener) bool{"Zero": func(o *opener) bool { return o.got == 0 }}
	s.ExpectViolation(t, "", "Zero")

	scenariotest.Refused(t, opening((*opener).inFilled, nil), "io.NopCloser")
}
