// Package pg stands in for a database driver: the interfaces a store reads
// rows through, and the types of another package it scans them into.
package pg

import "errors"

// ErrNoRows is what Scan gives where the statement found no row.
var ErrNoRows = errors.New("no rows in result set")

// Row is one row of an answer, as pgx.Row is.
type Row interface{ Scan(dest ...any) error }

// Rows is the rows of an answer, as pgx.Rows is.
type Rows interface {
	Next() bool
	Scan(dest ...any) error
	Err() error
}

// Tx is a transaction, as pgx.Tx is.
type Tx interface {
	QueryRow(sql string, args ...any) Row
	Query(sql string, args ...any) (Rows, error)
}

// ID is an identifier held as its bytes, as a UUID is.
type ID [4]byte

// Int8 is a column that may be NULL, as pgtype.Int8 is.
type Int8 struct {
	Int64 int64
	Valid bool
}

// Text is a column that may be NULL, as pgtype.Text is.
type Text struct {
	String string
	Valid  bool
}

// ActorRef names who acts.
type ActorRef struct {
	Kind string
	ID   ID
}

// Scope identifies a render job and the worker processing it.
type Scope struct {
	Project ID
	Actor   ActorRef
	Job     ID
	Frame   int64
	Queue   string
}
