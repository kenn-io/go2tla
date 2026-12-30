package modelcheck

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

// A module whose go.sum lacks what its imports need is an error that says
// to run go mod tidy, not a package whose every type is unresolved. A tidy
// module reads.
func TestAnUntidyModuleSaysToRunGoModTidy(t *testing.T) {
	t.Setenv("GOFLAGS", "")
	t.Setenv("GOPROXY", "off")
	write := func(dir, name, text string) {
		t.Helper()
		WriteTestFile(t, filepath.Join(dir, name), text, 0o644)
	}
	untidy := t.TempDir()
	write(untidy, "go.mod", "module example.com/untidy\n\ngo 1.24\n\nrequire golang.org/x/mod v0.43.0\n")
	write(untidy, "p.go", "package p\n\nimport \"golang.org/x/mod/semver\"\n\nvar Valid = semver.IsValid(\"v1.0.0\")\n")
	_, err := parseIn(context.Background(), filepath.Join(untidy, "p.go"))
	if err == nil || !strings.Contains(err.Error(), "run go mod tidy in that module") {
		t.Errorf("want the untidy module refused with what to do, got: %v", err)
	}
	// With an import of the standard library too, go lists that one and
	// still asks for go mod tidy.
	partly := t.TempDir()
	write(partly, "go.mod", "module example.com/partly\n\ngo 1.24\n\nrequire golang.org/x/mod v0.43.0\n")
	write(partly, "p.go", "package p\n\nimport (\n\t\"strings\"\n\n\t\"golang.org/x/mod/semver\"\n)\n\nvar Valid = semver.IsValid(strings.ToLower(\"v1.0.0\"))\n")
	_, err = parseIn(context.Background(), filepath.Join(partly, "p.go"))
	if err == nil || !strings.Contains(err.Error(), "run go mod tidy in that module") {
		t.Errorf("want the module with a readable import refused too, got: %v", err)
	}

	tidy := t.TempDir()
	write(tidy, "go.mod", "module example.com/tidy\n\ngo 1.24\n")
	write(tidy, "p.go", "package p\n\nimport \"strings\"\n\nvar Upper = strings.ToUpper(\"a\")\n")
	if _, err := parseIn(context.Background(), filepath.Join(tidy, "p.go")); err != nil {
		t.Errorf("want the tidy module read, got: %v", err)
	}
}
