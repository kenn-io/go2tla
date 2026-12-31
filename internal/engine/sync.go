package go2tla

import (
	"cmp"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"go.kenn.io/go2tla/internal/process"
	"go.kenn.io/go2tla/internal/syncshape"
	"go.kenn.io/go2tla/internal/tla"
	"golang.org/x/tools/go/cfg"
)

// Kind names a Go type whose calls the generator gives a meaning of its own,
// so the contract does not have to describe them.
type Kind string

const (
	// Mutex is a sync.Mutex: Lock, Unlock and TryLock.
	Mutex Kind = "Mutex"
	// RWMutex is a sync.RWMutex: Lock, Unlock, TryLock, RLock, RUnlock and
	// TryRLock. A writer that is waiting holds back new readers, as in Go.
	RWMutex Kind = "RWMutex"
	// Once is a sync.Once: Do. A variable that holds a function made by
	// sync.OnceFunc, OnceValue or OnceValues is a Once too, keyed by its name,
	// and calling it is its Do.
	Once Kind = "Once"
)

// Primitive says that the calls on one Go value mean what the calls on a
// sync type mean. It is the value of a Model.Sync entry. The entry's key is a
// receiver as written, such as "c.mu", and each method called on it is taken
// by its Go name: c.mu.Lock, c.mu.Unlock. The Go types must say the value is
// of the Kind's type.
type Primitive struct {
	// Kind is the built-in Go sync type (Mutex, RWMutex, or Once).
	Kind Kind
	// Name says which object the key means. Entries with one Name are one
	// object, so "r.mu" in a caller and "st.mu" in the function it calls can
	// be the same mutex. Empty means the key.
	Name string
	// ByActor names the object for one actor, when the same expression is a
	// different object for different callers: a lock per request or per key.
	// An actor without an entry uses Name.
	ByActor map[string]string
}

// operation is one method of a Kind.
type operation struct {
	// args is how many arguments the Go method takes.
	args int
	// result reports a bool the caller can branch on.
	result bool
	// runs reports a call that runs a function for one of its callers.
	// Actions bound to the same callee in Model.Calls say what that function
	// does, and run only for that caller.
	runs bool
}

var operations = map[Kind]map[string]operation{
	Mutex: {"Lock": {}, "Unlock": {}, "TryLock": {result: true}},
	RWMutex: {
		"Lock": {}, "Unlock": {}, "TryLock": {result: true},
		"RLock": {}, "RUnlock": {}, "TryRLock": {result: true},
	},
	Once: {"Do": {args: 1, runs: true}},
}

// unmodeled gives the reason a method has no built-in meaning. A call to one
// on a declared value is an error: leaving it out would drop what it does.
var unmodeled = map[Kind]map[string]string{
	Mutex: {
		"RLock":    "a sync.Mutex has no RLock; declare the value as RWMutex",
		"RUnlock":  "a sync.Mutex has no RUnlock; declare the value as RWMutex",
		"TryRLock": "a sync.Mutex has no TryRLock; declare the value as RWMutex",
		"RLocker":  "a sync.Mutex has no RLocker; declare the value as RWMutex",
	},
	RWMutex: {"RLocker": "RLocker returns the read lock as a value, which the generator does not follow"},
}

// object is one modeled mutex or Once.
type object struct {
	kind Kind
	// name is what the test calls it. variable holds its state in GoFlow.
	name, variable string
}

type entry struct {
	Primitive
	key string
	// Shared receivers are grouped once. A local holder gets a
	// different object for each caller at the declaration.
	groups []actorGroup
	// explicit reports a Name or ByActor: the author said which value the
	// key means, and the types do not split it.
	explicit bool
	used     bool
	// local reports a variable of a function that holds a function made by
	// sync.OnceFunc: each call of the function makes its own, so each caller
	// has its own.
	local bool
	// Callers of the same routine share its receiver locations.
	places map[*routineBody][]place
}

// SyncChoiceError is returned by [Generate] and [Check] for a [Model.Sync]
// entry of any [Kind] whose key the Go types place at more than one fixed
// place, such as s.mu on two types. The model cannot tell whether the callers
// share it, and either guess can hide a race, so the entry needs Name for one
// shared value or ByActor for one value per caller. A value not at a fixed
// place, such as a local mutex, is refused with a [*SyncPlaceError] instead; a
// local holding a function made by sync.OnceFunc is each caller's own without
// a choice.
type SyncChoiceError struct {
	// Key is the Model.Sync key. Kind is its Kind. Places describes where
	// the types put the value.
	Key    string
	Kind   Kind
	Places []string
	// Actors are the callers that use it.
	Actors []string
}

