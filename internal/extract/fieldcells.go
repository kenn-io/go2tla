package extract

import (
	"cmp"
	"go/ast"
	"go/token"
	"go/types"
	"slices"
	"strings"

	"go.kenn.io/go2tla/internal/process"
)

// A field whose address the code keeps, as in a field, a literal or a
// result, lives in a cell of its own in every object of its struct, named
// after the object: the field f of the object o lives in o \o "/f", and a
// field b of a struct a held by value in o lives in o \o "/a.b". So &o.f
// is that cell's identity, and every place stays one path the model can
// read and store. A struct field's cell is an object that holds its
// record, as &T{} makes one, whose own such fields live in cells named
// after it. A value outside an object, as a local, an argument, an element
// of a slice or what an interface holds, keeps the field in its record, so
// a copy out of an object gathers the cells and a store into one scatters
// to them, as Go copies the fields. The object's own record leaves such a
// field out, so a contract that reads it there fails in the checker.
//
// A field whose array is sliced for a call that may write into the slice
// or keep it, as binding.Thumbprint[:] given to a query of a transaction
// the test fakes, lives in a cell too: the slice is (&x.f)[:], and shares
// the cell's array (see sharedSlice).

// forceFieldCells, where a test sets it, decides which fields live in
// cells, so the layout can be tested before code that keeps an address is
// read.
var forceFieldCells func(*types.Var) bool

// A layout includes just the paths that reach a separate cell, in
// declaration order. Inline structs keep the parent object's identity.
// A cell starts a new object, either a record or a single slot (v or e).
type cellLayout []fieldCell

type fieldCell struct {
	name   string
	typ    types.Type // nil for an inline struct
	slot   string
	nested cellLayout
}

// holdsRecord reports a type the model keeps field by field, as a record.
func (l *lowerer) holdsRecord(t types.Type) bool {
	k, _ := l.kindOf(t)
	return k == record
}

// inCell reports a field that lives in a cell.
func (l *lowerer) inCell(f *types.Var) bool {
	if l.p == nil || len(l.p.fieldCells) == 0 {
		return false
	}
	return l.p.fieldCells[l.fieldKey(f)]
}

// fieldKey names a field by where it is declared, which a rule's reading
// of the package, a type check of its own, shares with the lowering's.
func (l *lowerer) fieldKey(f *types.Var) string {
	// Imported declarations have positions in the importer's file set.
	return l.fsetOf(f.Pkg()).Position(f.Pos()).String() + " " + f.Name()
}

// One immutable layout per struct, shared by reads, writes and allocations.
func (l *lowerer) cellsOf(t types.Type) cellLayout {
	if l.p == nil || len(l.p.fieldCells) == 0 {
		return nil
	}
	st, ok := t.Underlying().(*types.Struct)
	if !ok {
		return nil
	}
	if cells, ok := l.layouts[st]; ok {
		return cells
	}
	if l.layouts == nil {
		l.layouts = make(map[*types.Struct]cellLayout)
	}
	l.layouts[st] = nil // break cycles in incomplete type information
	var cells cellLayout
	for f := range st.Fields() {
		if f.Name() == "_" {
			continue
		}
		c := fieldCell{name: f.Name()}
		record := structValue(f.Type()) && l.holdsRecord(f.Type())
		if record {
			c.nested = l.cellsOf(f.Type())
		}
		if l.inCell(f) {
			c.typ = f.Type()
			if !record {
				c.slot = l.cellField(c.typ)
			}
		} else if len(c.nested) == 0 {
			continue
		}
		cells = append(cells, c)
	}
	l.layouts[st] = cells
	return cells
}

func (l *lowerer) recordPlace(object string, t types.Type) place {
	return place{object: object, typ: t, cells: l.cellsOf(t)}
}

// selectField follows a field into its cell or along the record. Keep
// the original object for Go's nil check even across several cells.
func (p *place) selectField(f *types.Var) {
	p.typ = f.Type()
	cells := p.cells
	p.cells = nil
	for _, c := range cells {
		if c.name != f.Name() {
			continue
		}
		p.cells = c.nested
		if c.typ != nil {
			p.base = cmp.Or(p.base, p.object)
			p.object, p.field = cellID(p.object, p.prefix+c.name), c.slot
			p.prefix = ""
			return
		}
		p.prefix += c.name + "."
		break
	}
	p.field += "[" + quote(f.Name()) + "]"
}

func cellID(object, name string) string {
	return "(" + object + `) \o ` + quote("/"+name)
}

