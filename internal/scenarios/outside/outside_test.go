package outside

import (
	"net"
	"strings"
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenarios/outside/lib"
	"go.kenn.io/go2tla/internal/scenariotest"
)

func done(b *box) bool    { return !modelcheck.Done("a") || b.done }
func isOK(b *box) bool    { return !modelcheck.Done("a") || b.ok }
func notOK(b *box) bool   { return !modelcheck.Done("a") || !b.ok }
func zero(b *box) bool    { return !modelcheck.Done("a") || b.n == 0 }
func less(b *box) bool    { return !modelcheck.Done("a") || b.n == -1 }
func isOne(b *box) bool   { return !modelcheck.Done("a") || b.n == 1 }
func small(b *box) bool   { return !modelcheck.Done("a") || b.n >= -1 && b.n <= 1 }
func present(b *box) bool { return !modelcheck.Done("a") || b.present }
func empty(b *box) bool   { return !modelcheck.Done("a") || !b.done || b.text == "" }
func hasText(b *box) bool { return !modelcheck.Done("a") || !b.done || b.text != "" }
func notDone(b *box) bool { return !modelcheck.Done("a") || !b.done }
func always(b *box) bool  { return true }

// strconv.Atoi may give any integer and any error, so a rule on either
// fails, while the code after the call runs on every path.
func TestACallOfAnotherPackageGivesAnyValue(t *testing.T) {
	scenariotest.Verify(t, fresh, (*box).parse, "Done", done)
	scenariotest.Breaks(t, fresh, (*box).parse, "Parsed", isOK)
	scenariotest.Breaks(t, fresh, (*box).parse, "Failed", notOK)
	scenariotest.Breaks(t, fresh, (*box).parse, "Zero", zero)
	scenariotest.Verify(t, fresh, (*box).parse, "Small", small)
	scenariotest.Breaks(t, fresh, (*box).parse, "One", isOne)
	scenariotest.Breaks(t, fresh, (*box).parse, "MinusOne", less)
	// cmp.Compare of integers or strings is read exactly.
	scenariotest.Verify(t, fresh, (*box).compareStrings, "Less", less)
	scenariotest.Breaks(t, fresh, (*box).compareStringsAfter, "Less", less)
	scenariotest.Verify(t, fresh, (*box).compare, "Less", less)
}

// A stub stands in for a generic function of another package, with the
// call's type arguments in its signature.
func TestAStubStandsInForAGenericCall(t *testing.T) {
	stubbed := func(stub func(a, b int) int) modelcheck.Scenario[*box] {
		s := scenariotest.One(fresh, (*box).compare, "Less", less)
		s.Stubs = map[string]any{"cmp.Compare": stub}
		return s
	}
	stubbed(func(a, b int) int { return -1 }).Verify(t, "")
	stubbed(func(a, b int) int { return 1 }).ExpectViolation(t, "", "Less")
}

// errors.Is on an error another package returned may give either answer,
// and its Error any text.
// errors.As into a type of the package ends the check there, where the
// check cannot follow the chain.
func TestAnErrorOfAnotherPackage(t *testing.T) {
	scenariotest.Breaks(t, fresh, (*box).eof, "Is", isOK)
	scenariotest.Breaks(t, fresh, (*box).eof, "IsNot", notOK)
	scenariotest.Breaks(t, fresh, (*box).describe, "Empty", empty)
	scenariotest.Breaks(t, fresh, (*box).describe, "Text", hasText)
	scenariotest.UnfinishedBecause(t, scenariotest.One(fresh, (*box).asOwn, "Any", always), "",
		"errors.As meets an error a call outside the package returned")
}

// A *regexp.Regexp is an object of another package the check holds as an
// identity. A method of one gives any value; on a nil one the check ends,
// as most such methods stop the program.
func TestAnObjectOfAnotherPackage(t *testing.T) {
	scenariotest.Breaks(t, withPattern, (*box).match, "Matched", isOK)
	scenariotest.Breaks(t, withPattern, (*box).match, "Missed", notOK)
	scenariotest.UnfinishedBecause(t, scenariotest.One(fresh, (*box).match, "Any", always), "",
		"b.re.MatchString (regexp.Regexp.MatchString) is called on a nil *regexp.Regexp")
}