func (e *SyncChoiceError) Error() string {
	return fmt.Sprintf("Sync entry %q: the Go types place this %s in %s, and cannot say whether that is one value; give the entry Name if it is one value, or ByActor for one value per caller",
		e.Key, e.Kind, strings.Join(e.Places, " and "))
}

// Report unused entries before asking the author to disambiguate
// values the types place at more than one fixed location.
func (b *builtins) finish(programs []program) (*syncModel, error) {
	if b == nil {
		return nil, nil
	}
	keys := slices.Sorted(maps.Keys(b.entries))
	for _, key := range keys {
		if e := b.entries[key]; !e.used {
			return nil, fmt.Errorf("Sync entry %q matches nothing: no selected function calls a %s method on %s; `go2tla inspect` lists the sync types a function uses", key, e.Kind, key)
		}
	}
	for _, key := range keys {
		e := b.entries[key]
		if len(e.places) == 0 {
			continue
		}
		var keys, places []string
		for _, program := range programs {
			for _, p := range e.places[program.routineBody] {
				if !slices.Contains(keys, p.key) {
					keys = append(keys, p.key)
					places = append(places, p.object)
				}
			}
		}
		if len(keys) < 2 {
			continue
		}
		var actors []string
		for _, program := range programs {
			if len(e.places[program.routineBody]) > 0 {
				actors = append(actors, program.actor)
			}
		}
		return nil, &SyncChoiceError{Key: key, Kind: e.Kind, Places: places, Actors: actors}
	}
	return b.syncModel, nil
}

// variant is an operator's definition for the actors that mean one object.
type variant struct {
	actors string
	body   string
	// writes lists the generated variables body gives a next value.
	writes []string
}

type operator struct {
	name, comment string
	variants      []variant
}

// Only the variables, operators and result names belong to the model.
// The type cache and binding tables can go away before the checker runs.
type syncModel struct {
	objects   []*object
	operators []*operator
	order     []string
}

// builtins resolves Model.Sync calls and builds the corresponding TLA+.
type builtins struct {
	*syncModel
	cache   typeCache
	actors  []string
	entries map[string]*entry
	named   map[string]*object
	defined map[string]*operator
	// registers maps the Go text of a result, a call or a local, to the
	// name it is stored under for each actor.
	registers map[string]string
	// next is the scope of the next body a call runs.
	next scope
	reading
}

// declared gives where a declaration is, as a key two loads of one file
// agree on.
func declared(fset *token.FileSet, pos token.Pos) string {
	position := fset.PositionFor(pos, false)
	file, err := filepath.Abs(position.Filename)
	if err != nil {
		file = position.Filename
	}
	return file + "#" + strconv.Itoa(position.Offset)
}

// reading is what builtins knows about the function body being read. A
// followed call reads its callee in the middle of the caller's body, so the
// walk keeps the caller's reading and puts it back when the callee returns.
type reading struct {
	types   *typedFile
	fset    *token.FileSet
	dead    map[ast.Node]bool
	tracked []*ast.Object // locals that hold a sync result in this call
	body    syncshape.Scope
	scope
}

// A root function can use its own parameters. A method called on its
// receiver sees only that receiver. Inline literals inherit the enclosing
// scope. Declaration positions match across the two parses of the file.
type scope struct {
	params   map[string]bool
	via      string // Follow key that can also run a goroutine's enclosing function
	receiver string // receiver of a followed method
	copied   string // call that copied a value receiver
	outside  string // first call outside the actor's receiver chain
}

func parameters(fset *token.FileSet, fn *ast.FuncDecl) map[string]bool {
	names := map[string]bool{}
	for _, name := range process.NamedFields(fn.Recv, fn.Type.Params) {
		names[declared(fset, name.Pos())] = true
	}
	return names
}

const results = "goResult"

// fatal holds "" until a caller does what stops a Go program, such as
// unlocking a mutex nobody holds. Then it holds Go's message and no step can
// follow, so the checker reports a deadlock that ends at that call.
const fatal = "goFatal"

