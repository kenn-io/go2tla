package go2tla

import (
	"cmp"
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"go.kenn.io/go2tla/internal/process"
	"go.kenn.io/go2tla/internal/syncshape"
	"golang.org/x/tools/go/packages"
)

// SyncSite describes a Go sync value reported in [Outline.Sync] by [Inspect],
// [InspectFile], and [InspectModel] for tooling such as cmd/go2tla. When Kind
// is set, Model.Sync[Key] = Primitive{Kind: Kind} gives its calls their
// built-in meaning; otherwise Unmodeled says why it has none.
//
// Recognition needs the package's types. Spelling cannot tell a sync.Mutex
// from another type with a Lock method, so nothing is listed without them.
type SyncSite struct {
	// Key is the Model.Sync key: the receiver as written.
	Key string
	// Type is the Go type, such as "sync.Mutex" or "atomic.Bool".
	Type string
	// Kind is the built-in Kind for Model.Sync, or empty when Unmodeled
	// is set.
	Kind Kind
	// Object says which declaration Key resolves to, such as "Server.mu" for
	// a field, or "parameter mu". Two functions that spell different
	// declarations alike need Primitive.ByActor to keep them apart.
	Object string
	// Pos is the first use of Key in the function.
	Pos token.Position
	// Calls are the Model.Calls keys of the calls this entry covers.
	Calls []string
	// Unmodeled is why the value has no built-in meaning. Its calls keep the
	// rule for any other call: they change nothing unless bound.
	Unmodeled string
}

// family is the packages whose types are synchronization primitives.
var family = syncshape.Family

// goType is the Go type each Kind stands for.
var goType = map[Kind]string{
	Mutex:   "sync.Mutex",
	RWMutex: "sync.RWMutex",
	Once:    "sync.Once",
}

// unrecognized says why a sync type has no built-in meaning.
var unrecognized = map[string]string{
	"atomic.Bool":        "only a mutex or a Once has a built-in meaning; bind the calls to actions in Calls",
	"singleflight.Group": "only a mutex or a Once has a built-in meaning; bind Do to actions in Calls",
	"sync.WaitGroup":     "the count is not modeled; bind Add, Done and Wait to actions, and Wait then waits until its action can happen",
	"errgroup.Group":     "its Go method starts a goroutine inside the errgroup package, which no go statement in the code shows; bind its calls to actions",
	"sync.Cond":          "Wait blocks until another goroutine signals, which is not modeled",
	"sync.Map":           "the keys and values of a map are not modeled; bind the calls to actions",
	"sync.Pool":          "what a pool holds is not modeled",
	"atomic.Pointer":     "the value of a pointer is not modeled; bind the calls to actions",
	"atomic.Value":       "the stored value is not modeled; bind the calls to actions",
	"atomic.Int32":       "the value of a counter is not modeled; bind the calls to actions",
	"atomic.Int64":       "the value of a counter is not modeled; bind the calls to actions",
	"atomic.Uint32":      "the value of a counter is not modeled; bind the calls to actions",
	"atomic.Uint64":      "the value of a counter is not modeled; bind the calls to actions",
	"atomic.Uintptr":     "the value of a counter is not modeled; bind the calls to actions",
	"semaphore.Weighted": "a weighted semaphore is not modeled; bind the calls to actions",
	"atomic function":    "the value behind the pointer is not modeled; bind the call to an action",
	"sync.Locker":        "an interface, so the type behind it decides what Lock means",
}

// typedFile is one Go file with the types of the package it belongs to.
type typedFile struct {
	pkg    *packages.Package
	syntax *ast.File
	// problem says why the types cannot be relied on in full: the package
	// was not found, or it has errors. pkg is nil when it was not found.
	problem string
	once    sync.Once
	calls   map[int]*ast.CallExpr
	// shape is the package as the shared rules read it, one for all its
	// files, so what they read once is read once per load.
	shape syncshape.Package
}

// loadKey is a file as one build read it, for the types LoadTypes keeps.
type loadKey struct{ path, build string }

// loads keeps the types LoadTypes read, for InspectFile. A file edited
// after LoadTypes read it is read as it was then.
var loads sync.Map

// typeCache holds the types one call of Generate, Check or Inspect loaded,
// by file. A package is loaded once in a call, and its files share the
// types; the next call loads anew, so it reads the package and what it
// imports as they are then.
type typeCache map[string]*typedFile

// load type-checks the package that holds file, in the build the code under
// check runs in, as the walk reads it.
func (c typeCache) load(file string) *typedFile {
	abs, err := filepath.Abs(file)
	if err != nil {
		return &typedFile{problem: err.Error()}
	}
	if known := c[abs]; known != nil {
		return known
	}
	tf := c.loadPackage(abs)
	c[abs] = tf
	return tf
}

