package pkgvars

import (
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

func isOK(b *box) bool  { return !modelcheck.Done("a") || b.ok }
func notOK(b *box) bool { return !modelcheck.Done("a") || !b.ok }

func refusal(t *testing.T, run func(*box), want string) {
	t.Helper()
	scenariotest.Refused(t, scenariotest.One(fresh, run, "Any", func(*box) bool { return true }), want)
}

// An error declared as another package's error variable is that error:
// ==, errors.Is against either name and Error give what Go gives.
func TestAnErrorDeclaredAsAnotherPackagesIsThatError(t *testing.T) {
	b := fresh()
	b.refused()
	if !b.ok || b.text != "catalog: duplicate item" {
		t.Fatalf("Go gives %v, %q", b.ok, b.text)
	}
	scenariotest.Verify(t, fresh, (*box).refused, "OK", isOK)
	scenariotest.Breaks(t, fresh, (*box).refused, "NotOK", notOK)
	scenariotest.Verify(t, fresh, (*box).refused, "Text", func(b *box) bool { return !modelcheck.Done("a") || b.text == "catalog: duplicate item" })
	scenariotest.Breaks(t, fresh, (*box).refused, "Own", func(b *box) bool { return !modelcheck.Done("a") || b.text == "pkgvars: rejected" })
}

// One declared as an error whose value the check does not read is that
// error too: errors.Is finds it under either name.
func TestAnErrorDeclaredAsAnUnreadErrorIsThatError(t *testing.T) {
	b := fresh()
	b.unread()
	if !b.ok {
		t.Fatal("Go gives false, and the fixture is written for true")
	}
	scenariotest.Verify(t, fresh, (*box).unread, "OK", isOK)
	scenariotest.Breaks(t, fresh, (*box).unread, "NotOK", notOK)
}

// One declared as an error the other package may set is refused at its
// declaration, as a read of that error is.
func TestAnErrorDeclaredAsOneItsPackageMaySetIsRefused(t *testing.T) {
	refusal(t, (*box).later, "pkgvars.go:24:13: catalog.ErrLater is an error of another package declared with no value of its own, which a scenario check does not read: it reads one declared with a value")
}

// A second name of the package for such an error, and a wrapper of it,
// are refused.
func TestAnErrorDeclaredFromSuchAnErrorIsRefused(t *testing.T) {
	refusal(t, (*box).again, "errAgain is a package variable whose first value, ErrTaken, a scenario check does not read")
	refusal(t, (*box).wrapped, `errWrapped is a package variable whose first value, fmt.Errorf("addItem: %w", ErrTaken), a scenario check does not read`)
	// The refusal says whose error a name or a wrapper may be of.
	refusal(t, (*box).again, "another such error of this package")
}

// A string declared as strconv.Itoa of a constant reads as the text Go
// gives it. One of a value that is no constant is refused.
func TestAStringDeclaredAsItoaOfAConstantReadsItsText(t *testing.T) {
	b := fresh()
	b.query()
	if b.text != "SELECT id FROM rows ORDER BY id LIMIT 32 FOR UPDATE" {
		t.Fatalf("Go gives %q", b.text)
	}
	scenariotest.One(fresh, (*box).query, "Text", func(b *box) bool {
		return !modelcheck.Done("a") || b.text == "SELECT id FROM rows ORDER BY id LIMIT 32 FOR UPDATE"
	}).Verify(t, "")
	scenariotest.One(fresh, (*box).query, "Other", func(b *box) bool {
		return !modelcheck.Done("a") || b.text == "SELECT id FROM rows ORDER BY id LIMIT 0 FOR UPDATE"
	}).ExpectViolation(t, "", "Other")
	refusal(t, (*box).measured, "widthLimit is a package variable whose first value, strconv.Itoa(len(batchLimit)), a scenario check does not read: it reads a constant, strconv.Itoa of a constant,")
}

// A table of structs that slices.IndexFunc searches, in a function literal
// another function runs, is read as written: the stage found and the one
// after it, the last one, and a name the table does not hold.
func TestATableIndexFuncSearchesIsRead(t *testing.T) {
	b, c, d := fresh(), fresh(), fresh()
	b.advanceOrders()
	c.advanceShops()
	d.advanceUnknown()
	if b.text != "orders WHERE active, then shops" || b.ok || b.rejected {
		t.Fatalf("Go gives %q, %v, %v", b.text, b.ok, b.rejected)
	}
	if c.text != "shops" || !c.ok || c.rejected {
		t.Fatalf("Go gives %q, %v, %v", c.text, c.ok, c.rejected)
	}
	if d.text != "" || d.ok || !d.rejected {
		t.Fatalf("Go gives %q, %v, %v", d.text, d.ok, d.rejected)
	}
	next := func(b *box) bool {
		return !modelcheck.Done("a") || b.text == "orders WHERE active, then shops" && !b.ok && !b.rejected
	}
	last := func(b *box) bool { return !modelcheck.Done("a") || b.text == "shops" && b.ok && !b.rejected }
	unknown := func(b *box) bool { return !modelcheck.Done("a") || b.text == "" && !b.ok && b.rejected }
	scenariotest.Verify(t, fresh, (*box).advanceOrders, "Next", next)
	scenariotest.Verify(t, fresh, (*box).advanceShops, "Last", last)
	scenariotest.Verify(t, fresh, (*box).advanceUnknown, "Unknown", unknown)
	// Each stage ends as no other does.
	scenariotest.Breaks(t, fresh, (*box).advanceOrders, "Last", last)
	scenariotest.Breaks(t, fresh, (*box).advanceShops, "Unknown", unknown)
	scenariotest.Breaks(t, fresh, (*box).advanceUnknown, "Next", next)
	// ContainsFunc searches the table the same way.
	e := fresh()
	e.holdsShops()
	if !e.ok {
		t.Fatal("Go gives false, and the fixture is written for true")
	}
	scenariotest.Verify(t, fresh, (*box).holdsShops, "OK", isOK)
	scenariotest.Breaks(t, fresh, (*box).holdsShops, "NotOK", notOK)
}

// The function IndexFunc runs gets a copy of each element, so one that
// changes its parameter leaves the table as written.
func TestTheFunctionIndexFuncRunsLeavesTheTable(t *testing.T) {
	b := fresh()
	b.rename()
	if b.text != "items" || b.n != -1 {
		t.Fatalf("Go gives %q, %d", b.text, b.n)
	}
	scenariotest.Verify(t, fresh, (*box).rename, "Kept", func(b *box) bool { return !modelcheck.Done("a") || b.text == "items" && b.n == -1 })
	scenariotest.Breaks(t, fresh, (*box).rename, "Renamed", func(b *box) bool { return !modelcheck.Done("a") || b.text == "renamed" })
}

// A table whose elements hold functions of the package runs the one the
// element IndexFunc found holds.
func TestATableOfFunctionsIndexFuncSearchesRunsTheOneFound(t *testing.T) {
	b, c := fresh(), fresh()
	b.scopedItems()
	c.scopedOrders()
	if b.text != "s/r" || c.text != "r" {
		t.Fatalf("Go gives %q and %q", b.text, c.text)
	}
	byShop := func(b *box) bool { return !modelcheck.Done("a") || b.text == "s/r" }
	scenariotest.Verify(t, fresh, (*box).scopedItems, "ByShop", byShop)
	scenariotest.Verify(t, fresh, (*box).scopedOrders, "ByRegion", func(b *box) bool { return !modelcheck.Done("a") || b.text == "r" })
	scenariotest.Breaks(t, fresh, (*box).scopedOrders, "ByShop", byShop)
}

// A slice read out of a map table is read where IndexFunc and
// ContainsFunc search it, directly or in a variable that keeps it.
func TestASliceOfAMapTableIndexFuncSearchesIsRead(t *testing.T) {
	b := fresh()
	b.column()
	if b.n != 1 || !b.ok {
		t.Fatalf("Go gives %d, %v", b.n, b.ok)
	}
	scenariotest.Verify(t, fresh, (*box).column, "Second", func(b *box) bool { return !modelcheck.Done("a") || b.n == 1 && b.ok })
	scenariotest.Breaks(t, fresh, (*box).column, "First", func(b *box) bool { return !modelcheck.Done("a") || b.n == 0 && b.ok })
}
