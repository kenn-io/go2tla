package structs

import (
	"strings"
	"testing"

	"go.kenn.io/go2tla/internal/scenariotest"
)

func tableTwelve(t *table) bool   { return !t.done || t.n == 12 }
func tableFourteen(t *table) bool { return !t.done || t.n == 14 }
func tableSeven(t *table) bool    { return !t.done || t.n == 7 }
func tableFiftyOne(t *table) bool { return !t.done || t.n == 51 }
func tableZero(t *table) bool     { return !t.done || t.n == 0 }
func tableFour(t *table) bool     { return !t.done || t.n == 4 }
func tableSix(t *table) bool      { return !t.done || t.n == 6 }
func tableTwo(t *table) bool      { return !t.done || t.n == 2 }
func tableNot(t *table) bool      { return !t.done }
func anyTable(t *table) bool      { return true }

// A pointer to an element or a field, kept in a local or given to a
// function of the package, is another name for that place, with the index
// as it was at the &.
func TestAPointerToAnElementIsItsPlace(t *testing.T) {
	scenariotest.Results(t, freshTable, func(b *table) int { return b.n }, "Holds", "Not", []scenariotest.ResultCase[*table, int]{
		{"each", (*table).each, 12, tableTwelve, tableNot},
		{"passed", (*table).passed, 14, tableFourteen, tableNot},
		{"relayed", (*table).relayed, 7, tableSeven, tableNot},
		{"frozen", (*table).frozen, 51, tableFiftyOne, tableNot},
		{"copied", (*table).copied, 0, tableZero, tableNot},
		{"field", (*table).field, 4, tableFour, tableNot},
		{"rebased", (*table).rebased, 7, tableSeven, tableNot},
		{"fieldOf", (*table).fieldOfEntry, 51, tableFiftyOne, tableNot},
		{"read", (*table).readBack, 6, tableSix, tableNot},
		{"last", (*table).last, 2, tableTwo, tableNot},
	})

	// Control: a copy does not write the line.
	scenariotest.Breaks(t, freshTable, (*table).copied, "Seven", tableSeven)
}

// The address of an element past the end stops the program, and a pointer
// that is stored is refused.
func TestWhatAnElementPointerStopsOrRefuses(t *testing.T) {
	scenariotest.PanicWithPrefix(t, scenariotest.One(freshTable, (*table).outside, "Any", anyTable), "",
		"panic: runtime error: index out of range [5] with length 2")
	for name, run := range map[string]func(*table){"stored": (*table).stored, "returned": (*table).returned, "moved": (*table).moved, "captured": (*table).captured, "started": (*table).started, "called": (*table).called} {
		_, err := scenariotest.One(freshTable, run, "Any", anyTable).Generate("X")
		if want := "takes the address of a variable or a field"; err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: want %q, got: %v", name, want, err)
		}
	}
}

// A function a stub stands in for is not given the place, so passing the
// pointer to it is refused.
func TestAnElementPointerToAStubIsRefused(t *testing.T) {
	stubbed := scenariotest.One(freshTable, (*table).stubbedMark, "Any", anyTable)
	stubbed.Stubs = map[string]any{"markEntry": func(p *entry) {}}
	scenariotest.Refused(t, stubbed, "&t.lines[0] takes the address of a variable or a field")
}

// An actor written as a function literal keeps its own element pointer.
func TestAnElementPointerInALiteralActor(t *testing.T) {
	actor := func(t *table) {
		r := &t.lines[0]
		r.n = 7
		t.n = r.n
		t.done = true
	}
	scenario := scenariotest.One(freshTable, actor, "Seven", tableSeven)
	scenario.Verify(t, "")
	// Control: the actor does finish, with 7.
	scenario.Rules = map[string]func(*table) bool{"Not": tableNot}
	scenario.ExpectViolation(t, "", "Not")
}

func traced(t *tracer) bool { return !t.done || t.ok && t.count == 34 }

