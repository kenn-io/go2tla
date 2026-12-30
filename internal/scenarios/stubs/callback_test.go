package stubs

import (
	"context"
	"testing"
)

func runRegion(_ context.Context, _ string, fn func()) { fn() }

func TestStubCallback(t *testing.T) {
	// This ordinary call has a source the check cannot follow. It
	// supplies no argument to the scenario's calls.
	callbacks := map[string]func(){"set": func() {}}
	runRegion(context.Background(), "set", callbacks["set"])
	b := fresh()
	b.regions()
	if b.out != 9 {
		t.Fatalf("Go got %d", b.out)
	}
	s := one((*box).regions, map[string]any{"trace.WithRegion": runRegion}, "Nine", nine)
	s.Verify(t, "")
	s.Stubs["trace.WithRegion"] = func(_ context.Context, name string, fn func()) {
		if name == "add" {
			fn = func() {}
		}
		fn()
	}
	s.ExpectViolation(t, "", "Nine")
}
