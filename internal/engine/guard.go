package engine

import (
	"fmt"
	"go/ast"
	"go/token"
	"slices"
)

// ErrorGuard is go2tla.ErrorGuard, whose comments say what each field means.
type ErrorGuard struct {
	File, Function, Call string
	Conditions           map[string]string
	Refused              []string
}

// Predicate is go2tla.ErrorGuard.Predicate.
func (g ErrorGuard) Predicate() (string, error) {
	src, fn, err := sources{}.lookup(g.File, g.Function)
	if err != nil {
		return "", err
	}
	body := fn.Body
	var callbacks []*ast.FuncLit
	ast.Inspect(body, func(n ast.Node) bool {
		if call, ok := n.(*ast.CallExpr); ok && spelling(call.Fun) == g.Call {
			for _, a := range call.Args {
				if fn, ok := a.(*ast.FuncLit); ok {
					callbacks = append(callbacks, fn)
				}
			}
		}
		return true
	})
	if len(callbacks) != 1 {
		return "", fmt.Errorf("%s: expected one inline callback to %s, found %d", g.Function, g.Call, len(callbacks))
	}
	return g.decision(src.fset, callbacks[0].Body.List)
}

func (g ErrorGuard) decision(fset *token.FileSet, stmts []ast.Stmt) (string, error) {
	if len(stmts) == 0 {
		return "", fmt.Errorf("%s: missing callback return", g.Function)
	}
	switch s := stmts[0].(type) {
	case *ast.ReturnStmt:
		if len(stmts) == 1 && len(s.Results) == 1 {
			value := spelling(s.Results[0])
			if value == "nil" {
				return "FALSE", nil
			}
			if slices.Contains(g.Refused, value) {
				return "TRUE", nil
			}
		}
	case *ast.IfStmt:
		pred := predicate(s.Cond, g.Conditions)
		if pred != "" && s.Init == nil && s.Else == nil {
			then, err := g.decision(fset, s.Body.List)
			if err != nil {
				return "", err
			}
			rest, err := g.decision(fset, stmts[1:])
			if err != nil {
				return "", err
			}
			return fmt.Sprintf("IF (%s) THEN (%s) ELSE (%s)", pred, then, rest), nil
		}
	}
	return "", fmt.Errorf("%s: unsupported error guard statement: %s", fset.Position(stmts[0].Pos()), spelling(stmts[0]))
}
