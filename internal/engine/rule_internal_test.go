package engine

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.kenn.io/go2tla/internal/extract"
)

// A generated rule has no function value in the test binary. Read it and
// the actors from the same file, so they share the type of box.
type guardedRule struct {
	file   string
	actors []string
}

func (r guardedRule) read(ctx context.Context) (*scenario, error) {
	src, err := parseFresh(ctx, r.file, nil)
	if err != nil {
		return nil, err
	}
	setup, err := find(src.file, r.file, "fresh")
	if err != nil {
		return nil, err
	}
	rule, err := find(src.file, r.file, "long")
	if err != nil {
		return nil, err
	}
	s := &scenario{src: src, setup: setup, rules: []extract.GoRule{{Name: "Long", Func: rule}}}
	for i, method := range r.actors {
		fn, err := find(src.file, r.file, "box."+method)
		if err != nil {
			return nil, err
		}
		s.actors = append(s.actors, extract.Actor{Name: []string{"First", "Second", "Third"}[i], Func: fn})
	}
	return s, nil
}

func writeGuardedRule(t testing.TB, file string, n int) {
	t.Helper()
	fixture, err := os.ReadFile("../scenarios/rules/rules.go")
	if err != nil {
		t.Fatal(err)
	}
	const guard = "if b.n >= 0 { if b.n > 2 { return false } }\n"
	WriteTestFile(t, file, string(fixture)+"\nfunc long(b *box) bool {\n"+strings.Repeat(guard, n)+"return true\n}\n", 0o600)
}

// Exercise the full checker with the long rule, including the control
// where the third caller breaks it.
func TestARuleOfManyChecksIsWrittenOnce(t *testing.T) {
	r := guardedRule{file: filepath.Join(t.TempDir(), "rules.go"), actors: []string{"addOne"}}
	writeGuardedRule(t, r.file, 30)
	verifyScenario(t, r, "", nil)
	r.actors = append(r.actors, "addTwo", "addThree")
	expectScenarioViolation(t, r, "", "Long", nil)
}
