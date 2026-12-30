// Package syncshape decides which Go sync values the checker can follow, and
// says why it cannot follow the rest. The generator refuses what it cannot
// follow, modelcheck scan lists it, and the lint plugin reports it, all with
// the text this package writes, so the three never disagree.
//
// A value the checker can follow sits at a fixed place that no write can
// change unseen: a package variable, or a pointer receiver or pointer
// parameter that points to a struct, followed only by fields held by value,
// embedded ones included, ending in the sync value. A function made by
// sync.OnceFunc, OnceValue or OnceValues can be followed when a package
// variable, or a local declared outside any loop, holds it and every use of
// it is a direct call outside any function literal.
package syncshape

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"slices"
	"sync"

	"go.kenn.io/go2tla/internal/process"
)

// Family maps the import path of each package of the sync family to the
// name a type of it is written with, as in "sync.Mutex".
var Family = map[string]string{
	"sync":                           "sync",
	"sync/atomic":                    "atomic",
	"golang.org/x/sync/singleflight": "singleflight",
	"golang.org/x/sync/errgroup":     "errgroup",
	"golang.org/x/sync/semaphore":    "semaphore",
}

// Supported are the sync types the checker gives a meaning.
var Supported = map[string]bool{"sync.Mutex": true, "sync.RWMutex": true, "sync.Once": true}

// Makers are the functions of package sync whose result runs its argument
// once.
var Makers = []string{"OnceFunc", "OnceValue", "OnceValues"}

// Name is the name of a type of the sync family, such as "sync.Mutex", or "".
func Name(t types.Type) string {
	named, ok := types.Unalias(t).(*types.Named)
	if !ok || named.Obj().Pkg() == nil {
		return ""
	}
	if short, known := Family[named.Obj().Pkg().Path()]; known {
		return short + "." + named.Obj().Name()
	}
	return ""
}

// What to do instead, for each kind of reason.
const (
	AdvicePlace = "hold the value by value in a field of the type that owns what it guards, or bind its calls to actions in Calls"
	AdviceOnce  = "hold the function in a package variable, or in a local outside any loop, and only call it; or bind its calls to actions in Calls"
	AdviceWrite = "do not overwrite a sync value; give the new state a new owner, or bind its calls to actions in Calls"
)

// Pointer is the reason a pointer to a sync value cannot be followed.
func Pointer(text, typ string) string {
	return fmt.Sprintf("%s is a pointer to a %s, so the %s it reaches can change", text, typ, typ)
}

// PointerOnTheWay is the reason a pointer between the root and the value
// cannot be followed.
func PointerOnTheWay(text string) string {
	return text + " is a pointer, so what it points to can change"
}

// Container is the reason sync values kept in a map, a slice or an array
// cannot be followed.
func Container(text string, t types.Type) string {
	kind, elem := container(t)
	if elem == nil {
		return text + " is an element of a map, a slice or an array, so which value a call reaches depends on the index"
	}
	return fmt.Sprintf("%s is %s of %s, so which value a call reaches depends on the index", text, kind, types.TypeString(elem, qualifier))
}

func container(t types.Type) (string, types.Type) {
	switch x := t.Underlying().(type) {
	case *types.Map:
		return "a map", x.Elem()
	case *types.Slice:
		return "a slice", x.Elem()
	case *types.Array:
		return "an array", x.Elem()
	}
	return "", nil
}

// Replaced is the reason a write that can give a sync value a new one cannot
// be followed. how says what the write does, as "is assigned".
func Replaced(text, how, what string, through bool) string {
	holds := "holds"
	if through {
		holds = "points to a value that holds"
	}
	return fmt.Sprintf("%s %s, and it %s a %s, so that %s can be a new one after it", text, how, holds, what, what)
}

func qualifier(p *types.Package) string { return p.Name() }

// FixedFrom says why the receiver of a method call is not at a fixed
// place, or "" if it is. The caller supplies the root of a followed call.
func FixedFrom(info *types.Info, call *ast.SelectorExpr, root func(obj types.Object, text string) string) string {
	selection := info.Selections[call]
	if selection == nil {
		return "the Go types do not resolve " + spelling(call)
	}
	if why := Embedded(selection.Recv(), selection.Index()[:len(selection.Index())-1]); why != "" {
		return why
	}
	return Place(info, call.X, root)
}

