// Package unfaked holds the fixtures for pgx.CollectRows and pgx.ForEachRow
// where no type of the package is the rows they are given.
package unfaked

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.kenn.io/go2tla/internal/scenarios/collectrows/elsewhere"
)

// shelf holds rows it was given, or none, and what a listing of them left.
type shelf struct {
	pool      *pgxpool.Pool
	rows      pgx.Rows
	counter   *elsewhere.Counter
	source    *elsewhere.Source
	count     int
	failed    bool
	recovered bool
}

// empty gives a shelf with no rows: the interface is nil.
func empty() *shelf { return &shelf{} }

// stocked gives a shelf with rows a call of another package gave.
func stocked() *shelf { return &shelf{rows: pgx.RowsFromResultReader(nil, nil)} }

// connected gives a shelf over a pool, or over none where the pool could
// not be made.
func connected() *shelf {
	pool, err := pgxpool.New(context.Background(), "postgres://localhost/library")
	if err != nil {
		return &shelf{}
	}
	return &shelf{pool: pool}
}

// query collects the rows of a query of the pool.
func (s *shelf) query() {
	if s.pool == nil {
		return
	}
	rows, err := s.pool.Query(context.Background(), `SELECT DISTINCT title FROM books`)
	if err != nil {
		return
	}
	s.rows = rows
	s.list()
}

// counted gives a shelf whose rows are a fake's of another package of the
// module, which counts in a counter the shelf holds too.
func counted() *shelf {
	counter := &elsewhere.Counter{}
	return &shelf{counter: counter, rows: &elsewhere.Rows{Counter: counter, Left: 2}}
}

// fromFactory gives a shelf whose rows a function of another package made
// with the counter the shelf holds.
func fromFactory() *shelf {
	counter := &elsewhere.Counter{}
	return &shelf{counter: counter, rows: elsewhere.NewRows(counter)}
}

// independent gives one whose rows count where no code of the package can
// look.
func independent() *shelf { return &shelf{rows: elsewhere.Independent()} }

// sourced gives a shelf with no rows, a counter, and a source whose rows
// count in it.
func sourced() *shelf {
	counter := &elsewhere.Counter{}
	return &shelf{counter: counter, source: elsewhere.NewSource(counter)}
}

// list collects the rows the shelf holds.
func (s *shelf) list() { s.collect(s.rows) }

// listScanned collects them with a function that scans each row itself.
func (s *shelf) listScanned() { s.collectScanned(s.rows) }

// listEach counts them with pgx.ForEachRow.
func (s *shelf) listEach() { s.countEach(s.rows) }

// The listings below read rows a function of another package makes: one
// given the counter, which gives them as they are, in a struct or as an
// interface of its own, a method of an object that holds it, one given that
// object in an interface, and one given nothing.

func (s *shelf) listMade()        { s.collect(elsewhere.NewRows(s.counter)) }
func (s *shelf) listMadeStructs() { s.collectStructs(elsewhere.NewRows(s.counter)) }
func (s *shelf) listMadeScanned() { s.collectScanned(elsewhere.NewRows(s.counter)) }
func (s *shelf) listCursor()      { s.collect(elsewhere.Open(s.counter)) }
func (s *shelf) listMadeEach()    { s.countEach(elsewhere.NewRows(s.counter)) }
func (s *shelf) listSource()      { s.collect(s.source.Query()) }
func (s *shelf) listBoxed()       { s.collect(elsewhere.From(s.source)) }
func (s *shelf) listShared()      { s.collect(elsewhere.Shared()) }

// listField collects the rows in a field, which the check also takes to be
// nil.
func (s *shelf) listField() {
	if listing := elsewhere.List(s.counter); listing.Rows != nil {
		s.collect(listing.Rows)
	}
}

func (s *shelf) collect(rows pgx.Rows) {
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	s.failed, s.count = err != nil, len(names)
}

func (s *shelf) countEach(rows pgx.Rows) {
	var name string
	_, err := pgx.ForEachRow(rows, []any{&name}, func() error {
		s.count++
		return nil
	})
	s.failed = err != nil
}

type title struct{ Name string }

func (s *shelf) collectStructs(rows pgx.Rows) {
	titles, err := pgx.CollectRows(rows, pgx.RowToStructByPos[title])
	s.failed, s.count = err != nil, len(titles)
}

func (s *shelf) collectScanned(rows pgx.Rows) {
	names, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (string, error) {
		var name string
		err := row.Scan(&name)
		return name, err
	})
	s.failed, s.count = err != nil, len(names)
}

// listGuarded lists under a deferred recover, as a handler that reports a
// panic does.
func (s *shelf) listGuarded() {
	defer s.recover()
	s.list()
}

func (s *shelf) listEachGuarded() {
	defer s.recover()
	s.listEach()
}

func (s *shelf) recover() {
	if recover() != nil {
		s.recovered = true
	}
}
