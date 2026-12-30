package extract

import (
	"go/ast"
	"go/token"
	"go/types"
	"maps"
	"slices"

	"go.kenn.io/go2tla/internal/effects"
)

// The model makes up what a call outside the package returns, whatever the
// call was given. So a write such a call makes can change an outcome only
// where code of the package reads the memory written. memoryUse lists the
// memory the package's code reads, and the memory it writes, by kind.
type memoryUse struct {
	reads, writes map[effects.Cell]bool
	// fields holds every struct field the code names, to read or to set.
	fields map[effects.Cell]bool
	// contract is set where a TLA+ contract reads the model. The check does not
	// read the contract, so any location may be one it looks at.
	contract bool
}

// narrow leaves in m only the locations the code or a rule may read.
func (u *memoryUse) narrow(m *effects.Memory) {
	if !u.contract {
		m.Only(u.reads)
	}
}

// exact are the packages whose functions the model runs as Go does, where the
// result can depend on all an argument leads to. The model makes up what any
// other library gives back, and a log call gives nothing.
var exact = map[string]bool{
	"bytes": true, "cmp": true, "context": true, "errors": true, "fmt": true, "maps": true, "slices": true,
	"sort": true, "strconv": true, "strings": true, "time": true,
}

func (l *lowerer) memoryUse() *memoryUse {
	if l.plan != nil {
		return l.pkg.memory[1]()
	}
	if !l.contract {
		return l.pkg.memory[0]()
	}
	u := *l.pkg.memory[0]()
	u.contract = true
	return &u
}