// Place says why the value e reaches is not at a fixed place, or "", judging
// its root by root: e must be its root and then fields held by value.
func Place(info *types.Info, e ast.Expr, root func(obj types.Object, text string) string) string {
	for e = ast.Unparen(e); ; {
		switch x := e.(type) {
		case *ast.Ident:
			return root(info.Uses[x], x.Name)
		case *ast.SelectorExpr:
			s := info.Selections[x]
			if s == nil {
				// A variable of another package, such as pkg.Var.
				return root(info.Uses[x.Sel], spelling(x))
			}
			if s.Kind() != types.FieldVal {
				return spelling(x) + " is not a field"
			}
			if why := Embedded(s.Recv(), s.Index()[:len(s.Index())-1]); why != "" {
				return why
			}
			if p, pointer := s.Obj().Type().Underlying().(*types.Pointer); pointer {
				if what := Name(p.Elem()); what != "" {
					return Pointer(spelling(x), what)
				}
				return PointerOnTheWay(spelling(x))
			}
			e = ast.Unparen(x.X)
		case *ast.IndexExpr:
			return Container(spelling(x.X), info.TypeOf(x.X))
		case *ast.IndexListExpr:
			return Container(spelling(x.X), info.TypeOf(x.X))
		case *ast.CallExpr:
			return spelling(x) + " is the result of a call"
		case *ast.StarExpr:
			return spelling(x) + " is reached through a pointer"
		default:
			return spelling(x) + " is not a variable or a field"
		}
	}
}

// Root says why obj, spelled text, cannot start a fixed place in an actor's
// own function, or "". There a pointer receiver or pointer parameter is the
// test author's statement that the actors share what it points to.
func Root(obj types.Object, text string) string {
	v, ok := obj.(*types.Var)
	if !ok {
		return text + " is not a variable"
	}
	p, pointer := v.Type().Underlying().(*types.Pointer)
	if pointer {
		if what := Name(p.Elem()); what != "" {
			return Pointer(text, what)
		}
	}
	switch {
	case v.Pkg() != nil && v.Parent() == v.Pkg().Scope():
		return ""
	case v.Kind() == types.RecvVar || v.Kind() == types.ParamVar:
		if pointer {
			return ""
		}
		return text + " is passed by value, so each call works on a copy of its own"
	}
	return text + " is a local variable, which a call can make anew"
}

// Embedded says why the embedded fields at index from t, through which a
// field or method is promoted, are not all held by value, or "".
func Embedded(t types.Type, index []int) string {
	for _, i := range index {
		f := process.StructField(process.Deref(t), i)
		if f == nil {
			return "the Go types do not say what " + types.TypeString(t, qualifier) + " embeds"
		}
		if _, pointer := f.Type().Underlying().(*types.Pointer); pointer {
			return PointerOnTheWay("the embedded field " + f.Name())
		}
		t = f.Type()
	}
	return ""
}

// Held names the sync type of wanted that a value of type t holds by value,
// or "". With through it also looks through one pointer, and reports whether
// it did.
func Held(t types.Type, wanted map[string]bool, through bool) (string, bool) {
	if t == nil {
		return "", false
	}
	if through {
		if p, ok := t.Underlying().(*types.Pointer); ok {
			what := byValue(p.Elem(), wanted)
			return what, what != ""
		}
	}
	return byValue(t, wanted), false
}

func byValue(t types.Type, wanted map[string]bool) string {
	// A sync type is one value: a sync.Once holds a mutex of its own, which
	// is not a mutex the code declares.
	if what := Name(t); what != "" {
		if wanted[what] {
			return what
		}
		return ""
	}
	switch u := t.Underlying().(type) {
	case *types.Struct:
		for i := range u.NumFields() {
			if what := byValue(u.Field(i).Type(), wanted); what != "" {
				return what
			}
		}
	case *types.Array:
		return byValue(u.Elem(), wanted)
	}
	return ""
}

// Generic reports whether t has a type parameter anywhere in it.
func Generic(t types.Type) bool {
	switch x := types.Unalias(t).(type) {
	case *types.TypeParam:
		return true
	case *types.Pointer:
		return Generic(x.Elem())
	case *types.Slice:
		return Generic(x.Elem())
	case *types.Array:
		return Generic(x.Elem())
	case *types.Map:
		return Generic(x.Key()) || Generic(x.Elem())
	case *types.Chan:
		return Generic(x.Elem())
	case *types.Struct:
		for i := range x.NumFields() {
			if Generic(x.Field(i).Type()) {
				return true
			}
		}
	case *types.Named:
		for arg := range x.TypeArgs().Types() {
			if Generic(arg) {
				return true
			}
		}
	}
	return false
}

// Package is what the rules read of a type-checked package.
type Package struct {
	Fset  *token.FileSet
	Files []*ast.File
	Info  *types.Info
	Types *types.Package
	// memo holds what the rules read once for the package. NewPackage
	// gives a package one, so it lives as long as the package does.
	memo *memo
}