// edit restores fields from their cells on a read, and drops them from
// the stored record when read is nil.
func (cells cellLayout) edit(record, prefix string, read func(string, fieldCell) string) string {
	var nested, fields []string
	for _, c := range cells {
		key := quote(c.name)
		name := prefix + c.name
		if c.typ == nil {
			sub := c.nested.edit("("+record+")["+key+"]", name+".", read)
			nested = append(nested, "!["+key+"] = "+sub)
			continue
		}
		if read != nil {
			key = "(" + key + " :> " + read(name, c) + ")"
		}
		fields = append(fields, key)
	}
	if len(nested) > 0 {
		record = "[" + record + " EXCEPT " + strings.Join(nested, ", ") + "]"
	}
	if len(fields) == 0 {
		return record
	}
	if read == nil {
		return "GoDrop(" + record + ", {" + strings.Join(fields, ", ") + "})"
	}
	return "(" + record + " @@ " + strings.Join(fields, " @@ ") + ")"
}

// each visits the cells owned by one object. A.B identifies the cell,
// while ["A"]["B"] selects its value in a copy of the record.
func (cells cellLayout) each(prefix, path string, visit func(string, string, fieldCell)) {
	for _, c := range cells {
		name := prefix + c.name
		part := path + "[" + quote(c.name) + "]"
		if c.typ == nil {
			c.nested.each(name+".", part, visit)
		} else {
			visit(name, part, c)
		}
	}
}

func (cells cellLayout) gather(record, heap, object, prefix string) string {
	return cells.edit(record, prefix, func(name string, c fieldCell) string {
		id := cellID(object, name)
		value := heap + "[" + id + "]" + c.slot
		if len(c.nested) == 0 {
			return value
		}
		return c.nested.gather(value, heap, id, "")
	})
}

// split writes the record first, then its cells in declaration order.
// Assignments update a slot in place. Allocations create the whole cell.
func (cells cellLayout) split(object, prefix, value string, put func(string, fieldCell, string)) {
	put(object, fieldCell{}, cells.edit(value, "", nil))
	cells.each(prefix, "", func(name, path string, c fieldCell) {
		id := cellID(object, name)
		part := "(" + value + ")" + path
		if c.slot != "" {
			put(id, c, part)
		} else {
			c.nested.split(id, "", part, put)
		}
	})
}

func (l *lowerer) storeRecord(object, value string, cells cellLayout, put func(string, string)) {
	cells.split(object, "", value, func(id string, scalar fieldCell, v string) {
		if scalar.slot != "" {
			v = l.cellObject(scalar.typ, v)
		}
		put(id, v)
	})
}

// globalCells adds the package variable and its cells to the initial heap.
func (l *lowerer) globalCells(id string, t types.Type, value string) {
	cells := l.cellsOf(t)
	l.storeRecord(id, value, cells, l.p.global)
	l.listCells(nil, id, l.recordCells(cells))
}

// cellObject is a struct field's cell of a named type: an object of that
// type that GoObjects lists, as one &T{} makes. Its identity is that of an
// object made at site, or of the package variable id, with suffix after
// it.
type cellObject struct {
	site            *site
	id, suffix, typ string
}

// recordCells pairs the suffix of each cell holding a named struct
// with its type name, including those nested in another cell.
func (l *lowerer) recordCells(cells cellLayout) [][2]string {
	var out [][2]string
	cells.each("", "", func(name, _ string, c fieldCell) {
		if c.slot != "" {
			return
		}
		suffix := "/" + name
		if named, ok := types.Unalias(c.typ).(*types.Named); ok {
			out = append(out, [2]string{suffix, l.objectName(named)})
		}
		for _, inner := range l.recordCells(c.nested) {
			out = append(out, [2]string{suffix + inner[0], inner[1]})
		}
	})
	return out
}

// listCells registers the named cells of a package variable or allocation
// site with GoObjects.
func (l *lowerer) listCells(at *site, id string, records [][2]string) {
	for _, c := range records {
		o := cellObject{site: at, id: id, suffix: c[0], typ: c[1]}
		if !slices.Contains(l.p.cellObjects, o) {
			l.p.cellObjects = append(l.p.cellObjects, o)
		}
	}
}