// config is the go/packages configuration for the build the code under
// check runs in: the build tags and settings the walk reads files by.
func config(dir string, tests bool) *packages.Config {
	b := building()
	return &packages.Config{Mode: packages.LoadSyntax, Dir: dir, Tests: tests, BuildFlags: b.flags, Env: append(os.Environ(), b.env...)}
}

// file pairs one file of a loaded package with the package's types.
func file(p *packages.Package, f *ast.File, shape syncshape.Package) *typedFile {
	if p.TypesInfo == nil || p.Types == nil {
		return &typedFile{problem: "the package has no type information"}
	}
	tf := &typedFile{pkg: p, syntax: f, shape: shape}
	if len(p.Errors) > 0 {
		tf.problem = fmt.Sprintf("the package does not type-check (%d errors, such as: %s)", len(p.Errors), firstLine(p.Errors[len(p.Errors)-1].Error()))
	}
	return tf
}

// LoadTypes type-checks every package under dir in one run of the go command,
// for tooling such as go2tla scan that inspects many files. [InspectFile] then
// recognizes sync types in those files without loading each package again. A
// file it could not load is still read from syntax. [Inspect], [Generate], and
// [Check] load what they read themselves on each call.
func LoadTypes(dir string, patterns ...string) error {
	return tree(dir, patterns, nil)
}

// tree loads every package patterns name under dir with one run of the go
// command, and keeps each file's types for InspectFile.
func tree(dir string, patterns []string, visit func(syncshape.Package)) error {
	pkgs, err := packages.Load(config(dir, false), patterns...)
	if err != nil {
		return fmt.Errorf("go list: %s", firstLine(err.Error()))
	}
	build := building().key
	for _, p := range pkgs {
		shape := syncshape.NewPackage(p.Fset, p.Syntax, p.TypesInfo, p.Types)
		for _, f := range p.Syntax {
			loads.Store(loadKey{p.Fset.File(f.Pos()).Name(), build}, file(p, f, shape))
		}
		if visit != nil && p.TypesInfo != nil && p.Types != nil {
			visit(shape)
		}
	}
	return nil
}

// SyncHazard is a result of [SyncHazards], used by tooling such as go2tla scan
// to report a sync value outside test files in a shape a [Model] cannot
// follow. Such a shape is likely a bug of its own: which mutex or Once a call
// reaches can change while the program runs.
type SyncHazard struct {
	// Pos is where the hazard appears in the Go source.
	Pos token.Position
	// Kind names the kind of shape, for a count by kind.
	Kind string
	// Reason says what the shape is, in the words a refusal of it uses.
	Reason string
	// Advice says what to do instead.
	Advice string
}

// SyncHazards lists sync values in shapes a [Model] cannot follow across
// packages under dir that patterns name, for tooling such as go2tla scan. It
// loads packages as [LoadTypes] does and keeps each file's types for
// [InspectFile], so a tool that needs both runs the go command once. Packages
// without type information are left out.
func SyncHazards(dir string, patterns ...string) ([]SyncHazard, error) {
	var found []SyncHazard
	err := tree(dir, patterns, func(p syncshape.Package) {
		for _, h := range syncshape.Hazards(p) {
			found = append(found, SyncHazard{Pos: p.Fset.Position(h.Pos), Kind: h.Kind, Reason: h.Reason, Advice: h.Advice})
		}
	})
	slices.SortFunc(found, func(a, b SyncHazard) int {
		return cmp.Or(strings.Compare(a.Pos.Filename, b.Pos.Filename), a.Pos.Line-b.Pos.Line, a.Pos.Column-b.Pos.Column)
	})
	return found, err
}

// loaded returns the types of a file a load already covered, or nil.
func loaded(path string) *typedFile {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil
	}
	if known, ok := loads.Load(loadKey{abs, building().key}); ok {
		return known.(*typedFile)
	}
	return nil
}

// loadPackage shares types with the package's other files. Loading a
// test variant must not change the types used for ordinary source files.
func (c typeCache) loadPackage(abs string) *typedFile {
	// A test file is in a package only when the load includes tests.
	tests := strings.HasSuffix(abs, "_test.go")
	want, err := os.Stat(abs)
	if err != nil {
		return &typedFile{problem: err.Error()}
	}
	pkgs, err := packages.Load(config(filepath.Dir(abs), tests), "file="+abs)
	if err != nil {
		return &typedFile{problem: "go list: " + firstLine(err.Error())}
	}
	for _, p := range pkgs {
		for _, f := range p.Syntax {
			if got, err := os.Stat(p.Fset.File(f.Pos()).Name()); err != nil || !os.SameFile(want, got) {
				continue
			}
			shape := syncshape.NewPackage(p.Fset, p.Syntax, p.TypesInfo, p.Types)
			if !tests {
				for _, other := range p.Syntax {
					name := p.Fset.File(other.Pos()).Name()
					if other != f && filepath.Dir(name) == filepath.Dir(abs) && c[name] == nil {
						c[name] = file(p, other, shape)
					}
				}
			}
			return file(p, f, shape)
		}
	}
	if len(pkgs) > 0 && len(pkgs[0].Errors) > 0 {
		return &typedFile{problem: firstLine(pkgs[0].Errors[0].Error())}
	}
	return &typedFile{problem: "the file is not part of a package the go command builds here"}
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	return line
}

