package libreads

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"testing"
)

// A module whose path has no dot, as app, holds its own types, not the
// standard library's. A Batch of it that holds a pointer is no copy that
// shares nothing, though it is comparable and its field is its own, so a
// helper that calls a method writing through the pointer writes into what
// it is given.
func TestABatchOfAModuleWithoutADotIsWritten(t *testing.T) {
	root, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	sums, err := os.ReadFile(filepath.Join(root, "go.sum"))
	if err != nil {
		t.Fatal(err)
	}
	mod, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	// The go line of this module, so the fixture builds with the same Go.
	version := regexp.MustCompile(`(?m)^go .*$`).Find(mod)
	dir := t.TempDir()
	for name, text := range map[string]string{
		"go.mod": "module app\n\n" + string(version) + "\n\nrequire go.kenn.io/go2tla v0.0.0\n\nreplace go.kenn.io/go2tla => " + root + "\n",
		"go.sum": string(sums),
		"keys/keys.go": `package keys

type Counter struct{ N int }

// Batch holds the counter by pointer: a copy of it shares the counter.
type Batch struct{ c *Counter }

func NewBatch() Batch { return Batch{c: &Counter{}} }

func (b Batch) Mark() { b.c.N++ }

func MarkBatch(b Batch) { b.Mark() }
`,
		"app.go": `package app

import (
	"sync"

	"app/keys"
)

type state struct {
	mu sync.Mutex
	b  keys.Batch
}

func (s *state) mark() { keys.MarkBatch(s.b) }
`,
		"app_test.go": `package app

import (
	"strings"
	"testing"

	"app/keys"
	"go.kenn.io/go2tla"
)

func TestRefused(t *testing.T) {
	_, err := modelcheck.Scenario[*state]{
		Setup:  func() *state { return &state{b: keys.NewBatch()} },
		Actors: map[string]func(*state){"a": (*state).mark},
		Rules:  map[string]func(*state) bool{"Any": func(*state) bool { return true }},
	}.Generate("X")
	want := "which keys.MarkBatch writes into through its parameter b at keys.go:"
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("want %q, got: %v", want, err)
	}
}
`,
	} {
		if err := os.MkdirAll(filepath.Join(dir, filepath.Dir(name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.CommandContext(t.Context(), "go", "test", "-count=1", "-mod=mod", ".")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
}