// memoryUse walks the package once. follows is set for a check that follows
// library source.
func (pkg Package) memoryUse(follows bool) *memoryUse {
	u := &memoryUse{reads: map[effects.Cell]bool{}, writes: map[effects.Cell]bool{}, fields: map[effects.Cell]bool{}}
	info := pkg.Info
	// Behind is slow to ask for each argument of each call.
	led := map[types.Type]bool{}
	all := func(t types.Type) {
		if t != nil && !led[t] && effects.Refers(t) {
			led[t] = true
			for c := range effects.Behind(t, func(types.Type) bool { return false }, nil).Cells {
				u.reads[c] = true
			}
		}
	}
	// whole marks what a value holds, where the code may look at all of it.
	whole := func(t types.Type) {
		if t != nil {
			for c := range effects.Located(t) {
				u.reads[c] = true
			}
		}
	}
	// location marks a read or a write of a location of type t. Copying a
	// struct or an array reads none of it: what the code reads of the copy, it
	// names.
	location := func(t types.Type, stored bool) {
		if aggregate(t) {
			if stored {
				for c := range effects.Located(t) {
					u.writes[c] = true
				}
			}
			return
		}
		u.reads[effects.Location(t)] = true
		if stored {
			u.writes[effects.Location(t)] = true
		}
	}
	for _, f := range pkg.Files {
		stored := map[ast.Expr]bool{}
		var parents []ast.Node
		ast.Inspect(f, func(n ast.Node) bool {
			if n == nil {
				parents = parents[:len(parents)-1]
				return true
			}
			defer func() { parents = append(parents, n) }()
			if e, ok := n.(ast.Expr); ok {
				if tv, ok := info.Types[e]; ok && tv.IsValue() {
					if m, ok := tv.Type.Underlying().(*types.Map); ok {
						whole(m.Key())
					}
					if aggregate(tv.Type) && !copies(info, e, parents) {
						whole(tv.Type)
					}
				}
			}
			switch x := n.(type) {
			case *ast.AssignStmt:
				for _, lhs := range x.Lhs {
					stored[ast.Unparen(lhs)] = true
				}
			case *ast.IncDecStmt:
				stored[ast.Unparen(x.X)] = true
			case *ast.Ident:
				// A pointer to the variable may write it.
				if v, ok := info.Uses[x].(*types.Var); ok && !v.IsField() {
					location(v.Type(), stored[x])
				}
			case *ast.RangeStmt:
				switch r := info.TypeOf(x.X).Underlying().(type) {
				case *types.Slice:
					location(r.Elem(), false)
				case *types.Array:
					location(r.Elem(), false)
				case *types.Pointer:
					if a, ok := r.Elem().Underlying().(*types.Array); ok {
						location(a.Elem(), false)
					}
				case *types.Map, *types.Chan:
					u.reads[effects.Location(info.TypeOf(x.X))] = true
				}
			case *ast.UnaryExpr:
				switch x.Op {
				case token.ARROW:
					u.reads[effects.Location(info.TypeOf(x.X))] = true
				case token.AND:
					// A read of the variable itself is one of the location.
					location(info.TypeOf(x.X), false)
				}
			case *ast.SelectorExpr:
				sel := info.Selections[x]
				if sel == nil {
					break
				}
				if sel.Kind() == types.FieldVal {
					u.selected(sel.Recv(), sel.Index(), stored[x])
					break
				}
				// A promoted method reads the fields on the way to its receiver.
				u.selected(sel.Recv(), sel.Index()[:len(sel.Index())-1], false)
				fn, _ := sel.Obj().(*types.Func)
				if fn != nil && packagePath(fn.Pkg()) == "sync/atomic" {
					// It reads its own location. What the code reads through a
					// pointer in there, it names.
					if p, ok := fn.Signature().Recv().Type().(*types.Pointer); ok {
						whole(p.Elem())
					}
					break
				}
				if fn != nil && exact[packagePath(fn.Pkg())] || follows && mayFollow(info.TypeOf(x.X)) {
					// The model reads the receiver as the method does.
					all(types.NewPointer(info.TypeOf(x.X)))
				}
			case *ast.IndexExpr:
				tv, ok := info.Types[x.X]
				if !ok || !tv.IsValue() {
					return true
				}
				switch r := tv.Type.Underlying().(type) {
				case *types.Map:
					u.reads[effects.Location(tv.Type)] = true
					if stored[x] {
						u.writes[effects.Location(tv.Type)] = true
					}
				case *types.Slice:
					location(r.Elem(), stored[x])
				case *types.Array:
					location(r.Elem(), stored[x])
				case *types.Pointer:
					if a, ok := r.Elem().Underlying().(*types.Array); ok {
						location(a.Elem(), stored[x])
					}
				}
			case *ast.StarExpr:
				if tv, ok := info.Types[x]; ok && tv.IsValue() {
					location(tv.Type, stored[x])
				}
			case *ast.CallExpr:
				u.calls(info, x, whole, all)
			case *ast.CompositeLit:
				u.literal(info, x)
			}
			return true
		})
	}
	// A generic function of the package reads locations of the types its uses
	// give it, and entries of maps of them.
	for id, inst := range info.Instances {
		if obj := info.Uses[id]; obj != nil && obj.Pkg() == pkg.Pkg {
			for t := range inst.TypeArgs.Types() {
				whole(t)
				for key := range inst.TypeArgs.Types() {
					if types.Comparable(key) {
						u.reads[effects.Location(types.NewMap(key, t))] = true
					}
				}
			}
		}
	}
	for _, cells := range []map[effects.Cell]bool{u.reads, u.writes} {
		maps.DeleteFunc(cells, func(c effects.Cell, _ bool) bool { return c.Unnamed() })
	}
	return u
}

func aggregate(t types.Type) bool {
	switch t.Underlying().(type) {
	case *types.Struct, *types.Array:
		return true
	}
	return false
}

