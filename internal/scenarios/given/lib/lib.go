// Package lib gives nothing: each call gives nil, where its type lets it
// give something.
package lib

import (
	"errors"
	"time"
)

// Row is a struct a caller can look into.
type Row struct {
	N     int
	At    time.Time
	Spent time.Duration
	Key   [2]byte
}

func Get[T any]() *T           { return nil }
func Find[T any]() (*T, bool)  { return nil, false }
func Read[T any]() (*T, error) { return nil, errors.New("not found") }

func Load() *Row                         { return nil }
func Numbers() []int                     { return nil }
func Table() map[string]int              { return nil }
func Lists() map[string][]int            { return nil }
func Level() *int                        { return nil }
func Both() ([]int, map[string][]int)    { return nil, nil }
func Spans() ([]time.Duration, []string) { return nil, nil }

// Scanner fills what it is given, as a row of a database does.
type Scanner interface{ Scan(dest ...any) error }

type nulls struct{}

// Scan leaves the pointers it is given nil.
func (nulls) Scan(...any) error { return nil }

func Query() Scanner { return nulls{} }

// Source gives a Row through an interface.
type Source interface{ Next() *Row }

type empty struct{}

func (empty) Next() *Row { return nil }

func Open() Source { return empty{} }
