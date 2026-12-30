package extract

import (
	"go/ast"
	"go/token"
	"go/types"
	"slices"
)

// freshValue reports a struct literal e, given by value, that reaches
// nothing the scenario shares: Go copies it into the call, no one names it
// after, and each field it sets holds no pointer, slice, map, channel,
// function or interface at any depth, is nil, or is a *slog.Logger or a
// *log.Logger held in a variable that nothing assigns after it is
// declared, whose state the check does not keep. A field it leaves out is
// the zero value. Whatever the call does with its copy, then, keeps it or
// writes into it, it changes nothing the check can see, as for
// kcpclient.Factory{Logger: logger} that a cache keeps. The parameter of
// fn at index must be of the literal's own type: given as an interface,
// the copy brings its methods, which the call may run.
func (l *lowerer) freshValue(fn *types.Func, e ast.Expr, index int) bool {
	lit, ok := ast.Unparen(e).(*ast.CompositeLit)
	if !ok || fn == nil {
		return false
	}
	t := l.info.TypeOf(lit)
	if t == nil || !types.Identical(paramType(fn.Signature(), index), t) {
		return false
	}
	st, ok := t.Underlying().(*types.Struct)
	if !ok {
		return false
	}
	for i, elt := range lit.Elts {
		// What the field holds is the field's type: a value of a type with
		// no reference, given to an interface field, holds methods the
		// call may run.
		field, elt := literalField(l.info, st, i, elt)
		if field == nil {
			return false
		}
		switch {
		case l.info.value(elt).IsNil(), holdsNoReference(field.Type(), map[types.Type]bool{}):
		case isLogger(field.Type()):
			id, ok := ast.Unparen(elt).(*ast.Ident)
			if !ok {
				return false
			}
			if obj := l.info.use(id); obj == nil || !l.stable(obj) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// valueOnly recognizes booleans, numbers, strings and their arrays
// and structs. Frequent operand checks need no visited set.
func valueOnly(t types.Type) bool { return holdsNoReference(t, nil) }

// For large types callers supply a visited set to walk shared fields once.
func holdsNoReference(t types.Type, seen map[types.Type]bool) bool {
	if t == nil {
		return false
	}
	if seen != nil {
		if seen[t] {
			return true
		}
		seen[t] = true
	}
	switch u := t.Underlying().(type) {
	case *types.Basic:
		return u.Info()&types.IsConstType != 0
	case *types.Array:
		return holdsNoReference(u.Elem(), seen)
	case *types.Struct:
		for field := range u.Fields() {
			if !holdsNoReference(field.Type(), seen) {
				return false
			}
		}
		return true
	}
	return false
}

// sliceWriter reports a function of a library outside the module that may
// write into a slice of type t it is given at index: it gives back a slice
// of the same elements, as an Append function gives back its destination
// grown, and it is no known reader nor a call that gives back new memory.
func (l *lowerer) sliceWriter(fn *types.Func, t types.Type, index int) bool {
	if fn == nil || fn.Pkg() == nil || l.inModule(fn.Pkg().Path()) {
		return false
	}
	switch ruleFor(writerKey(fn)).kind {
	case readsSlice, shallowCopy, freshResult:
		return false
	}
	return appendShape(fn.Signature(), index, t)
}

// ownedSlice reports a slice the function itself made, which no other code
// holds: one made where it is given (see makesSlice), or a local declared with
// one that the function only grows in place and reads (see ownedLocal),
// as material is set to append([]byte(key), ...), grown by
// AppendUint64(material, n) and read by sha256.Sum256(material).
func (l *lowerer) ownedSlice(e ast.Expr) bool {
	if id, ok := ast.Unparen(e).(*ast.Ident); ok {
		v, _ := l.info.use(id).(*types.Var)
		return v != nil && l.ownedLocal(v)
	}
	return l.info.makesSlice(e)
}

// makesSlice reports an expression that makes new memory: nil, a literal, make,
// a conversion of nil or of a string, as []byte(key), or append or an Append
// function onto one of those.
func (info typeView) makesSlice(e ast.Expr) bool {
	e = ast.Unparen(e)
	if info.value(e).IsNil() {
		return true
	}
	switch x := e.(type) {
	case *ast.CompositeLit:
		return true
	case *ast.CallExpr:
		if info.value(x.Fun).IsType() {
			if len(x.Args) != 1 {
				return false
			}
			return info.value(x.Args[0]).IsNil() || isString(info.TypeOf(x.Args[0]))
		}
		if builtinName(info.base, unindexed(x.Fun)) == "make" {
			return true
		}
		if dst := grown(info.base, x); dst != nil {
			return info.makesSlice(dst)
		}
	}
	return false
}

// growers are library functions known to give back their first argument
// grown, writing only past its length, or new memory: what they give
// back holds no other memory, so a slice the function made stays its own.
// A function off the list may give back memory another operand or its
// receiver holds, or write into the slice's elements.
var growers = map[string]bool{
	"strconv.AppendInt": true, "strconv.AppendUint": true, "strconv.AppendFloat": true, "strconv.AppendBool": true,
	"strconv.AppendQuote": true, "strconv.AppendQuoteToASCII": true, "strconv.AppendQuoteToGraphic": true,
	"strconv.AppendQuoteRune": true, "strconv.AppendQuoteRuneToASCII": true, "strconv.AppendQuoteRuneToGraphic": true,
	"encoding/binary.AppendUvarint": true, "encoding/binary.AppendVarint": true,
	"encoding/binary.littleEndian.AppendUint16": true, "encoding/binary.littleEndian.AppendUint32": true, "encoding/binary.littleEndian.AppendUint64": true,
	"encoding/binary.bigEndian.AppendUint16": true, "encoding/binary.bigEndian.AppendUint32": true, "encoding/binary.bigEndian.AppendUint64": true,
	"unicode/utf8.AppendRune": true, "encoding/hex.AppendEncode": true, "time.Time.AppendFormat": true,
	"encoding/base64.Encoding.AppendEncode":                      true,
	"google.golang.org/protobuf/encoding/protowire.AppendVarint": true, "google.golang.org/protobuf/encoding/protowire.AppendBytes": true,
	"google.golang.org/protobuf/encoding/protowire.AppendTag": true, "google.golang.org/protobuf/encoding/protowire.AppendString": true,
	"google.golang.org/protobuf/encoding/protowire.AppendFixed32": true, "google.golang.org/protobuf/encoding/protowire.AppendFixed64": true,
}

// grown gives the slice a call gives back grown in its own room: the first
// argument of append or of a function on the growers list. nil for any
// other call.
func grown(info *types.Info, c *ast.CallExpr) ast.Expr {
	if len(c.Args) == 0 {
		return nil
	}
	obj, _ := callTarget(info, c.Fun)
	if b, ok := obj.(*types.Builtin); ok && b.Name() == "append" {
		return c.Args[0]
	}
	fn, _ := obj.(*types.Func)
	if fn == nil || fn.Pkg() == nil || !growers[writerKey(fn)] {
		return nil
	}
	return c.Args[0]
}

// ownedLocal reports a local the function declares with a slice it made
// (see makesSlice) and names after only to set it to another, to grow it in
// place, as buf = strconv.AppendInt(buf, n, 10), and to read it into a
// value that holds nothing, as len(buf), buf[0], string(buf),
// append(out, buf...), copy(out, buf), a range over it and
// sha256.Sum256(buf) do. Any other mention may keep its array, which a
// later append writes: a reslice, as buf[:2], &buf[0], a store, a return,
// a call of the module, a parameter, or an append whose result is
// dropped, as the slice still holds the room it wrote.
func (l *lowerer) ownedLocal(v *types.Var) bool {
	info := l.info
	var decl *ast.FuncDecl
	if f := fileOf(l.pkg.Files, v.Pos()); f != nil {
		for _, d := range f.Decls {
			if fd, ok := d.(*ast.FuncDecl); ok && fd.Body != nil && fd.Body.Pos() <= v.Pos() && v.Pos() < fd.Body.End() {
				decl = fd
			}
		}
	}
	if decl == nil {
		return false
	}
	ok, declared := true, false
	ast.PreorderStack(decl.Body, nil, func(n ast.Node, stack []ast.Node) bool {
		if !ok {
			return false
		}
		id, isIdent := n.(*ast.Ident)
		if !isIdent || info.ObjectOf(id) != v || len(stack) < 1 {
			return true
		}
		parent := stack[len(stack)-1]
		var grand ast.Node
		if len(stack) > 1 {
			grand = stack[len(stack)-2]
		}
		if info.def(id) == v {
			declared = true
			value, known := declaredWith(id, parent)
			ok = known && (value == nil || info.makesSlice(value))
		} else {
			ok = l.ownedUse(id, parent, grand, v)
		}
		return true
	})
	return ok && declared
}

// ownedUse reports a mention of an owned local that keeps none of its
// array: see ownedLocal.
func (l *lowerer) ownedUse(id *ast.Ident, parent, grand ast.Node, v *types.Var) bool {
	info := l.info
	switch p := parent.(type) {
	case *ast.AssignStmt:
		// Set to a slice it made, or to itself grown.
		i := slices.Index(p.Lhs, ast.Expr(id))
		if i < 0 || p.Tok != token.ASSIGN || len(p.Lhs) != len(p.Rhs) {
			return false
		}
		if info.makesSlice(p.Rhs[i]) {
			return true
		}
		c, isCall := ast.Unparen(p.Rhs[i]).(*ast.CallExpr)
		return isCall && info.names(grown(info.base, c), v)
	case *ast.CallExpr:
		dst := grown(info.base, p)
		if dst == ast.Expr(id) {
			// Grown in place: only where what the call gives back is put
			// in it again.
			a, isAssign := grand.(*ast.AssignStmt)
			if !isAssign || a.Tok != token.ASSIGN || len(a.Lhs) != len(a.Rhs) {
				return false
			}
			i := slices.Index(a.Rhs, ast.Expr(p))
			return i >= 0 && info.names(a.Lhs[i], v)
		}
		if dst != nil && builtinName(info.base, unindexed(p.Fun)) == "" {
			// Another operand of a grower, as hex.AppendEncode's source,
			// is read: a grower writes only into its destination.
			return true
		}
		return l.readsInto(p, id)
	case *ast.BinaryExpr:
		// A comparison with nil keeps nothing.
		other := p.Y
		if p.Y == ast.Expr(id) {
			other = p.X
		}
		return (p.Op == token.EQL || p.Op == token.NEQ) && info.value(other).IsNil()
	case *ast.IndexExpr:
		// An element read into a value; &buf[0] keeps the array.
		if u, isUnary := grand.(*ast.UnaryExpr); isUnary && u.Op == token.AND {
			return false
		}
		return p.X == ast.Expr(id) && valueOnly(info.TypeOf(p))
	case *ast.RangeStmt:
		// A range copies each element out.
		return p.X == ast.Expr(id)
	}
	return false
}

// readsInto reports a call that reads id into a value that holds nothing:
// len or cap, a conversion to a string, append given its elements, copy
// given it as the source, or a
// function of a library, on no receiver, whose results hold nothing, as
// sha256.Sum256 or bytes.Equal.
func (l *lowerer) readsInto(c *ast.CallExpr, id *ast.Ident) bool {
	info := l.info
	if info.value(c.Fun).IsType() {
		return valueOnly(info.TypeOf(c))
	}
	obj := packageObject(info.base, unindexed(c.Fun))
	if b, ok := obj.(*types.Builtin); ok {
		switch b.Name() {
		case "len", "cap":
			return true
		case "copy":
			return len(c.Args) == 2 && c.Args[1] == ast.Expr(id)
		case "append":
			return c.Ellipsis.IsValid() && len(c.Args) > 1 && c.Args[len(c.Args)-1] == ast.Expr(id)
		}
		return false
	}
	fn, _ := obj.(*types.Func)
	if fn == nil || fn.Pkg() == nil || l.inModule(fn.Pkg().Path()) || fn.Signature().Recv() != nil {
		return false
	}
	for r := range fn.Signature().Results().Variables() {
		if !valueOnly(r.Type()) {
			return false
		}
	}
	return true
}
