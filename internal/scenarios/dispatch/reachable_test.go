package dispatch

import (
	"math/rand"
	"strings"
	"testing"
)

func TestInstalledTestStoreRuns(t *testing.T) {
	one(withMem, "SawOne", sawOne).Verify(t, "")
	one(withExtra, "SawTwo", sawTwo).Verify(t, "")
	v := one(withExtra, "SawOne", sawOne).ExpectViolation(t, "", "SawOne")
	if !strings.Contains(strings.Join(v.Steps, "\n"), "extra_test.go:") {
		t.Fatalf("missing test store lock in trace: %v", v.Steps)
	}
}

func TestStoreInstalledAfterTheCallSite(t *testing.T) {
	s := one(withMem, "SawOne", sawOne)
	s.Actors["a"] = addTwice
	s.ExpectViolation(t, "", "SawOne")
}

func getStore(c *counter) Store {
	if rand.Intn(2) == 0 {
		return &doubled{}
	}
	return c.store
}

func readReturned(c *counter) { c.seen = getStore(c).Get() }

func TestReturnedInterfaceKeepsAllBranches(t *testing.T) {
	s := one(withMem, "SawOne", sawOne)
	s.Actors["a"] = readReturned
	got, err := s.Generate("X")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"memStore", "extraStore", "clockStore"} {
		if !strings.Contains(got, "*dispatch."+name) {
			t.Errorf("no branch for %s", name)
		}
	}
}