// regexp.Compile gives a nil *regexp.Regexp only with an error, as Go's
// functions do, so code that checks the error never calls a method on nil.
// Code that does not check it may.
func TestAnObjectIsNilOnlyWithAnError(t *testing.T) {
	scenariotest.Breaks(t, fresh, (*box).compile, "Compiled", present)
	scenariotest.Verify(t, fresh, (*box).compile, "Any", always)
	scenariotest.UnfinishedBecause(t, scenariotest.One(fresh, (*box).compileUnchecked, "Any", always), "",
		"re.MatchString (regexp.Regexp.MatchString) is called on a nil *regexp.Regexp")
}

// A dropped result needs no value. If the call also returns an error
// and the caller keeps it, both branches on the error are reachable.
func TestADroppedResultNeedsNoValue(t *testing.T) {
	scenariotest.Verify(t, fresh, (*box).splitDropped, "Done", done)
	scenariotest.Breaks(t, fresh, (*box).splitDropped, "NotDone", notDone)
	scenariotest.Verify(t, fresh, (*box).readDir, "Done", done)
	scenariotest.Breaks(t, fresh, (*box).readDir, "Read", isOK)
	scenariotest.Breaks(t, fresh, (*box).readDir, "Failed", notOK)
}

// Go evaluates what a call is made on and given before the call, and
// stops on an index out of range or a division by zero there.
func TestACallsArgumentsAreEvaluated(t *testing.T) {
	for name, test := range map[string]struct {
		run  func(*box)
		want string
	}{
		"argument": {(*box).index, "index out of range"},
		"receiver": {(*box).firstWait, "index out of range"},
		"sleep":    {(*box).sleepDivided, "integer divide by zero"},
		"time":     {(*box).later, "integer divide by zero"},
	} {
		stopped := scenariotest.Panic(t, scenariotest.One(fresh, test.run, "Any", always), "")
		if got := stopped.State["fatal error"]; !strings.Contains(got, test.want) {
			t.Errorf("%s: fatal error %q", name, got)
		}
	}
}

// == between an error of another package and io.EOF ends the check: the
// check does not know which error it is. errors.Is gives either answer.
func TestComparingAnErrorOfAnotherPackageEndsTheCheck(t *testing.T) {
	scenariotest.UnfinishedBecause(t, scenariotest.One(fresh, (*box).isEOF, "Any", always), "",
		"this == or != compares an error a call outside the package returned")
	scenariotest.Verify(t, fresh, (*box).parse, "Any", always)
}

// A call given what can reach the scenario's shared values, or one whose
// result the check cannot make up, is refused, with the stub to add.
func TestWhatThePolicyRefuses(t *testing.T) {
	scenariotest.Refusals(t, fresh, "Any", always, []scenariotest.Refusal[*box]{
		{(*box).build, `b.held.Clear (lib.Record.Clear) is outside the package the check reads, and is called on b.held, a value the scenario holds, through a pointer`},
		{(*box).fatal, `log.Fatalf stops the program or the goroutine, which a scenario check does not follow: call it from a function of the package with fixed parameters, and give that function a stub`},
		{(*box).exit, `os.Exit stops the program or the goroutine, which a scenario check does not follow: add a stub for it, "os.Exit"`},
		{(*box).isNaN, `cmplx.IsNaN is outside the package the check reads, and is given b.samples[0], which the check cannot read`},
		{(*box).lockThrough, `b.locker.Lock (sync.Locker.Lock) is a method of an interface, and no type of the package implements it: it is a sync operation, which a scenario check does not guess`},
	})
}

// An interface that holds a value of another package that reaches the
// scenario's values, as a sort.IntSlice of its slice, ends the check where
// its method runs: the method may change them.
func TestAnInterfaceHoldingSharedValuesEndsTheCheck(t *testing.T) {
	scenariotest.UnfinishedBecause(t, scenariotest.One(fresh, (*box).swap, "Any", always), "",
		"the interface holds a value of another package that reaches values the scenario shares, whose Swap the check cannot follow")
}

