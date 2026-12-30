package structs

import (
	"fmt"
	"testing"

	"go.kenn.io/go2tla/internal/scenariotest"
)

func TestCopiesOfStructsHeldInPartAgreeWithGo(t *testing.T) {
	scenariotest.AsGo(t, newTracer, map[string]func(*tracer){
		"a copy by assignment and by a result": (*tracer).keep,
		"a copy given to a function and changed there": func(tr *tracer) {
			tr.last = record(5)
			tr.count = traceBumped(tr.last).held + tr.last.held
			tr.ok = true
			tr.done = true
		},
		"swapping a saved record and a local copy": func(tr *tracer) {
			tr.last = record(3)
			next := traceBumped(tr.last)
			next.name = "next"
			tr.last, next = next, tr.last
			tr.count = next.held
			tr.ok = next.name == "pool" && tr.last.name == "next"
		},
		"a slice keeps the record passed to append": func(tr *tracer) {
			tr.last = record(4)
			saved := append([]trace{}, tr.last)
			tr.last = traceBumped(tr.last)
			saved[0].name = "saved"
			tr.count = saved[0].held
			tr.ok = tr.last.name == "pool" && saved[0].name == "saved"
		},
		"a missing map entry replaces a record with its zero value": func(tr *tracer) {
			tr.last = record(5)
			saved := map[string]trace{"first": tr.last}
			tr.last = saved["missing"]
			tr.count = saved["first"].held
			tr.ok = tr.last.name == ""
		},
	}, func(tr *tracer) string {
		return fmt.Sprintf(`Box["count"] = %d /\ Box["ok"] = %s /\ Box["last"]["held"] = %d`, tr.count, scenariotest.Bool(tr.ok), tr.last.held)
	})
}

func TestArraysOfStructsAgreeWithGo(t *testing.T) {
	scenariotest.AsGo(t, newShelf, map[string]func(*shelf){
		"elements written whole and by field, and a copy": (*shelf).fill,
		"indexed beside a range over a slice":             (*shelf).each,
		"a local array":                                   (*shelf).localArray,
		"a literal of literals compared with ==":          (*shelf).literal,
		"a map keyed by the array":                        (*shelf).keyed,
		"a field's address taken with a constant index":   (*shelf).fieldAddressedConst,
		"rows that differ only in a named string field":   (*shelf).namedRows,
		"an indexed read copies the row before the field changes": func(s *shelf) {
			s.index = indexOf("1")
			i := 1
			s.index.artifacts[i] = s.index.artifacts[0]
			saved := s.index.artifacts[i]
			s.index.artifacts[i].size++
			s.n = saved.size*10 + s.index.artifacts[i].size
			s.ok = saved == s.index.artifacts[0]
		},
		"a slice shares the original array after a copy": func(s *shelf) {
			rows := indexOf("1").artifacts
			saved := rows
			tail := rows[1:]
			tail[0].size = 7
			s.n = rows[1].size
			s.ok = saved != rows && saved[1].size == 0
		},
		"array equality depends on the order of the rows": func(s *shelf) {
			rows := indexOf("1").artifacts
			saved := rows
			rows[0], rows[1] = rows[1], rows[0]
			s.ok = saved == rows
			s.n = rows[1].size
		},
		"a boolean field distinguishes two array keys": func(s *shelf) {
			var key [2]struct{ active bool }
			counts := map[[2]struct{ active bool }]int{key: 3}
			original := key
			key[1].active = true
			counts[key] = 5
			s.n = counts[original] + counts[key]
			s.ok = key == original
		},
		"a map keeps its key when the last row changes": func(s *shelf) {
			key := indexOf("1").artifacts
			original := key
			counts := map[[2]artifact]int{key: 4}
			key[1].size++
			counts[key] = 7
			s.n = counts[original]*10 + counts[key]
			delete(counts, key)
			s.ok = len(counts) == 1 && counts[original] == 4
		},
		"a read past the end leaves the destination unchanged": func(s *shelf) {
			s.n = 7
			defer func() { s.ok = recover() != nil }()
			s.pastEnd()
		},
		"a negative index panics before the field store": func(s *shelf) {
			s.index = indexOf("1")
			defer func() {
				s.ok = recover() != nil
				s.n = s.index.artifacts[0].size
			}()
			i := -1
			s.index.artifacts[i].size = 9
		},
	}, func(s *shelf) string {
		return fmt.Sprintf(`Box["n"] = %d /\ Box["ok"] = %s`, s.n, scenariotest.Bool(s.ok))
	})
}
