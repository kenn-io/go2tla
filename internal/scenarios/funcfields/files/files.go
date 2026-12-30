// Package files holds a store that calls functions it holds in fields, as
// a credential store calls os.RemoveAll through a field its tests can
// replace: library functions, functions of its package that read what
// they are given, and a closure that captures nothing, each set where the
// store is made.
package files

import (
	"strconv"
	"unicode/utf8"
)

// Store saves under a reference.
type Store interface{ Save(ref string) error }

// Persist saves one reference.
func Persist(st Store) error { return st.Save("1") }

type files struct {
	dir   string
	buf   []byte
	parse func(string) (int, error)
	sync  func(string) error
	check func(string) bool
	sum   func([]byte) int
	count func([]byte) int
}

// New makes a store.
func New(dir string) Store {
	return &files{dir: dir, buf: []byte(dir), parse: strconv.Atoi, sync: syncDir, check: func(p string) bool { return len(p) > 0 }, sum: sum, count: utf8.RuneCount}
}

func (s *files) Save(ref string) error { return s.save(s.dir + ref) }

func (s *files) save(path string) error {
	if !s.check(path) || s.sum([]byte(path)) < 0 || s.count(s.buf) < 0 {
		return nil
	}
	if _, err := s.parse(path); err != nil {
		return s.sync(path)
	}
	return nil
}

func syncDir(string) error { return nil }

func sum(b []byte) int {
	n := 0
	for _, c := range b {
		n += int(c)
	}
	return n
}
