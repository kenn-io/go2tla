// Package far is another package of the module, with types a library may
// print: one whose String writes, and one whose String only reads.
package far

import "net/http"

// Counting counts, in the int it points at, each time a library prints it.
type Counting struct{ At *int }

func (c Counting) String() string {
	*c.At++
	return "counting"
}

// Label prints its name.
type Label struct{ Name string }

func (l Label) String() string { return l.Name }

// Serving is a handler that counts each request in the int it points at.
type Serving struct{ At *int }

func (s Serving) ServeHTTP(http.ResponseWriter, *http.Request) { *s.At++ }

// Reporter gives a function that asks an error for its text.
func Reporter() func(error) { return func(err error) { _ = err.Error() } }