func newBuiltins(m Model, seen usage) (*builtins, error) {
	if len(m.Sync) == 0 {
		return nil, nil
	}
	b := &builtins{
		syncModel: &syncModel{},
		actors:    m.Actors, entries: map[string]*entry{},
		defined: map[string]*operator{}, registers: map[string]string{},
		named: map[string]*object{}, cache: seen.types,
	}
	kinds := map[string]Kind{}
	// joined lists the keys another entry names: a Name or ByActor of
	// "c.mu" joins that entry, so the types do not split it.
	joined := map[string]bool{}
	for _, p := range m.Sync {
		joined[p.Name] = true
		for _, name := range p.ByActor {
			joined[name] = true
		}
	}
	for _, key := range slices.Sorted(maps.Keys(m.Sync)) {
		p := m.Sync[key]
		_, ok := operations[p.Kind]
		switch {
		case key == "":
			return nil, fmt.Errorf("empty key in Sync")
		case !ok:
			return nil, fmt.Errorf("Sync entry %q: unknown Kind %q", key, p.Kind)
		}
		for actor, name := range p.ByActor {
			if seen.actors[actor] == nil {
				return nil, fmt.Errorf("Sync entry %q: ByActor names unknown actor %q", key, actor)
			}
			if name == "" {
				return nil, fmt.Errorf("Sync entry %q: ByActor gives actor %q an empty name", key, actor)
			}
		}
		e := &entry{Primitive: p, key: key, explicit: p.Name != "" || len(p.ByActor) > 0 || joined[key]}
		if len(p.ByActor) == 0 {
			e.groups = []actorGroup{{name: cmp.Or(p.Name, key)}}
		} else {
			byName := map[string][]string{}
			for _, actor := range m.Actors {
				name := cmp.Or(p.ByActor[actor], p.Name, key)
				if byName[name] == nil {
					e.groups = append(e.groups, actorGroup{name: name})
				}
				byName[name] = append(byName[name], actor)
			}
			if len(e.groups) > 1 {
				for i, g := range e.groups {
					e.groups[i].actors = quoted(byName[g.name])
				}
			}
		}
		for _, g := range e.groups {
			if kind, ok := kinds[g.name]; ok && kind != p.Kind {
				return nil, fmt.Errorf("Sync entry %q: %q is declared both %s and %s", key, g.name, kind, p.Kind)
			}
			kinds[g.name] = p.Kind
		}
		b.entries[key] = e
	}
	return b, nil
}

// Allocate variables on first use, in projection order. Different keys
// can name the same object.
func (b *builtins) variable(kind Kind, name string) string {
	if o := b.named[name]; o != nil {
		return o.variable
	}
	o := &object{kind: kind, name: name, variable: "goSync" + strconv.Itoa(len(b.objects)+1)}
	b.objects = append(b.objects, o)
	b.named[name] = o
	return o.variable
}

// builtinUse is a call that Model.Sync gives a meaning.
type builtinUse struct {
	entry  *entry
	op     string
	spec   operation
	call   *ast.CallExpr
	callee string
	// holder reports a call of a variable that holds a function made by
	// sync.OnceFunc, OnceValue or OnceValues.
	holder bool
	// place is where the types put the receiver, when they do.
	place place
	// kept names where the model keeps the result of this call, for a
	// branch to read. It is empty when the model keeps none.
	kept string
}

func (s *builtinUse) kind() Kind { return s.entry.Kind }

// label names the operation in a counterexample: "Mutex.Lock".
func (s *builtinUse) label() string { return string(s.kind()) + "." + s.op }

// resolve returns the meaning Model.Sync gives call, or nil.
func (b *builtins) resolve(call *ast.CallExpr) (*builtinUse, error) {
	if b == nil {
		return nil, nil
	}
	callee := spelling(call.Fun)
	// A variable declared Once that holds a function made by sync.OnceFunc:
	// calling it is its Do.
	// (cleanup)() is keyed as inspect spells it, or as cleanup.
	fun := ast.Unparen(call.Fun)
	e := b.entries[callee]
	if e == nil && fun != call.Fun {
		e = b.entries[spelling(fun)]
	}
	if e != nil && e.Kind == Once {
		return &builtinUse{entry: e, op: "Do", spec: operation{runs: true}, call: call, callee: callee, holder: true}, nil
	}
	// (s.mu.Unlock)() calls what s.mu.Unlock() does.
	sel, ok := fun.(*ast.SelectorExpr)
	if !ok {
		return nil, nil
	}
	e = b.entries[spelling(sel.X)]
	if e == nil {
		return nil, nil
	}
	method := sel.Sel.Name
	spec, ok := operations[e.Kind][method]
	if !ok {
		if reason, ok := unmodeled[e.Kind][method]; ok {
			return nil, fmt.Errorf("%s: %s is declared %s in Sync, and %s", callee, e.key, e.Kind, reason)
		}
		// Not a method of the sync type: the value embeds it.
		return nil, nil
	}
	if len(call.Args) != spec.args {
		return nil, fmt.Errorf("%s is called with %d arguments, but %s takes %d, so %s is not a %s; leave it out of Sync and bind its calls to actions in Calls",
			callee, len(call.Args), string(e.Kind)+"."+method, spec.args, e.key, e.Kind)
	}
	return &builtinUse{entry: e, op: method, spec: spec, call: call, callee: callee}, nil
}