// A struct another package returns is its zero value or one whose fields
// all take another value; a pointer is a new such object, nil only beside
// an error.
func TestAStructOrPointerOfAnotherPackage(t *testing.T) {
	zeroX := func(b *box) bool { return !modelcheck.Done("a") || b.n == 0 }
	otherX := func(b *box) bool { return !modelcheck.Done("a") || b.n != 0 }
	scenariotest.Breaks(t, fresh, (*box).point, "Zero", zeroX)
	scenariotest.Breaks(t, fresh, (*box).point, "Other", otherX)
	named := func(b *box) bool { return !modelcheck.Done("a") || !b.done || b.text != "" }
	unnamed := func(b *box) bool { return !modelcheck.Done("a") || !b.done || b.text == "" }
	scenariotest.Verify(t, fresh, (*box).current, "Named", named)
	scenariotest.Breaks(t, fresh, (*box).current, "Unnamed", unnamed)
}

// A field of a struct another package returns that the check cannot make
// up, as a slice, a map or a pointer, keeps its zero value, and the struct's other
// fields still take the policy's values.
func TestAFieldTheCheckCannotMakeUpIsZero(t *testing.T) {
	noTags := func(b *box) bool { return !b.done || (b.n == 0 && !b.present) }
	unnamed := func(b *box) bool { return !b.done || b.text == "" }
	scenariotest.Verify(t, fresh, (*box).record, "NoTags", noTags)
	scenariotest.Breaks(t, fresh, (*box).record, "Unnamed", unnamed)
	// A request whose header map is zero is made, beside no error.
	notMade := func(b *box) bool { return !b.done || !b.ok }
	scenariotest.Breaks(t, fresh, (*box).request, "NotMade", notMade)
}

// A pointer to a struct another package makes may be nil where no error
// comes with it; one no code reads makes no object; a *time.Time and two
// such pointers at once are refused.
func TestAnOptionalPointerOfAnotherPackage(t *testing.T) {
	scenariotest.Breaks(t, fresh, (*box).optional, "Missing", isOK)
	scenariotest.Breaks(t, fresh, (*box).optional, "Found", notOK)
	scenariotest.Verify(t, fresh, (*box).manyDropped, "Done", done)
	scenariotest.Refusals(t, fresh, "Any", always, []scenariotest.Refusal[*box]{
		{(*box).pair, "lib.Pair is outside the package the check reads, and returns more than one pointer to a struct the check makes up"},
		{(*box).whenever, "lib.When is outside the package the check reads, and returns a *time.Time, which the check cannot make up"},
	})
}

// errors.AsType of another package's type, on an error another package
// returned, may find one or not, and one it finds is made as the policy
// makes a struct: a field the check cannot make up is zero.
func TestAsTypeOfAnotherPackagesError(t *testing.T) {
	b := fresh()
	b.asLib()
	if !b.ok || b.text != "x" {
		t.Fatalf("Go finds %q, %v", b.text, b.ok)
	}
	notFound := func(b *box) bool { return !b.done || !b.ok }
	found := func(b *box) bool { return !b.done || b.ok }
	unnamed := func(b *box) bool { return !b.done || b.text == "12" || b.text == "" }
	noPath := func(b *box) bool { return !b.done || b.n == 0 }
	scenariotest.Breaks(t, fresh, (*box).asLib, "NotFound", notFound)
	scenariotest.Breaks(t, fresh, (*box).asLib, "Found", found)
	scenariotest.Breaks(t, fresh, (*box).asLib, "Unnamed", unnamed)
	scenariotest.Verify(t, fresh, (*box).asLib, "NoPath", noPath)
	// errors.As into a variable of that type reads the same way.
	scenariotest.Breaks(t, fresh, (*box).asLibInto, "NotFound", notFound)
	scenariotest.Breaks(t, fresh, (*box).asLibInto, "Found", found)
}

// errors.AsType finds an error the package made, of its own type or of
// another package's, along the chain it wrapped, as Go does.
func TestAsTypeFindsWhatThePackageMade(t *testing.T) {
	for name, test := range map[string]struct {
		run         func(*box)
		want        string
		found, diff func(*box) bool
	}{
		"own": {(*box).asOwnType, "12",
			func(b *box) bool { return !b.done || (b.ok && b.text == "12") },
			func(b *box) bool { return !b.done || b.text != "12" }},
		"other": {(*box).asMadeHere, "c",
			func(b *box) bool { return !b.done || (b.ok && b.text == "c") },
			func(b *box) bool { return !b.done || b.text != "c" }},
	} {
		t.Run(name, func(t *testing.T) {
			b := fresh()
			test.run(b)
			if !b.ok || b.text != test.want {
				t.Fatalf("Go finds %q, %v", b.text, b.ok)
			}
			scenariotest.Verify(t, fresh, test.run, "Found", test.found)
			scenariotest.Breaks(t, fresh, test.run, "Other", test.diff)
		})
	}
}