// recordAt makes an object of the struct t that starts as value, with the
// cells of its fields that live in them, and puts its identity in the
// slot key.
func (l *lowerer) recordAt(pos token.Pos, key, value, kind string, t types.Type) {
	cells := l.cellsOf(t)
	if len(cells) == 0 {
		l.objectAt(pos, key, value, kind, t)
		return
	}
	// Two structs with no name made by one statement share a kind, and so
	// a site; one whose fields' cells GoObjects lists is told apart by
	// its type.
	records := l.recordCells(cells)
	if kind == varSite && len(records) > 0 {
		// The kind stays one no type of the package has.
		kind = varSite + " " + types.TypeString(t, l.qualify)
	}
	l.listCells(l.site(pos, kind), "", records)
	l.makeObject(pos, key, allocation{kind: kind, holds: t, object: value, result: "new", cells: cells})
}

// findFieldCells finds the fields that live in cells: those whose address
// the code the scenario runs keeps, where the reader cannot take it as
// another name for the place (see aliasOf).
func (l *lowerer) findFieldCells(bodies []initBody) {
	l.p.fieldCells, l.p.cellRoots = map[string]bool{}, map[*types.Var]bool{}
	if forceFieldCells != nil {
		// A test says which fields of the package's structs live in cells.
		for _, name := range l.home.Pkg.Scope().Names() {
			tn, ok := l.home.Pkg.Scope().Lookup(name).(*types.TypeName)
			if !ok {
				continue
			}
			var walk func(t types.Type, depth int)
			walk = func(t types.Type, depth int) {
				st, ok := t.Underlying().(*types.Struct)
				if !ok || depth > 3 {
					return
				}
				for f := range st.Fields() {
					if forceFieldCells(f) && l.cellable(f.Type()) {
						l.p.fieldCells[l.fieldKey(f)] = true
					}
					// A struct with no name has its fields here only.
					if _, named := types.Unalias(f.Type()).(*types.Named); !named {
						walk(f.Type(), depth+1)
					}
				}
			}
			walk(tn.Type(), 0)
		}
		return
	}
	// keepers holds the pointer receivers whose method keeps the address
	// of a field reached from them, and calls each call of a method, with
	// what it is called on and the method's receiver.
	keepers := map[*types.Var]bool{}
	type methodCall struct {
		on   ast.Expr
		recv *types.Var
	}
	var calls []methodCall
	// Share the ancestor stack across the reachable bodies.
	var stack []ast.Node
	visit := func(node ast.Node) bool {
		if node == nil {
			stack = stack[:len(stack)-1]
			return true
		}
		parents := stack
		stack = append(stack, node)
		switch x := node.(type) {
		case *ast.CallExpr:
			fun, ok := ast.Unparen(x.Fun).(*ast.SelectorExpr)
			if !ok {
				return true
			}
			s := l.pkg.Info.Selections[fun]
			if s != nil && s.Kind() == types.MethodVal && len(s.Index()) == 1 {
				if fn, ok := s.Obj().(*types.Func); ok {
					calls = append(calls, methodCall{fun.X, fn.Origin().Signature().Recv()})
				}
			}
		case *ast.SelectorExpr:
			// A method value such as w.reporting.Store keeps the field's address.
			if f := l.atomicMethodField(x, parents); f != nil && l.cellable(f.Type()) {
				l.p.fieldCells[l.fieldKey(f)] = true
				if v := l.localRoot(x.X); v != nil {
					l.p.cellRoots[v] = true
				}
			}
		case *ast.SliceExpr:
			l.findSlicedField(x, parents)
		case *ast.UnaryExpr:
			if x.Op != token.AND {
				return true
			}
			sel, ok := ast.Unparen(x.X).(*ast.SelectorExpr)
			if !ok {
				return true
			}
			f := selectedField(l.pkg.Info, sel)
			if f == nil || !l.cellable(f.Type()) || l.handle(types.NewPointer(f.Type())) {
				return true
			}
			// A record of an imported type has storage too, in a local or
			// in an object a pointer the model follows leads to.
			if f.Pkg() != l.pkg.Pkg && !l.reachedByPointer(sel) {
				root := l.localRoot(sel)
				if root == nil || !l.recordPointer(types.NewPointer(root.Type())) {
					return true
				}
			}
			if !l.keptAddress(x, parents) {
				return true
			}
			l.p.fieldCells[l.fieldKey(f)] = true
			// A local struct whose field's address is kept lives in an
			// object, which names the cell.
			if v := l.localRoot(sel); v != nil {
				l.p.cellRoots[v] = true
			}
			if v := l.pointerRoot(sel); v != nil {
				keepers[v] = true
			}
		}
		return true
	}
	for _, body := range bodies {
		restore := l.useTypes(body.view)
		ast.Inspect(body.node, visit)
		restore()
	}
	// A local struct such a method is called on lives in an object too: Go
	// takes the local's address for the call, and the method keeps the
	// address of a part of it, as a row scanner's destinations does. A
	// method that calls such a method on its own receiver is one too.
	for more := true; more; {
		more = false
		for _, c := range calls {
			if !keepers[c.recv] {
				continue
			}
			if v := l.pointerRoot(c.on); v != nil && !keepers[v] {
				keepers[v], more = true, true
			}
			if v := l.localRoot(c.on); v != nil {
				l.p.cellRoots[v] = true
			}
		}
	}
}

