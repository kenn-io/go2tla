package extract

import (
	"go/ast"
	"go/token"
	"go/types"
	"runtime"
	"strings"

	"go.kenn.io/go2tla/internal/process"
)

// A variable that a goroutine's function literal captures lives in an
// object of its own, as Go's escape analysis puts it on the heap. Its slot
// holds that object, and the goroutine gets the object too, so both read
// and write the one variable, as a Go closure does. A struct lives in an
// object that is the struct, as one made by &T{...} is. A value of another
// type, a sync value included, lives in a cell (see cells.go).
//
// The object is made where the variable comes to be: where it is declared,
// where a function it is a parameter or a named result of is entered, at
// each turn of a range loop it is a variable of, and before each turn
// after the first of a for loop that declares it, which Go gives a
// variable of its own.
//
// A named result that lives in an object has two slots: the variable's,
// which holds the object, and the one the caller reads. A return stores
// into the object, as Go's stores into the variable, the deferred calls
// read and set it there, and the exit copies it to the caller's slot once
// they have run (see unwind).

// varSite is the name of a place that makes such objects, in an object's
// identity. It is no type's name, so GoObjects does not take it.
const varSite = "var"

// severalVariables stands for the name of a variable where one place makes
// objects for several.
const severalVariables = "*"

// waitGroupType reports sync.WaitGroup, and the types held as one.
func waitGroupType(t types.Type) bool {
	n, ok := types.Unalias(t).(*types.Named)
	if !ok || n.Obj().Pkg() == nil {
		return false
	}
	name := n.Obj().Pkg().Path() + "." + n.Obj().Name()
	return name == "sync.WaitGroup" || name == "golang.org/x/sync/errgroup.Group" || name == "sync.Once"
}

// captured finds the variables that live in objects of their own: those
// the function literal of a go statement or of WaitGroup.Go reads from the
// function around it, and a WaitGroup that is a variable, which the
// goroutines WaitGroup.Go starts and the functions it is passed to by
// pointer reach.
func captured(facts *escapeFacts, cell func(types.Type) bool) map[*types.Var]bool {
	found := map[*types.Var]bool{}
	for _, v := range facts.always {
		found[v] = true
	}
	// A variable the check gives no object of its own keeps its slot where
	// its address is taken: &x of one is refused, and an atomic operation
	// on &x works on the slot as before.
	for _, v := range facts.addressed {
		if _, notOwn := facts.unshared[v]; waitGroupType(v.Type()) || cell(v.Type()) && !notOwn {
			found[v] = true
		}
	}
	return found
}

// escapeFacts is what captured reads of the package, which does not depend
// on the scenario: the variables that escape whatever their type, the
// local variables whose address is taken, and the variables that cannot
// move to an object (loop variables without a post statement and deferred
// literal parameters).
type escapeFacts struct {
	always, addressed []*types.Var
	unshared          map[*types.Var]string
}

func escapes(pkg Package) *escapeFacts {
	facts := &escapeFacts{unshared: map[*types.Var]string{}}
	unshared := func(e ast.Expr, why string) {
		if id, ok := e.(*ast.Ident); ok {
			if v, ok := pkg.Info.Defs[id].(*types.Var); ok {
				facts.unshared[v] = why
			}
		}
	}
	local := func(v *types.Var) bool {
		return !v.IsField() && v.Pkg() == pkg.Pkg && v.Parent() != pkg.Pkg.Scope()
	}
	for _, f := range pkg.Files {
		// A literal called directly or deferred runs in its enclosing frame.
		// A go statement starts a new frame. All other literals escape as
		// values, including those passed to WaitGroup.Go.
		inPlace := map[*ast.FuncLit]bool{}
		ast.Inspect(f, func(n ast.Node) bool {
			var lit *ast.FuncLit
			switch x := n.(type) {
			case *ast.GoStmt:
				lit, _ = ast.Unparen(x.Call.Fun).(*ast.FuncLit)
			case *ast.CallExpr:
				if fn, ok := ast.Unparen(x.Fun).(*ast.FuncLit); ok {
					inPlace[fn] = true
				}
			case *ast.FuncLit:
				if !inPlace[x] {
					lit = x
				}
			case *ast.DeferStmt:
				if fn, ok := ast.Unparen(x.Call.Fun).(*ast.FuncLit); ok {
					for _, id := range process.NamedFields(fn.Type.Params) {
						unshared(id, "a parameter of a deferred function literal")
					}
				}
			case *ast.ForStmt:
				if init, ok := x.Init.(*ast.AssignStmt); ok && init.Tok == token.DEFINE && x.Post == nil {
					for _, lhs := range init.Lhs {
						unshared(lhs, "a variable of a for loop with no post statement")
					}
				}
			case *ast.Ident:
				if v, ok := pkg.Info.Defs[x].(*types.Var); ok && local(v) && waitGroupType(v.Type()) {
					facts.always = append(facts.always, v)
				}
			case *ast.UnaryExpr:
				// A WaitGroup, or a value a pointer cell can point to, whose
				// address is taken.
				if id, ok := ast.Unparen(x.X).(*ast.Ident); ok && x.Op == token.AND {
					if v, ok := pkg.Info.Uses[id].(*types.Var); ok && local(v) {
						facts.addressed = append(facts.addressed, v)
					}
				}
			case *ast.SliceExpr:
				// An array that is sliced: the slice shares it.
				if id, ok := ast.Unparen(x.X).(*ast.Ident); ok {
					if v, ok := pkg.Info.Uses[id].(*types.Var); ok && local(v) {
						if _, array := v.Type().Underlying().(*types.Array); array {
							facts.addressed = append(facts.addressed, v)
						}
					}
				}
			}
			if lit == nil {
				return true
			}
			ast.Inspect(lit.Body, func(n ast.Node) bool {
				if id, ok := n.(*ast.Ident); ok {
					if v, ok := pkg.Info.Uses[id].(*types.Var); ok && local(v) && (v.Pos() < lit.Pos() || v.Pos() >= lit.End()) {
						facts.always = append(facts.always, v)
					}
				}
				return true
			})
			return true
		})
	}
	return facts
}

