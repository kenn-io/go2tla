// Package ordered holds a store that sets its field in a literal without
// keys, and again by an assignment where it is nil.
package ordered

import "os"

// Store saves under a reference.
type Store interface{ Save(ref string) error }

// Persist saves one reference.
func Persist(st Store) error { return st.Save("") }

type ordered struct {
	sync func(string) error
}

// New makes a store.
func New() Store {
	s := &ordered{syncDir}
	if s.sync == nil {
		s.sync = os.Chdir
	}
	return s
}

func (s *ordered) Save(ref string) error { return s.sync(ref) }

func syncDir(string) error { return nil }
