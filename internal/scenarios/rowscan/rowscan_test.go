package rowscan

import (
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

func one(name string, rule func(*store) bool) go2tla.Scenario[*store] {
	return scenariotest.One(fresh, (*store).load, name, rule)
}

// Scan fills the generation with a made-up value, or leaves it as it was.
func TestAScanOfAnInterfaceFills(t *testing.T) {
	one("Small", func(s *store) bool { return s.gen == 5 || s.gen == 0 || s.gen == 1 }).ExpectViolation(t, "Small")
	one("Kept", func(s *store) bool { return !s.done || s.gen == 5 }).ExpectViolation(t, "Kept")
}

// Scan fills bytes declared nil just before: they stay nil, or hold one
// made-up byte.
func TestAScanFillsNilBytes(t *testing.T) {
	scenariotest.Verify(t, fresh, (*store).loadBytes, "NilOrOne", func(s *store) bool { return s.size == 0 || s.size == 1 })
	scenariotest.Breaks(t, fresh, (*store).loadBytes, "Empty", func(s *store) bool { return !s.done || s.size == 0 })
}

// Scan fills a pointer declared nil just before: it stays nil, or points
// to a made-up value, which the code reads where it is set.
func TestAScanFillsANilPointer(t *testing.T) {
	scenariotest.Verify(t, fresh, (*store).loadPointer, "Done", func(s *store) bool { return !s.done || s.ok || !s.bound })
	scenariotest.Breaks(t, fresh, (*store).loadPointer, "NeverBound", func(s *store) bool { return !s.done || !s.bound })
	// A successful scan may still find NULL.
	scenariotest.Breaks(t, fresh, (*store).loadPointer, "AlwaysBound", func(s *store) bool { return !s.done || !s.ok || s.bound })
	// What the pointer points to is a made-up identifier, which the code
	// copies.
	scenariotest.Breaks(t, fresh, (*store).loadPointer, "ZeroID", func(s *store) bool { return !s.bound || !s.set })
}

// Scan fills a named result it is given the address of, and the caller
// gets what it wrote: a made-up value, or the zero value it started with.
func TestAScanFillsANamedResult(t *testing.T) {
	scenariotest.Breaks(t, fresh, (*store).loadNamed, "Small", func(s *store) bool { return !s.done || s.gen == 0 || s.gen == 1 })
	scenariotest.Breaks(t, fresh, (*store).loadNamed, "Kept", func(s *store) bool { return !s.done || s.gen == 0 })
}
