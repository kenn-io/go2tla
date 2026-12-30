package collectrows

import (
	"fmt"
	"strings"
	"testing"
	"uuid"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

func removals(setup func() *database, first, second func(*database)) modelcheck.Scenario[*database] {
	return modelcheck.Scenario[*database]{
		Setup:  setup,
		Actors: map[string]func(*database){"First": first, "Second": second},
		Rules:  map[string]func(*database) bool{"OwnerRemains": func(db *database) bool { return db.first || db.second }},
	}
}

// Two owners each remove themselves. Each lists the other owners under
// the lock on the grants, and removes its grant only where the listing has
// a row. The rows are the fake's, so the second removal finds none and
// stops: with rows the check made up, it would find one and go on. A fake
// that lets go of the lock when it has read lets both find the other.
func TestARemovalCountsTheOwnersTheFakeLists(t *testing.T) {
	db := twoOwners()
	db.removeFirst()
	db.removeSecond()
	if db.first || !db.second {
		t.Fatalf("Go leaves first %v and second %v", db.first, db.second)
	}
	removals(twoOwners, (*database).removeFirst, (*database).removeSecond).Verify(t, "")
	removals(unlockedEarly, (*database).removeFirst, (*database).removeSecond).ExpectViolation(t, "", "OwnerRemains")
}

// tuple writes a UUID as the model holds it.
func tuple(id uuid.UUID) string {
	var parts []string
	for _, b := range id {
		parts = append(parts, fmt.Sprint(b))
	}
	return "<<" + strings.Join(parts, ", ") + ">>"
}

// What CollectRows gives is what Go gives over the same fake: the rows in
// order, an empty slice that is not nil where there are none, and nil with
// the error where a row or the rows fail, after one Close.
func TestCollectRowsAgreesWithGo(t *testing.T) {
	for name, setup := range map[string]func() *database{
		"two rows":             twoOwners,
		"one row":              func() *database { return &database{second: true} },
		"no rows":              func() *database { return &database{} },
		"the first row fails":  func() *database { return &database{first: true, second: true, failing: 1} },
		"the second row fails": func() *database { return &database{first: true, second: true, failing: 2} },
		"the rows end early":   func() *database { return &database{first: true, second: true, broken: true} },
		"a row is too wide":    func() *database { return &database{first: true, second: true, wide: true} },
	} {
		t.Run(name, func(t *testing.T) {
			scenariotest.AsGo(t, setup, map[string]func(*database){
				"RowTo of a UUID":                           (*database).listIDs,
				"RowTo of a string":                         (*database).listNames,
				"RowToStructByPos of a struct":              (*database).listOwnerships,
				"a function literal":                        (*database).listScanned,
				"a function of the package":                 (*database).listNamed,
				"RowToStructByPos of a struct the function": (*database).removeFirst,
			}, func(db *database) string {
				return fmt.Sprintf(`Box["count"] = %d /\ Box["listed"] = %s /\ Box["failed"] = %s /\ Box["lastUser"] = %s /\ Box["lastName"] = %q /\ Box["lastMarked"] = %s /\ Box["scans"] = %d /\ Box["closed"] = %d /\ Box["first"] = %s`,
					db.count, scenariotest.Bool(db.listed), scenariotest.Bool(db.failed), tuple(db.lastUser), db.lastName, scenariotest.Bool(db.lastMarked), db.scans, db.closed, scenariotest.Bool(db.first))
			})
		})
	}
}

func one(setup func() *database, run func(*database), name string, rule func(*database) bool) modelcheck.Scenario[*database] {
	return modelcheck.Scenario[*database]{Setup: setup, Actors: map[string]func(*database){"A": run}, Rules: map[string]func(*database) bool{name: rule}}
}

func always(db *database) bool { return true }

// Rows with no RawValues of their own serve pgx.RowTo, which never asks
// for it. pgx.RowToStructByPos calls it, which in Go is a call on the nil
// pgx.Rows the fake embeds: the check ends there.
func TestRowsWithoutRawValues(t *testing.T) {
	bare := func() *database { return &database{first: true, second: true, bare: true} }
	scenariotest.AsGo(t, bare, map[string]func(*database){
		"RowTo of a UUID":   (*database).listIDs,
		"RowTo of a string": (*database).listNames,
	}, func(db *database) string {
		return fmt.Sprintf(`Box["count"] = %d /\ Box["lastUser"] = %s /\ Box["lastName"] = %q /\ Box["closed"] = %d`, db.count, tuple(db.lastUser), db.lastName, db.closed)
	})
	scenariotest.GoPanic(t, bare(), (*database).listOwnerships)
	scenariotest.UnfinishedBecause(t, one(bare, (*database).listOwnerships, "Any", always), "",
		"the interface holds a *collectrows.bareRows, whose RawValues is outside the package the check reads")
}

// A panic in a row's Scan stops the program, as in Go. Where a deferred
// recover could stop it, Go closes the rows on the way out, which the
// model does not follow: the check ends.
func TestAPanicInARow(t *testing.T) {
	torn := func() *database { return &database{first: true, torn: true} }
	scenariotest.GoPanic(t, torn(), (*database).listNames)
	scenariotest.PanicContaining(t, one(torn, (*database).listNames, "Any", always), "",
		"index out of range [1] with length 1")
	db := torn()
	db.listGuarded()
	if !db.failed || db.closed != 1 {
		t.Fatalf("Go recovers %v and closes %d listings", db.failed, db.closed)
	}
	scenariotest.UnfinishedBecause(t, one(torn, (*database).listGuarded, "Any", always), "",
		"a panic here leaves pgx.CollectRows, which closes its rows as it returns")
}

// Each row takes an array for what Scan is given, and the slice one more,
// from the 16 objects a caller may make at the call: 15 rows are
// collected, and the sixteenth ends the check. A row of a struct takes a
// cell for each field too, each from a place of the field's own, so rows of
// five fields are as many as rows of one value.
func TestTheRowsOneCallCollects(t *testing.T) {
	runs := map[string]func(*database){"RowTo of a string": (*database).listNames, "RowToStructByPos of a struct": (*database).listOwnerships}
	fifteen := func() *database { return &database{more: 15} }
	scenariotest.AsGo(t, fifteen, runs, func(db *database) string {
		return fmt.Sprintf(`Box["count"] = %d /\ Box["lastName"] = %q`, db.count, db.lastName)
	})
	for name, run := range runs {
		stopped := scenariotest.Unfinished(t, one(func() *database { return &database{more: 16} }, run, "Any", always), "")
		if !strings.Contains(stopped.Reason, "this place made 16 objects, the most one caller may make at one place") {
			t.Errorf("%s: want the check to end at the sixteenth row, got: %s", name, stopped.Reason)
		}
	}
}

// Rows that are nil stop the program where pgx defers their Close.
func TestNilRows(t *testing.T) {
	scenariotest.GoPanic(t, twoOwners(), (*database).listGiven)
	scenariotest.PanicContaining(t, one(twoOwners, (*database).listGiven, "Any", always), "",
		"nil pointer dereference")
}

// Rows of a type outside the package end the check, whoever made them: a
// call of another package, or the scenario, of a fake another package of
// the module declares. The check runs none of their methods.
// TestCollectRowsAgreesWithGo is the control, on rows of the package.
func TestRowsOfAnotherPackage(t *testing.T) {
	for name, setup := range map[string]func() *database{"a library's": fromAnotherPackage, "a fake's": fromAFakeElsewhere} {
		for _, run := range []func(*database){(*database).listGiven, (*database).listGivenScanned} {
			stopped := scenariotest.Unfinished(t, one(setup, run, "Any", always), "")
			if want := "pgx.CollectRows is given rows of a type outside the package, whose Next, Scan, Err and Close a scenario check does not run"; !strings.Contains(stopped.Reason, want) {
				t.Errorf("%s: want %q, got: %s", name, want, stopped.Reason)
			}
		}
	}
}

// What pgx.CollectRows is given that the check does not read is refused,
// with what it reads.
func TestWhatIsRefused(t *testing.T) {
	for _, test := range []struct {
		run  func(*database)
		want string
	}{
		{(*database).listByName, "a scenario check runs pgx.RowTo, pgx.RowToStructByPos, a function literal or a function of the package with no stub, and this is pgx.RowToStructByName[namedOwner]"},
		{(*database).listLists, "a scenario check reads pgx.RowTo of a boolean, an integer, a string or a value held whole, as a uuid.UUID, and this is a []string"},
		{(*database).listPointers, "a scenario check reads pgx.RowTo of a boolean, an integer, a string or a value held whole, as a uuid.UUID, and this is a *string"},
		{(*database).listNotAStruct, "pgx.RowToStructByPos makes a struct, and this is a string"},
		{(*database).listEmbedded, "embeddedOwner embeds namedOwner"},
		{(*database).listUnexported, "projectID of ownershipRow is not, so pgx leaves it out"},
		{(*database).listTagged, `Name of taggedOwner is, so pgx leaves it out`},
		{(*database).listSliceField, "Names of listedOwner is a []string"},
	} {
		_, err := one(twoOwners, test.run, "Any", always).Generate("X")
		if err == nil || !strings.Contains(err.Error(), test.want) || !strings.Contains(err.Error(), "make this call in a function of the package that an actor or Setup calls, and give that function a stub") {
			t.Errorf("want %q, got: %v", test.want, err)
		}
	}
}

// A local implementation of pgx.Rows selects a different path in the reader.
func TestRowsFromFactory(t *testing.T) {
	db := twoOwners()
	db.listFromFactory()
	if db.scans != 2 || db.closed != 1 {
		t.Fatalf("Go made %d scans and %d closes", db.scans, db.closed)
	}
	zero := func(db *database) bool { return db.scans == 0 }
	one(twoOwners, (*database).listNames, "ZeroScans", zero).ExpectViolation(t, "", "ZeroScans")
	scenariotest.UnfinishedBecause(t, one(twoOwners, (*database).listFromFactory, "ZeroScans", zero), "",
		"pgx.CollectRows is given rows of a type outside the package")
}
