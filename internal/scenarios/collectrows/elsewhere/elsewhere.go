// Package elsewhere is another package of the module that declares a fake's
// rows, as a package of test helpers does, and functions that make them. The
// package under check is given the rows, and reads none of their methods.
package elsewhere

import (
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Counter counts what the rows do, for the code that made them to read.
type Counter struct{ Scans, Closed int }

// Rows are Left rows of one name each.
type Rows struct {
	pgx.Rows
	Counter *Counter
	Left    int
}

func (r *Rows) Next() bool {
	r.Left--
	return r.Left >= 0
}

func (r *Rows) Scan(dest ...any) error {
	r.Counter.Scans++
	name, _ := dest[0].(*string)
	*name = "name"
	return nil
}

func (r *Rows) Err() error { return nil }

func (r *Rows) Close() { r.Counter.Closed++ }

// RawValues gives each row one value.
func (r *Rows) RawValues() [][]byte { return make([][]byte, 1) }

func (r *Rows) CommandTag() pgconn.CommandTag { return pgconn.CommandTag{} }

// Note is a function of this package that pgx.ForEachRow can be given.
func Note() error { return nil }

// NewRows gives two rows that count in counter.
func NewRows(counter *Counter) pgx.Rows { return &Rows{Counter: counter, Left: 2} }

// Listing holds rows in a field.
type Listing struct{ Rows pgx.Rows }

// List gives a listing whose rows count in counter.
func List(counter *Counter) Listing { return Listing{Rows: &Rows{Counter: counter, Left: 2}} }

// Cursor is rows with a method more.
type Cursor interface {
	pgx.Rows
	Rewind()
}

func (r *Rows) Rewind() { r.Left = 2 }

// Open gives a cursor that counts in counter.
func Open(counter *Counter) Cursor { return &Rows{Counter: counter, Left: 2} }

// Source makes rows that count in the counter it was made with.
type Source struct{ counter *Counter }

// NewSource gives a source for counter.
func NewSource(counter *Counter) *Source { return &Source{counter: counter} }

// Query gives the source's rows.
func (s *Source) Query() pgx.Rows { return NewRows(s.counter) }

// Querier is what gives rows.
type Querier interface{ Query() pgx.Rows }

// From gives the rows of what q holds.
func From(q Querier) pgx.Rows { return q.Query() }

// Kept is a counter of this package, which the rows Shared gives count in.
var Kept = &Counter{}

// Shared gives two rows, and is given nothing.
func Shared() pgx.Rows { return NewRows(Kept) }

// Independent gives two rows that count where no caller can look.
func Independent() pgx.Rows { return NewRows(&Counter{}) }
