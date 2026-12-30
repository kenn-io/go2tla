package extract

import (
	"go/types"
	"testing"
)

// TestSecondsConvertedUntyped reads a package whose import does not
// type-check, so a conversion and a receiver in it have no type, as in a
// module whose generated files are missing. The scan must finish, and
// still find the conversion of a duration's seconds that does type-check.
func TestSecondsConvertedUntyped(t *testing.T) {
	const src = `package p

import (
	"time"

	"example.com/missing"
)

func f(d time.Duration) (int, int64, int) {
	return int(missing.Delay.Seconds()), int64(d.Seconds()), missing.Count(d.Seconds())
}
`
	pkg := incompletePackage(t, src)
	found := secondsConverted(typeView{base: pkg.Info}, pkg.Files)
	var names []string
	for call := range found {
		names = append(names, types.ExprString(call))
	}
	if len(found) != 1 || names[0] != "d.Seconds()" {
		t.Errorf("found %v, want only d.Seconds() of int64(d.Seconds())", names)
	}
}