// findSlicedField makes the field whose array x slices live in a cell
// where x is given to a call that may write into it or keep it (see
// sharedSlice), where stack leads to x.
func (l *lowerer) findSlicedField(x *ast.SliceExpr, stack []ast.Node) {
	up := pastParens(stack)
	if up < 0 {
		return
	}
	call, ok := stack[up].(*ast.CallExpr)
	if !ok {
		return
	}
	index := slices.IndexFunc(call.Args, func(arg ast.Expr) bool { return ast.Unparen(arg) == ast.Expr(x) })
	if index < 0 {
		return
	}
	f := l.sharedSlice(x, call, index)
	if f == nil || !l.cellable(f.Type()) {
		return
	}
	// A local record of an imported type has storage too.
	root := l.localRoot(x.X)
	if f.Pkg() != l.pkg.Pkg && (root == nil || !l.recordPointer(types.NewPointer(root.Type()))) {
		return
	}
	l.p.fieldCells[l.fieldKey(f)] = true
	// A local struct a field of which is sliced lives in an object, which
	// names the cell.
	if root != nil {
		l.p.cellRoots[root] = true
	}
}

// cellable reports a type a field of which can live in a cell: one a
// pointer cell points to, or a struct the model follows through a
// pointer.
func (l *lowerer) cellable(t types.Type) bool {
	p := types.NewPointer(t)
	return l.cellPointer(p) || l.recordPointer(p)
}

// pastParens gives the index of the first ancestor outside parentheses.
func pastParens(stack []ast.Node) int {
	up := len(stack) - 1
	for up > 0 {
		if _, ok := stack[up].(*ast.ParenExpr); !ok {
			break
		}
		up--
	}
	return up
}

// keptAddress reports an &x.f whose pointer the code keeps, where stack leads to
// it: one that is not only given to a local assigned it once, or to a
// function of the package, as another name for the place, nor given to a
// function of another package that only reads or fills it.
func (l *lowerer) keptAddress(u *ast.UnaryExpr, stack []ast.Node) bool {
	if len(stack) == 0 {
		return true
	}
	body := process.EnclosingBody(stack)
	// Parentheses around the & change nothing, as aliasOf unwraps them.
	up := pastParens(stack)
	var at ast.Expr = u
	if up < len(stack)-1 {
		at = stack[up+1].(ast.Expr)
	}
	switch parent := stack[up].(type) {
	case *ast.AssignStmt:
		v := l.shortVar(parent)
		return v == nil || body == nil || !l.aliasable(v, body, map[*types.Var]bool{})
	case *ast.CallExpr:
		fn := l.functionOf(parent.Fun)
		if fn == nil {
			return true
		}
		if fn.Pkg() != l.pkg.Pkg {
			// The body of a followed call may keep it.
			if l.opensPackage(fn.Pkg()) {
				return true
			}
			// A typed atomic pointer keeps what it is given.
			recv := recvType(fn)
			if recv == nil {
				return false
			}
			// A local implementation of an imported interface gets the
			// actual pointer, unlike an outside call that samples a write.
			if iface, ok := recv.Underlying().(*types.Interface); ok && len(l.implementers(iface, fn.Name())) != 0 {
				return true
			}
			return l.atomicValue(recv) != nil
		}
		decl := l.pkg.decls[fn.Origin()]
		if decl == nil || decl.Body == nil {
			return true
		}
		params := fn.Signature().Params()
		for i, arg := range parent.Args {
			if arg == at && i < params.Len() {
				return !l.aliasable(params.At(i), decl.Body, map[*types.Var]bool{})
			}
		}
		return true
	}
	return true
}

// recvType gives the receiver's type of a method, or nil.
func recvType(fn *types.Func) types.Type {
	if recv := fn.Signature().Recv(); recv != nil {
		t := recv.Type()
		if p, ok := t.(*types.Pointer); ok {
			return p.Elem()
		}
		return t
	}
	return nil
}

