package queryargs

import (
	"database/sql"
	"testing"

	"go.kenn.io/go2tla"
)

var transactions = struct{ active map[*sql.Tx]bool }{active: make(map[*sql.Tx]bool)}

func TestTransactionHandle(t *testing.T) {
	s := modelcheck.Scenario[*store]{
		Setup: func() *store { return &store{db: &sql.DB{}} },
		Actors: map[string]func(*store){"a": func(s *store) {
			tx, err := s.db.Begin()
			other, err2 := s.db.Begin()
			if err == nil && err2 == nil {
				first := tx.Commit()
				second := other.Commit()
				s.done = first == nil && second == nil
			}
		}},
		Stubs: map[string]any{
			"sql.DB.Begin": func(db *sql.DB) (*sql.Tx, error) {
				tx := &sql.Tx{}
				transactions.active[tx] = db != nil
				return tx, nil
			},
			"sql.Tx.Commit": func(tx *sql.Tx) error {
				if !transactions.active[tx] {
					return sql.ErrNoRows
				}
				delete(transactions.active, tx)
				return nil
			},
		},
		Rules: map[string]func(*store) bool{"Committed": ends},
	}
	s.Verify(t, "")
	s.Actors["a"] = func(s *store) {
		tx, _ := s.db.Begin()
		tx.Commit()
		s.done = tx.Commit() == nil
	}
	s.ExpectViolation(t, "", "Committed")
}
