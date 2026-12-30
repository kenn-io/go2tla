package syncshape

import (
	"go/ast"
	"go/token"
	"go/types"
	"slices"
	"strings"

	"go.kenn.io/go2tla/internal/process"
)

// Hazard is a sync value in a shape the checker cannot follow. Such a shape
// is likely a bug of its own: which mutex or Once a call reaches can change
// while the program runs.
type Hazard struct {
	Pos token.Pos
	// Kind is one of the kinds below, for a count by kind.
	Kind string
	// Reason says what the shape is, in the words a refusal of it uses.
	Reason string
	// Advice says what to do instead.
	Advice string
}

// The kinds of Hazard.
const (
	KindPointer   = "pointer to a sync value"
	KindContainer = "sync values in a map, a slice or an array"
	KindOnceFunc  = "function made by sync.OnceFunc held where it cannot be followed"
	KindWrite     = "sync value overwritten in place"
)

// Hazards lists the shapes of the package's code, other than its test
// files, that the checker cannot follow:
//
//   - a field, variable or parameter whose type is a pointer to a sync.Mutex,
//     sync.RWMutex or sync.Once;
//   - a map, a slice or an array of those values, or of pointers to them;
//   - a function made by sync.OnceFunc, OnceValue or OnceValues that is held
//     anywhere but a variable the checker can follow as a Once;
//   - a write that overwrites a sync value in place.
func Hazards(p Package) []Hazard {
	var found []Hazard
	add := func(at token.Pos, kind, reason, advice string) {
		h := Hazard{Pos: at, Kind: kind, Reason: reason, Advice: advice}
		if !slices.Contains(found, h) {
			found = append(found, h)
		}
	}
	declared := func(id *ast.Ident, text string) {
		obj := p.Info.Defs[id]
		if obj == nil || id.Name == "_" {
			return
		}
		if kind, reason := declaredShape(text, obj.Type()); reason != "" {
			add(id.Pos(), kind, reason, AdvicePlace)
		}
	}
	// Test files are left out of everything the rules read here, holders'
	// uses included, so a test's use of a value is not reported.
	isTest := func(f *ast.File) bool {
		return strings.HasSuffix(p.Fset.Position(f.Pos()).Filename, "_test.go")
	}
	if slices.ContainsFunc(p.Files, isTest) {
		p.Files = slices.DeleteFunc(slices.Clone(p.Files), isTest)
		p.memo = nil // the complete package includes other uses
	}
	if p.memo == nil {
		p.memo = &memo{}
	}
	write := func(lhs ast.Expr, fresh bool) {
		if id, ok := lhs.(*ast.Ident); fresh && ok {
			declared(id, id.Name)
			return
		}
		if what, _ := Held(p.Info.TypeOf(lhs), Supported, false); what != "" {
			add(lhs.Pos(), KindWrite, Replaced(spelling(ast.Unparen(lhs)), "is assigned", what, false), AdviceWrite)
		}
	}
	// Reuse the ancestor stack across files in the package.
	var stack []ast.Node
	visit := func(n ast.Node) bool {
		if n == nil {
			stack = stack[:len(stack)-1]
			return true
		}
		parents := stack
		stack = append(stack, n)
		fields := func(list *ast.FieldList, named, anonymous string) {
			if list == nil {
				return
			}
			for _, field := range list.List {
				for _, name := range field.Names {
					declared(name, named+name.Name)
				}
				if len(field.Names) == 0 {
					if kind, reason := declaredShape(anonymous+types.ExprString(field.Type), p.Info.TypeOf(field.Type)); reason != "" {
						add(field.Pos(), kind, reason, AdvicePlace)
					}
				}
			}
		}
		switch x := n.(type) {
		case *ast.StructType:
			// A named struct's fields are spelled with its name, and
			// an anonymous struct's as fields.
			owner := "field "
			if len(parents) > 0 {
				if spec, ok := parents[len(parents)-1].(*ast.TypeSpec); ok {
					owner = spec.Name.Name + "."
				}
			}
			fields(x.Fields, owner, owner)
		case *ast.FuncType:
			fields(x.Params, "parameter ", "a parameter of type ")
			fields(x.Results, "parameter ", "a parameter of type ")
		case *ast.ValueSpec, *ast.AssignStmt, *ast.RangeStmt:
			Writes(p.Info, x, write)
		case *ast.CallExpr:
			if Maker(p.Info, x) != "" {
				if at, reason := held(p, parents, x); reason != "" {
					if !at.IsValid() {
						at = x.Pos()
					}
					add(at, KindOnceFunc, reason, AdviceOnce)
				}
			}
		}
		return true
	}
	for _, f := range p.Files {
		ast.Inspect(f, visit)
	}
	return found
}

