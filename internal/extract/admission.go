package extract

import (
	"go/ast"
	"go/token"
	"go/types"
	"slices"
	"strings"
)

// Explicit selections and wider admission predicates are used by tests.
type admission struct {
	follow              map[*types.Func]bool
	allow               func(*body) bool
	depth, instructions int
}

func (l *lowerer) callPath(next *types.Func) string {
	var names []string
	for _, f := range l.active {
		names = append(names, f.FullName())
	}
	if next != nil {
		names = append(names, next.FullName())
	}
	return strings.Join(names, " -> ")
}

// Selection commits the check to following this call. A nonmatch retains
// ordinary dispatch. An error after selection must never retry by sampling.
// args are the type arguments fn is called with.
func (l *lowerer) selectBody(call *ast.CallExpr, fn *types.Func, args []types.Type, decl *ast.FuncDecl) bool {
	if l.plan.follow != nil {
		return l.plan.follow[fn.Origin()] && l.callStub(call, fn) == nil
	}
	if decl != nil || generic(fn) && len(args) == 0 || l.callStub(call, fn) != nil {
		return false
	}
	if l.opens(fn, args) {
		return true
	}
	if l.sealedCall(fn, args) && (fn.Signature().Recv() != nil || l.readsSealed(instanceSignature(fn, args).Results().At(0).Type())) {
		return true
	}
	if generic(fn) || fn.Signature().Recv() != nil || len(call.Args) != 0 {
		return false
	}
	if !leafResult(fn.Signature()) || !l.mayBeLeaf(fn) {
		return false
	}
	b, _ := l.bodyOf(fn)
	return b != nil && l.admit(b)
}

// mayBeLeaf looks at fn's syntax alone. The body of a library function
// takes a type check of every package that imports the library, which most
// calls, such as time.Now, can do without. Where the declaration is not
// found, only the body can tell.
func (l *lowerer) mayBeLeaf(fn *types.Func) bool {
	at := l.pkg.importedPosition(fn.Pos())
	f := l.source.file(at.Filename, "")
	if f == nil {
		return true
	}
	for _, d := range f.Decls {
		if fd, ok := d.(*ast.FuncDecl); ok && fd.Name.Name == fn.Name() && l.source.fset.Position(fd.Name.Pos()).Line == at.Line {
			return leafLiteral(fd) != nil
		}
	}
	return true
}

// leafLiteral gives the literal that is all the function returns, or nil.
func leafLiteral(fn *ast.FuncDecl) ast.Expr {
	if fn.Body == nil || len(fn.Body.List) != 1 {
		return nil
	}
	ret, ok := fn.Body.List[0].(*ast.ReturnStmt)
	if !ok || len(ret.Results) != 1 {
		return nil
	}
	switch x := ast.Unparen(ret.Results[0]).(type) {
	case *ast.BasicLit:
		return x
	case *ast.CompositeLit:
		if len(x.Elts) == 0 {
			return x
		}
	}
	return nil
}

// treeCall gives a call in a followed body its one decision: a stub, or the
// body it runs. Any other call has a meaning the check only approximates,
// or none, and refuses the check.
func (l *lowerer) treeCall(call *ast.CallExpr) {
	obj, on := callTarget(l.info.base, call.Fun)
	if b, ok := obj.(*types.Builtin); ok && b.Name() == "delete" && l.opensPackage(l.pkg.Pkg) {
		l.changes(call, b)
		return
	}
	fn, _ := obj.(*types.Func)
	if fn == nil || fn.Signature().Recv() != nil && types.IsInterface(fn.Signature().Recv().Type()) {
		l.undecided(call)
		return
	}
	fn = l.libraryMethodAt(call, fn)
	if stub := l.callStub(call, fn); stub != nil {
		// A followed body holds no function but nil (see pruning.go).
		for v := range l.calledSig(call, fn).Results().Variables() {
			if isFunc(v.Type()) {
				l.refuse(call.Pos(), "%s: the stub for %s returns a function, which a followed body does not hold", l.callPath(nil), l.calleeName(fn))
				return
			}
		}
		l.stubbed(call, fn, stub, "")
		return
	}
	// A promoted method runs on a part of what the call names.
	if sel, ok := unindexed(call.Fun).(*ast.SelectorExpr); on != nil && (!ok || len(l.selection(sel).Index()) > 1) {
		l.undecided(call)
		return
	}
	if l.exactOperation(call, fn, on) {
		return
	}
	// Outside a test's own plan, any body the list admits can be followed.
	if l.plan.follow != nil && !l.plan.follow[fn.Origin()] {
		l.undecided(call)
		return
	}
	l.followBody(call, fn, l.calledArgs(call, fn))
}

