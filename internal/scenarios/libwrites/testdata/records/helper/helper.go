// Package helper is part of the app's module and passes what it is given on.
package helper

import (
	"log/slog"

	"example.com/dep"
)

func Forward(r *dep.Row)      { dep.IncRow(r) }
func ForwardAll(os []dep.Own) { dep.IncAll(os) }
func Count(r *dep.Row) int    { return r.N }

// Attr only logs the row.
func Attr(r *dep.Row) slog.Attr { return slog.Any("row", r) }

// Put gives the map to a library function that writes it.
func Put(names dep.Names) { dep.Fill(names, 2, "new") }

// Edit gives the library a function that writes the bytes, which the library
// keeps in a private field.
func Edit(b []byte) { dep.Run(b, dep.NewHidden(func(b []byte) { b[0] = 1 })) }

type Sink interface{ Take(error) }

type Counter struct{}

func (Counter) Take(err error) { Mutate(err) }

func Mutate(err error) {
	if f, ok := err.(*dep.Failure); ok {
		f.N++
	}
}

// Same gives back the error it was given.
func Same(err error) error { return err }

// Wrapper keeps a pointer it was given and writes through it when printed.
type Wrapper struct{ n *int }

func (w Wrapper) String() string { *w.n++; return "wrapper" }

func Wrap(n *int) any { return Wrapper{n} }

// Message asks an error for its text.
func Message(err error) string { return err.Error() }

// Bump changes a row through the library.
func Bump(r *dep.Row) { r.Bump() }
