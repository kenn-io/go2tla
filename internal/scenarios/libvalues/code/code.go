// Package code declares a value the libvalues fixture holds and passes
// back: a struct with only unexported fields, one a map, as a registered
// diagnostics code is.
package code

import "regexp"

// Code is one registered event.
type Code struct {
	name    string
	reasons map[string]struct{}
}

// Define registers a code.
func Define(name string) Code { return Code{name: name, reasons: map[string]struct{}{}} }

// Name gives the code's name.
func Name(c Code) string { return c.name }

// Maker makes a pattern, as a package that uses this one may implement.
type Maker interface{ Make() *regexp.Regexp }