// A call that changes its object must be a step of its own.
func (b *builtins) at(ops *operands) (*builtinUse, error) {
	if b == nil {
		return nil, nil
	}
	var found *builtinUse
	for _, call := range ops.calls {
		site, err := b.resolve(call)
		if err != nil {
			return nil, err
		}
		if site == nil {
			if err := b.foreign(call); err != nil {
				return nil, err
			}
			continue
		}
		if err := b.confirm(site); err != nil {
			return nil, err
		}
		site.entry.used = true
		if call != ops.direct {
			return nil, &SyncPlaceError{Key: site.entry.key, message: fmt.Sprintf("%s (%s) must be a whole statement, the single value assigned or returned, or a whole condition; otherwise leave %s out of Sync and bind its calls to actions in Calls", site.callee, site.label(), site.entry.key)}
		}
		found = site
	}
	return found, nil
}

// register returns the name the result with this Go text is stored under: the
// text of a call that is a condition, or the name of a local.
func (b *builtins) register(text string) string {
	name, ok := b.registers[text]
	if !ok {
		name = fmt.Sprintf("r%d", len(b.order)+1)
		b.registers[text] = name
		b.order = append(b.order, name)
	}
	return name
}

// local returns the register of a local that holds a result. A local is
// known by its declaration, so a followed function's local of the same name
// keeps a register of its own.
func (b *builtins) local(obj *ast.Object) string {
	return b.register(obj.Name + " declared at " + b.fset.PositionFor(obj.Pos(), false).String())
}

// stored is the TLA+ expression that reads a register for the running actor.
func stored(register string) string {
	return results + "[self][" + strconv.Quote(register) + "]"
}

// conditions returns own, the Conditions that hold in body, with the results
// of body's built-in calls added, so a branch on one follows what the call
// returned. A lock attempt is a step, and the branch reads the result that
// step stored.
func (b *builtins) conditions(own map[string]string, f *frame, graph *cfg.CFG, entered bool) (map[string]string, error) {
	body := f.body
	b.types, b.fset = b.cache.load(f.file), f.fset
	b.body = syncshape.BodyScope(f.fset, body, entered)
	if entered {
		b.scope, b.next = b.next, scope{}
	}
	if err := b.writes(f.fset, body); err != nil {
		return nil, err
	}
	// Statements that never run add no evidence of where a value lives.
	b.dead = deadNodes(graph)
	if err := b.condWait(body); err != nil {
		return nil, err
	}
	bound := maps.Clone(own)
	if bound == nil {
		bound = map[string]string{}
	}
	var err error
	ast.Inspect(body, func(n ast.Node) bool {
		if _, ok := n.(*ast.FuncLit); ok || err != nil || b.dead[n] {
			return false
		}
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		site, _ := b.resolve(call) // at reports a call that cannot be resolved
		if site == nil || !site.spec.result {
			return true
		}
		_ = b.confirm(site) // for its place; at reports a wrong type
		key := spelling(call)
		for _, written := range slices.Sorted(maps.Keys(own)) {
			if test := resultCall(written); test != nil && spelling(test) == key {
				err = fmt.Errorf("condition %q is bound in Conditions, but Sync already gives it the result of %s", written, site.label())
				return false
			}
		}
		bound[key] = stored(b.register(key))
		return true
	})
	if err != nil {
		return nil, err
	}
	b.tracked = b.locals(body)
	for _, local := range b.tracked {
		// A key the author bound keeps its meaning.
		if _, ok := own[local.Name]; !ok {
			bound[local.Name] = stored(b.local(local))
		}
	}
	return bound, nil
}

// resultCall returns the call a condition key tests: the f() of "f()",
// "!f()" and "x := g(); !f()". It is nil for any other key.
func resultCall(key string) *ast.CallExpr {
	expr, err := parser.ParseExpr(key)
	if err != nil {
		if i := strings.LastIndex(key, "; "); i >= 0 {
			expr, err = parser.ParseExpr(key[i+2:])
		}
		if err != nil {
			return nil
		}
	}
	call, _ := process.DirectCall(expr).(*ast.CallExpr)
	return call
}