// exactOperation runs a call the model has an exact rule for, in a body of
// an opened package: a new error of a constant text, and a lock taken for
// writing. The rules for readers and for Try methods are not used here. The
// decision is made as the call is lowered, so it holds for this run alone.
func (l *lowerer) exactOperation(call *ast.CallExpr, fn *types.Func, on ast.Expr) bool {
	if !l.opensPackage(l.pkg.Pkg) || !exactCall(l.info, call, fn) {
		return false
	}
	if fn.Name() == "New" {
		return l.errorsFunction(call, "New")
	}
	of, _ := receiverOf(fn.Signature().Recv())
	l.mutex(call, fn.Name(), on, nil, isRWMutex(of))
	return true
}

func exactCall(info typeView, call *ast.CallExpr, fn *types.Func) bool {
	if packagePath(fn.Pkg()) == "errors" && fn.Name() == "New" && len(call.Args) == 1 {
		return info.value(call.Args[0]).Value != nil
	}
	return exclusiveLock(fn)
}

func (l *lowerer) undecided(call *ast.CallExpr) {
	l.refuse(call.Pos(), "%s: no decision for %s in admitted body", l.callPath(nil), types.ExprString(call.Fun))
}

// sealedScalar reports a struct of another package whose fields are all
// private booleans, integers or strings, as pgconn.CommandTag is. Only its
// own package can make or read one, and a copy shares nothing.
func (l *lowerer) sealedScalar(t types.Type) bool {
	named, ok := types.Unalias(t).(*types.Named)
	if !ok || named.Obj().Pkg() == nil || named.Obj().Pkg() == l.home.Pkg || syncFamily(named.Obj().Pkg()) || !scalars(named.TypeArgs().Types()) {
		return false
	}
	st, ok := named.Underlying().(*types.Struct)
	if !ok || st.NumFields() == 0 {
		return false
	}
	for f := range st.Fields() {
		if f.Exported() || f.Embedded() || leafScalar(f.Type()) == 0 {
			return false
		}
	}
	return true
}

func (l *lowerer) plainValue(t types.Type) bool { return leafScalar(t) != 0 || l.sealedScalar(t) }

// plainSignature reports a function that takes and returns only values with
// no memory of their own, so nothing it does outlives the call but its
// results.
func (l *lowerer) plainSignature(sig *types.Signature) bool {
	if sig.Variadic() || sig.Results().Len() == 0 {
		return false
	}
	for _, tuple := range []*types.Tuple{taken(sig), sig.Results()} {
		for v := range tuple.Variables() {
			if !l.plainValue(v.Type()) {
				return false
			}
		}
	}
	return true
}

// noteSealedRead records a sealed struct whose value method the scenario's
// own code runs without a stub. Only then does the scenario look into the
// struct, so only then is its constructor followed. With every method
// stubbed the constructor keeps its ordinary meaning, and a sample beside
// it is no reason to refuse the check.
func (l *lowerer) noteSealedRead(id *ast.Ident, fn *types.Func) {
	// A generic body is read here without its type arguments, where no stub
	// needs them.
	if l.plan == nil || l.pkg.Pkg != l.home.Pkg || fn.Signature().Recv() == nil || !generic(fn) && !l.sealedCall(fn, nil) || l.stubs[l.stubKey(fn, l.functionInstance(id, fn))] != nil {
		return
	}
	of, _ := receiverOf(fn.Signature().Recv())
	named, ok := types.Unalias(of).(*types.Named)
	if !ok {
		return
	}
	if l.sealedReads == nil {
		l.sealedReads = map[*types.TypeName]bool{}
	}
	l.sealedReads[named.Origin().Obj()] = true
}

