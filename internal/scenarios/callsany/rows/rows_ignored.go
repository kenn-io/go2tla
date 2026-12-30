//go:build ignore

package rows

// each, in a file no build takes, keeps what it is given.
func (s *Store) each(onRow func(name string)) int {
	s.kept = onRow
	return 0
}