// A result can be tracked only when the whole write stores it
// in one named variable. The scan and the emitted step must agree.
func resultTarget(n ast.Node) *ast.Ident {
	switch x := n.(type) {
	case *ast.AssignStmt:
		if len(x.Lhs) == 1 && (x.Tok == token.ASSIGN || x.Tok == token.DEFINE) {
			id, _ := ast.Unparen(x.Lhs[0]).(*ast.Ident)
			return id
		}
	case *ast.ValueSpec:
		if len(x.Names) == 1 {
			return x.Names[0]
		}
	}
	return nil
}

// locals returns the local variables of fn that hold the result of a built-in
// call and nothing else, and whose name means no other variable in fn. A
// branch on such a name can follow the result. Any other local is left
// unbound, so a branch on it is explored both ways.
func (b *builtins) locals(body *ast.BlockStmt) []*ast.Object {
	var candidates []*ast.Object
	spoiled := map[*ast.Object]bool{}
	names := map[string]*ast.Object{}
	written := func(e, value ast.Expr) {
		id, ok := ast.Unparen(e).(*ast.Ident)
		if !ok || id.Obj == nil {
			return
		}
		if call, ok := value.(*ast.CallExpr); ok {
			if site, _ := b.resolve(call); site != nil && site.spec.result {
				if !slices.Contains(candidates, id.Obj) {
					candidates = append(candidates, id.Obj)
				}
				return
			}
		}
		spoiled[id.Obj] = true
	}
	var walk func(n ast.Node, closure bool)
	walk = func(n ast.Node, closure bool) {
		ast.Inspect(n, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.FuncLit:
				if !closure {
					walk(x.Body, true)
					return false
				}
			case *ast.SelectorExpr:
				// The name after the dot is a field or method, not a variable.
				walk(x.X, closure)
				return false
			case *ast.KeyValueExpr:
				// A key without a declaration is a field name.
				if id, ok := x.Key.(*ast.Ident); ok && id.Obj == nil {
					walk(x.Value, closure)
					return false
				}
			case *ast.Ident:
				if prev, seen := names[x.Name]; seen && prev != x.Obj {
					names[x.Name] = nil // shadowed
				} else {
					names[x.Name] = x.Obj
				}
			case *ast.AssignStmt, *ast.ValueSpec:
				// A bare declaration also writes its zero value.
				if id := resultTarget(n); id != nil && !closure {
					written(id, process.DirectCall(n))
					break
				}
				for binding := range process.Bindings(n) {
					written(binding.Dst, nil)
				}
			case *ast.IncDecStmt, *ast.RangeStmt:
				for _, target := range process.Targets(n) {
					written(target, nil)
				}
			case *ast.UnaryExpr:
				// A variable whose address is taken can change anywhere.
				if x.Op == token.AND {
					written(x.X, nil)
				}
			}
			return true
		})
	}
	walk(body, false)
	// Parameters, named results and captured or package variables
	// can all receive values from outside this body.
	return slices.DeleteFunc(candidates, func(o *ast.Object) bool {
		if spoiled[o] || names[o.Name] != o {
			return true
		}
		switch decl := o.Decl.(type) {
		case *ast.AssignStmt, *ast.ValueSpec:
			node := decl.(ast.Node)
			return node.Pos() < body.Pos() || node.End() > body.End()
		}
		return true
	})
}

type actorGroup struct {
	name, variable string
	actors         string // quoted set, empty when all actors share the object
}

func (b *builtins) groups(e *entry, p place) []actorGroup {
	groups := e.groups
	if e.local {
		groups = make([]actorGroup, len(b.actors))
		for i, actor := range b.actors {
			groups[i].name = p.object + " of " + actor
			if len(groups) > 1 {
				groups[i].actors = "{" + strconv.Quote(actor) + "}"
			}
		}
	}
	if groups[0].variable == "" {
		for i, g := range groups {
			groups[i].variable = b.variable(e.Kind, g.name)
		}
	}
	return groups
}

func quoted(actors []string) string {
	names := make([]string, len(actors))
	for i, a := range actors {
		names[i] = strconv.Quote(a)
	}
	return "{" + strings.Join(names, ", ") + "}"
}

// syncExpr writes an expression over the variable of the object self means.
func syncExpr(groups []actorGroup, f func(v string) string) string {
	if len(groups) == 1 {
		return f(groups[0].variable)
	}
	var arms []string
	for _, g := range groups {
		arms = append(arms, fmt.Sprintf(`self \in %s -> (%s)`, g.actors, f(g.variable)))
	}
	return "(CASE " + strings.Join(arms, " [] ") + ")"
}

