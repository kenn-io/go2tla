// Package queryargs holds the fixtures for the arguments of a query, which
// a library takes as any: a value a function of the package put in an
// interface, and a slice of them spread into the call. The package has
// types whose methods do not only read, as a package of any size has, so
// what each argument holds decides whether the call is read.
package queryargs

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"uuid"
)

var errSoldOut = errors.New("out of stock")

// soldOutError is an error whose Error calls Error on an interface, which
// may hold anything.
type soldOutError struct{ itemID uuid.UUID }

func (*soldOutError) Error() string { return errSoldOut.Error() }

// printed counts the times a counted value was printed.
var printed int

// counted is a value whose String counts each time a library prints it.
type counted struct{}

func (counted) String() string {
	printed++
	return "counted"
}

type store struct {
	db     *sql.DB
	tb     testing.TB
	shop   uuid.UUID
	bin    uuid.UUID
	item   uuid.UUID
	stage  stage
	held   any
	args   []any
	given  int
	failed bool
	done   bool
}

func fresh() *store {
	return &store{db: sql.OpenDB(nil), shop: uuid.UUID{1}, item: uuid.UUID{2}, stage: stage{rows: "orders", shopScoped: true}}
}

// nullableID gives nil for no identifier, which a query takes as NULL, and
// the identifier otherwise.
func nullableID(id uuid.UUID) any {
	if id == uuid.Nil() {
		return nil
	}
	return id
}

// enqueue gives a query an identifier as itself, a new one, a string, and
// two that a function of the package put in an any.
func (s *store) enqueue() {
	var id int
	err := s.db.QueryRowContext(context.Background(), `
		INSERT INTO orders (shop_id, order_id, kind, bin_id, item_id)
		VALUES ($1, $2, $3, $4, $5) RETURNING 1`,
		s.shop, uuid.New(), "pickup", nullableID(s.bin), nullableID(s.item),
	).Scan(&id)
	s.failed = err != nil
	s.done = true
}

// write spreads either a pair or a triple of values into a query.
func write(ctx context.Context, db *sql.DB, parts ...any) error {
	query := "INSERT INTO labels (name, value) VALUES ($1, $2)"
	if len(parts) == 3 {
		query = "INSERT INTO labels (name, value, item_id) VALUES ($1, $2, $3)"
	}
	_, err := db.ExecContext(ctx, query, parts...)
	return err
}

func (s *store) writeLabel() {
	s.failed = write(context.Background(), s.db, "stock", s.shop, s.item) != nil
	s.done = true
}

// writeCounted includes a value whose String method writes.
func (s *store) writeCounted() {
	s.failed = write(context.Background(), s.db, "stock", counted{}) != nil
	s.done = true
}

// stage is one stage of a cleanup, over the rows of one table.
type stage struct {
	rows       string
	shopScoped bool
}

// scope gives the arguments the queries over the stage's rows take.
func (stage stage) scope(shop, bin uuid.UUID) []any {
	if stage.shopScoped {
		return []any{shop, bin}
	}
	return []any{bin}
}

// remains asks whether the stage has rows left, given the arguments its
// scope makes.
func (s *store) remains() {
	var left bool
	err := s.db.QueryRowContext(context.Background(),
		`SELECT EXISTS (SELECT 1 FROM `+s.stage.rows+`)`,
		s.stage.scope(s.shop, s.bin)...,
	).Scan(&left)
	s.failed = err != nil
	s.done = true
}

// clean gives a query the arguments the stage's scope makes, with one
// more appended.
func (s *store) clean() {
	args := s.stage.scope(s.shop, s.bin)
	args = append(args, int64(3))
	_, err := s.db.ExecContext(context.Background(), `DELETE FROM `+s.stage.rows, args...)
	s.failed = err != nil
	s.done = true
}

// heldValue gives what the store holds.
func (s *store) heldValue() any { return s.held }

// enqueueError gives a query an error of the package, whose Error may
// write, which a function of the package gives as an any.
func (s *store) enqueueError() {
	s.held = &soldOutError{itemID: s.item}
	_, err := s.db.ExecContext(context.Background(), `SELECT $1`, s.heldValue())
	s.failed = err != nil
	s.done = true
}

// cleanLiteral gives a query its arguments as a literal written in the
// call.
func (s *store) cleanLiteral() {
	_, err := s.db.ExecContext(context.Background(), `SELECT $1, $2`, []any{s.shop, s.bin}...)
	s.failed = err != nil
	s.done = true
}

// cleanIndexed gives a query one of the arguments the store holds, by its
// index.
func (s *store) cleanIndexed() {
	s.args = []any{s.shop}
	_, err := s.db.ExecContext(context.Background(), `SELECT $1`, s.args[0])
	s.failed = err != nil
	s.done = true
}

// recorder stands behind testing.TB, an interface a library declares with
// a method that takes its arguments as ...any, as a test's transaction
// stands behind a database driver's. It counts what the queries are given.
type recorder struct {
	testing.TB
	s *store
}

func (r recorder) Log(args ...any) { r.s.given += len(args) }

// logKey spreads the parts of a key into a method of the library's
// interface.
func logKey(tb testing.TB, parts ...any) { tb.Log(parts...) }

// record gives a query's arguments to a method of a library's interface
// that a type of the package stands behind, spread and one by one.
func (s *store) record() {
	s.tb = recorder{s: s}
	logKey(s.tb, "stock", s.shop, nullableID(s.bin))
	s.tb.Log("item", nullableID(s.item))
	s.done = true
}
