package extract

import (
	"context"
	"testing"
)

// sorts gives a sort a method expression of another package, which the
// lowerer runs on elements it names itself.
const sorts = `package p

import (
	"net/netip"
	"slices"
)

type shelf struct{ addrs []netip.Addr }

func setup() *shelf { return &shelf{addrs: []netip.Addr{{}, {}}} }

func (s *shelf) run() { slices.SortFunc(s.addrs, netip.Addr.Compare) }
`

// The package's type information is shared by the scenarios that read it,
// which may be lowered at once, so lowering adds the types of the names it
// makes to a copy of its own and leaves the package's as it was.
func TestLoweringLeavesThePackagesTypesAsTheyWere(t *testing.T) {
	pkg := typed(t, sorts)
	before := len(pkg.Info.Types)
	if _, err := Compile(context.Background(), pkg, scenarioOf(t, pkg, "run")); err != nil {
		t.Fatal(err)
	}
	if after := len(pkg.Info.Types); after != before {
		t.Fatalf("lowering added %d types to the package's own information", after-before)
	}
}