// operator defines an action on the object self means and returns its name.
// body gives the action for one variable and names what else it writes.
func (b *builtins) operator(groups []actorGroup, comment string, body func(v string) (text string, writes []string)) string {
	op := &operator{comment: comment, variants: make([]variant, 0, len(groups))}
	var key strings.Builder
	for _, g := range groups {
		text, writes := body(g.variable)
		op.variants = append(op.variants, variant{actors: g.actors, body: text, writes: writes})
		key.WriteString(g.actors)
		key.WriteByte(0)
		key.WriteString(text)
		key.WriteByte(0)
	}
	if known, ok := b.defined[key.String()]; ok {
		return known.name
	}
	op.name = fmt.Sprintf("GoSyncOp%d", len(b.operators)+1)
	b.defined[key.String()] = op
	b.operators = append(b.operators, op)
	return op.name
}

func (b *syncModel) builtin(name string) bool {
	return b != nil && slices.ContainsFunc(b.operators, func(op *operator) bool { return op.name == name })
}

// emit adds the steps of the built-in call at n. actions are what Model.Calls
// binds to the same callee: the work of the function a Do call runs.
// A deferred call adds no step here. Its one action is returned, for the
// caller to register with the function's other deferred calls.
func (b *builtins) emit(st *cursor, site *builtinUse, n ast.Node, actions []string) (deferred string, err error) {
	e, callee, label := site.entry, site.callee, site.label()
	described := callee + " / " + label
	if len(actions) > 0 && !site.spec.runs {
		return "", fmt.Errorf("%s has the meaning of %s from Sync and is also bound in Calls; remove one", callee, label)
	}
	for _, action := range actions {
		if !tla.Name(action) {
			return "", fmt.Errorf("invalid TLA+ operator %q", action)
		}
	}

	// A result is kept when the caller can branch on it: the call is the
	// condition itself, or its value goes to a local that holds nothing else.
	register := ""
	if site.spec.result {
		if _, condition := n.(ast.Expr); condition {
			register = b.register(spelling(site.call))
		} else if id := resultTarget(n); id != nil && slices.Contains(b.tracked, id.Obj) {
			register = b.local(id.Obj)
		}
	}
	site.kept = register
	// keep is the conjunct that stores a result, or nothing when no branch
	// can read it.
	keep := func(result string) string {
		if register == "" {
			return ""
		}
		return fmt.Sprintf(" /\\ %[1]s' = [%[1]s EXCEPT ![self][%[2]s] = (%[3]s)]", results, strconv.Quote(register), result)
	}
	// A receiver may be ambiguous across callers. Record the location
	// once for this routine, before expanding its steps and actor groups.
	if p := site.place; !e.explicit && !e.local && p.key != "" {
		if e.places == nil {
			e.places = make(map[*routineBody][]place)
		}
		if !slices.Contains(e.places[st.p], p) {
			e.places[st.p] = append(e.places[st.p], p)
		}
	}
	groups := b.groups(e, site.place)
	// define makes an action that changes the object and keeps the result.
	define := func(comment string, body func(v string) string) string {
		return b.operator(groups, comment, func(v string) (string, []string) {
			writes := []string{v}
			if register != "" {
				writes = append(writes, results)
			}
			return body(v), writes
		})
	}
	// release makes an unlock: when allowed holds it frees the object as
	// body says, and otherwise it does what Go does with the call. Go stops
	// the program for the misuse in message, so the model stops too.
	release := func(comment, allowed, message string, body func(v string) string) string {
		return b.operator(groups, comment, func(v string) (string, []string) {
			ok := strings.ReplaceAll(allowed, "@", v)
			// One line in parentheses: a bulleted list would depend on the
			// column the operator puts it at.
			return fmt.Sprintf("((%s /\\ %s /\\ UNCHANGED %s) \\/ (~(%s) /\\ %s' = %s /\\ UNCHANGED %s))", ok, body(v), fatal, ok, fatal, strconv.Quote(message), v), []string{v, fatal}
		})
	}
	_, isDeferred := n.(*ast.DeferStmt)
	if isDeferred && (site.spec.runs || label == "RWMutex.Lock") {
		return "", &SyncPlaceError{Key: e.key, message: fmt.Sprintf("a deferred %s is not supported: it takes more than one step; leave %s out of Sync and bind its calls to actions in Calls", label, e.key)}
	}

	var effect string
	switch label {
	case "Mutex.Lock":
		effect = define(described, func(v string) string {
			return fmt.Sprintf(`%[1]s = "" /\ %[1]s' = self`, v)
		})
	case "Mutex.Unlock":
		effect = release(described, `@ /= ""`, "sync: unlock of unlocked mutex", func(v string) string {
			return v + `' = ""`
		})
	case "Mutex.TryLock":
		effect = define(described, func(v string) string {
			return fmt.Sprintf(`%[1]s' = (IF %[1]s = "" THEN self ELSE %[1]s)`, v) + keep(v+` = ""`)
		})
	case "RWMutex.Lock":
		// Go's Lock first shuts out other writers and new readers, then
		// waits for the readers that hold the lock to leave.
		st.then(define(described+" (shuts out new readers)", func(v string) string {
			return fmt.Sprintf(`%[1]s.writer = "" /\ %[1]s' = [%[1]s EXCEPT !.writer = self, !.waiting = TRUE]`, v)
		}), described+" (shuts out new readers)")
		described += " (the readers have left)"
		effect = define(described, func(v string) string {
			return fmt.Sprintf(`%[1]s.writer = self /\ %[1]s.waiting /\ %[1]s.readers = 0 /\ %[1]s' = [%[1]s EXCEPT !.waiting = FALSE]`, v)
		})
	case "RWMutex.Unlock":
		// Go stops a program that unlocks an RWMutex no writer holds. While
		// the writer still waits for readers, Go goes on, but that writer is
		// never woken: the readers' RUnlock no longer looks for it.
		effect = b.operator(groups, described, func(v string) (string, []string) {
			return fmt.Sprintf("((%[1]s.writer /= \"\" /\\ ~%[1]s.waiting /\\ %[1]s' = [%[1]s EXCEPT !.writer = \"\"] /\\ UNCHANGED %[2]s)"+
				" \\/ (%[1]s.writer = \"\" /\\ %[2]s' = %[3]s /\\ UNCHANGED %[1]s)"+
				" \\/ (%[1]s.waiting /\\ %[2]s' = %[4]s /\\ UNCHANGED %[1]s))",
				v, fatal, strconv.Quote("sync: Unlock of unlocked RWMutex"), strconv.Quote("Unlock of an RWMutex whose writer still waits for readers; that writer then waits for ever")), []string{v, fatal}
		})
	case "RWMutex.TryLock":
		effect = define(described, func(v string) string {
			free := fmt.Sprintf(`%[1]s.writer = "" /\ %[1]s.readers = 0`, v)
			return fmt.Sprintf(`%[1]s' = (IF %[2]s THEN [%[1]s EXCEPT !.writer = self] ELSE %[1]s)`, v, free) + keep(free)
		})
	case "RWMutex.RLock":
		effect = define(described, func(v string) string {
			return fmt.Sprintf(`%[1]s.writer = "" /\ %[1]s' = [%[1]s EXCEPT !.readers = @ + 1]`, v)
		})
	case "RWMutex.RUnlock":
		effect = release(described, `@.readers > 0`, "sync: RUnlock of unlocked RWMutex", func(v string) string {
			return fmt.Sprintf(`%[1]s' = [%[1]s EXCEPT !.readers = @ - 1]`, v)
		})
	case "RWMutex.TryRLock":
		effect = define(described, func(v string) string {
			free := v + `.writer = ""`
			return fmt.Sprintf(`%[1]s' = (IF %[2]s THEN [%[1]s EXCEPT !.readers = @ + 1] ELSE %[1]s)`, v, free) + keep(free)
		})
	case "Once.Do":
		// The first caller runs the function. One that arrives while it runs
		// waits, and one that arrives after it returned goes on at once.
		start, done := st.current, st.fresh()
		st.edge(start, done, syncExpr(groups, func(v string) string { return v + ".done" }), "", described+" (already done)")
		st.then(define(described+" (runs the function)", func(v string) string {
			return fmt.Sprintf(`~%[1]s.done /\ %[1]s.running = "" /\ %[1]s' = [%[1]s EXCEPT !.running = self]`, v)
		}), described+" (runs the function)")
		for _, action := range actions {
			st.then(action, callee+" / "+action)
		}
		st.edge(st.current, done, "", define(described+" (the function returned)", func(v string) string {
			return fmt.Sprintf(`%s' = [running |-> "", done |-> TRUE]`, v)
		}), described+" (the function returned)")
		st.current = done
		return "", nil
	default:
		return "", fmt.Errorf("%s has no built-in meaning", label)
	}

	if isDeferred {
		return effect, nil
	}
	st.then(effect, described)
	return "", nil
}

