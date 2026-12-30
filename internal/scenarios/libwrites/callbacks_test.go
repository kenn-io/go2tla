package libwrites

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"testing"
)

// A library of another module, example.com/dep, runs funcs it is given
// on bytes: as a variadic func, through a pointer or a channel, in an
// options struct or a receiver, promoted from an unexported embedded
// field, as a type parameter's value, in a reflect.Value, or in an
// interface or an any, or calls the methods of a value it is given as
// an interface. A helper of
// the app that gives it one that writes the bytes writes into what it is
// given, and is refused; a method that runs none of them, promoted past a
// wrapper's hook or known to read its receiver, stays read (see
// testdata/callbacks/app_test.go). The fixture is its own module, so the
// library is outside the module the check reads, as a dependency is.
func TestALibraryGivenAFuncItMayRun(t *testing.T) {
	testModule(t, "testdata/callbacks", false)
}

// A check that follows library source reads what the records of
// example.com/dep hold, so a call that may write one refuses the check.
func TestALibraryGivenARecordItMayWrite(t *testing.T) {
	testModule(t, "testdata/records", true)
}

// testModule tests a copy of the fixture. The check reads a file under the
// module's directory for what it writes. apart moves dep out of there, as
// the module cache keeps a dependency.
func testModule(t *testing.T, fixture string, apart bool) {
	t.Helper()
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
	version := regexp.MustCompile(`(?m)^go .*$`).Find(mod)
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(fixture)); err != nil {
		t.Fatal(err)
	}
	dep := "./dep"
	if apart {
		dep = filepath.Join(t.TempDir(), "dep")
		if err := os.Rename(filepath.Join(dir, "dep"), dep); err != nil {
			t.Fatal(err)
		}
	}
	gomod := "module app\n\n" + string(version) + "\n\nrequire (\n\tgo.kenn.io/go2tla v0.0.0\n\texample.com/dep v0.0.0\n)\n\n" +
		"replace go.kenn.io/go2tla => " + root + "\n\nreplace example.com/dep => " + dep + "\n"
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(gomod), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "go.sum"), sums, 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), "go", "test", "-count=1", "-mod=mod", ".")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
}