// localRoot gives the local holding a path of fields by value.
func (l *lowerer) localRoot(e ast.Expr) *types.Var {
	_, v := l.localRecord(e)
	return v
}

func (l *lowerer) localRecord(e ast.Expr) (*ast.Ident, *types.Var) {
	for {
		switch x := ast.Unparen(e).(type) {
		case *ast.Ident:
			v, ok := l.info.use(x).(*types.Var)
			if !ok || v.IsField() || v.Parent() == v.Pkg().Scope() || !structValue(v.Type()) {
				return nil, nil
			}
			return x, v
		case *ast.SelectorExpr:
			s := l.selection(x)
			if s == nil || s.Kind() != types.FieldVal || s.Indirect() {
				return nil, nil
			}
			e = x.X
		default:
			return nil, nil
		}
	}
}

// pointerRoot gives the variable that holds the pointer a field is reached
// from, along fields held by value, as scanner for scanner.a.b where
// scanner is a pointer, or nil.
func (l *lowerer) pointerRoot(e ast.Expr) *types.Var {
	for {
		switch x := ast.Unparen(e).(type) {
		case *ast.Ident:
			v, ok := l.info.use(x).(*types.Var)
			if !ok {
				return nil
			}
			if _, pointer := v.Type().Underlying().(*types.Pointer); !pointer {
				return nil
			}
			return v
		case *ast.SelectorExpr:
			s := l.pkg.Info.Selections[x]
			if s == nil || s.Kind() != types.FieldVal || len(s.Index()) != 1 {
				return nil
			}
			if _, id := ast.Unparen(x.X).(*ast.Ident); !id && s.Indirect() {
				return nil
			}
			e = x.X
		default:
			return nil
		}
	}
}

// reachedByPointer reports a field reached, along fields held by value,
// from a pointer to a struct the model follows, as scope.Actor.ID for a
// scope that is a *Scope: the field is then in the object the pointer
// leads to, or in the place the pointer is another name for.
func (l *lowerer) reachedByPointer(e ast.Expr) bool {
	for {
		x, ok := ast.Unparen(e).(*ast.SelectorExpr)
		if !ok {
			return false
		}
		s := l.pkg.Info.Selections[x]
		if s == nil || s.Kind() != types.FieldVal {
			return false
		}
		if t := l.info.TypeOf(x.X); t != nil {
			if _, pointer := t.Underlying().(*types.Pointer); pointer {
				return len(s.Index()) == 1 && l.recordPointer(t)
			}
		}
		if s.Indirect() {
			return false
		}
		e = x.X
	}
}

// fieldCellOperators are what a contract reads a field that lives in a
// cell with: GoCell(o, f) is the identity of the cell of the field f of
// the object o, a path of names as "A.B" for a field B of a struct A held
// by value in o, and GoField(o, f) is the value of such a field that is
// not a struct, as GoField(goRoot, "N"). A struct field's cell holds the
// struct, as goHeap[GoCell(goRoot, "Org")]["Done"], and a field of it that
// lives in a cell is GoField(GoCell(goRoot, "Org"), "ID"). An array's cell
// holds its elements, which GoField reads. GoField of a struct stops the checker:
// its cell has neither of the two fields.
const fieldCellOperators = `\* The identity of the cell of the field f, a path as "A.B", of the object o.
GoCell(o, f) == o \o "/" \o f
\* The value of the field f of the object o, which lives in a cell of its own:
\* its value, or the elements of an array.
GoField(o, f) == LET c == goHeap[GoCell(o, f)] IN IF "` + CellValue + `" \in DOMAIN c THEN c["` + CellValue + `"] ELSE c["` + ArrayElements + `"]
`

// fieldCellAddress gives the cell of the field that sel names, which lives
// in one, as &sel reads it; at is what takes the address. The
// place must be the field's own cell, not a part of the cell of a field
// the path went through.
func (l *lowerer) fieldCellAddress(at ast.Expr, sel *ast.SelectorExpr) (string, bool) {
	p, ok := l.place(sel)
	if !ok {
		return `""`, false
	}
	// In an instance of a generic type the selection still has the type
	// the field is declared with. The place has the instance's.
	whole := l.cellField(p.typ)
	if l.holdsRecord(p.typ) {
		whole = ""
	}
	if p.base == "" || p.index != "" || p.field != whole {
		l.refuse(at.Pos(), "%s takes the address of a field of an element of a slice or an array, or of a variable a scenario check gives no object of its own, and keeps it: a scenario check gives a field a cell of its own only in an object", types.ExprString(at))
		return `""`, false
	}
	return p.object, true
}