// errors.AsType of the package's own type on an error another package
// returned ends the check, as errors.As does; an interface is refused.
func TestAsTypeItCannotFollow(t *testing.T) {
	scenariotest.UnfinishedBecause(t, scenariotest.One(fresh, (*box).asOwnInOutside, "Any", always), "",
		"errors.AsType meets an error a call outside the package returned, whose chain the check cannot follow")
	scenariotest.Refused(t, scenariotest.One(fresh, (*box).asInterface, "Any", always),
		"a scenario check reads errors.AsType of a named type that is not an interface")
}

// A type of another package the check cannot make up is refused.
func TestAsTypeOfATypeItCannotMakeUp(t *testing.T) {
	scenariotest.Refused(t, scenariotest.One(fresh, (*box).asProblemsOutside, "Any", always),
		"errors.AsType[lib.Problems] asks for a lib.Problems, which the check cannot make up")
}

// A call is assumed not to write into the shared values it is given, so a
// library call that reads a slice reads, and gives any text.
func TestACallThatReadsWhatItIsGivenReads(t *testing.T) {
	text := func(b *box) bool { return !b.done || b.text == "" }
	scenariotest.Breaks(t, named, (*box).joined, "Empty", text)
	// A method of strings.Builder on a value the box holds reads, and
	// String gives any text.
	scenariotest.Breaks(t, named, (*box).built, "Empty", text)
	// The call gives any integer, so a rule that it gives 0 fails.
	zero := func(b *box) bool { return !b.done || b.n == 0 }
	scenariotest.Breaks(t, named, (*box).counted, "Zero", zero)
	// maps.Copy into a map of the function's own only reads its source.
	scenariotest.Breaks(t, named, (*box).copiedFrom, "Zero", zero)
	// The length of a slice passed on to a function of the module the
	// package keeps to itself is a copy.
	scenariotest.Breaks(t, named, (*box).countedPrivately, "Zero", zero)
	// A struct passed on by value is a copy, so passing it on is no write.
	scenariotest.Breaks(t, named, (*box).described, "Empty", text)
	// .Message on an error the policy made up reads, and gives any text.
	message := func(b *box) bool { return !b.done || !b.ok || b.text == "" }
	scenariotest.Breaks(t, named, (*box).message, "Empty", message)
}

// A call that writes into what it is given is refused: a library writer,
// a Read given bytes, and a function of the module whose body writes
// through the parameter, which the message names with its line.
func TestACallThatWritesWhatItIsGivenIsRefused(t *testing.T) {
	scenariotest.Refusals(t, named, "Any", always, []scenariotest.Refusal[*box]{
		{(*box).filledModule, "which lib.Source.Read writes into through its parameter p at lib.go:"},
		{(*box).filledLib, "is given b.names, a []string, which lib.Fill writes into through its parameter xs at lib.go:"},
		{(*box).appended, "which lib.Add writes into through its parameter xs at lib.go:"},
		{(*box).sortedLib, "which lib.SortAll writes into through its parameter xs at lib.go:"},
		{(*box).reset, "which lib.Reset writes into through its parameter r at lib.go:"},
		{(*box).touched, "which lib.Error.Touch writes into through its parameter e at lib.go:"},
		{(*box).cleared, "which lib.ClearAll writes into through its parameter m at lib.go:"},
		{(*box).aliased, "which lib.Alias writes into through its parameter xs at lib.go:"},
		{(*box).sortedTail, "which lib.SortTail writes into through its parameter xs at lib.go:"},
		{(*box).readInto, "which lib.ReadInto writes into through its parameter p at lib.go:"},
		{(*box).clearedHeld, "which lib.ClearHeld writes into through its parameter h at lib.go:"},
		{(*box).wrapped, "which lib.Wrap writes into through its parameter xs at lib.go:"},
		{(*box).drained, "is given b.ch, a chan int, which the call may send on, receive from or close"},
		{(*box).ran, "is given b.bump, a func(), which the call may run"},
		{(*box).swapped, "which sort.IntSlice.Swap writes into"},
		{(*box).copiedOut, "is given b.w, a io.Writer, which io.CopyBuffer writes into"},
		{(*box).forwardedRenamed, "which lib.ForwardRenamed writes into through its parameter xs at lib.go:"},
		{(*box).lookedUp, "which lib.LookupStore writes into through its parameter m at lib.go:"},
		{(*box).filledPrivately, "which lib.FillPrivately writes into through its parameter xs at lib.go:"},
	})
}