// Writes visits destinations that can replace a sync value, in source
// order. A short assignment can both declare and overwrite variables.
// Use the parser's bindings when the package could not be typed.
func Writes(info *types.Info, n ast.Node, visit func(target ast.Expr, declared bool)) {
	switch s := n.(type) {
	case *ast.AssignStmt:
		for _, lhs := range s.Lhs {
			fresh := false
			if id, ok := lhs.(*ast.Ident); ok && s.Tok == token.DEFINE {
				if info != nil {
					fresh = info.Defs[id] != nil
				} else {
					fresh = id.Obj != nil && id.Obj.Decl == s
				}
			}
			visit(lhs, fresh)
		}
	case *ast.RangeStmt:
		for _, e := range []ast.Expr{s.Key, s.Value} {
			if e != nil {
				visit(e, s.Tok == token.DEFINE)
			}
		}
	case *ast.ValueSpec:
		for _, id := range s.Names {
			visit(id, true)
		}
	}
}

// declaredShape says why a value of type t, spelled text, cannot be
// followed, with the kind of reason, or "".
func declaredShape(text string, t types.Type) (string, string) {
	if t == nil {
		return "", ""
	}
	if p, ok := t.Underlying().(*types.Pointer); ok {
		if what := Name(p.Elem()); Supported[what] {
			return KindPointer, Pointer(text, what)
		}
		return "", ""
	}
	if _, elem := container(t); elem != nil && Supported[Name(process.Deref(elem))] {
		return KindContainer, Container(text, t)
	}
	return "", ""
}

// held says why the result of a maker call, inside the nodes of stack, is
// held where the checker cannot follow it, and where, or "".
func held(p Package, stack []ast.Node, call *ast.CallExpr) (token.Pos, string) {
	var child ast.Expr = call
	for i := len(stack) - 1; i >= 0; i-- {
		switch parent := stack[i].(type) {
		case *ast.ParenExpr:
			child = parent
			continue
		case *ast.ValueSpec, *ast.AssignStmt:
			var target ast.Expr
			for b := range process.Bindings(parent) {
				if b.Result < 0 && b.Src == child {
					target = b.Dst
					break
				}
			}
			switch t := ast.Unparen(target).(type) {
			case *ast.Ident:
				v, ok := p.Info.ObjectOf(t).(*types.Var)
				if !ok {
					return token.NoPos, ""
				}
				_, why, at := holder(p, v, BodyScope(p.Fset, process.EnclosingBody(stack), false))
				return at, why
			case *ast.SelectorExpr:
				return token.NoPos, OnceField(spelling(t))
			}
			return token.NoPos, "the result of " + spelling(call.Fun) + " is used as a value, not held by a variable"
		case *ast.KeyValueExpr:
			if parent.Value == child {
				return token.NoPos, OnceField(spelling(parent.Key))
			}
		case *ast.ReturnStmt:
			return token.NoPos, "the result of " + spelling(call.Fun) + " is returned, so its caller holds it as a plain function"
		}
		return token.NoPos, "the result of " + spelling(call.Fun) + " is used as a value, not held by a variable"
	}
	return token.NoPos, ""
}