type memo struct {
	once sync.Once
	made map[types.Object]*holderUse
}

// NewPackage returns the package, with what the rules read once for it kept
// as long as it is.
func NewPackage(fset *token.FileSet, files []*ast.File, info *types.Info, pkg *types.Package) Package {
	return Package{Fset: fset, Files: files, Info: info, Types: pkg, memo: &memo{}}
}

// Scope tracks a function body and its loops by byte offset in its file.
type Scope struct {
	From, To int
	loops    [][2]int
	entered  bool
}

// BodyScope records the loops in body. Include the entire for statement:
// a value made in its initializer can be replaced in the post or body.
func BodyScope(fset *token.FileSet, body *ast.BlockStmt, entered bool) Scope {
	if body == nil {
		return Scope{}
	}
	s := Scope{entered: entered, From: fset.Position(body.Lbrace).Offset, To: fset.Position(body.Rbrace).Offset}
	ast.Inspect(body, func(n ast.Node) bool {
		switch n.(type) {
		case *ast.ForStmt, *ast.RangeStmt:
			s.loops = append(s.loops, [2]int{fset.Position(n.Pos()).Offset, fset.Position(n.End()).Offset})
		}
		return true
	})
	return s
}

// Recreated explains why a local declared at offset is made more than once.
func (s Scope) Recreated(offset int) string {
	for _, loop := range s.loops {
		if loop[0] <= offset && offset < loop[1] {
			return "is declared inside a loop, so Go makes a new one on each pass"
		}
	}
	if s.entered {
		return "is declared in a function the caller runs through a call, so Go makes a new one on each call"
	}
	return ""
}

// Holder is a variable that holds a function made by sync.OnceFunc,
// OnceValue or OnceValues, which the checker can follow as a Once.
type Holder struct {
	Var *types.Var
	// Maker made it, as "sync.OnceValue".
	Maker string
	// Local reports a variable of a function: each call of the function
	// makes a new one, so each caller has its own.
	Local bool
	// Declared is where it is declared.
	Declared token.Position
}

// OnceHolder reads the variable a call calls. It returns the holder, or why
// the checker cannot follow it and, when one use is the reason, where that
// use is. Its identity is its Go object, so no spelling is involved. A
// variable that no maker made returns neither.
func OnceHolder(p Package, fun ast.Expr, scope Scope) (*Holder, string, token.Pos) {
	var id *ast.Ident
	switch x := ast.Unparen(fun).(type) {
	case *ast.Ident:
		id = x
	case *ast.SelectorExpr:
		if sel := p.Info.Selections[x]; sel != nil {
			if sel.Kind() == types.FieldVal && made(p)[sel.Obj()] != nil {
				return nil, OnceField(spelling(x)), token.NoPos
			}
			return nil, "", token.NoPos
		}
		id = x.Sel
	default:
		return nil, "", token.NoPos
	}
	v, ok := p.Info.Uses[id].(*types.Var)
	if !ok {
		return nil, "", token.NoPos
	}
	return holder(p, v, scope)
}

// The declaration and first unsafe use belong to the package. Whether
// a local is created repeatedly depends on the calling scope.
type holderUse struct {
	decl, at   token.Pos
	maker, why string
}

// made indexes the variables and fields that can hold a maker's result.
func made(p Package) map[types.Object]*holderUse {
	if p.memo == nil {
		return findMade(p)
	}
	p.memo.once.Do(func() { p.memo.made = findMade(p) })
	return p.memo.made
}

func findMade(p Package) map[types.Object]*holderUse {
	found := map[types.Object]*holderUse{}
	names := map[string]bool{}
	add := func(obj types.Object) {
		if obj != nil && found[obj] == nil {
			found[obj] = &holderUse{}
			names[obj.Name()] = true
		}
	}
	for _, file := range p.Files {
		ast.Inspect(file, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.ValueSpec, *ast.AssignStmt:
				for b := range process.Bindings(x) {
					if b.Result >= 0 || Maker(p.Info, b.Src) == "" {
						continue
					}
					switch dst := ast.Unparen(b.Dst).(type) {
					case *ast.Ident:
						add(p.Info.ObjectOf(dst))
					case *ast.SelectorExpr:
						add(p.Info.Uses[dst.Sel])
					}
				}
			case *ast.KeyValueExpr:
				if id, ok := x.Key.(*ast.Ident); ok && Maker(p.Info, x.Value) != "" {
					add(p.Info.Uses[id])
				}
			}
			return true
		})
	}
	if len(found) == 0 {
		return nil
	}
	// A use can precede the declaration in another file. Walk the
	// package in source order once for all holders, including shadowed
	// names. Skip type lookups for unrelated identifiers.
	for _, file := range p.Files {
		ast.PreorderStack(file, nil, func(n ast.Node, stack []ast.Node) bool {
			id, ok := n.(*ast.Ident)
			if !ok {
				return true
			}
			if !names[id.Name] {
				return false
			}
			if obj := p.Info.Uses[id]; obj != nil {
				if h := found[obj]; h != nil && h.why == "" {
					if h.why = use(stack, id); h.why != "" {
						h.at = id.Pos()
					}
				}
				return false
			}
			obj := p.Info.Defs[id]
			h := found[obj]
			if h == nil || id.Pos() != obj.Pos() {
				return false
			}
			for b := range process.Bindings(stack[len(stack)-1]) {
				if b.Dst == id {
					h.decl = id.Pos()
					if b.Result < 0 {
						h.maker = Maker(p.Info, b.Src)
					}
					break
				}
			}
			return false
		})
	}
	return found
}

