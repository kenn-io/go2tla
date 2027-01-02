package collections

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"go.kenn.io/go2tla/internal/scenariotest"
)

func TestDeletesAgreeWithGo(t *testing.T) {
	setup := func() *store { return &store{names: []string{"start", "a", "b", "c", "end"}} }
	scenariotest.AsGo(t, setup, map[string]func(*store){
		"write through the shortened subslice": func(s *store) {
			kept := slices.DeleteFunc(s.names[1:4], func(v string) bool { return v == "a" })
			kept[0] = "new"
			s.n = len(kept)
		},
		"the original sees the cleared tail": func(s *store) {
			alias := s.names[1:]
			kept := slices.DeleteFunc(alias, func(v string) bool { return v == "b" || v == "c" })
			s.n = len(kept)
		},
		"predicate changes a retained prefix": func(s *store) {
			kept := slices.DeleteFunc(s.names[1:4], func(v string) bool {
				if v == "b" {
					s.names[1] = "changed"
				}
				return v == "b"
			})
			s.n = len(kept)
		},
		"compaction copies the value read before the predicate": func(s *store) {
			kept := slices.DeleteFunc(s.names[1:4], func(v string) bool {
				if v == "b" {
					s.names[2] = "changed"
				}
				return v == "a"
			})
			s.n = len(kept)
		},
		"deleting everything keeps the subslice offset for append": func(s *store) {
			kept := slices.DeleteFunc(s.names[1:4], func(string) bool { return true })
			kept = append(kept, "only")
			s.n = len(kept)
		},
	}, func(s *store) string {
		x := s.names
		return fmt.Sprintf(`Box["n"] = %d /\ goHeap[Box["names"].a].range = <<%q, %q, %q, %q, %q>>`,
			s.n, x[0], x[1], x[2], x[3], x[4])
	})
}

func TestMapDeletesAgreeWithGo(t *testing.T) {
	setup := func() *store { return &store{saved: map[string]bool{"a": true, "b": false, "c": true}} }
	scenariotest.AsGo(t, setup, map[string]func(*store){
		"delete the entries the function picks": func(s *store) {
			maps.DeleteFunc(s.saved, func(_ string, kept bool) bool { return !kept })
			s.n = len(s.saved)
		},
		"delete every entry": func(s *store) {
			maps.DeleteFunc(s.saved, func(string, bool) bool { return true })
			s.n = len(s.saved)
		},
		"delete from a nil map": func(s *store) {
			s.saved = nil
			maps.DeleteFunc(s.saved, func(string, bool) bool { return true })
		},
		"a predicate deletes all pending entries": func(s *store) {
			maps.DeleteFunc(s.saved, func(string, bool) bool {
				s.n++
				clear(s.saved)
				return true
			})
		},
		"a predicate updates each retained value": func(s *store) {
			maps.DeleteFunc(s.saved, func(k string, v bool) bool {
				s.saved[k] = !v
				return !v
			})
		},
	}, func(s *store) string {
		if s.saved == nil {
			return fmt.Sprintf(`Box["n"] = %d /\ Box["saved"] = ""`, s.n)
		}
		var entries []string
		for _, k := range slices.Sorted(maps.Keys(s.saved)) {
			entries = append(entries, fmt.Sprintf("%q :> %s", k, scenariotest.Bool(s.saved[k])))
		}
		held := "<<>>"
		if len(entries) > 0 {
			held = "(" + strings.Join(entries, " @@ ") + ")"
		}
		return fmt.Sprintf(`Box["n"] = %d /\ goHeap[Box["saved"]] = %s`, s.n, held)
	})
}
