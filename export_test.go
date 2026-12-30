package modelcheck

import (
	"os"
	"path/filepath"
	"testing"
)

// BuildTagsForTest makes the generator read packages as a build with tags
// would, for the rest of t, as if the test binary had been built with them.
func BuildTagsForTest(t testing.TB, tags string) {
	saved := testTags
	testTags = &tags
	t.Cleanup(func() { testTags = saved })
}

var goSlots = make(chan struct{}, 2)

// ParallelGo runs at most two tests that invoke the Go tool at once.
// Each command can itself use several cores.
func ParallelGo(t *testing.T) {
	t.Helper()
	t.Parallel()
	goSlots <- struct{}{}
	t.Cleanup(func() { <-goSlots })
}

// WriteTestFile writes a fixture with the permissions its test needs.
func WriteTestFile(t testing.TB, path, data string, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, []byte(data), mode); err != nil {
		t.Fatal(err)
	}
}

// ContractForTest writes a contract and its config, and returns the contract's path.
func ContractForTest(t *testing.T, module, body string, invariants ...string) string {
	t.Helper()
	dir := t.TempDir()
	config := "INIT GoInit\nNEXT GoNext\n"
	for _, invariant := range invariants {
		config += "INVARIANT " + invariant + "\n"
	}
	path := filepath.Join(dir, module+".tla")
	WriteTestFile(t, path, "---- MODULE "+module+" ----\n"+body+"====\n", 0o600)
	WriteTestFile(t, filepath.Join(dir, module+".cfg"), config, 0o600)
	return path
}
