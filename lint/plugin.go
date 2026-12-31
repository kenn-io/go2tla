// Package lint registers the go2tla golangci-lint v2 module plugin.
//
// The plugin runs a single analyzer named go2tla that reports:
//
//   - Every Go construct a Model cannot represent (such as type switches,
//     goto, panic, recover, or empty select statements) in functions whose doc
//     comment has an exact //tla:process line.
//   - Every sync value outside test files in a shape go2tla cannot follow
//     (such as a *sync.Mutex field, a collection of mutexes, or a sync value
//     overwritten by assignment).
//
// The plugin does not run Everystate, does not check functions selected only
// by Model.Function without //tla:process, and does not verify bindings or
// contracts.
//
// # Enable the plugin
//
// Declare the plugin in .custom-gcl.yml:
//
//	version: v2.14.0
//	plugins:
//	  - module: go.kenn.io/go2tla
//	    import: go.kenn.io/go2tla/lint
//	    version: latest
//
// Enable it in .golangci.yml:
//
//	version: "2"
//	linters:
//	  enable: [go2tla]
//	  settings:
//	    custom:
//	      go2tla:
//	        type: module
//
// Build and run the custom binary:
//
//	golangci-lint custom
//	./custom-gcl run ./...
package lint

import (
	"go/ast"

	"github.com/golangci/plugin-module-register/register"
	"go.kenn.io/go2tla/internal/process"
	"go.kenn.io/go2tla/internal/syncshape"
	"golang.org/x/tools/go/analysis"
)

type plugin struct{}

func init() {
	register.Plugin("go2tla", func(any) (register.LinterPlugin, error) { return plugin{}, nil })
}

// The sync values a check cannot follow are found from the Go types.
func (plugin) GetLoadMode() string { return register.LoadModeTypesInfo }

func (plugin) BuildAnalyzers() ([]*analysis.Analyzer, error) {
	return []*analysis.Analyzer{{
		Name: "go2tla",
		Doc:  "report unsupported control flow in //tla:process functions, and sync values anywhere in a shape go2tla cannot follow",
		Run:  run,
	}}, nil
}

func run(pass *analysis.Pass) (any, error) {
	for _, file := range pass.Files {
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || !process.Marked(fn) {
				continue
			}
			for _, issue := range process.Validate(fn.Body) {
				pos := issue.Pos
				if !pos.IsValid() {
					pos = fn.Pos()
				}
				pass.Reportf(pos, "%s", issue.Message)
			}
		}
	}
	// The same rules the generator refuses a Sync entry by, in all of the
	// package's code. Hazards skips test files.
	if pass.TypesInfo != nil {
		for _, h := range syncshape.Hazards(syncshape.Package{Fset: pass.Fset, Files: pass.Files, Info: pass.TypesInfo, Types: pass.Pkg}) {
			pass.Reportf(h.Pos, "%s; %s", h.Reason, h.Advice)
		}
	}
	return nil, nil
}