// index prepares what is asked of a file more than once.
func (tf *typedFile) index() {
	tf.once.Do(func() {
		tf.calls = map[int]*ast.CallExpr{}
		ast.Inspect(tf.syntax, func(n ast.Node) bool {
			if call, ok := n.(*ast.CallExpr); ok {
				tf.calls[tf.pkg.Fset.Position(call.Lparen).Offset] = call
			}
			return true
		})
	})
}

// method is what the types say about a call x.M(...).
type method struct {
	// owner is the type that declares M: "sync.Mutex" for a sync type, or
	// the Go type as written for any other.
	owner string
	// sync reports that owner is a type of the sync family, by its
	// package's path: a package of another path named sync is not.
	sync bool
	name string
	// place is where the value whose method it is lives.
	place place
}

// method resolves a call whose function is a method value. ok is false for
// any other call, and for a call the type checker could not resolve.
func (tf *typedFile) method(call *ast.CallExpr) (m method, ok bool) {
	sel, isSel := ast.Unparen(call.Fun).(*ast.SelectorExpr)
	if !isSel {
		return m, false
	}
	selection := tf.pkg.TypesInfo.Selections[sel]
	if selection == nil || selection.Kind() != types.MethodVal {
		return m, false
	}
	fn, isFunc := selection.Obj().(*types.Func)
	if !isFunc || fn.Signature().Recv() == nil {
		return m, false
	}
	t := fn.Signature().Recv().Type()
	if p, isPtr := t.(*types.Pointer); isPtr {
		t = p.Elem()
	}
	m.name = fn.Name()
	m.owner = named(t)
	if named, isNamed := t.(*types.Named); isNamed && fn.Pkg() != nil {
		if short, known := family[fn.Pkg().Path()]; known {
			m.owner, m.sync = short+"."+named.Obj().Name(), true
		}
	}
	index := selection.Index()
	m.place = tf.where(sel.X, index[:len(index)-1])
	return m, true
}

// place says where a mutex lives, from the expression that reaches it and
// the embedded fields a promoted method goes through.
type place struct {
	// object describes it for a person: "Server.mu", "guarded.registry.mu".
	object string
	// key is the root and the field path: the root's type for a receiver or
	// parameter, the variable for a package variable. One spelling that
	// reaches two keys needs Name or ByActor. Different keys are not proof of
	// different values, so the check never splits on them. It is empty when
	// the types cannot place the value.
	key string
}

// where places the value e reaches, then the embedded fields in promoted.
func (tf *typedFile) where(e ast.Expr, promoted []int) place {
	info := tf.pkg.TypesInfo
	// Selectors nest from right to left. Follow their field paths from
	// the root out, ending with the fields promoting the method.
	var path []int
	var id *ast.Ident
	for id == nil {
		switch x := ast.Unparen(e).(type) {
		case *ast.SelectorExpr:
			if sel := info.Selections[x]; sel != nil && sel.Kind() == types.FieldVal {
				for _, index := range slices.Backward(sel.Index()) {
					path = append(path, index)
				}
				e = x.X
				continue
			}
			id = x.Sel // A variable of another package, such as pkg.Var.
		case *ast.Ident:
			id = x
		default:
			return place{}
		}
	}
	root, ok := info.Uses[id].(*types.Var)
	if !ok {
		return place{}
	}
	slices.Reverse(path)
	p, t := rooted(root), root.Type()
	for _, index := range append(path, promoted...) {
		f := process.StructField(process.Deref(t), index)
		if f == nil {
			return place{}
		}
		p.key += "." + f.Name()
		p.object += "." + f.Name()
		t = f.Type()
	}
	return p
}

// rooted is the place of a root variable itself: a package variable by its
// name, a local by its declaration, and a receiver or parameter by its type.
func rooted(root *types.Var) place {
	short := func(t types.Type) string { return types.TypeString(t, func(*types.Package) string { return "" }) }
	switch {
	case root.Pkg() != nil && root.Parent() == root.Pkg().Scope():
		return place{key: root.Pkg().Path() + "." + root.Name(), object: root.Pkg().Name() + "." + root.Name()}
	case root.Kind() == types.LocalVar:
		return place{key: "local " + strconv.Itoa(int(root.Pos())), object: "local " + root.Name()}
	}
	t := process.Deref(root.Type())
	return place{key: types.TypeString(t, nil), object: short(t)}
}

