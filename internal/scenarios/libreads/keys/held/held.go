// Package held is a package of the module that holds a value of another
// package, which the keys fixtures call a method of.
package held

import (
	"database/sql"
	"io"
)

// Row is a row of database/sql, whose Scan writes what it is given.
var Row = &sql.Row{}

// Sink is a writer of another package held in an interface.
var Sink io.Writer = io.Discard