// initial is the state of an object no caller has touched: Go's zero value.
func initial(kind Kind) string {
	switch kind {
	case RWMutex:
		return `[writer |-> "", waiting |-> FALSE, readers |-> 0]`
	case Once:
		return `[running |-> "", done |-> FALSE]`
	}
	return `""`
}

// variables lists what the generated module adds for Sync, in a fixed order.
func (b *syncModel) variables() []string {
	if b == nil {
		return nil
	}
	var all []string
	for _, o := range b.objects {
		all = append(all, o.variable)
	}
	if len(b.order) > 0 {
		all = append(all, results)
	}
	return append(all, fatal)
}

// extends names the modules the generated module needs for Sync: the one
// that declares its variables, and the standard module the reader count of an
// RWMutex needs.
func (b *syncModel) extends() string {
	if b == nil {
		return ""
	}
	if slices.ContainsFunc(b.objects, func(o *object) bool { return o.kind == RWMutex }) {
		return ", " + syncModule + ", Naturals"
	}
	return ", " + syncModule
}

// syncModule declares the variables Sync adds. It is a module of its own so
// that a contract can extend it and read them: the generated module extends
// the contract, and a module cannot see what extends it.
const syncModule = "GoSync"

func (b *syncModel) companion() companionModule {
	if b == nil {
		return companionModule{}
	}
	return companionModule{name: syncModule + ".tla", source: b.module}
}