// confirm checks a built-in call against the Go types. A value declared
// Mutex whose Lock belongs to another type is an error: its meaning would be
// invented. So is a call the types do not resolve, and a value that is not at
// a fixed place, by the rules of package syncshape.
func (b *builtins) confirm(s *builtinUse) error {
	if b.outside != "" {
		return &SyncPlaceError{Key: s.entry.key, message: fmt.Sprintf("%s is declared %s in Sync, but the walk reaches it through the call %s, which is not a method called on the actor's own receiver. Sync gives a value its meaning only in the function an actor runs and in methods called directly on its receiver; bind its calls to actions in Calls", s.entry.key, s.kind(), b.outside)}
	}
	if b.types == nil || b.types.pkg == nil || b.types.pkg.TypesInfo == nil {
		problem := "the package was not loaded"
		if b.types != nil {
			problem = cmp.Or(b.types.problem, problem)
		}
		return fmt.Errorf("%s is declared %s in Sync, and Sync needs the Go types of the code it reads, which could not be loaded: %s", s.entry.key, s.kind(), problem)
	}
	b.types.index()
	call := b.types.calls[b.fset.Position(s.call.Lparen).Offset]
	if call == nil {
		return fmt.Errorf("%s is declared %s in Sync, and Sync needs the Go types of %s, which the loaded package does not hold", s.entry.key, s.kind(), s.callee)
	}
	info := b.types.pkg.TypesInfo
	if s.holder {
		return b.holder(s, call)
	}
	m, ok := b.types.method(call)
	if !ok {
		return fmt.Errorf("%s is declared %s in Sync, but the Go types do not resolve %s to a method, and Sync needs them to; %s", s.entry.key, s.kind(), s.callee, cmp.Or(b.types.problem, "the call is not a method call"))
	}
	if want := goType[s.kind()]; !m.sync || m.owner != want {
		return fmt.Errorf("%s is declared %s in Sync, but %s is a method of %s, not %s; leave it out of Sync and bind its calls to actions in Calls",
			s.entry.key, s.kind(), s.callee, m.owner, want)
	}
	if why := syncshape.FixedFrom(info, ast.Unparen(call.Fun).(*ast.SelectorExpr), b.root); why != "" {
		return &SyncPlaceError{Key: s.entry.key, message: fmt.Sprintf("%s is declared %s in Sync, but %s. Sync needs the value at a fixed place: a package variable, or a pointer receiver or pointer parameter to a struct, followed only by fields held by value. Bind its calls to actions in Calls instead", s.entry.key, s.kind(), why)}
	}
	s.place = m.place
	return nil
}

// root judges the root of a value's place. The actor's own receiver and
// parameters, and the receiver of a method called on it, are the test
// author's statement that the actors share them. Any other receiver or
// parameter holds whatever a call passed.
func (b *builtins) root(obj types.Object, text string) string {
	v, ok := obj.(*types.Var)
	if !ok || v.Kind() != types.RecvVar && v.Kind() != types.ParamVar {
		return syncshape.Root(obj, text)
	}
	if why := syncshape.Root(obj, text); why != "" {
		return why
	}
	key := declared(b.types.pkg.Fset, v.Pos())
	if b.params[key] && b.via != "" {
		return fmt.Sprintf("%s belongs to the function around this goroutine's literal, which Follow[%q] also runs through a call, so the goroutine can hold whatever that call passed", text, b.via)
	}
	if key == b.receiver && b.copied != "" {
		return fmt.Sprintf("%s is the receiver of a method that runs on a copy, made where %s is called on a value receiver", text, b.copied)
	}
	if b.params[key] || key == b.receiver {
		return ""
	}
	return text + " is a parameter of a function the actor runs through a call, which holds whatever the call passed"
}

// enterCall decides the scope of the body call runs, before the walk reads
// it. Sync gives its meaning in the function an actor runs and in methods
// called directly on that function's receiver, and on through methods called
// on theirs. A function literal is the code around it, and keeps its scope.
// Any other call leaves the scope, and every Sync value the walk reaches
// through it is refused, naming the call. recv is the function's receiver,
// with positions in fset.
func (b *builtins) enterCall(call *ast.CallExpr, recv *ast.FieldList, fset *token.FileSet) {
	b.next = scope{outside: b.outside}
	if b.outside != "" {
		return
	}
	if _, literal := ast.Unparen(call.Fun).(*ast.FuncLit); literal {
		// Parameters supplied by Follow are still untrusted in a literal.
		if b.via == "" {
			b.next = b.scope
		}
		return
	}
	copied, ok := b.sameReceiver(call)
	if !ok {
		b.next.outside = spelling(call.Fun)
	} else if recv != nil && len(recv.List) == 1 && len(recv.List[0].Names) == 1 {
		b.next.receiver = declared(fset, recv.List[0].Names[0].Pos())
		b.next.copied = copied
	}
}

