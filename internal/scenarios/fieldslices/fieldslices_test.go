package fieldslices

import (
	"context"
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenarios/fieldslices/db"
	"go.kenn.io/go2tla/internal/scenariotest"
)

// fakeTx is the transaction the scenarios run on, as a test's fake of
// pgx.Tx is: a type of the package, whose methods the check reads.
type fakeTx struct{ l *ledger }

// fakeRow keeps the arguments of its query until Scan reads the row.
type fakeRow struct {
	l    *ledger
	args []any
}

func (tx *fakeTx) QueryRow(_ context.Context, _ string, args ...any) db.Row {
	return &fakeRow{l: tx.l, args: args}
}

// Exec stamps the bytes it is given: it writes into the slice.
func (tx *fakeTx) Exec(_ context.Context, _ string, args ...any) (int64, error) {
	given, ok := args[0].([]byte)
	if !ok {
		panic("unexpected statement")
	}
	given[0] = 7
	return 1, nil
}

// Scan answers the statement its arguments belong to. reserve($1, $2, $3)
// gives the reservation to the first key that asks and to that key again,
// and count_of($1) counts the bytes it is given that are set.
func (row *fakeRow) Scan(dest ...any) error {
	l := row.l
	if outcome, ok := dest[0].(*string); ok {
		thumbprint, ok := row.args[2].([]byte)
		if !ok {
			panic("unexpected statement")
		}
		l.mu.Lock()
		defer l.mu.Unlock()
		if l.held && l.owner != thumbprint[0] {
			*outcome = "conflict"
			return nil
		}
		l.held, l.owner = true, thumbprint[0]
		*outcome = "reserved"
		return nil
	}
	count, ok := dest[0].(*int)
	if !ok {
		panic("unexpected statement")
	}
	given, ok := row.args[0].([]byte)
	if !ok {
		*count = -1
		return nil
	}
	for _, b := range given {
		if b != 0 {
			*count++
		}
	}
	return nil
}

func fresh() *ledger {
	l := &ledger{rows: []receipt{{}}, ids: [][32]byte{{}}}
	l.tx = &fakeTx{l: l}
	return l
}

func check(actors map[string]func(*ledger), name string, rule func(*ledger) bool) modelcheck.Scenario[*ledger] {
	return modelcheck.Scenario[*ledger]{Setup: fresh, Actors: actors, Rules: map[string]func(*ledger) bool{name: rule}}
}

func one(run func(*ledger), name string, rule func(*ledger) bool) modelcheck.Scenario[*ledger] {
	return check(map[string]func(*ledger){"a": run}, name, rule)
}

// oneOwner holds where one reservation is granted, whichever key asks
// first, and the other key is told of the conflict.
func oneOwner(l *ledger) bool {
	return !modelcheck.Done("first") || !modelcheck.Done("second") || l.reserved == 1 && l.conflict == 1
}

// A slice of an array in a struct a gateway is given by value, given to a
// query of a transaction the test fakes, carries the array's bytes, and
// the gateway decides from the row the fake gives: the fake reads the key
// each caller names, so one of two keys gets the reservation. Given an
// array both bindings hold the same, the fake takes the two callers for
// one key and grants both.
func TestAQueryReadsASliceOfAFieldsArray(t *testing.T) {
	l, m := fresh(), fresh()
	l.first()
	l.second()
	m.firstOther()
	m.secondOther()
	if l.reserved != 1 || l.conflict != 1 || m.reserved != 2 || m.conflict != 0 {
		t.Fatalf("Go grants %d and refuses %d, and with the array both hold %d and %d", l.reserved, l.conflict, m.reserved, m.conflict)
	}
	check(map[string]func(*ledger){"first": (*ledger).first, "second": (*ledger).second}, "OneOwner", oneOwner).Verify(t, "")
	check(map[string]func(*ledger){"first": (*ledger).firstOther, "second": (*ledger).secondOther}, "OneOwner", oneOwner).ExpectViolation(t, "", "OneOwner")
}

func stamped(l *ledger) bool  { return !modelcheck.Done("a") || l.seen == 7 }
func acquired(l *ledger) bool { return !modelcheck.Done("a") || l.seen == 17 }
func counted(l *ledger) bool  { return !modelcheck.Done("a") || l.count == 2 }
func each(l *ledger) bool     { return !modelcheck.Done("a") || l.seen == 15 }
func closed(l *ledger) bool   { return !modelcheck.Done("a") || l.seen == 72 }
func own(l *ledger) bool      { return !modelcheck.Done("a") || l.count == 11 }