// copies reports a struct or an array that the code around it only copies into a
// place of the same type, or takes a part or the address of. What the code
// reads of the copy, it names. Any other use may look at all of it, as an
// interface that == compares does, or the key of a map.
func copies(info *types.Info, e ast.Expr, parents []ast.Node) bool {
	t := info.TypeOf(e)
	into := func(to types.Type) bool { return to != nil && !types.IsInterface(to) && types.Identical(to, t) }
	var parent ast.Node
	child, at := ast.Node(e), len(parents)-1
	for ; at >= 0; at-- {
		if _, ok := parents[at].(*ast.ParenExpr); !ok {
			parent = parents[at]
			break
		}
		child = parents[at]
	}
	switch p := parent.(type) {
	case *ast.SelectorExpr, *ast.SliceExpr, *ast.ExprStmt:
		return true
	case *ast.UnaryExpr:
		return p.Op == token.AND
	case *ast.IndexExpr:
		return p.X == child
	case *ast.RangeStmt:
		return true
	case *ast.AssignStmt:
		for _, lhs := range p.Lhs {
			if lhs == child {
				return true
			}
		}
		for i, rhs := range p.Rhs {
			if rhs == child && len(p.Lhs) == len(p.Rhs) {
				if id, ok := p.Lhs[i].(*ast.Ident); ok && id.Name == "_" {
					return true
				}
				return into(info.TypeOf(p.Lhs[i]))
			}
		}
	case *ast.ValueSpec:
		return p.Type == nil || into(info.TypeOf(p.Type))
	case *ast.SendStmt:
		c, ok := info.TypeOf(p.Chan).Underlying().(*types.Chan)
		return ok && p.Value == child && into(c.Elem())
	case *ast.ReturnStmt:
		sig := enclosing(info, parents[:at])
		for i, r := range p.Results {
			if r == child && sig != nil && len(p.Results) == sig.Results().Len() {
				return into(sig.Results().At(i).Type())
			}
		}
	case *ast.CompositeLit:
		return into(elementOf(info, p, child))
	case *ast.KeyValueExpr:
		if at > 0 && p.Value == child {
			if lit, ok := parents[at-1].(*ast.CompositeLit); ok {
				return into(elementOf(info, lit, p))
			}
		}
	case *ast.CallExpr:
		return p.Fun == child || copiesArgument(info, p, child, t, into)
	}
	return false
}

func copiesArgument(info *types.Info, call *ast.CallExpr, arg ast.Node, t types.Type, into func(types.Type) bool) bool {
	if info.Types[ast.Unparen(call.Fun)].IsType() {
		// A conversion gives a value of its own, which is looked at in turn.
		return aggregate(info.TypeOf(call))
	}
	switch builtinName(info, call.Fun) {
	case "len", "cap", "new":
		return true
	case "append":
		s, ok := info.TypeOf(call).Underlying().(*types.Slice)
		return ok && into(s.Elem())
	}
	sig, ok := info.TypeOf(call.Fun).Underlying().(*types.Signature)
	if !ok {
		return false
	}
	for i, a := range call.Args {
		if a == arg {
			return into(paramType(sig, i))
		}
	}
	return false
}

// enclosing gives the signature of the function a statement is in.
func enclosing(info *types.Info, parents []ast.Node) *types.Signature {
	for i := len(parents) - 1; i >= 0; i-- {
		var t types.Type
		switch f := parents[i].(type) {
		case *ast.FuncLit:
			t = info.TypeOf(f)
		case *ast.FuncDecl:
			t = info.TypeOf(f.Name)
		default:
			continue
		}
		sig, _ := t.(*types.Signature)
		return sig
	}
	return nil
}

// elementOf gives the type a literal holds its element elt as, or nil.
func elementOf(info *types.Info, lit *ast.CompositeLit, elt ast.Node) types.Type {
	t := info.TypeOf(lit).Underlying()
	if p, ok := t.(*types.Pointer); ok {
		t = p.Elem().Underlying() // &T left out in a list of pointers
	}
	switch u := t.(type) {
	case *types.Slice:
		return u.Elem()
	case *types.Array:
		return u.Elem()
	case *types.Map:
		return u.Elem()
	case *types.Struct:
		for i, e := range lit.Elts {
			if e == elt {
				if field, _ := literalField(typeView{base: info}, u, i, e); field != nil {
					return field.Type()
				}
			}
		}
	}
	return nil
}

// literal marks the fields a literal sets, and those on the way to one an
// embedded struct promotes, each by the struct that declares it.
func (u *memoryUse) literal(info *types.Info, x *ast.CompositeLit) {
	t := info.TypeOf(x)
	if p, ok := t.Underlying().(*types.Pointer); ok {
		t = p.Elem()
	}
	st, ok := t.Underlying().(*types.Struct)
	if !ok {
		return
	}
	for i, elt := range x.Elts {
		path, _ := literalPath(typeView{base: info}, st, i, elt)
		owner := t
		for _, field := range path {
			u.fields[effects.FieldOf(owner, field)] = true
			owner = field.Type()
		}
	}
}

