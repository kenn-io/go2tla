// Package db declares the interfaces of a database driver, as pgx declares
// pgx.Tx and pgx.Row: the fieldslices fixture calls them, and a fake of its
// test implements them.
package db

import "context"

// Tx is a transaction, with the methods of pgx.Tx the fixture calls.
type Tx interface {
	QueryRow(ctx context.Context, sql string, args ...any) Row
	Exec(ctx context.Context, sql string, args ...any) (int64, error)
}

// Row is the row a query gives, as pgx.Row is.
type Row interface {
	Scan(dest ...any) error
}
