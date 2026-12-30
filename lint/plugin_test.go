package lint_test

import (
	"testing"

	"github.com/golangci/plugin-module-register/register"
	"golang.org/x/tools/go/analysis/analysistest"

	_ "go.kenn.io/go2tla/lint"
)

// The test loads the analyzer the way golangci-lint does, by the plugin name
// a .custom-gcl.yml gives, and runs it on testdata/src/unsupported and
// testdata/src/hazards. Each "// want" comment there is a diagnostic the
// analyzer must report on that line. A diagnostic on any other line fails
// the test, so the shapes modelcheck can follow, in hazards, report nothing.
func TestPluginReportsUnsupportedConstructs(t *testing.T) {
	newPlugin, err := register.GetPlugin("modelcheck")
	if err != nil {
		t.Fatal(err)
	}
	plugin, err := newPlugin(nil)
	if err != nil {
		t.Fatal(err)
	}
	analyzers, err := plugin.BuildAnalyzers()
	if err != nil {
		t.Fatal(err)
	}
	if len(analyzers) != 1 {
		t.Fatalf("plugin built %d analyzers, want 1", len(analyzers))
	}
	analysistest.Run(t, analysistest.TestData(), analyzers[0], "unsupported", "hazards", "hazardtests")
}