// sameReceiver reports a method call made directly on the receiver of the
// body being read, as s.prune() in a method of s, not promoted from an
// embedded field. copied names the call at which that receiver became a
// copy of what the actor shares, or is "" while it is still the actor's.
func (b *builtins) sameReceiver(call *ast.CallExpr) (copied string, ok bool) {
	if b.types == nil || b.types.pkg == nil || b.types.pkg.TypesInfo == nil {
		return "", false
	}
	b.types.index()
	typed := b.types.calls[b.fset.Position(call.Lparen).Offset]
	if typed == nil {
		return "", false
	}
	info := b.types.pkg.TypesInfo
	sel, isSel := ast.Unparen(typed.Fun).(*ast.SelectorExpr)
	if !isSel {
		return "", false
	}
	selection := info.Selections[sel]
	if selection == nil || selection.Kind() != types.MethodVal || len(selection.Index()) != 1 {
		return "", false
	}
	id, isIdent := ast.Unparen(sel.X).(*ast.Ident)
	if !isIdent {
		return "", false
	}
	v, isVar := info.Uses[id].(*types.Var)
	if !isVar || v.Kind() != types.RecvVar {
		return "", false
	}
	key := declared(b.types.pkg.Fset, v.Pos())
	if key != b.receiver && (!b.params[key] || b.via != "") {
		return "", false
	}
	if b.copied != "" {
		return b.copied, true
	}
	if !isPointer(v.Type()) {
		return spelling(call.Fun), true
	}
	return "", true
}

// holder confirms a call of a variable declared Once: it must hold a
// function made by sync.OnceFunc, OnceValue or OnceValues, by the rule of
// package syncshape.
func (b *builtins) holder(s *builtinUse, call *ast.CallExpr) error {
	h, why, at := syncshape.OnceHolder(b.types.shape, call.Fun, b.body)
	switch {
	case why != "":
		if at.IsValid() {
			position := b.types.pkg.Fset.Position(at)
			why = fmt.Sprintf("%s (%s:%d:%d)", why, filepath.Base(position.Filename), position.Line, position.Column)
		}
		return &SyncPlaceError{Key: s.entry.key, message: fmt.Sprintf("%s is declared Once in Sync, but %s; bind its calls to actions in Calls", s.entry.key, why)}
	case h == nil:
		return &SyncPlaceError{Key: s.entry.key, message: fmt.Sprintf("%s is declared Once in Sync, but it is neither a sync.Once nor a variable that holds a function made by sync.OnceFunc, OnceValue or OnceValues; bind its calls to actions in Calls", s.entry.key)}
	case h.Local && s.entry.explicit:
		return fmt.Errorf("%s is declared Once in Sync with Name or ByActor, but it is a local, which each call of its function makes anew, so each caller has its own; leave out Name and ByActor", s.entry.key)
	}
	s.entry.local = h.Local
	if h.Local {
		s.place = place{object: fmt.Sprintf("%s (line %d, column %d)", h.Var.Name(), h.Declared.Line, h.Declared.Column), key: "local " + h.Declared.String()}
	} else {
		s.place = rooted(h.Var)
	}
	return nil
}

