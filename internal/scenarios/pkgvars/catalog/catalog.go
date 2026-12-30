// Package catalog declares the errors the pkgvars fixture names again.
package catalog

import "errors"

var (
	// ErrDuplicate reports a duplicate item.
	ErrDuplicate = errors.New("catalog: duplicate item")
	// ErrTaken reports a name already in use.
	ErrTaken = errors.New("catalog: taken")
	// ErrMade is made by a function, whose value the check does not read.
	ErrMade = made("made")
	// ErrLater is nil until something sets it.
	ErrLater error
)

func made(text string) error { return errors.New(text) }
