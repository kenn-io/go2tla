package modelcheck

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func mustParseIn(t testing.TB, file string) *checked {
	t.Helper()
	parsed, err := parseIn(context.Background(), file)
	if err != nil {
		t.Fatal(err)
	}
	return parsed
}

func editVariable(t *testing.T, file string) {
	t.Helper()
	WriteTestFile(t, file, "package p\n\nvar Z = 2\n", 0o644)
	later := time.Now().Add(time.Second)
	if err := os.Chtimes(file, later, later); err != nil {
		t.Fatal(err)
	}
}

// A package is checked once for the files as they are: a second parse of
// the same file gives the same check, and a change to a file of the
// package gives a new one that reads the change.
func TestAPackageIsCheckedOnceForItsFiles(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "p.go")
	WriteTestFile(t, file, "package p\n\nvar X = 1\n", 0o644)
	first := mustParseIn(t, file)
	again := mustParseIn(t, file)
	if again != first {
		t.Fatal("the second parse of an unchanged package checked it again")
	}
	// A file beside it that the package gains is a change too.
	other := filepath.Join(dir, "q.go")
	WriteTestFile(t, other, "package p\n\nvar Y = 2\n", 0o644)
	changed := mustParseIn(t, file)
	if changed == first || changed.pkg.Scope().Lookup("Y") == nil {
		t.Fatal("a parse after a file was added did not read it")
	}
	// So is an edit that keeps the size, by its modification time.
	editVariable(t, other)
	edited := mustParseIn(t, file)
	if edited == changed || edited.pkg.Scope().Lookup("Z") == nil {
		t.Fatal("a parse after a file was edited did not read the edit")
	}
}

// A file read by a relative path and by its absolute path is checked for
// each, since each check's positions name the file as its path did.
func TestAPathIsCheckedAsItIsWritten(t *testing.T) {
	dir := t.TempDir()
	WriteTestFile(t, filepath.Join(dir, "p.go"), "package p\n\nvar X = 1\n", 0o644)
	t.Chdir(dir)
	relative := mustParseIn(t, "p.go")
	absolute := mustParseIn(t, filepath.Join(dir, "p.go"))
	if got := absolute.fset.Position(absolute.file.Pos()).Filename; got != filepath.Join(dir, "p.go") {
		t.Errorf("the absolute path's check names the file %q", got)
	}
	if got := relative.fset.Position(relative.file.Pos()).Filename; got != "p.go" {
		t.Errorf("the relative path's check names the file %q", got)
	}
}

// A file of the package that is a symbolic link is keyed by the file it
// points to, so an edit to that file is read.
func TestAnEditThroughASymbolicLinkIsRead(t *testing.T) {
	dir, outside := t.TempDir(), t.TempDir()
	file := filepath.Join(dir, "p.go")
	WriteTestFile(t, file, "package p\n\nvar X = 1\n", 0o644)
	target := filepath.Join(outside, "q.go")
	WriteTestFile(t, target, "package p\n\nvar Y = 2\n", 0o644)
	if err := os.Symlink(target, filepath.Join(dir, "q.go")); err != nil {
		t.Skip("no symbolic links here:", err)
	}
	first := mustParseIn(t, file)
	if first.pkg.Scope().Lookup("Y") == nil {
		t.Fatal("the linked file was not read")
	}
	editVariable(t, target)
	edited := mustParseIn(t, file)
	if edited.pkg.Scope().Lookup("Z") == nil {
		t.Fatal("the edit to the linked file was not read")
	}
}