// escapes reports a variable that lives in an object of its own.
func (l *lowerer) escapes(v *types.Var) bool { return v != nil && l.captured[v] }

// escaped is the place of a variable that lives in an object of its own,
// whose slot is key.
func (l *lowerer) escaped(key string, t types.Type) place {
	object := read(key)
	if k, _ := l.kindOf(t); k == record {
		return l.recordPlace(object, t)
	}
	return l.cellPlace(object, t)
}

// heap moves the value the slot key holds into an object of its own, and
// puts the object in the slot. With again, the slot already holds an
// object, and the new object starts as a copy of it: the next turn's
// variable of a for loop.
func (l *lowerer) heap(pos token.Pos, key string, t types.Type, again bool) {
	value := read(key)
	k, _ := l.kindOf(t)
	if again {
		value = "s.h[" + read(key) + "]"
		if k == record {
			value = l.recordPlace(read(key), t).read()
		}
	} else if k != record {
		value = l.cellObject(t, value)
	}
	// A struct's object is one of its type, as &T{} makes, so a rule over
	// every object of the type sees it.
	if named, ok := types.Unalias(t).(*types.Named); ok && l.recordPointer(types.NewPointer(t)) {
		l.recordAt(pos, key, value, l.objectName(named), t)
		return
	}
	if k == record {
		l.recordAt(pos, key, value, varSite, t)
		return
	}
	l.ownObject(pos, key, value, t)
	_, name, _ := strings.Cut(key, ".")
	name, _, _ = strings.Cut(name, "#")
	// Variables declared together, as a, b := 1, 2, are made at one place.
	if s := l.site(pos, varSite); s.variable == "" {
		s.variable = name
	} else if s.variable != name {
		s.variable = severalVariables
	}
}

// ownObject makes an object of its own that starts as value, and puts it in
// the slot key, in one instruction that leaves the statement's slots as
// they are. It holds a t.
func (l *lowerer) ownObject(pos token.Pos, key, value string, t types.Type) {
	l.objectAt(pos, key, value, varSite, t)
}

// boxed moves captured variables into their own objects once the
// statement or call has given them their initial values.
func (l *lowerer) boxed(pos token.Pos, vars []*types.Var) {
	for _, v := range vars {
		if key := l.f.vars[v]; key != "" {
			l.heap(pos, key, v.Type(), false)
		}
	}
}

// recordPointer reports a pointer to a struct the model follows, whose
// object is the struct's value, of a type an object can be named by as
// &T{} names it: named, not generic unless an instance of a generic type
// of the package, declared outside any function, and with a size, since Go
// lets two pointers to values with none be equal.
func (l *lowerer) recordPointer(t types.Type) bool {
	p, ok := types.Unalias(t).(*types.Pointer)
	if !ok || l.handle(t) {
		return false
	}
	// In a generic function's own body, as the escape analysis reads it,
	// an instance names the function's type parameters, as box[T] does.
	// Each call reads the body with its own type arguments, and the size
	// is checked there.
	if named, ok := types.Unalias(p.Elem()).(*types.Named); ok && named.TypeArgs().Len() > 0 && l.ownPackage(named.Obj().Pkg()) && !l.ownInstance(named) {
		_, isStruct := named.Underlying().(*types.Struct)
		return isStruct && named.Obj().Parent() == named.Obj().Pkg().Scope()
	}
	if k, _ := l.kindOf(t); k != pointer {
		return false
	}
	if k, _ := l.kindOf(p.Elem()); k != record {
		return false
	}
	named, ok := types.Unalias(p.Elem()).(*types.Named)
	if !ok {
		// A struct with no name, as var body struct{ ... }, has an object
		// of its own that no type names, so GoObjects does not list it.
		// One that holds a type parameter, in a generic function's own
		// body, has no size until a call gives it one.
		_, isStruct := types.Unalias(p.Elem()).(*types.Struct)
		return isStruct && !holdsParameter(p.Elem(), true, map[types.Type]bool{}) && types.SizesFor("gc", runtime.GOARCH).Sizeof(p.Elem()) > 0
	}
	if named.TypeArgs().Len() > 0 && !l.ownInstance(named) || (l.ownPackage(named.Obj().Pkg()) && named.Obj().Parent() != named.Obj().Pkg().Scope()) {
		return false
	}
	return types.SizesFor("gc", runtime.GOARCH).Sizeof(p.Elem()) > 0
}
