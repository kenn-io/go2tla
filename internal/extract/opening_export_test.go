package extract

import "testing"

// Open follows the entries into the heap for one test.
func Open(t *testing.T, packages, entries []string) {
	saved := openings
	t.Cleanup(func() { openings = saved })
	openings = append(openings[:len(openings):len(openings)], opening{entries: entries, packages: packages})
}