// The slice shares the field's array: what the callee writes into it is in
// the field after, a callee that kept it reads what the field holds by
// then, bytes copied into it reach the query, and a slice of the array
// behind a pointer is that array. A named result's array is shared so too,
// until the caller is given its copy of the result. Each rule holds where
// Go ends as the fixture says, and fails on a control that Go ends
// otherwise.
func TestASliceOfAFieldsArraySharesIt(t *testing.T) {
	scenariotest.RulesAsGo(t, fresh, "AsGo", map[string]scenariotest.RuleCase[*ledger]{
		"a statement writes into a local struct's array":      {(*ledger).stamped, (*ledger).stampedCopy, stamped, func(l *ledger) bool { return l.seen == 7 }},
		"a struct held by value in a parameter, given back":   {(*ledger).acquired, (*ledger).acquiredCopy, acquired, func(l *ledger) bool { return l.seen == 17 }},
		"a row that keeps the slice past a write":             {(*ledger).later, (*ledger).laterCopy, counted, func(l *ledger) bool { return l.count == 2 }},
		"copy into the array, read through a pointer":         {(*ledger).loaded, (*ledger).loadedShort, counted, func(l *ledger) bool { return l.count == 2 }},
		"a slice of the array a pointer points to, in an any": {(*ledger).optional, (*ledger).optionalNone, counted, func(l *ledger) bool { return l.count == 2 }},
		"each turn's range variable":                          {(*ledger).each, (*ledger).eachCopy, each, func(l *ledger) bool { return l.seen == 15 }},
		"a named result, given back":                          {(*ledger).returned, (*ledger).returnedCopy, stamped, func(l *ledger) bool { return l.seen == 7 }},
		"a named result a deferred call gives after a return": {(*ledger).closed, (*ledger).closedCopy, closed, func(l *ledger) bool { return l.seen == 72 }},
		"a named result's array a row keeps past the return":  {(*ledger).opened, (*ledger).openedBoth, own, func(l *ledger) bool { return l.count == 11 }},
	})
}

func sampled(l *ledger) bool { return !modelcheck.Done("a") || l.seen == 0 || l.seen == 1 }
func stayed(l *ledger) bool  { return !modelcheck.Done("a") || l.seen == 0 }

// A call outside the package that fills the slice writes into the field's
// array: the byte read is one the policy makes up, so it is not always the
// zero the array started with.
func TestAFillThroughTheSliceReachesTheField(t *testing.T) {
	one((*ledger).filled, "Sampled", sampled).Verify(t, "")
	one((*ledger).filled, "Stayed", stayed).ExpectViolation(t, "", "Stayed")
}

// A slice of the array behind a nil pointer stops the program, as in Go.
func TestASliceOfANilPointerStops(t *testing.T) {
	scenariotest.Panic(t, one((*ledger).absent, "Any", func(l *ledger) bool { return true }), "",
		"invalid memory address or nil pointer dereference")
}

// A slice of a field's array that is kept in a variable is refused, also
// where the field is in a cell of its own, and so is one converted in a
// call's argument, with a refusal that names the conversion. So is one
// given to a call that may write into it where the struct has no object of
// its own, as an element of a slice or a variable of a for loop with no
// post statement, or where the array is itself an element.
func TestWhatIsRefused(t *testing.T) {
	for _, test := range []scenariotest.Refusal[*ledger]{
		{(*ledger).kept, "reads b.thumbprint[:], a slice of an array in a field or an element, only where it is given to a call, and this one is kept"},
		{(*ledger).converted, "and this one is kept, as in a variable or by a conversion to another slice type"},
		{(*ledger).element, "reads l.rows[0].accessID[:], a slice of an array in a field given to a call that may write into it or keep it, only where the struct is in an object of its own"},
		{(*ledger).loopVariable, "reads r.accessID[:], a slice of an array in a field given to a call that may write into it or keep it, only where the struct is in an object of its own"},
		{(*ledger).arrayElement, "reads l.ids[0][:], a slice of an array in an element of a slice or an array"},
	} {
		scenariotest.Refused(t, one(test.Run, "Any", func(l *ledger) bool { return true }), test.Want)
	}
}
