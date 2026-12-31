package go2tla

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/tools/go/packages"
)

// Export data of another build makes go compile every dependency again.
func TestTheListingSharesTheBuildOfTheTestBinary(t *testing.T) {
	path, err := filepath.Abs("testdata/scenario/tally.go")
	if err != nil {
		t.Fatal(err)
	}
	b, err := listScenario(t.Context(), filepath.Dir(path), path)
	if err != nil {
		t.Fatal(err)
	}
	exports := map[string]string{}
	packages.Visit([]*packages.Package{b.root}, nil, func(p *packages.Package) { exports[p.PkgPath] = p.ExportFile })
	settings, _ := buildSettings()
	trimmed := settings["-trimpath"] == "true"
	// The tags, -race and the like are the binary's own here too.
	own := building()
	args := append([]string{"list", "-export", "-trimpath=" + strconv.FormatBool(trimmed)}, own.flags...)
	cmd := exec.CommandContext(t.Context(), "go", append(args, "-f", "{{.Export}}", "sync")...)
	cmd.Env = append(os.Environ(), own.env...)
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	if want := strings.TrimSpace(string(out)); want == "" || exports["sync"] != want {
		t.Errorf("with -trimpath=%t the listing uses %q for sync, and the build %q", trimmed, exports["sync"], want)
	}
}