func (l *lowerer) readsSealed(t types.Type) bool {
	return l.sealedReads[types.Unalias(t).(*types.Named).Origin().Obj()]
}

// discoveredBody gives the library body a call of fn is followed into, where
// it can matter before Setup runs. A body of an opened package can keep the
// address of a field. Any other can only call a stub, which may read a
// package variable whose initializer must run first.
func (l *lowerer) discoveredBody(fn *types.Func, args []types.Type) *body {
	if l.plan == nil || l.plan.follow != nil || fn.Pkg() == nil || fn.Pkg() == l.home.Pkg {
		return nil
	}
	if !l.opensPackage(fn.Pkg()) {
		if len(l.stubs) == 0 {
			return nil
		}
		inTree := l.pkg.Pkg != l.home.Pkg
		if sig := instanceSignature(fn, args); !l.sealedCall(fn, args) && (!inTree || sig == nil || !l.plainSignature(sig)) {
			return nil
		}
	}
	b, _ := l.bodyOf(fn)
	if b == nil {
		return nil
	}
	l.packageOf(b.pkg)
	return b
}

// sealedCall reports a constructor or a value method of a sealed scalar
// struct. The shape of the call commits the check: a body the list below
// does not admit refuses it, and is never sampled instead.
func (l *lowerer) sealedCall(fn *types.Func, args []types.Type) bool {
	if fn.Pkg() == nil || fn.Pkg() == l.home.Pkg {
		return false
	}
	sig := instanceSignature(fn, args)
	if sig == nil || !l.plainSignature(sig) {
		return false
	}
	if recv := sig.Recv(); recv != nil {
		return l.sealedScalar(recv.Type())
	}
	if sig.Results().Len() != 1 {
		return false
	}
	named, ok := types.Unalias(sig.Results().At(0).Type()).(*types.Named)
	return ok && named.Obj().Pkg() == fn.Pkg() && l.sealedScalar(named)
}

func leafScalar(t types.Type) types.BasicInfo {
	if t == nil {
		return 0
	}
	b, ok := t.Underlying().(*types.Basic)
	if !ok || b.Kind() == types.Uintptr {
		return 0
	}
	return b.Info() & (types.IsBoolean | types.IsInteger | types.IsString)
}

// leafResult reports a single result the model holds as a value. An
// interface, as context.Background returns, is not one.
func leafResult(sig *types.Signature) bool {
	if sig.Results().Len() != 1 {
		return false
	}
	switch t := sig.Results().At(0).Type().Underlying().(type) {
	case *types.Basic:
		return leafScalar(t) != 0
	case *types.Array:
		return leafScalar(t.Elem()) != 0
	case *types.Struct:
		for f := range t.Fields() {
			if !f.Exported() || leafScalar(f.Type()) == 0 {
				return false
			}
		}
		return true
	}
	return false
}

// A closed leaf reads no arguments, variables or other calls. Its
// type-checked return guarantees the literal fits the declared type.
func (l *lowerer) admit(b *body) bool {
	fn := b.fn
	sig := fn.Signature()
	if sig.Recv() != nil || sig.Params().Len() != 0 || generic(fn) || !leafResult(sig) {
		return false
	}
	result := sig.Results().At(0).Type()
	switch x := leafLiteral(b.decl).(type) {
	case *ast.BasicLit:
		kind := leafScalar(result)
		return x.Kind == token.INT && kind == types.IsInteger || x.Kind == token.STRING && kind == types.IsString
	case *ast.CompositeLit:
		return types.Identical(b.info.TypeOf(x), result)
	}
	return false
}

// followValue runs a function a value holds. A method value carries what it
// is called on, which a followed body does not take from a value.
func (l *lowerer) followValue(call *ast.CallExpr, c candidate) {
	if c.method {
		l.fatalAdmission = true
		l.refuse(call.Pos(), "%s is a method of a library type kept in a value, which a check that follows library source does not read: call the method where it is used", c.name)
		return
	}
	l.followBody(call, c.fn, c.target.args)
}

