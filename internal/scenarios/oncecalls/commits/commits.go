// Package commits holds a database that begins a transaction of the package,
// whose Commit changes something. pgx.BeginFunc runs it after the function.
package commits

import (
	"context"

	"github.com/jackc/pgx/v5"
)

type beginner interface {
	Begin(ctx context.Context) (pgx.Tx, error)
}

type store struct {
	db        beginner
	committed int
	ran       int
	done      bool
}

type countingTx struct {
	pgx.Tx
	committed *int
}

func (t countingTx) Commit(context.Context) error {
	*t.committed++
	return nil
}

func (countingTx) Rollback(context.Context) error { return nil }

// fakeDB only makes a transaction, which counts for itself.
type fakeDB struct{ committed *int }

func (d fakeDB) Begin(context.Context) (pgx.Tx, error) {
	return countingTx{committed: d.committed}, nil
}

// total is what a transaction of a totalDB counts in.
var total int

type totalDB struct{}

func (totalDB) Begin(context.Context) (pgx.Tx, error) { return countingTx{committed: &total}, nil }

func fresh() *store {
	s := &store{}
	s.db = fakeDB{&s.committed}
	return s
}

func (s *store) held() {
	_ = pgx.BeginFunc(context.Background(), s.db, func(pgx.Tx) error { return nil })
	s.done = true
}

func (s *store) named() {
	total = 0
	_ = pgx.BeginFunc(context.Background(), totalDB{}, func(pgx.Tx) error { return nil })
	s.committed = total
	s.done = true
}

// library begins a transaction of pgx, which changes nothing of the package.
func (s *store) library() {
	conn, err := pgx.Connect(context.Background(), "")
	if err != nil {
		return
	}
	_ = pgx.BeginFunc(context.Background(), conn, func(pgx.Tx) error {
		s.ran++
		return nil
	})
	s.done = true
}
