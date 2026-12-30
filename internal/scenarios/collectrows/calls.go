package collectrows

import (
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"go.kenn.io/go2tla/internal/scenarios/collectrows/elsewhere"
)

// ledger is a fake whose rows write down each call pgx makes on them, as a
// fake that counts its calls or takes a lock in one of them sees them.
type ledger struct {
	// rows is how many rows a listing has, and columns how many values
	// each of them has.
	rows, columns int
	// failing is the row a Scan fails on, counted from 1, or 0. broken
	// ends the rows with an error.
	failing int
	broken  bool
	// refusing is the row a function given to pgx.ForEachRow fails on,
	// counted as failing is.
	refusing int
	// tag is what the rows' CommandTag gives.
	tag pgconn.CommandTag
	// trace has a letter for each call made on the rows, in order: N for
	// Next, S for Scan, R for RawValues, V for Values, F for
	// FieldDescriptions, E for Err, T for CommandTag and C for Close. A
	// function given to pgx.ForEachRow writes an f.
	trace string

	// What a caller read.
	count  int
	failed bool
	// scans is how many rows of another package were scanned.
	scans int
	// last and scanned are the row a function given to pgx.ForEachRow saw
	// last and the one scanned last.
	last, scanned string
	// row is a variable rows are scanned into.
	row       string
	recovered bool
	// tags has a letter for each call of pgx.ForEachRow: T where it gave
	// tag, 0 where it gave an empty one. untagged is set where tag is
	// empty.
	tags     string
	untagged bool
}

// tracedRows are the rows of a ledger's listing.
type tracedRows struct {
	pgx.Rows
	l  *ledger
	at int
}

func (l *ledger) listing() pgx.Rows { return &tracedRows{l: l} }

func (r *tracedRows) Next() bool {
	r.l.trace += "N"
	r.at++
	return r.at <= r.l.rows
}

// Scan fails as pgx's own rows do where it is given another number of
// pointers than the row has values.
func (r *tracedRows) Scan(dest ...any) error {
	r.l.trace += "S"
	if r.at == r.l.failing || len(dest) != r.l.columns {
		return errScan
	}
	value, _ := dest[0].(*string)
	*value = "first"
	if r.at > 1 {
		*value = "second"
	}
	if len(dest) > 1 {
		other, _ := dest[1].(*string)
		*other = "other"
	}
	return nil
}

func (r *tracedRows) RawValues() [][]byte {
	r.l.trace += "R"
	return make([][]byte, r.l.columns)
}

func (r *tracedRows) Values() ([]any, error) {
	r.l.trace += "V"
	return nil, nil
}

func (r *tracedRows) FieldDescriptions() []pgconn.FieldDescription {
	r.l.trace += "F"
	return nil
}

func (r *tracedRows) Err() error {
	r.l.trace += "E"
	if r.l.broken {
		return errRows
	}
	return nil
}

func (r *tracedRows) CommandTag() pgconn.CommandTag {
	r.l.trace += "T"
	return r.l.tag
}

func (r *tracedRows) Close() { r.l.trace += "C" }

// oneValue and twoValues are the structs a listing is collected into.
type oneValue struct{ Value string }

type twoValues struct{ Value, Other string }

// intoOneField collects the listing into a struct of one field.
func (l *ledger) intoOneField() {
	held, err := pgx.CollectRows(l.listing(), pgx.RowToStructByPos[oneValue])
	l.failed, l.count = err != nil, len(held)
}

// intoTwoFields collects it into a struct of two.
func (l *ledger) intoTwoFields() {
	held, err := pgx.CollectRows(l.listing(), pgx.RowToStructByPos[twoValues])
	l.failed, l.count = err != nil, len(held)
}

// intoOneValue collects it into a string.
func (l *ledger) intoOneValue() {
	held, err := pgx.CollectRows(l.listing(), pgx.RowTo[string])
	l.failed, l.count = err != nil, len(held)
}

// cursor is an interface of the package that is rows with a method more.
type cursor interface {
	pgx.Rows
	rewind()
}

func (r *tracedRows) rewind() { r.at = 0 }

func (l *ledger) cursor() cursor { return &tracedRows{l: l} }

// fromCursor collects rows the package gives as that interface.
func (l *ledger) fromCursor() {
	held, err := pgx.CollectRows(l.cursor(), pgx.RowTo[string])
	l.failed, l.count = err != nil, len(held)
}

// fromField collects rows of the package that a struct of another package
// holds.
func (l *ledger) fromField() {
	listing := elsewhere.Listing{Rows: l.listing()}
	held, err := pgx.CollectRows(listing.Rows, pgx.RowTo[string])
	l.failed, l.count = err != nil, len(held)
}

// borrowedRows is a type of the package whose methods are those of rows of
// another package.
type borrowedRows struct{ *elsewhere.Rows }

// fromBorrowed collects them.
func (l *ledger) fromBorrowed() {
	counter := &elsewhere.Counter{}
	held, err := pgx.CollectRows(borrowedRows{&elsewhere.Rows{Counter: counter, Left: 2}}, pgx.RowTo[string])
	l.failed, l.count, l.scans = err != nil, len(held), counter.Scans
}
