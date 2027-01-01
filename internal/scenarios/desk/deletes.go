package desk

import "slices"

// Deletes takes the second item out with slices.Delete, which also clears the last item.
func (s *Shelf) Deletes() {
	xs := s.items
	s.mu.Lock()
	xs = slices.Delete(xs, 1, 2)
	s.count = len(xs)
	s.mu.Unlock()
}