// A struct with a field the model does not hold is copied without it: the
// other fields read as in Go. A read of that field, and == on such
// structs, are refused.
func TestAStructWithAnUnheldFieldIsCopied(t *testing.T) {
	tr := newTracer()
	tr.keep()
	if !traced(tr) {
		t.Fatalf("Go gives %d %v", tr.count, tr.ok)
	}
	scenariotest.Verify(t, newTracer, (*tracer).keep, "Traced", traced)
	scenariotest.Refusals(t, newTracer, "Traced", traced, []scenariotest.Refusal[*tracer]{
		{(*tracer).callers, "t.last.caller"},
		{(*tracer).compared, "this comparison is of a struct the check cannot compare as a whole: its field caller is one the check does not hold"},
		{(*tracer).copiedAtomic, "copies a struct the check cannot copy as a whole: its field value is a atomic.Value, which Go says not to copy"},
	})
}

// A struct held in part does not go in an interface, where ==, errors.Is,
// or a key of a map or a context would compare it by the fields the model
// holds. The same code on structs whose fields are all held runs as Go
// runs it.
func TestAStructHeldInPartIsNotPutInAnInterface(t *testing.T) {
	const held = "which a scenario check holds in part and does not put in an interface"
	scenariotest.Refusals(t, newTracer, "Traced", traced, []scenariotest.Refusal[*tracer]{
		{(*tracer).boxedCompared, "is a trace, " + held + ", where == or errors.Is or a key of a map or a context would compare it: its field caller is one the check does not hold"},
		{(*tracer).boxedUncomparable, "is a loose, " + held},
		{(*tracer).isStack, "is a stackErr, " + held},
		{(*tracer).keyedStack, "is a stackKey, " + held},
	})
	for _, run := range []func(*tracer){(*tracer).isCode, (*tracer).keyedHeld} {
		tr := newTracer()
		run(tr)
		if !traced(tr) {
			t.Fatalf("Go gives %d %v", tr.count, tr.ok)
		}
		scenariotest.Verify(t, newTracer, run, "Traced", traced)
	}
	// Control: the rule fails where errors.Is or the context lookup would.
	scenariotest.Breaks(t, newTracer, (*tracer).keyedHeld, "Unkeyed", func(tr *tracer) bool { return !tr.done || !tr.ok })
	scenariotest.Breaks(t, newTracer, (*tracer).isCode, "Unmatched", func(tr *tracer) bool { return !tr.done || !tr.ok })
}

// Two values in interfaces of a struct Go cannot compare stop the program
// at their type, as in Go, before any field: also one that holds an error
// a call outside the package gave, whose identity the check does not know.
func TestAnUncomparableStructPanicsInAnInterfaceBeforeAnyField(t *testing.T) {
	check := scenariotest.One(newTracer, (*tracer).boxedBags, "Traced", traced)
	scenariotest.Panic(t, check, "", "panic: runtime error: comparing uncomparable type structs.bag")
}

// errors.Is skips == for a target Go cannot compare, so such an error does
// not match itself; a key Go cannot compare stops context.WithValue.
func TestUncomparableErrorsAndContextKeys(t *testing.T) {
	tr := newTracer()
	tr.isList()
	if !traced(tr) {
		t.Fatalf("Go gives %d %v", tr.count, tr.ok)
	}
	scenariotest.Verify(t, newTracer, (*tracer).isList, "Traced", traced)
	scenariotest.Breaks(t, newTracer, (*tracer).isList, "Matched", func(tr *tracer) bool { return !tr.done || !tr.ok })

	scenariotest.Panic(t, scenariotest.One(newTracer, (*tracer).keyedList, "Traced", traced), "", "panic: key is not comparable")
	// A deferred recover catches it, as in Go.
	tr = newTracer()
	tr.keyedListRecovered()
	if !traced(tr) {
		t.Fatalf("Go gives %d %v", tr.count, tr.ok)
	}
	scenariotest.Verify(t, newTracer, (*tracer).keyedListRecovered, "Traced", traced)
	scenariotest.Breaks(t, newTracer, (*tracer).keyedListRecovered, "Unrecovered", func(tr *tracer) bool { return !tr.done })
}
