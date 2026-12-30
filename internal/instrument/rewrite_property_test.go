//go:build (linux && !android && (amd64 || arm64)) || (darwin && !ios && arm64) || (windows && (amd64 || arm64))

package instrument

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"hegel.dev/go/hegel"
)

// The order in which callers discover probes cannot change how probes
// nest in the source. A switch and the sites that use its tag stay together.
func TestRewriteKeepsEveryLineNumber(t *testing.T) {
	source, err := os.ReadFile(shapes)
	if err != nil {
		t.Fatal(err)
	}
	all := every(t)
	hegel.Test(t, func(ht *hegel.T) {
		offset := hegel.Draw(ht, hegel.Integers(0, 1_000_000))
		var sites []Site
		for _, site := range all {
			site.ID += offset
			if site.Switch != 0 {
				site.Switch += offset
			}
			if site.Switch != 0 || site.Kind == Kept || hegel.Draw(ht, hegel.Booleans()) {
				sites = append(sites, site)
			}
		}
		want := checkLines(ht, source, sites)
		// A probe on the right-hand side must run after the index
		// expression, even when other statements are instrumented.
		for _, site := range sites {
			if site.Kind == Call && string(source[site.Start:site.End]) == "b.one()" {
				got := line(ht, want, "b.one()")
				if !strings.Contains(got, fmt.Sprintf("xs[b.index()] = probe.Pass(probe.Call(%d), b.one())", site.ID)) {
					ht.Fatalf("the probe changed operand order in %q", got)
				}
			}
		}
		for i := len(sites) - 1; i > 0; i-- {
			j := hegel.Draw(ht, hegel.Integers(0, i))
			sites[i], sites[j] = sites[j], sites[i]
		}
		if !slices.Equal(rewritten(ht, sites...), want) {
			ht.Fatalf("reordering probes changed the source: %+v", sites)
		}
	}, hegel.WithDatabase(t.TempDir()), hegel.WithTestCases(32))
}
