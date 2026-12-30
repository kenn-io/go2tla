package refused_test

import (
	"strings"
	"testing"

	"go.kenn.io/go2tla"
)

type outside struct{ n int }

func freshOutside() *outside { return &outside{} }

func bumpOutside(o *outside) { o.n++ }

// A scenario whose functions are of the external test package is refused:
// the check reads the package under test, where those functions are not.
func TestAScenarioInAnExternalTestPackageIsRefused(t *testing.T) {
	check := modelcheck.Scenario[*outside]{Setup: freshOutside, Actors: map[string]func(*outside){"A": bumpOutside}}
	_, err := check.Generate("Rules")
	if err == nil || !strings.Contains(err.Error(), "an external test package; write it in the package under test") {
		t.Fatalf("want the scenario refused, got: %v", err)
	}
	// Function literals of the external test package are refused too.
	literal := modelcheck.Scenario[*outside]{
		Setup:  func() *outside { return &outside{} },
		Actors: map[string]func(*outside){"A": func(o *outside) { o.n++ }},
	}
	if _, err := literal.Generate("Rules"); err == nil || !strings.Contains(err.Error(), "an external test package") {
		t.Fatalf("want the scenario refused, got: %v", err)
	}
}
