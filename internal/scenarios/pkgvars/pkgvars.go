// Package pkgvars holds the fixtures for package variables declared as
// another package's error and as strconv.Itoa of a constant, and for a
// table slices.IndexFunc searches.
package pkgvars

import (
	"errors"
	"fmt"
	"slices"
	"strconv"

	"go.kenn.io/go2tla/internal/scenarios/pkgvars/catalog"
)

var (
	// ErrRejected is an error of this package's own.
	ErrRejected = errors.New("pkgvars: rejected")
	// ErrDuplicate is the catalog package's error under this package's
	// name.
	ErrDuplicate = catalog.ErrDuplicate
	// ErrMade is one whose value the check does not read.
	ErrMade = catalog.ErrMade
	// ErrLater is one the catalog package may set.
	ErrLater = catalog.ErrLater
	// ErrTaken is one this package names twice and wraps.
	ErrTaken = catalog.ErrTaken
)

type box struct {
	err      error
	ok       bool
	rejected bool
	text     string
	n        int
}

func fresh() *box { return &box{} }

// insert stands in for the catalog's write, which refuses a duplicate item.
func insert(used bool) error {
	if used {
		return catalog.ErrDuplicate
	}
	return nil
}

// addItem gives the catalog's refusal under this package's name.
func addItem(used bool) error {
	if err := insert(used); err != nil {
		if errors.Is(err, catalog.ErrDuplicate) {
			return ErrDuplicate
		}
		return err
	}
	return nil
}

// refused asks for the error addItem returns under both of its names.
func (b *box) refused() {
	b.err = addItem(true)
	b.ok = errors.Is(b.err, ErrDuplicate) && errors.Is(b.err, catalog.ErrDuplicate) &&
		b.err == catalog.ErrDuplicate && !errors.Is(b.err, ErrRejected)
	b.text = b.err.Error()
}

// unread asks for an error whose value the check does not read under both
// of its names.
func (b *box) unread() {
	b.ok = errors.Is(ErrMade, catalog.ErrMade) && errors.Is(catalog.ErrMade, ErrMade)
}

func (b *box) later() { b.err = ErrLater }

// errAgain and errWrapped are declared from this package's name for a
// catalog error. They name one no other fixture reads: an initializer
// that names a variable runs before Setup, and the variable then holds
// what that run gave it.
var (
	errAgain   = ErrTaken
	errWrapped = fmt.Errorf("addItem: %w", ErrTaken)
)

func (b *box) again()   { b.err = errAgain }
func (b *box) wrapped() { b.err = errWrapped }

const batch = 32

var batchLimit = strconv.Itoa(batch)

// query builds the text of a statement from the limit.
func (b *box) query() {
	b.text = `SELECT id FROM rows ORDER BY id LIMIT ` + batchLimit + ` FOR UPDATE`
}

var widthLimit = strconv.Itoa(len(batchLimit))

// measured reads a limit made from what is no constant.
func (b *box) measured() { b.text = widthLimit }

// stage is one stage of a cleanup: the rows it has left and how to scope
// them.
type stage struct {
	name   string
	rows   string
	scoped bool
}

var stages = []stage{
	{name: "items", rows: "items WHERE shop = $1", scoped: true},
	{name: "orders", rows: "orders WHERE active"},
	{name: "shops", rows: "shops"},
}

func (s stage) clean() string {
	if s.scoped {
		return "scoped " + s.rows
	}
	return s.rows
}

func within(run func() error) error { return run() }

// advance finds the named stage, cleans it and names the next.
func (b *box) advance(name string) {
	b.err = within(func() error {
		position := slices.IndexFunc(stages, func(known stage) bool {
			return known.name == name
		})
		if position < 0 {
			return ErrRejected
		}
		current := stages[position]
		b.text = current.clean()
		if position+1 == len(stages) {
			b.ok = true
			return nil
		}
		b.text += ", then " + stages[position+1].name
		return nil
	})
	b.rejected = errors.Is(b.err, ErrRejected)
}

func (b *box) advanceOrders()  { b.advance("orders") }
func (b *box) advanceShops()   { b.advance("shops") }
func (b *box) advanceUnknown() { b.advance("returns") }

// holdsShops asks whether the table holds a stage.
func (b *box) holdsShops() {
	b.ok = slices.ContainsFunc(stages, func(known stage) bool { return known.name == "shops" })
}

// rename changes the copy of an element that IndexFunc gives it, which
// leaves the table as written.
func (b *box) rename() {
	b.n = slices.IndexFunc(stages, func(known stage) bool {
		known.name = "renamed"
		return false
	})
	b.text = stages[0].name
}

// step is a stage that holds what it runs.
type step struct {
	name  string
	scope func(shop, region string) string
}

func byShop(shop, region string) string { return shop + "/" + region }
func byRegion(_, region string) string  { return region }

var steps = []step{
	{name: "items", scope: byShop},
	{name: "orders", scope: byRegion},
}

// scoped runs the function the named step holds.
func (b *box) scoped(name string) {
	position := slices.IndexFunc(steps, func(known step) bool { return known.name == name })
	if position < 0 {
		return
	}
	b.text = steps[position].scope("s", "r")
}

func (b *box) scopedItems()  { b.scoped("items") }
func (b *box) scopedOrders() { b.scoped("orders") }

// stageColumns is a table whose values are slices.
var stageColumns = map[string][]string{
	"orders": {"item_id", "active"},
}

// column finds a column in a slice read out of the table.
func (b *box) column() {
	columns := stageColumns["orders"]
	b.n = slices.IndexFunc(columns, func(column string) bool { return column == "active" })
	b.ok = slices.ContainsFunc(stageColumns["orders"], func(column string) bool { return column == "item_id" })
}