// A method of the module called on a nil pointer to a struct ends the
// check, as reading through nil stops Go; a slice made with a negative
// length for a call's argument stops the program, though the call is
// guessed.
func TestWhatTheCallerEvaluatesStillStops(t *testing.T) {
	scenariotest.UnfinishedBecause(t, scenariotest.One(named, (*box).nilMessage, "Any", always), "",
		"e.Message (lib.Error.Message) is called on a nil *lib.Error")
	scenariotest.PanicWithPrefix(t, scenariotest.One(named, (*box).madeNegative, "Any", always), "",
		"panic: runtime error: makeslice: len out of range")
	scenariotest.PanicWithPrefix(t, scenariotest.One(named, (*box).peekFirst, "Any", always), "",
		"panic: runtime error: index out of range [0] with length 0")
}

// A slice another package returns is nil or one made-up element, as Go's
// strings.Split may give one; a slice of bytes too.
func TestASliceOfAnotherPackageIsNilOrOneElement(t *testing.T) {
	b := fresh()
	b.splitCount()
	if b.n != 1 {
		t.Fatalf("Go gives %d", b.n)
	}
	nilOrOne := func(b *box) bool { return !b.done || b.n == 0 || b.n == 1 }
	none := func(b *box) bool { return !b.done || b.n != 0 }
	single := func(b *box) bool { return !b.done || b.n != 1 }
	scenariotest.Verify(t, fresh, (*box).splitCount, "NilOrOne", nilOrOne)
	scenariotest.Breaks(t, fresh, (*box).splitCount, "None", none)
	scenariotest.Breaks(t, fresh, (*box).splitCount, "Single", single)
	// The element is the sample's other text.
	first := func(b *box) bool { return !b.done || b.text == "12" || b.text == "" }
	scenariotest.Breaks(t, fresh, (*box).splitFirst, "First", first)
	scenariotest.Verify(t, fresh, (*box).upperLen, "NilOrOne", nilOrOne)
	scenariotest.Breaks(t, fresh, (*box).upperLen, "Single", single)
	// A slice of pointers is nil only.
	zero := func(b *box) bool { return !b.done || b.n == 0 }
	scenariotest.Verify(t, fresh, (*box).sources, "Zero", zero)
	scenariotest.Breaks(t, fresh, (*box).sources, "NotZero", func(b *box) bool { return !b.done || b.n != 0 })
}

// An interface another package returns holds a value whose methods follow
// the policy, nil only beside an error; a context is one never done.
func TestAnInterfaceOrContextOfAnotherPackage(t *testing.T) {
	isDir := func(b *box) bool { return !b.done || !b.ok }
	scenariotest.Breaks(t, fresh, (*box).lstat, "NotDir", isDir)
	scenariotest.Verify(t, fresh, (*box).lstat, "Any", always)
	live := func(b *box) bool { return !b.done || b.ok }
	scenariotest.Verify(t, fresh, (*box).detached, "Live", live)
	scenariotest.Breaks(t, fresh, (*box).detached, "Dead", func(b *box) bool { return !b.done || !b.ok })
	// Two such values have no identity the check knows, so == ends it.
	scenariotest.UnfinishedBecause(t, scenariotest.One(fresh, (*box).sameInfo, "Any", always), "",
		"compares a value a call outside the package returned in an interface")
	// An interface that is an error holds an error of another package,
	// which may wrap io.EOF.
	notEOF := func(b *box) bool { return !b.done || !b.ok }
	scenariotest.Breaks(t, fresh, (*box).failureIsEOF, "NotEOF", notEOF)
}

