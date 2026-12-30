// Package pkgread holds a store whose field is a closure that reads only
// its parameter and a variable of a library, io.EOF.
package pkgread

import "io"

// Store saves under a reference.
type Store interface{ Save(ref string) error }

// Persist saves one reference.
func Persist(st Store) error { return st.Save("1") }

type pkgread struct{ ended func(error) bool }

// New makes a store.
func New() Store { return &pkgread{ended: func(err error) bool { return err == io.EOF }} }

func (s *pkgread) Save(string) error {
	if s.ended(nil) {
		return io.EOF
	}
	return nil
}