// module is the text of GoSync.tla.
func (b *syncModel) module() string {
	var text strings.Builder
	fmt.Fprintf(&text, "---- MODULE %s ----\n", syncModule)
	text.WriteString("\\* Generated from Model.Sync. It holds the state of each declared value. A\n\\* contract that extends this module can read that state, and must not\n\\* change it.\n")
	fmt.Fprintf(&text, "VARIABLES %s\n", strings.Join(b.variables(), ", "))
	text.WriteString("\\* The state of the value a test names, as in GoSyncState(\"c.mu\").\nGoSyncState(name) ==\n")
	for i, o := range b.objects {
		lead := "  CASE"
		if i > 0 {
			lead = "    []"
		}
		fmt.Fprintf(&text, "%s name = %s -> %s\n", lead, strconv.Quote(o.name), o.variable)
	}
	text.WriteString("====\n")
	return text.String()
}

// init is the rest of GoInit.
func (b *syncModel) init() string {
	if b == nil {
		return ""
	}
	var text strings.Builder
	for _, o := range b.objects {
		fmt.Fprintf(&text, "          /\\ %s = %s\n", o.variable, initial(o.kind))
	}
	if len(b.order) > 0 {
		fmt.Fprintf(&text, "          /\\ %s = [goActor \\in GoActors |-> [goOf \\in %s |-> FALSE]]\n", results, quoted(b.order))
	}
	fmt.Fprintf(&text, "          /\\ %s = \"\"\n", fatal)
	return text.String()
}

// definitions is the tuple of the added variables and the operators that
// work on them. Each operator says what happens to the contract's variables
// and to every other added variable, so the contract never has to.
func (b *syncModel) definitions() string {
	if b == nil {
		return ""
	}
	var text strings.Builder
	for _, o := range b.objects {
		fmt.Fprintf(&text, "\\* %s is the %s %s\n", o.variable, o.kind, oneLine(o.name))
	}
	all := b.variables()
	fmt.Fprintf(&text, "goSync == <<%s>>\n", strings.Join(all, ", "))
	for _, op := range b.operators {
		fmt.Fprintf(&text, "\\* %s\n%s(self) ==\n", oneLine(op.comment), op.name)
		for _, v := range op.variants {
			rest := []string{"vars"}
			for _, name := range all {
				if !slices.Contains(v.writes, name) {
					rest = append(rest, name)
				}
			}
			frame := fmt.Sprintf("UNCHANGED <<%s>>", strings.Join(rest, ", "))
			if v.actors == "" {
				fmt.Fprintf(&text, "  /\\ %s\n  /\\ %s\n", v.body, frame)
			} else {
				fmt.Fprintf(&text, "  \\/ /\\ self \\in %s\n     /\\ %s\n     /\\ %s\n", v.actors, v.body, frame)
			}
		}
	}
	return text.String()
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// readable gives a checker state with each added variable under the name the
// test gave its object, such as "c.mu".
func (b *syncModel) readable(state map[string]string) map[string]string {
	if b == nil || state == nil {
		return state
	}
	shown := maps.Clone(state)
	// Go's message, once a caller stops the program.
	if message, ok := shown[fatal]; ok {
		delete(shown, fatal)
		shown["fatal error"] = message
	}
	for _, o := range b.objects {
		value, ok := state[o.variable]
		// A contract variable of the same name keeps it.
		if _, taken := state[o.name]; ok && !taken {
			delete(shown, o.variable)
			shown[o.name] = value
		}
	}
	return shown
}