// A refusal during a selected expansion must survive speculative dispatch.
// args are its type arguments.
func (l *lowerer) followBody(call *ast.CallExpr, fn *types.Func, args []types.Type) {
	before := l.refusals
	defer func() {
		if l.refusals != before {
			l.fatalAdmission = true
		}
	}()
	if slices.Contains(l.active, fn.Origin()) {
		l.refuse(call.Pos(), "%s is already running", l.callPath(fn))
		return
	}
	b, why := l.bodyOf(fn)
	if b == nil {
		l.refuse(call.Pos(), "%s: body outside the admission list %s", l.callPath(fn), why)
		return
	}
	var inst *instance
	info, sig := b.info, fn.Signature()
	if generic(fn) {
		view := b.info
		if b.pkg == l.home.Pkg {
			view = l.info
		}
		if inst, why = l.specialize(view, fn, b.decl, args); inst == nil {
			l.refuse(call.Pos(), "%s %s", l.callPath(fn), why)
			return
		}
		info, sig = inst.info, inst.sig
	}
	if l.treeDepth == 0 && l.opensPackage(b.pkg) {
		if why := l.entryArgs(call, fn); why != "" {
			l.refuse(call.Pos(), "%s", why)
			return
		}
	}
	known := l.constantArgs(call, sig, b.decl.Body, info)
	if !l.admit(b) && (l.plan.allow == nil || !l.plan.allow(b)) {
		at, why := l.preflight(b, sig, info, known)
		if why != "" {
			l.refuse(at, "%s: body outside the admission list: %s", l.callPath(fn), why)
			return
		}
	}
	// Read the body with the facts of the package that declares it.
	l.packageOf(b.pkg)
	l.resolveStubs(b.pkg, b.info.base)
	if l.followed == nil {
		l.followed = make(map[*ast.CallExpr]*ast.FuncDecl)
	}
	// Other candidates at this call site retain ordinary dispatch.
	l.followed[call] = b.decl
	if l.origins.followed == "" {
		l.origins.followed = l.calleeName(fn) + " at " + l.position(call.Pos()).String()
	}
	l.walk(call, fn, b.decl, inst, known)
}

// calledArgs gives the type arguments of the generic function or method a
// call runs, or nil.
func (l *lowerer) calledArgs(call *ast.CallExpr, fn *types.Func) []types.Type {
	switch origin := fn.Origin().Signature(); {
	case origin.RecvTypeParams().Len() > 0:
		return l.receiverArgs(call)
	case origin.TypeParams().Len() > 0:
		return l.functionInstance(call.Fun, fn).args
	}
	return nil
}

// instanceMethod gives the method of the type that has args for its type
// parameters, or nil where they do not fit. In a generic body a selection
// still names the declared method, and a stub is named by the instance.
func instanceMethod(fn *types.Func, args []types.Type) *types.Func {
	of, _ := receiverOf(fn.Origin().Signature().Recv())
	named, _ := types.Unalias(of).(*types.Named)
	if named == nil || named.Origin().TypeParams().Len() != len(args) {
		return nil
	}
	inst, _ := types.Instantiate(nil, named.Origin(), args, false)
	obj, _, _ := types.LookupFieldOrMethod(inst, true, fn.Pkg(), fn.Name())
	method, _ := obj.(*types.Func)
	return method
}

// libraryMethodAt resolves the method of a generic library type a call runs
// on the receiver it has in this run of the body.
func (l *lowerer) libraryMethodAt(call *ast.CallExpr, fn *types.Func) *types.Func {
	if fn.Pkg() == l.home.Pkg || fn.Origin().Signature().RecvTypeParams().Len() == 0 {
		return fn
	}
	if method := instanceMethod(fn, l.receiverArgs(call)); method != nil {
		return method
	}
	return fn
}

// instanceSignature gives the signature fn has with args for its type
// parameters, or nil where they do not fit.
func instanceSignature(fn *types.Func, args []types.Type) *types.Signature {
	origin := fn.Origin().Signature()
	if len(args) == 0 {
		return origin
	}
	if origin.Recv() != nil {
		if method := instanceMethod(fn, args); method != nil {
			return method.Signature()
		}
		return nil
	}
	if origin.TypeParams().Len() != len(args) {
		return nil
	}
	inst, _ := types.Instantiate(nil, origin, args, false)
	sig, _ := inst.(*types.Signature)
	return sig
}