// A func() another package returns does nothing where it is called, as a
// release whose work the check does not follow.
func TestAFuncOfAnotherPackageDoesNothing(t *testing.T) {
	three := func(b *box) bool { return !b.done || b.n == 3 }
	scenariotest.Verify(t, fresh, (*box).acquired, "Three", three)
	finished := func(b *box) bool { return !b.done }
	scenariotest.Breaks(t, fresh, (*box).acquired, "Finished", finished)
	// Go makes what the release is given, with its checks.
	scenariotest.PanicWithPrefix(t, scenariotest.One(fresh, (*box).releasedMade, "Any", always), "",
		"panic: runtime error: makeslice: len out of range")
	// A stub for the call gives its own function, which the check follows
	// out of the stub's returns.
	stubbed := scenariotest.One(fresh, (*box).acquired, "Three", three)
	stubbed.Stubs = map[string]any{"lib.Acquire": func() (func(), error) { return func() {}, nil }}
	stubbed.Verify(t, "")
	stubbed.Rules = map[string]func(*box) bool{"Finished": finished}
	stubbed.ExpectViolation(t, "", "Finished")
}

// A variable of another package that holds a function, as a seam its
// tests replace, runs the stub that stands in for it, and the function the
// stub returns is followed. Without a stub the call is refused.
func TestAStubStandsInForAVariableThatHoldsAFunction(t *testing.T) {
	b := fresh()
	b.hooked()
	if !b.ok || !b.done {
		t.Fatalf("Go gives %v, %v", b.ok, b.done)
	}
	ok := func(b *box) bool { return !b.done || b.ok }
	hooked := func(hook any) modelcheck.Scenario[*box] {
		s := scenariotest.One(fresh, (*box).hooked, "OK", ok)
		s.Stubs = map[string]any{"lib.Hook": hook}
		return s
	}
	hooked(func(n int) (func(), bool) { return func() {}, true }).Verify(t, "")
	hooked(func(n int) (func(), bool) { return func() {}, false }).ExpectViolation(t, "", "OK")
	// The function the stub returns runs where the code defers it.
	scenariotest.PanicWithPrefix(t, hooked(func(n int) (func(), bool) {
		return func() {
			var m map[string]int
			m["released"] = 1
		}, true
	}), "", "panic: assignment to entry in nil map")
	scenariotest.Refused(t, scenariotest.One(fresh, (*box).hooked, "OK", ok),
		"lib.Hook is a call through a value that holds a function")
}

// A type assertion on what a call outside the package returned ends the
// check, since the check does not know the type it holds. Where it meets
// nil, the check reads it.
func TestATypeAssertionOnAnOutsideValueEndsTheCheck(t *testing.T) {
	for _, run := range []func(*box){(*box).assertOutsideError, (*box).assertOutsideValue} {
		scenariotest.UnfinishedBecause(t, scenariotest.One(fresh, run, "Any", always), "",
			"this type assertion asks what a call outside the package returned")
	}
	notOK := func(b *box) bool { return !b.done || !b.ok }
	scenariotest.Verify(t, fresh, (*box).assertOutsideNil, "NotOK", notOK)
	scenariotest.Breaks(t, fresh, (*box).assertOutsideNil, "OK", func(b *box) bool { return !b.done || b.ok })
}

// A pointer or an interface another package returns beside a bool follows
// the comma-ok idiom: nil only with false, and a value only with true. Code
// that reads the value where the bool is true never meets nil; code that
// reads it where the bool is false always does.
func TestACommaOKResultIsNilOnlyWithFalse(t *testing.T) {
	b := fresh()
	b.text = "a"
	b.foundInfo()
	if b.n != 1 {
		t.Fatalf("Go gives %d", b.n)
	}
	finished := func(b *box) bool { return true }
	scenariotest.Verify(t, fresh, (*box).foundInfo, "Any", finished)
	scenariotest.Breaks(t, fresh, (*box).foundInfo, "Found", func(b *box) bool { return !b.done || b.n == 0 })
	scenariotest.PanicWithPrefix(t, scenariotest.One(fresh, (*box).foundInfoWrong, "Any", finished), "",
		"panic: runtime error: invalid memory address or nil pointer dereference")
	scenariotest.Verify(t, fresh, (*box).failureText, "Any", finished)
	// A context is made up only as one that is not nil, so a context
	// lookup keeps both answers.
	scenariotest.Breaks(t, fresh, (*box).contextFound, "Found", func(b *box) bool { return !b.done || b.ok })
	scenariotest.Breaks(t, fresh, (*box).contextFound, "Missing", func(b *box) bool { return !b.done || !b.ok })
	// A string is no pointer: an empty name can be found, and a name can
	// be there without being found.
	scenariotest.Breaks(t, fresh, (*box).nameFound, "NoEmptyFound", func(b *box) bool { return !b.done || !b.ok || b.text != "" })
	scenariotest.Breaks(t, fresh, (*box).nameFound, "NoTextMissing", func(b *box) bool { return !b.done || b.ok || b.text == "" })
	scenariotest.Breaks(t, fresh, (*box).failureText, "NotFailure", func(b *box) bool { return !b.done || !b.ok })
}

