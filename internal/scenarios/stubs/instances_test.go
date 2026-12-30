package stubs

import (
	"slices"
	"strings"
	"testing"

	"go.kenn.io/go2tla"
)

func TestSpawnedInstances(t *testing.T) {
	r := freshReader()
	r.maxima()
	if r.got != 65790 {
		t.Fatal(r.got)
	}
	small := func(c chan int) { c <- 255 }
	large := func(c chan int) { c <- 65535 }
	s := reading(map[string]func(*reader){"a": (*reader).maxima}, map[string]any{"sendMax[uint8]": small, "sendMax[uint16]": large})
	s.Rules = map[string]func(*reader) bool{"Sum": func(r *reader) bool { return !modelcheck.Done("a") || r.got == 65790 }}
	s.Verify(t, "")
	s.Stubs["sendMax[uint16]"] = small
	s.ExpectViolation(t, "", "Sum")
}

func reverseCompare(a, b int) int { return b - a }

func TestInferredComparison(t *testing.T) {
	r := freshReader()
	r.ordered()
	if r.got != 3 {
		t.Fatal(r.got)
	}
	s := reading(map[string]func(*reader){"a": (*reader).ordered}, map[string]any{"cmp.Compare[int]": reverseCompare})
	v := []int{3, 7}
	slices.SortFunc(v, reverseCompare)
	if v[0] != 7 {
		t.Fatal(v)
	}
	if _, err := s.Generate("X"); err == nil || !strings.Contains(err.Error(), "cannot sort with a stub for cmp.Compare") {
		t.Fatal(err)
	}
	s.Stubs = nil
	s.Rules = map[string]func(*reader) bool{"Ascending": func(r *reader) bool { return !modelcheck.Done("a") || r.got == 3 }}
	s.Verify(t, "")
	s.Rules = map[string]func(*reader) bool{"Seven": seven}
	s.ExpectViolation(t, "", "Seven")
}

func TestInstanceInitializer(t *testing.T) {
	for name, run := range map[string]func(*reader){
		"function": (*reader).seeded,
		"method":   (*reader).methodSeed,
		"nested":   (*reader).nestedMethodSeed,
	} {
		t.Run(name, func(t *testing.T) {
			r := freshReader()
			run(r)
			if r.got != 7 {
				t.Fatal(r.got)
			}
			s := reading(map[string]func(*reader){"a": run}, map[string]any{"feed.Identity[int]": func(int) int { return seed }})
			s.Verify(t, "")
			s.Stubs["feed.Identity[int]"] = func(int) int { return seed + 1 }
			s.ExpectViolation(t, "", "Seven")
		})
	}
}

// Only the replacement the method's instance selects decides which
// initializers run. A check refuses the one the bare stub reads.
func TestMethodInstanceInitializer(t *testing.T) {
	s := reading(map[string]func(*reader){"a": (*reader).methodSeed}, map[string]any{
		"feed.Identity":      func(int) int { return recursiveSeed },
		"feed.Identity[int]": func(int) int { return seed },
	})
	s.Verify(t, "")
	s.Stubs["feed.Identity[int]"] = func(int) int { return seed + 1 }
	s.ExpectViolation(t, "", "Seven")
	delete(s.Stubs, "feed.Identity[int]")
	if _, err := s.Generate("X"); err == nil || !strings.Contains(err.Error(), "countdown") {
		t.Fatal(err)
	}
}

// A generic method can keep another type's method in a variable. The stub
// for that method is named by the receiver's concrete type.
func TestStoredMethodInitializer(t *testing.T) {
	r := freshReader()
	r.storedMethodSeed()
	if r.got != 7 {
		t.Fatal(r.got)
	}
	s := reading(map[string]func(*reader){"a": (*reader).storedMethodSeed}, map[string]any{
		"seedSource[int].read": func(*seedSource[int], int) int { return seed },
	})
	s.Verify(t, "")
	s.Stubs["seedSource[int].read"] = func(*seedSource[int], int) int { return seed + 1 }
	s.ExpectViolation(t, "", "Seven")
}

func TestInitializerReplacements(t *testing.T) {
	for _, row := range []struct {
		name            string
		run             func(*reader)
		correct, broken func() int
	}{
		{"setupVariable", (*reader).readVariable, setVariable, breakVariable},
		{"setupInit", (*reader).readInit, setInit, breakInit},
	} {
		t.Run(row.name, func(t *testing.T) {
			r := freshReader()
			row.run(r)
			if r.got != 7 {
				t.Fatal(r.got)
			}
			key := row.name + "[int]"
			s := reading(map[string]func(*reader){"a": row.run}, map[string]any{row.name: func() int { return 0 }, key: row.correct})
			s.Verify(t, "")
			s.Stubs[key] = row.broken
			s.ExpectViolation(t, "", "Seven")
		})
	}
}
