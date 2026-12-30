// Package collections holds the fixtures for the functions of slices and
// maps a scenario check reads exactly.
package collections

import (
	"maps"
	"slices"
)

type store struct {
	names []string
	none  []string
	saved map[string]bool
	n     int
	ok    bool
	done  bool
}

func fresh() *store {
	return &store{names: []string{"a"}, saved: map[string]bool{"a": true}}
}

// snapshot changes a clone of the names: the store's stay as they were.
func (s *store) snapshot() {
	c := slices.Clone(s.names)
	first := c[0]
	c[0] = "b"
	s.ok = first == "a" && s.names[0] == "a" && c[0] == "b"
	s.done = true
}

// sized makes a new slice of the same length without copying: its
// element is not the store's.
func (s *store) sized() {
	c := make([]string, len(s.names))
	first := c[0]
	c[0] = "b"
	s.ok = first == "a" && s.names[0] == "a" && c[0] == "b"
	s.done = true
}

// alias changes the names through a second slice of their array.
func (s *store) alias() {
	c := s.names
	first := c[0]
	c[0] = "b"
	s.ok = first == "a" && s.names[0] == "a" && c[0] == "b"
	s.done = true
}

// cloneNil clones a nil slice, which gives nil.
func (s *store) cloneNil() {
	s.ok = slices.Clone(s.none) == nil
	s.done = true
}

// same compares the names with a slice of the same elements.
func (s *store) same() {
	s.ok = slices.Equal(s.names, []string{"a"})
	s.done = true
}

// differ compares the names with a slice of other elements.
func (s *store) differ() {
	s.ok = slices.Equal(s.names, []string{"b"})
	s.done = true
}

// longer compares the names with a longer slice.
func (s *store) longer() {
	s.ok = slices.Equal(s.names, []string{"a", "b"})
	s.done = true
}

// mapSnapshot adds to a clone of the saved map: the store's keeps one entry.
func (s *store) mapSnapshot() {
	c := maps.Clone(s.saved)
	c["b"] = true
	s.n = len(s.saved)
	s.ok = c["a"]
	s.done = true
}

// mapSized makes a new empty map instead of a clone.
func (s *store) mapSized() {
	c := map[string]bool{}
	c["b"] = true
	s.n = len(s.saved)
	s.ok = c["a"]
	s.done = true
}

// mapAlias adds through a second name for the saved map.
func (s *store) mapAlias() {
	c := s.saved
	c["b"] = true
	s.n = len(s.saved)
	s.ok = c["a"]
	s.done = true
}

// copyInto copies the saved entries into a new map.
func (s *store) copyInto() {
	dst := map[string]bool{"z": false}
	maps.Copy(dst, s.saved)
	s.ok = dst["a"] && len(dst) == 2
	s.done = true
}

// copyEmpty copies the entries of an empty map.
func (s *store) copyEmpty() {
	dst := map[string]bool{"z": false}
	maps.Copy(dst, map[string]bool{})
	s.ok = dst["a"] && len(dst) == 2
	s.done = true
}

// copyIntoNil copies into a nil map, which stops the program.
func (s *store) copyIntoNil() {
	var dst map[string]bool
	maps.Copy(dst, s.saved)
}

// overwrite copies an entry under a key the destination holds: the
// source's value wins, and the destination's other entry stays.
func (s *store) overwrite() {
	dst := map[string]bool{"a": false, "z": true}
	maps.Copy(dst, s.saved)
	s.ok = dst["a"] && dst["z"]
	s.done = true
}

// overwriteFalse copies a false value over a true one.
func (s *store) overwriteFalse() {
	dst := map[string]bool{"a": true, "z": true}
	maps.Copy(dst, map[string]bool{"a": false})
	s.ok = dst["a"] && dst["z"]
	s.done = true
}
