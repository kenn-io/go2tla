// Package rowscan holds the fixtures for a Scan method of an interface
// that no type of the package implements: it fills each pointer it is
// given, as a row of a database does.
package rowscan

import (
	"database/sql"
	"sync"
)

// rowScanner is the interface code declares over a row of a database.
type rowScanner interface{ Scan(dest ...any) error }

// ID is an identifier held as its bytes, as a UUID is.
type ID [4]byte

type store struct {
	mu    sync.Mutex
	row   rowScanner
	gen   uint64
	size  int
	id    ID
	set   bool
	bound bool
	ok    bool
	done  bool
}

func fresh() *store { return &store{row: sql.OpenDB(nil).QueryRow("SELECT gen"), gen: 5} }

// load scans a column into the store's generation.
func (s *store) load() {
	s.mu.Lock()
	err := s.row.Scan(&s.gen)
	s.ok = err == nil
	s.done = true
	s.mu.Unlock()
}

// loadBytes scans a column into bytes declared nil just before.
func (s *store) loadBytes() {
	s.mu.Lock()
	var raw []byte
	err := s.row.Scan(&raw)
	s.ok = err == nil
	s.size = len(raw)
	s.done = true
	s.mu.Unlock()
}

// loadPointer scans a column that may be NULL into a pointer declared nil
// just before, and keeps what it points to where Scan set it, as a row
// with an optional identifier does.
func (s *store) loadPointer() {
	s.mu.Lock()
	var id *ID
	err := s.row.Scan(&id)
	s.ok = err == nil
	if err == nil && id != nil {
		s.id = *id
		s.set = s.id != ID{}
		s.bound = true
	}
	s.done = true
	s.mu.Unlock()
}

// scanNamed scans a column into its named result.
func (s *store) scanNamed() (gen uint64, err error) {
	err = s.row.Scan(&gen)
	return
}

// loadNamed keeps the generation a function scanned into its named result.
func (s *store) loadNamed() {
	s.mu.Lock()
	gen, err := s.scanNamed()
	s.ok = err == nil
	s.gen = gen
	s.done = true
	s.mu.Unlock()
}
