package stubs

import "database/sql"

type result struct{ value int }
type scanner struct{}

func (scanner) Scan(dest any) error {
	p, ok := dest.(*int)
	if ok {
		*p = 9
	}
	if q, ok := dest.(*int64); ok {
		*q = 9
	}
	return nil
}

func (b *box) scanField() {
	var dest result
	var row sql.Scanner = scanner{}
	_ = row.Scan(&dest.value)
	b.out = dest.value
}

func (b *box) localField() {
	n := sql.NullInt64{Valid: true}
	var row sql.Scanner = scanner{}
	_ = row.Scan(&n.Int64)
	if n.Valid {
		b.out = int(n.Int64)
	}
}