// A pointer to a generic type of another package whose fields no other
// package can name, as *lib.Stream[lib.Info], is held as any such
// pointer is: compared with nil, kept, and called on under the policy.
func TestAPointerToAGenericTypeOfAnotherPackage(t *testing.T) {
	opened := func(s *subscriber) bool { return !modelcheck.Done("a") || !s.done || s.opened }
	scenariotest.Verify(t, freshSubscriber, (*subscriber).reopen, "Opened", opened)
	scenariotest.Breaks(t, freshSubscriber, (*subscriber).reopenControl, "Opened", opened)
}

// Each handle a function known to make one makes, as regexp.MustCompile
// or os.Pipe, is an object of its own: two key two entries, and each is
// equal to itself and not to the other, as in Go. One any other call
// gives may be one already made, so keying a map by it, or comparing it
// with another, ends the check.
func TestHandlesAnAllocatorMakesAreTwo(t *testing.T) {
	check := func(run func(*registry), rule func(*registry) bool) modelcheck.Scenario[*registry] {
		return scenariotest.One(freshRegistry, run, "Two", rule)
	}
	counted := func(r *registry) bool { return !modelcheck.Done("a") || !r.done || r.out == 2 }
	for _, test := range []struct {
		name         string
		run, control func(*registry)
	}{
		{"two calls", (*registry).twoPatterns, (*registry).twoPatternsControl},
		{"two made at one place", (*registry).inALoop, (*registry).twoPatternsControl},
		{"two one call makes", (*registry).pipe, (*registry).twoPatternsControl},
	} {
		t.Run(test.name, func(t *testing.T) {
			r, c := freshRegistry(), freshRegistry()
			test.run(r)
			test.control(c)
			if r.out != 2 || c.out == 2 {
				t.Fatalf("Go gives %d and %d", r.out, c.out)
			}
			check(test.run, counted).Verify(t, "")
			check(test.control, counted).ExpectViolation(t, "", "Two")
		})
	}
	// A variable that holds a pattern a known allocator made is equal to
	// itself.
	check((*registry).madeVar, func(r *registry) bool { return !modelcheck.Done("a") || !r.done || r.same }).Verify(t, "")
	anything := func(r *registry) bool { return true }
	const keys = "keys a map with a value another package gave whose identity the check does not know"
	const compares = "this == or != compares a *lib.Pool that holds a value another package gave whose identity the check does not know"
	for _, test := range []struct {
		run  func(*registry)
		want string
	}{
		{(*registry).byGetter, "lib.Current().Self() " + keys},
		{(*registry).byUnknown, "p " + keys},
		{(*registry).byDefault, "lib.Default() " + keys},
		{(*registry).comparedToGetter, compares},
		{(*registry).byAlias, "holds a value another package gave whose identity the check does not know"},
		{(*registry).defaults, "this == or != compares a *slog.Logger that holds a value another package gave whose identity the check does not know"},
		{(*registry).wrappedVar, "this == or != compares a *slog.Logger that holds a value another package gave whose identity the check does not know"},
		{(*registry).lookupByGetter, "lib.Current().Self() " + keys},
	} {
		scenariotest.UnfinishedBecause(t, check(test.run, anything), "", test.want)
	}
}

// A rule does not look a map up by a handle, whose identity the check may
// not know and where a rule cannot end the check.
func TestARuleDoesNotLookUpAHandle(t *testing.T) {
	kept := func(r *registry) bool { return !modelcheck.Done("a") || !r.done || r.patterns[r.kept] == 1 }
	err := scenariotest.One(freshRegistry, (*registry).keep, "Kept", kept).Check(t.Context(), "")
	if want := "a rule does not look up r.patterns[r.kept]: its key holds a *regexp.Regexp"; err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("want %q, got: %v", want, err)
	}
}