// OnceField is the reason a struct field that holds a function made by
// sync.OnceFunc cannot be followed.
func OnceField(text string) string {
	return text + " is a struct field that holds a function made by sync.OnceFunc, OnceValue or OnceValues, and a field can be replaced through any value that holds it"
}

// holder applies the rule to v, a variable some maker's result reaches.
func holder(p Package, v *types.Var, scope Scope) (*Holder, string, token.Pos) {
	u := made(p)[v]
	if u == nil {
		return nil, "", token.NoPos
	}
	decl := u.decl
	h := &Holder{Var: v, Maker: u.maker}
	if decl.IsValid() {
		h.Declared = p.Fset.PositionFor(decl, false)
	}
	switch {
	case v.Pkg() != nil && v.Parent() == v.Pkg().Scope():
		if v.Pkg() != p.Types {
			return nil, v.Name() + " is a variable of another package, whose uses this check cannot read", token.NoPos
		}
	case v.Kind() == types.LocalVar:
		h.Local = true
		at := h.Declared.Offset
		if !decl.IsValid() || at < scope.From || at > scope.To {
			return nil, v.Name() + " is declared outside the function that calls it", decl
		}
		if why := scope.Recreated(at); why != "" {
			return nil, v.Name() + " " + why, decl
		}
	default:
		return nil, v.Name() + " is a parameter, which holds whatever its caller passed", token.NoPos
	}
	if u.why != "" {
		return nil, u.why, u.at
	}
	if u.maker == "" {
		return nil, v.Name() + " is not declared with the function it holds", decl
	}
	return h, "", token.NoPos
}

// Maker names the maker value is a direct call to, as "sync.OnceFunc", or "".
func Maker(info *types.Info, value ast.Expr) string {
	call, ok := ast.Unparen(value).(*ast.CallExpr)
	if !ok {
		return ""
	}
	fun := ast.Unparen(call.Fun)
	switch x := fun.(type) {
	case *ast.IndexExpr:
		fun = x.X
	case *ast.IndexListExpr:
		fun = x.X
	}
	sel, ok := fun.(*ast.SelectorExpr)
	if !ok {
		return ""
	}
	fn, ok := info.Uses[sel.Sel].(*types.Func)
	if ok && fn.Pkg() != nil && fn.Pkg().Path() == "sync" && slices.Contains(Makers, fn.Name()) {
		return "sync." + fn.Name()
	}
	return ""
}

// use says why one use of a holder, inside the nodes of stack, is not a
// direct call outside any function literal, or "".
func use(stack []ast.Node, id *ast.Ident) string {
	for _, n := range stack {
		if _, ok := n.(*ast.FuncLit); ok {
			return id.Name + " is used in a function literal, which can run it at any time"
		}
	}
	var child ast.Node = id
	for i := len(stack) - 1; i >= 0; i-- {
		if _, ok := stack[i].(*ast.ParenExpr); ok {
			child = stack[i]
			continue
		}
		switch parent := stack[i].(type) {
		case *ast.CallExpr:
			if parent.Fun == child {
				return ""
			}
			return id.Name + " is passed to a call, which can keep it or run it"
		case *ast.AssignStmt:
			if slices.ContainsFunc(parent.Lhs, func(e ast.Expr) bool { return e == child }) {
				return id.Name + " is assigned, which replaces the function"
			}
		case *ast.UnaryExpr:
			if parent.Op == token.AND {
				return id.Name + " has its address taken, so it can be replaced through it"
			}
		case *ast.ReturnStmt:
			return id.Name + " is returned, so its caller can run it"
		}
		return id.Name + " is used as a value, not called"
	}
	return id.Name + " is used as a value, not called"
}

// spelling is the Go text of e.
func spelling(e ast.Expr) string { return types.ExprString(e) }
