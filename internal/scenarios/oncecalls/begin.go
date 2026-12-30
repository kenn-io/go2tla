package oncecalls

import (
	"context"

	"github.com/jackc/pgx/v5"
)

type beginner interface {
	Begin(ctx context.Context) (pgx.Tx, error)
	BeginTx(ctx context.Context, options pgx.TxOptions) (pgx.Tx, error)
}

// store runs a function in a transaction of the database it holds.
type store struct {
	db    beginner
	begun int
	ran   int
	done  bool
}

// countingDB counts each transaction it is asked for.
type countingDB struct{ begun *int }

func (d countingDB) Begin(context.Context) (pgx.Tx, error) {
	*d.begun++
	return nil, errStop
}

func (d countingDB) BeginTx(ctx context.Context, _ pgx.TxOptions) (pgx.Tx, error) {
	return d.Begin(ctx)
}

// closedDB begins no transaction.
type closedDB struct{}

func (closedDB) Begin(context.Context) (pgx.Tx, error)                  { return nil, errStop }
func (closedDB) BeginTx(context.Context, pgx.TxOptions) (pgx.Tx, error) { return nil, errStop }

// openDB begins a transaction that changes nothing.
type openDB struct{}

func (openDB) Begin(context.Context) (pgx.Tx, error)                  { return quietTx{}, nil }
func (openDB) BeginTx(context.Context, pgx.TxOptions) (pgx.Tx, error) { return quietTx{}, nil }

type quietTx struct{ pgx.Tx }

func (quietTx) Commit(context.Context) error   { return nil }
func (quietTx) Rollback(context.Context) error { return nil }

func countingStore() *store {
	s := &store{}
	s.db = countingDB{&s.begun}
	return s
}

func closedStore() *store { return &store{db: closedDB{}} }
func openStore() *store   { return &store{db: openDB{}} }

func (s *store) begin() {
	_ = pgx.BeginFunc(context.Background(), s.db, func(pgx.Tx) error {
		s.ran++
		return nil
	})
	s.done = true
}

func (s *store) beginTx() {
	_ = pgx.BeginTxFunc(context.Background(), s.db, pgx.TxOptions{}, func(pgx.Tx) error {
		s.ran++
		return nil
	})
	s.done = true
}