// writes refuses a write in body that can give a declared mutex a new one.
// The model keeps one state for each mutex, and Go would start the new one
// unlocked, so a second caller could hold it while the first holds the old.
//
// A declared mutex sits at a fixed place: a package variable, or a pointer
// receiver or pointer parameter, and then fields held by value. Every type on
// that way holds the mutex by value. So a write that can change it is one
// whose target holds a declared Kind's Go type by value, or points to such a
// value, as an assignment to the root does. The types match by package path
// and name, so two loads of one package agree. A write whose type contains a
// type parameter may write anything, and its target must have a type at all.
//
// A write is an assignment, or a declaration where Go makes the value anew:
// inside a loop, or in a body a call runs. Code the model does not walk is not
// read, as for any unbound call.
func (b *builtins) writes(fset *token.FileSet, body *ast.BlockStmt) error {
	var info *types.Info
	root, at := ast.Node(body), fset
	if b.types != nil && b.types.pkg != nil && b.types.pkg.TypesInfo != nil {
		info, at = b.types.pkg.TypesInfo, b.types.pkg.Fset
		root = b.types.syntax
	}
	from, to := b.body.From, b.body.To
	wanted := map[string]bool{}
	for _, e := range b.entries {
		wanted[goType[e.Kind]] = true
	}
	var err error
	check := func(target ast.Expr, declared bool) {
		if id, ok := target.(*ast.Ident); ok && id.Name == "_" {
			return
		}
		position := at.Position(target.Pos())
		how := "is assigned while the function runs"
		if declared {
			how = b.body.Recreated(position.Offset)
			if how == "" {
				return
			}
		}
		text := spelling(ast.Unparen(target))
		var t types.Type
		if info != nil {
			t = info.TypeOf(target)
		}
		switch {
		case t == nil || t == types.Typ[types.Invalid]:
			problem := "its type is unknown"
			if b.types != nil {
				problem = cmp.Or(b.types.problem, problem)
			}
			err = &SyncWriteError{message: fmt.Sprintf("%s: %s %s, and Sync needs the Go type of every write in the code it reads, which the types do not give it; %s", position, text, how, problem)}
		case syncshape.Generic(t):
			err = &SyncWriteError{message: fmt.Sprintf("%s: %s %s, and its type %s has a type parameter, which can be a mutex, so the model cannot follow it; leave the mutexes it can write out of Sync and bind their calls to actions in Calls", position, text, how, named(t))}
		default:
			if what, through := syncshape.Held(t, wanted, true); what != "" {
				err = &SyncWriteError{Type: what, message: fmt.Sprintf("%s: %s, which the model does not follow; leave the %s values out of Sync and bind their calls to actions in Calls", position, syncshape.Replaced(text, how, what, through), what)}
			}
		}
	}
	ast.Inspect(root, func(n ast.Node) bool {
		if n == nil || err != nil {
			return false
		}
		end := at.Position(n.End()).Offset
		if end < from {
			return false
		}
		start := at.Position(n.Pos()).Offset
		if start > to {
			return false
		}
		if start >= from && end <= to+1 {
			syncshape.Writes(info, n, check)
		}
		return err == nil
	})
	return err
}

// named writes t with each package by its name, as the code spells it.
func named(t types.Type) string {
	return types.TypeString(t, func(p *types.Package) string { return p.Name() })
}

// SyncPlaceError is returned by [Generate] and [Check] for a [Model.Sync]
// entry whose value is not at a fixed place the check can follow, or whose
// call cannot be modeled in place (for example, a deferred call that takes
// multiple steps). Leaving Key out of Sync and binding its calls in Calls
// avoids it.
type SyncPlaceError struct {
	// Key is the Model.Sync key that was refused.
	Key     string
	message string
}

func (e *SyncPlaceError) Error() string { return e.message }

// SyncWriteError is returned by [Generate] and [Check] when code a [Model]
// walks can overwrite a declared sync value (such as a mutex or Once) with a
// new one, or writes a target whose type the check needs and cannot read.
// Leaving those values out of Sync and binding their calls in Calls avoids it.
type SyncWriteError struct {
	// Type is the Go type the target holds, such as "sync.Mutex", when the
	// write holds one, or "" when its type cannot be read.
	Type    string
	message string
}

func (e *SyncWriteError) Error() string { return e.message }

// foreign reports a call on a declared value that belongs to another sync
// type, such as CompareAndSwap on a value declared Mutex. The declaration is
// then wrong about the value, whatever else is called on it.
func (b *builtins) foreign(call *ast.CallExpr) error {
	sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr)
	if !ok || b.types == nil || b.types.pkg == nil {
		return nil
	}
	e := b.entries[spelling(sel.X)]
	if e == nil {
		return nil
	}
	b.types.index()
	typed := b.types.calls[b.fset.Position(call.Lparen).Offset]
	if typed == nil {
		return nil
	}
	if m, ok := b.types.method(typed); ok && m.sync && m.owner != goType[e.Kind] {
		return fmt.Errorf("%s is declared %s in Sync, but %s is a method of %s, not %s", e.key, e.Kind, spelling(call.Fun), m.owner, goType[e.Kind])
	}
	return nil
}

// receiverType names the sync type that declares a method, such as
// "sync.Cond", or "" for a method of any other type.
func receiverType(fn *types.Func) string {
	recv := fn.Signature().Recv()
	if recv == nil || fn.Pkg() == nil {
		return ""
	}
	t := recv.Type()
	if p, ok := t.(*types.Pointer); ok {
		t = p.Elem()
	}
	short, known := family[fn.Pkg().Path()]
	named, ok := t.(*types.Named)
	if !known || !ok {
		return ""
	}
	return short + "." + named.Obj().Name()
}