// calls marks what a call reads of its arguments, where the model reads
// the call as Go runs it.
func (u *memoryUse) calls(info *types.Info, call *ast.CallExpr, whole, all func(types.Type)) {
	target, _ := callTarget(info, call.Fun)
	fn, _ := target.(*types.Func)
	elem := func(t types.Type) types.Type {
		if s, ok := t.Underlying().(*types.Slice); ok {
			return s.Elem()
		}
		return nil
	}
	copied := func(t types.Type) {
		if e := elem(t); e != nil && !aggregate(e) {
			u.reads[effects.Location(e)] = true
		}
	}
	switch name := builtinName(info, call.Fun); {
	case fn != nil:
		if !exact[packagePath(fn.Pkg())] {
			return
		}
		for _, arg := range call.Args {
			t := info.TypeOf(arg)
			whole(t)
			if fn.Pkg().Path() == "fmt" {
				all(t)
				continue
			}
			// The others look at an element, and not at what it points to. A
			// function of the package they give it to names what it reads.
			switch u := t.Underlying().(type) {
			case *types.Pointer:
				whole(u.Elem())
			case *types.Slice:
				whole(u.Elem())
			case *types.Map:
				whole(t)
				whole(u.Key())
				whole(u.Elem())
			}
		}
	case info.Types[ast.Unparen(call.Fun)].IsType():
		// string(b) reads the bytes.
		for _, arg := range call.Args {
			copied(info.TypeOf(arg))
		}
	case name == "append" || name == "copy" || name == "clear" || name == "delete":
		for i, arg := range call.Args {
			t := info.TypeOf(arg)
			copied(t)
			if i > 0 {
				continue
			}
			if e := elem(t); e != nil {
				for c := range effects.Located(e) {
					u.writes[c] = true
				}
			} else if name != "append" {
				u.reads[effects.Location(t)], u.writes[effects.Location(t)] = true, true
				if m, ok := t.Underlying().(*types.Map); ok {
					whole(m.Key())
				}
			}
		}
	case name == "len" || name == "cap":
		u.reads[effects.Location(info.TypeOf(call.Args[0]))] = true
	}
}

// selected marks each field on the way a selector takes.
func (u *memoryUse) selected(t types.Type, path []int, stored bool) {
	for n, i := range path {
		if p, ok := t.Underlying().(*types.Pointer); ok {
			t = p.Elem()
		}
		st, ok := t.Underlying().(*types.Struct)
		if !ok {
			return
		}
		field := st.Field(i)
		u.fields[effects.FieldOf(t, field)] = true
		cells := []effects.Cell{effects.FieldOf(t, field)}
		if !aggregate(field.Type()) {
			cells = append(cells, effects.Location(field.Type()))
		}
		for _, c := range cells {
			u.reads[c] = true
			if stored && n == len(path)-1 {
				u.writes[c] = true
			}
		}
		t = field.Type()
	}
}

// mayFollow reports a library type whose methods a check may follow: one of an
// opened library, or a struct of scalars (see selectBody).
func mayFollow(t types.Type) bool {
	if p, ok := t.Underlying().(*types.Pointer); ok {
		t = p.Elem()
	}
	named, ok := types.Unalias(t).(*types.Named)
	if !ok || named.Obj().Pkg() == nil {
		return false
	}
	if slices.ContainsFunc(openings, func(o opening) bool { return slices.Contains(o.packages, named.Obj().Pkg().Path()) }) {
		return true
	}
	st, ok := named.Underlying().(*types.Struct)
	if !ok {
		return false
	}
	for f := range st.Fields() {
		if leafScalar(f.Type()) == 0 {
			// The scalar may be a type parameter.
			if _, param := f.Type().(*types.TypeParam); !param {
				return false
			}
		}
	}
	return true
}