// A float another package gives is 0 or a value other than 0, so both
// answers of == 0 are taken; compared with another constant, or as a map
// key, it ends the check.
func TestAFloatAnotherPackageGives(t *testing.T) {
	check := func(run func(*parsed), name string, rule func(*parsed) bool) modelcheck.Scenario[*parsed] {
		return scenariotest.One(freshParsed, run, name, rule)
	}
	check((*parsed).parseZero, "Zero", func(p *parsed) bool { return !modelcheck.Done("a") || !p.done || p.zero }).ExpectViolation(t, "", "Zero")
	check((*parsed).parseZero, "NotZero", func(p *parsed) bool { return !modelcheck.Done("a") || !p.done || !p.zero }).ExpectViolation(t, "", "NotZero")
	for _, test := range []struct {
		run  func(*parsed)
		want string
	}{
		{(*parsed).parseOne, "this == or != compares a float64 that holds a value another package gave whose identity the check does not know"},
		{(*parsed).parseKey, "f keys a map with a value another package gave whose identity the check does not know"},
	} {
		scenariotest.UnfinishedBecause(t, check(test.run, "Any", anyParsed), "", test.want)
	}
}

func anyParsed(p *parsed) bool { return true }

func resolvedOK(r *resolving) bool { return !r.done || !r.failed }

// resolverSeen is an initializer of a test file that names
// net.DefaultResolver. It is not the package's code, so it does not stop a
// scenario that reads that variable.
var resolverSeen = net.DefaultResolver != nil

// net.DefaultResolver, on the list of objects of another package that keep
// their zero value, is an object of its own: its fields read as Go has
// them, also through the address of one, and a method value of it can be
// kept, though a call through that value is not read yet. Any other pointer of another package is refused,
// also one declared as &T{}.
func TestAVariableOfAnotherPackageDeclaredAsAnObject(t *testing.T) {
	check := func(run func(*resolving), name string, rule func(*resolving) bool) modelcheck.Scenario[*resolving] {
		return scenariotest.One(newResolving, run, name, rule)
	}
	check((*resolving).keep, "OK", resolvedOK).Verify(t, "")
	check((*resolving).keepControl, "OK", resolvedOK).ExpectViolation(t, "", "OK")
	scenariotest.UnfinishedBecause(t, check((*resolving).resolve, "OK", resolvedOK), "",
		"(*net.Resolver).LookupIPAddr, a method of another package, which a scenario check does not call through a value yet")
	r, c := newResolving(), newResolving()
	r.preferGo()
	c.preferGoControl()
	if r.failed || !c.failed {
		t.Fatalf("Go gives %v and %v", r.failed, c.failed)
	}
	check((*resolving).preferGo, "OK", resolvedOK).Verify(t, "")
	check((*resolving).preferGoControl, "OK", resolvedOK).ExpectViolation(t, "", "OK")
	// The address of a field is the field's cell, which the object has
	// from the start: a read through it gives what the field holds.
	r, c = newResolving(), newResolving()
	r.preferGoAddress()
	c.preferGoAddressControl()
	if r.failed || !c.failed {
		t.Fatalf("through the address, Go gives %v and %v", r.failed, c.failed)
	}
	check((*resolving).preferGoAddress, "OK", resolvedOK).Verify(t, "")
	check((*resolving).preferGoAddressControl, "OK", resolvedOK).ExpectViolation(t, "", "OK")
	scenariotest.Refused(t, check((*resolving).commandLine, "OK", resolvedOK),
		"flag.CommandLine is a variable of another package of type *flag.FlagSet")
	// One declared as &T{} that the package sets while it initializes,
	// as lib does, is not on the list, and is refused as any other is.
	if !lib.Configured.Enabled {
		t.Fatal("lib's init did not run")
	}
	scenariotest.Refused(t, check((*resolving).enabled, "OK", resolvedOK),
		"lib.Configured is a variable of another package of type *lib.Settings")
	// One the package changes while it initializes is refused: the model
	// would start it at its zero value. The fixture is under testdata,
	// since its init would change net.DefaultResolver for every test here.
	for _, file := range []string{"resolverinit/resolverinit.go", "resolvercopy/resolvercopy.go"} {
		changed := modelcheck.SourceScenario{File: "testdata/" + file, Setup: "fresh", Actors: map[string]string{"a": "preferred"}}
		_, err := changed.Generate("X")
		if want := "the package may change net.DefaultResolver here while it initializes"; err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: want %q, got: %v", file, want, err)
		}
	}
}