// waitsOnCond reports a call to sync.Cond.Wait anywhere in body, in its
// function literals too. Wait unlocks the Cond's mutex while it waits and
// locks it again. The model does not follow that, so a mutex it holds there
// would keep others out when Go lets them in. fset is the file set body was
// parsed with.
func (tf *typedFile) waitsOnCond(fset *token.FileSet, body *ast.BlockStmt) (token.Position, bool) {
	tf.index()
	var at token.Position
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		if found {
			return false
		}
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		typed := tf.calls[fset.Position(call.Lparen).Offset]
		if typed == nil {
			return true
		}
		// c.Wait() and the method expression (*sync.Cond).Wait(c) alike.
		if sel, ok := ast.Unparen(typed.Fun).(*ast.SelectorExpr); ok {
			if selection := tf.pkg.TypesInfo.Selections[sel]; selection != nil {
				if fn, ok := selection.Obj().(*types.Func); ok && fn.Name() == "Wait" && receiverType(fn) == "sync.Cond" {
					at, found = fset.Position(call.Pos()), true
				}
			}
		}
		return true
	})
	return at, found
}

const condWait = "the function calls sync.Cond.Wait, which unlocks a mutex while it waits, and the model does not follow that"

// condWait refuses a declared mutex in a function that waits on a
// sync.Cond. Wait unlocks the Cond's mutex and locks it again, which the
// model does not follow, and the source does not say which mutex that is.
// A function literal counts as part of the function, whether or not it runs
// there.
func (b *builtins) condWait(body *ast.BlockStmt) error {
	if b.types == nil || b.types.pkg == nil {
		return nil
	}
	at, waits := b.types.waitsOnCond(b.fset, body)
	if !waits {
		return nil
	}
	declared := ""
	ast.Inspect(body, func(n ast.Node) bool {
		if call, ok := n.(*ast.CallExpr); ok && declared == "" {
			if site, _ := b.resolve(call); site != nil && (site.kind() == Mutex || site.kind() == RWMutex) {
				declared = site.entry.key
			}
		}
		return declared == ""
	})
	if declared == "" {
		return nil
	}
	return fmt.Errorf("%s: Sync declares %s a mutex, and %s; leave the mutex out of Sync and bind its calls to actions", at, declared, condWait)
}

