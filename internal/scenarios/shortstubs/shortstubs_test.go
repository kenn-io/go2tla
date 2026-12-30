// Package shortstubs stubs an application package that shares its name with
// a standard package. No file here may import the standard one: the test
// framework imports it, and that must not change what a short key names.
package shortstubs

import (
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenarios/boundary/testdata/strings"
	"go.kenn.io/go2tla/internal/scenariotest"
)

type box struct{ ok bool }

func fresh() *box         { return &box{} }
func counted(b *box) bool { return !modelcheck.Done("a") || b.ok }
func run(b *box)          { b.ok = strings.Count("xx", "x") == 2 }

const path = "go.kenn.io/go2tla/internal/scenarios/boundary/testdata/"

func TestShortStub(t *testing.T) {
	for _, key := range []string{"strings.Count", path + "strings.Count"} {
		t.Run(key, func(t *testing.T) {
			s := scenariotest.One(fresh, run, "Counted", counted)
			// Without the stub, the call returns samples.
			s.ExpectViolation(t, "", "Counted")
			s.Stubs = map[string]any{key: func(string, string) int { return 2 }}
			s.Verify(t, "")
			s.Stubs[key] = func(string, string) int { return 3 }
			s.ExpectViolation(t, "", "Counted")
		})
	}
}