// recognize fills o.Sync from the types of the package that holds file.
// fn is the function as the caller of recognize parsed it, with fset. A
// function a call follows spells its receiver and parameters as the caller
// does, so the keys are read from fn and the types from the typed parse,
// matched by the offset of each call's parenthesis.
func recognize(o *Outline, tf *typedFile, fset *token.FileSet, fn *ast.FuncDecl) {
	o.Untyped = tf.problem
	if tf.pkg == nil {
		return
	}
	tf.index()
	info := tf.pkg.TypesInfo
	_, waits := tf.waitsOnCond(fset, fn.Body)
	shape := tf.shape
	// The function's own receiver and parameters are where the check
	// starts. A function literal's parameters hold whatever its call
	// passed, as the check refuses them.
	own := parameters(fset, fn)
	root := func(obj types.Object, text string) string {
		if v, ok := obj.(*types.Var); ok && v.Kind() == types.ParamVar && !own[declared(tf.pkg.Fset, v.Pos())] {
			return text + " is a parameter of a function the actor runs through a call, which holds whatever the call passed"
		}
		return syncshape.Root(obj, text)
	}
	scope := syncshape.BodyScope(fset, fn.Body, false)
	index := map[string]int{}
	site := func(key string, at ast.Node) *SyncSite {
		i, ok := index[key]
		if !ok {
			i = len(o.Sync)
			index[key] = i
			o.Sync = append(o.Sync, SyncSite{Key: key, Pos: tf.pkg.Fset.Position(at.Pos())})
		}
		return &o.Sync[i]
	}
	// methods records the methods called on each receiver, with the number
	// of arguments, to check them against what the generator models.
	type use struct {
		method string
		args   int
	}
	methods := map[string][]use{}
	conflicts := map[string]bool{}
	// refused gives why a spelling's mutex is not at a fixed place.
	refused := map[string]string{}
	// Function literals count: one called in place runs in this caller, and
	// one a go statement starts runs the same values in another.
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		spelled, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		call := tf.calls[fset.Position(spelled.Lparen).Offset]
		if call == nil {
			return true
		}
		callee := spelling(spelled.Fun)
		if m, ok := tf.method(call); ok {
			if !m.sync {
				return true
			}
			on, ok := ast.Unparen(spelled.Fun).(*ast.SelectorExpr)
			if !ok {
				return true
			}
			key := spelling(on.X)
			s := site(key, call)
			if s.Type != "" && s.Type != m.owner {
				conflicts[key] = true
			}
			s.Type, s.Object = m.owner, m.place.object
			if why := syncshape.FixedFrom(info, ast.Unparen(call.Fun).(*ast.SelectorExpr), root); why != "" && refused[key] == "" {
				refused[key] = why
			}
			if !slices.Contains(s.Calls, callee) {
				s.Calls = append(s.Calls, callee)
			}
			methods[key] = append(methods[key], use{m.name, len(call.Args)})
			return true
		}
		var name *ast.Ident
		switch fun := ast.Unparen(call.Fun).(type) {
		case *ast.Ident:
			name = fun
		case *ast.SelectorExpr:
			name = fun.Sel
		default:
			return true
		}
		switch target := info.Uses[name].(type) {
		case *types.Func:
			// A function of sync/atomic, such as atomic.AddInt64(&n, 1).
			if target.Pkg() != nil && target.Pkg().Path() == "sync/atomic" && target.Signature().Recv() == nil {
				s := site(callee, call)
				s.Type, s.Calls = "atomic function", []string{callee}
			}
		case *types.Var:
			// A variable that holds a function made by sync.OnceFunc,
			// OnceValue or OnceValues, by the same rule the check applies.
			h, why, _ := syncshape.OnceHolder(shape, call.Fun, scope)
			if h == nil && why == "" {
				return true
			}
			s := site(callee, call)
			s.Calls = []string{callee}
			if h != nil {
				s.Type, s.Object = h.Maker, target.Name()
				if h.Local {
					s.Object = "local " + target.Name()
				}
			} else {
				s.Type = "function made by sync.OnceFunc"
				refused[callee] = why
			}
		}
		return true
	})
	kinds := map[string]Kind{"function made by sync.OnceFunc": Once}
	for kind, name := range goType {
		kinds[name] = kind
	}
	for _, maker := range syncshape.Makers {
		kinds["sync."+maker] = Once
	}
	for i := range o.Sync {
		s := &o.Sync[i]
		kind, known := kinds[s.Type]
		switch {
		case conflicts[s.Key]:
			s.Unmodeled = "the value embeds more than one sync type; bind its calls to actions in Calls"
		case !known:
			s.Unmodeled = unrecognized[s.Type]
			if s.Unmodeled == "" {
				s.Unmodeled = "this type has no built-in meaning"
			}
		case refused[s.Key] != "":
			s.Unmodeled = refused[s.Key]
			if !strings.Contains(s.Unmodeled, "bind its calls to actions in Calls") {
				s.Unmodeled += "; only a value at a fixed place has a built-in meaning, so bind its calls to actions in Calls"
			}
		case waits && (kind == Mutex || kind == RWMutex):
			s.Unmodeled = condWait
		default:
			s.Kind = kind
			for _, u := range methods[s.Key] {
				spec, ok := operations[kind][u.method]
				if reason := unmodeled[kind][u.method]; reason != "" {
					s.Kind, s.Unmodeled = "", reason
				} else if !ok || spec.args != u.args {
					s.Kind, s.Unmodeled = "", fmt.Sprintf("%s.%s has no built-in meaning", s.Type, u.method)
				}
			}
		}
	}
	// Drop sites whose calls are all unreachable and mark each
	// reachable call with the key of its modeled sync object.
	bodies := o.bodies()
	reachable := map[string]bool{}
	for _, body := range bodies {
		for i, call := range body.Calls {
			reachable[call.Key] = true
			for _, s := range o.Sync {
				if s.Kind != "" && slices.Contains(s.Calls, call.Key) {
					body.Calls[i].Sync = s.Key
				}
			}
		}
	}
	o.Sync = slices.DeleteFunc(o.Sync, func(s SyncSite) bool {
		return !slices.ContainsFunc(s.Calls, func(call string) bool { return reachable[call] })
	})
	// owner gives the Sync entry whose call a condition or a part of one is,
	// when that call returns a result the branch follows.
	owner := func(key string) string {
		call := resultCall(key)
		if call == nil {
			return ""
		}
		callee := spelling(call.Fun)
		for _, s := range o.Sync {
			if s.Kind == "" || !slices.Contains(s.Calls, callee) {
				continue
			}
			method := callee[strings.LastIndexByte(callee, '.')+1:]
			if operations[s.Kind][method].result {
				return s.Key
			}
		}
		return ""
	}
	// A condition that is the result of a built-in call follows that result,
	// and so does a part of a condition. Neither is offered for binding.
	for _, body := range bodies {
		for i, condition := range body.Conditions {
			body.Conditions[i].Sync = owner(condition.Key)
			body.Conditions[i].Terms = slices.DeleteFunc(condition.Terms, func(term string) bool { return owner(term) != "" })
		}
	}
}
