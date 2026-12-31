package go2tla

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"go/ast"
	"go/format"
	"go/token"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"go.kenn.io/go2tla/internal/process"
	"go.kenn.io/go2tla/internal/tla"
	"golang.org/x/tools/go/cfg"
)

// Model annotates Go control flow and binds selected calls, assignments,
// conditions, channel operations, goroutines, and sync primitives to a
// hand-written TLA+ contract. Use it when a [Scenario] cannot read the code
// under check.
//
// Bindings in Calls, Follow, Assigns, Conditions, Sends, Receives, Closes, and
// Go are shared across every selected function and matched by spelling. To
// limit a key to one function, prefix it with that function's name and a colon,
// as in "Resolver.reserve: ok"; that scoped entry takes precedence over the
// plain key inside that function. Unbound branches explore both outcomes;
// unbound calls and assignments leave the contract state unchanged.
type Model struct {
	// File is the Go source file holding the modeled function. Function names
	// that function (or "Type.method" / "(*Type).method" when several types
	// share the method name). An empty Function selects the single function
	// marked //tla:process in File.
	File, Function string
	// Actors lists the unique, non-empty names of the concurrent callers. Each
	// actor executes its function once.
	Actors []string
	// Processes assigns a different Process to named actors, such as a
	// launch racing a deletion. Actors without an entry run File and Function.
	// Each bound call and assignment must appear in at least one selected
	// function.
	Processes map[string]Process
	// Calls binds a Go callee, as written in source, to one or more TLA+
	// actions taking self. Unbound calls leave the modeled state unchanged.
	Calls map[string][]string
	// Follow maps a call as written to the function it runs, such as
	// "r.reserve": "Resolver.reserve", so the actor steps through that
	// function at the call site. The target is looked up in the caller's file
	// or sibling Go files, or in another file as
	// "path/file.go:Resolver.reserve". Function literals called in place are
	// always followed. Inside a followed function, its receiver and parameters
	// are spelled as the caller passed them.
	Follow map[string]string
	// Assigns binds a left-hand target as written (such as "c.loaded") or a
	// whole assignment statement to actions that run on =, operator
	// assignments, :=, ++, --, var declarations with a value, and range
	// assignments. Code that changes shared state by assignment under a lock
	// needs an entry here, because an unbound assignment changes nothing in
	// the model.
	Assigns map[string][]string
	// Conditions binds formatted Go branch or loop conditions to TLA+
	// predicates over contract variables and self. Unbound branches explore
	// both outcomes.
	Conditions map[string]string
	// Sends binds a channel expression as written to actions that run on a
	// send. The first action determines when the send is enabled, so the actor
	// waits while it is disabled. Unbound channel operations never wait and
	// change nothing.
	Sends map[string][]string
	// Receives binds a channel expression as written (or "range ch" for a
	// range loop over a channel, receiving once per turn) to actions that run
	// on a receive. The first action determines when the receive is enabled.
	// In a select, any enabled bound case can run, and default runs only when
	// no bound case is enabled.
	Receives map[string][]string
	// Closes binds a channel expression as written to actions that run on
	// close(ch).
	Closes map[string][]string
	// Go binds a go statement's callee as written (or "func" for a function
	// literal, whose body the actors run) to the actors it starts. Those
	// actors stay idle until the statement runs, and each execution starts the
	// next idle one; named callees get their function from Processes. An empty
	// list states that the go statement starts nothing modeled. Leaving a go
	// statement unbound is an error wrapping ErrUnboundGo when its callee
	// may run code of this package or its literal does bound work; any other
	// unbound go statement starts nothing.
	Go map[string][]string
	// Sync maps a Go sync value as written (such as "c.mu") to a Primitive
	// so the generator supplies Go's semantics in separate state without
	// mentioning it in the contract. Unlisted values keep the default rule:
	// their calls change nothing unless bound.
	Sync map[string]Primitive
}

// Process selects the Go function one actor in [Model.Processes] executes.
type Process struct {
	// File is the Go source file. Function selects the function in File, or
	// the single function marked //tla:process when empty.
	File, Function string
}

func (m Model) process(actor string) Process {
	if p, ok := m.Processes[actor]; ok {
		return p
	}
	return Process{File: m.File, Function: m.Function}
}

// routine is the code one actor runs: a function, or the function literal a
// go statement in that function starts. A literal's byte offset stays
// the same when the file is parsed with a different set of siblings.
type routine struct {
	Process
	offset int // zero for the declared function
}

// A projection owns the syntax it edits. A source file can share its
// type check with other files in the same build of the package.
type sources struct {
	byPath  map[string]*checked
	targets map[string]bool // possible entry points and followed functions
	follow  bool            // a bare Follow selector can reach sibling files
	mode    projectionMode
}

// lookup finds the declaration a selector names. A selector is a function
// name, or "Type.method" or "(*Type).method" to pick one method when several
// types in the file share the name. An empty selector picks the single
// function marked //tla:process.
func (files sources) lookup(path, selector string) (*checked, *ast.FuncDecl, error) {
	src := files.byPath[path]
	if src == nil {
		var err error
		src, err = parseFresh(context.Background(), path, &files)
		if err != nil {
			return nil, nil, err
		}
		if files.byPath != nil {
			files.byPath[path] = src
		}
	}
	fn, err := find(src.file, path, selector)
	return src, fn, err
}

func find(file *ast.File, path, selector string) (*ast.FuncDecl, error) {
	found := matches(file, selector)
	switch {
	case len(found) == 0 && selector == "":
		return nil, fmt.Errorf("%s: no function is marked //tla:process; set Function to the function to model", path)
	case len(found) == 0:
		return nil, fmt.Errorf("%s: no function %q", path, selector)
	case len(found) > 1:
		var names []string
		for _, fn := range found {
			names = append(names, strconv.Quote(Selector(fn)))
		}
		return nil, fmt.Errorf("%s: function %q is ambiguous; set Function to one of %s", path, selector, strings.Join(names, ", "))
	case found[0].Body == nil:
		return nil, fmt.Errorf("%s: function %q has no Go body", path, selector)
	}
	return found[0], nil
}

// matches lists the declarations in file that selector could name.
func matches(file *ast.File, selector string) []*ast.FuncDecl {
	receiver, name := "", selector
	if i := strings.LastIndexByte(selector, '.'); i >= 0 {
		receiver, name = strings.Trim(selector[:i], "(*)"), selector[i+1:]
	}
	var found []*ast.FuncDecl
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok {
			continue
		}
		if selector == "" && process.Marked(fn) ||
			selector != "" && fn.Name.Name == name && (receiver == "" || receiver == process.Receiver(fn)) {
			found = append(found, fn)
		}
	}
	if receiver == "" {
		return plain(found, func(fn *ast.FuncDecl) *ast.FuncDecl { return fn })
	}
	return found
}

// plain narrows the declarations a bare name matched. A function and a method
// may share a name, and the bare name is the function.
func plain[T any](found []T, decl func(T) *ast.FuncDecl) []T {
	if len(found) < 2 {
		return found
	}
	functions := slices.DeleteFunc(slices.Clone(found), func(f T) bool { return decl(f).Recv != nil })
	if len(functions) == 1 {
		return functions
	}
	return found
}

// Selector returns the [Model.Function] value that names fn within its file,
// for tooling that builds or inspects a [Model].
func Selector(fn *ast.FuncDecl) string {
	if r := process.Receiver(fn); r != "" {
		return r + "." + fn.Name.Name
	}
	return fn.Name.Name
}

func spelling(n ast.Node) string {
	switch x := n.(type) {
	case *ast.Ident:
		return x.Name
	case *ast.SelectorExpr:
		if id, ok := x.X.(*ast.Ident); ok {
			return id.Name + "." + x.Sel.Name
		}
	}
	var b bytes.Buffer
	if err := format.Node(&b, token.NewFileSet(), n); err != nil {
		panic(err)
	} // parsed Go AST
	return b.String()
}

// deadNodes lists the statements the generator leaves out of a body.
func deadNodes(graph *cfg.CFG) map[ast.Node]bool {
	dead := map[ast.Node]bool{}
	for _, block := range graph.Blocks {
		if !block.Live {
			for _, n := range block.Nodes {
				dead[n] = true
			}
		}
	}
	return dead
}

// controlFlow recovers source structure the CFG splits among blocks.
// Inspect and the generator use the same keys for conditions and cases.
type controlFlow struct {
	ifKey map[ast.Expr]string
	cases map[*ast.CaseClause]*switchCase
	// Select headers are evaluated before the branch, but their sends
	// and receives happen only in the chosen case.
	selectOf map[ast.Node]*ast.SelectStmt
	// The CFG puts the default body after the last non-default case.
	defaultAfter map[*ast.CommClause]bool
	// A defer runs once per trip of each enclosing loop, outermost first.
	looped map[ast.Node][]ast.Stmt
}

// A tagged switch compares values in order, but a fallthrough can
// reach the body before the graph has visited all its comparisons.
type switchCase struct {
	sw     *ast.SwitchStmt
	tag    string
	steps  []int
	values int
}

func (c *controlFlow) caseBody(b *cfg.Block) *switchCase {
	if b.Kind != cfg.KindSwitchCaseBody {
		return nil
	}
	return c.cases[b.Stmt.(*ast.CaseClause)]
}

func caseKey(tag string, e ast.Expr) string { return tag + " == " + spelling(e) }

func ifKey(init ast.Stmt, cond ast.Expr) string {
	if init == nil {
		return spelling(cond)
	}
	return spelling(init) + "; " + spelling(cond)
}

func (c *controlFlow) index(body *ast.BlockStmt) {
	ast.PreorderStack(body, nil, func(n ast.Node, stack []ast.Node) bool {
		switch s := n.(type) {
		case *ast.FuncLit:
			return false // the caller indexes a literal only if it runs
		case *ast.IfStmt:
			if s.Init != nil {
				if c.ifKey == nil {
					c.ifKey = map[ast.Expr]string{}
				}
				c.ifKey[s.Cond] = ifKey(s.Init, s.Cond)
			}
		case *ast.SwitchStmt:
			if s.Tag == nil {
				break // each case already names a condition
			}
			if c.cases == nil {
				c.cases = make(map[*ast.CaseClause]*switchCase, len(s.Body.List))
			}
			tag := spelling(s.Tag)
			entries := make([]switchCase, len(s.Body.List))
			for i, stmt := range s.Body.List {
				entries[i] = switchCase{sw: s, tag: tag}
				c.cases[stmt.(*ast.CaseClause)] = &entries[i]
			}
		case *ast.SelectStmt:
			var last *ast.CommClause
			var hasDefault bool
			for _, stmt := range s.Body.List {
				clause := stmt.(*ast.CommClause)
				if clause.Comm == nil {
					hasDefault = true
					continue
				}
				if c.selectOf == nil {
					c.selectOf = map[ast.Node]*ast.SelectStmt{}
				}
				c.selectOf[clause.Comm] = s
				last = clause
			}
			if hasDefault && last != nil {
				if c.defaultAfter == nil {
					c.defaultAfter = map[*ast.CommClause]bool{}
				}
				c.defaultAfter[last] = true
			}
		case *ast.DeferStmt:
			for _, parent := range stack {
				switch parent.(type) {
				case *ast.ForStmt, *ast.RangeStmt:
					if c.looped == nil {
						c.looped = map[ast.Node][]ast.Stmt{}
					}
					c.looped[s] = append(c.looped[s], parent.(ast.Stmt))
				}
			}
		}
		return true
	})
}

func rangeKey(loop *ast.RangeStmt) string { return "range " + spelling(loop.X) }

// statementKey is the Model.Assigns key for a whole assignment, such as
// "l, ok := p.leases[id]". It picks out one assignment when its left side is
// spelled like another variable's.
func statementKey(n ast.Node) string {
	switch n.(type) {
	case *ast.AssignStmt, *ast.IncDecStmt:
		return spelling(n)
	}
	return ""
}

func (m Model) project(mode projectionMode) (projection, error) {
	return m.projectUsing(m.usage(mode))
}

func (m Model) projectUsing(seen usage) (projection, error) {
	if len(m.Actors) == 0 {
		return projection{}, fmt.Errorf("specify at least one actor")
	}
	programs := make([]program, len(m.Actors))
	actors := make(map[string]*program, len(m.Actors))
	for i, a := range m.Actors {
		if _, duplicate := actors[a]; a == "" || duplicate {
			return projection{}, fmt.Errorf("empty or duplicate actor %q", a)
		}
		programs[i].actor = a
		actors[a] = &programs[i]
	}
	for a := range m.Processes {
		if _, ok := actors[a]; !ok {
			return projection{}, fmt.Errorf("process for unknown actor %q", a)
		}
	}
	// An empty key is never what the source spells, and matched branches
	// that have no key of their own.
	if _, ok := m.Calls[""]; ok {
		return projection{}, fmt.Errorf("empty key in Calls")
	}
	if _, ok := m.Follow[""]; ok {
		return projection{}, fmt.Errorf("empty key in Follow")
	}
	if _, ok := m.Assigns[""]; ok {
		return projection{}, fmt.Errorf("empty key in Assigns")
	}
	if _, ok := m.Conditions[""]; ok {
		return projection{}, fmt.Errorf("empty key in Conditions")
	}
	for _, field := range []struct {
		name     string
		bindings map[string][]string
	}{
		{"Sends", m.Sends}, {"Receives", m.Receives}, {"Closes", m.Closes}, {"Go", m.Go},
	} {
		if _, ok := field.bindings[""]; ok {
			return projection{}, fmt.Errorf("empty key in %s", field.name)
		}
	}
	if err := m.goroutines(actors, seen.literals); err != nil {
		return projection{}, err
	}
	var err error
	seen.actors = actors
	if seen.sync, err = newBuiltins(m, seen); err != nil {
		return projection{}, err
	}
	projected := map[routine]*routineBody{}
	// An actor that runs a function literal gets its body from the go
	// statement that starts it, which is found by projecting its parent.
	for pending, progress := len(m.Actors), true; pending > 0 && progress; {
		progress = false
		for i, a := range m.Actors {
			if programs[i].routineBody != nil {
				continue
			}
			proc, ready := m.routine(a, seen.literals)
			if !ready {
				continue
			}
			p, ok := projected[proc]
			if !ok {
				var err error
				if p, err = m.projectFunction(proc, seen); err != nil {
					return projection{}, err
				}
				projected[proc] = p
			}
			programs[i].routineBody = p
			pending, progress = pending-1, true
		}
	}
	if err := m.unmatched(seen, projected); err != nil {
		return projection{}, err
	}
	if i := slices.IndexFunc(programs, func(p program) bool { return p.routineBody == nil }); i >= 0 {
		return projection{}, fmt.Errorf("actor %q runs a function literal that no selected function starts", m.Actors[i])
	}
	if a := m.unreached(actors); a != "" {
		return projection{}, fmt.Errorf("actor %q is never started: the go statement that starts it runs only in actors that are never started themselves, so the model would check nothing they do", a)
	}
	if name := firstKeyExcept(m.Assigns, seen.assigns); name != "" {
		return projection{}, fmt.Errorf("modeled assignment to %q not found in any selected function; `go2tla inspect` lists what a function assigns", name)
	}
	for _, unused := range []struct{ kind, field, name string }{
		{"modeled", "Calls", firstKeyExcept(m.Calls, seen.calls)},
		{"followed", "Follow", firstKeyExcept(m.Follow, seen.follows)},
	} {
		name := unused.name
		if name == "" {
			continue
		}
		key, available, unreachable, started, left := seen.offered(name)
		// A go statement runs its callee in the actor it starts, so the
		// call is not one of the caller's steps.
		if started && !unreachable {
			return projection{}, fmt.Errorf("%s call %q is only the callee of a go statement, which Model.Go binds; a %s key matches a call the function makes itself", unused.kind, name, unused.field)
		}
		if unreachable {
			return projection{}, fmt.Errorf("%s call %q is only in code that never runs, such as a statement after a return", unused.kind, name)
		}
		if left {
			return projection{}, fmt.Errorf("%s call %q is only in a function literal that a go statement starts and Model.Go leaves out", unused.kind, name)
		}
		if close := nearest(key, available); len(close) > 0 {
			return projection{}, fmt.Errorf("%s call %q not found in any selected function; the code calls %s", unused.kind, name, strings.Join(close, ", "))
		}
		return projection{}, fmt.Errorf("%s call %q not found in any selected function; `go2tla inspect` lists the calls a function makes", unused.kind, name)
	}
	sync, err := seen.sync.finish(programs)
	if err != nil {
		return projection{}, err
	}
	result := projection{programs: programs, sync: sync, loops: seen.loops}
	if seen.mode == forInspection {
		result.outlines = seen.outlines
	}
	return result, nil
}

// firstKeyExcept preserves lexical diagnostic order without sorting keys
// on a successful projection. Empty keys were rejected before the walk.
func firstKeyExcept[V any](bindings map[string]V, used map[string]bool) string {
	var first string
	for key := range bindings {
		if !used[key] && (first == "" || key < first) {
			first = key
		}
	}
	return first
}

// A goroutine literal has no body until its parent has been projected.
func (m Model) routine(actor string, literals map[string]routine) (routine, bool) {
	if r, ok := literals[actor]; ok {
		return r, r.offset != 0
	}
	return routine{Process: m.process(actor)}, true
}

// assignment is the first place a bound assignment key matched.
type assignment struct {
	// owner is the variable the left side starts with, and scope the function
	// that assigns it. passed says the variable is one a caller passed in.
	owner, scope, fn string
	passed           bool
	// pos is the use, and from the call that runs the function, if any.
	pos, from token.Position
	statement string
}

// A walk copies the caller and frame when it enters a function. Every
// frame in the projection contributes to the same binding checks.
type usage struct {
	*projector
	in Process // function the actor runs
	at *frame  // body being read
}

// Most models bind only a few kinds of operation.
type usedKeys map[string]bool

func (keys *usedKeys) add(key string) {
	if *keys == nil {
		*keys = usedKeys{}
	}
	(*keys)[key] = true
}

type projector struct {
	actors map[string]*program
	// types holds the Go types this call loaded.
	types                                                    typeCache
	calls, assigns, follows, sends, receives, closes, starts usedKeys
	// literals gives each actor started from a function literal its body.
	literals map[string]routine
	// pairs holds the Receives keys that matched a loop with two variables.
	pairs usedKeys
	// sites gives each Go key the function whose go statements it matched,
	// and that function's file.
	sites map[string][2]string
	// owners gives each bound key, of each kind, the thing it named first.
	// One table serves the functions one caller runs, the ones it follows
	// and the function literals its go statements start included, because a
	// literal or a helper can declare a name again like any block.
	owners map[Process]map[string]assignment
	sources
	outlines []Outline // in the order the actors reach the functions
	unbound  error     // first go statement a literal's dry run could not bind
	// probing holds the function literals whose dry run is under way, so
	// literals that start each other's functions end.
	probing map[string]bool
	// loops lists the loops each actor's walk reached, per function it runs.
	loops map[Process][]LoopSite
	// sync is what Model.Sync gives a meaning, shared by every walk.
	sync *builtins
}

// Projection always validates the model and builds the same transitions.
// The caller selects which additional information the walk should keep.
type projectionMode uint8

const (
	forGeneration projectionMode = iota
	forCheck
	forInspection
	forConformance
)

func (m Model) usage(mode projectionMode) usage {
	var targets map[string]bool
	if len(m.Actors) != 0 {
		targets = make(map[string]bool, 1+len(m.Follow)+len(m.Processes))
		for _, actor := range m.Actors {
			name := m.process(actor).Function
			targets[name[strings.LastIndexByte(name, '.')+1:]] = true
		}
		for _, target := range m.Follow {
			targets[target[strings.LastIndexAny(target, ":.")+1:]] = true
		}
	}
	p := &projector{
		owners:  map[Process]map[string]assignment{},
		sources: sources{byPath: map[string]*checked{}, targets: targets, follow: len(m.Follow) > 0, mode: mode},
		types:   typeCache{},
	}
	if mode == forCheck {
		p.loops = map[Process][]LoopSite{}
	}
	if len(m.Go) != 0 {
		p.literals = map[string]routine{}
		p.sites = map[string][2]string{}
	}
	return usage{projector: p}
}

// offered returns the calls a key could have matched, and the key as those
// calls spell it. A key limited to one function is offered that function's
// calls alone. unreachable reports that the call is in one of the functions
// after all, in code control cannot reach, which an outline leaves out, and
// started that it is the callee of a go statement.
func (u usage) offered(name string) (key string, calls []string, unreachable, started, left bool) {
	key, scope := name, ""
	for _, o := range u.outlines {
		if rest, ok := strings.CutPrefix(name, o.Function+": "); ok {
			key, scope = rest, o.Function
		}
	}
	for _, o := range u.outlines {
		if scope != "" && o.Function != scope {
			continue
		}
		for _, body := range o.bodies() {
			for _, call := range body.Calls {
				calls = append(calls, call.Key)
			}
		}
		// A followed function's calls are spelled as its caller spells what
		// it passes, which a fresh parse of it does not show.
		if o.Call != "" {
			continue
		}
		_, fn, err := u.lookup(o.Pos.Filename, o.Function)
		if err != nil {
			continue
		}
		var goCall *ast.CallExpr
		inline := map[*ast.FuncLit]bool{}
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			switch s := n.(type) {
			case *ast.GoStmt:
				goCall = s.Call
			case *ast.CallExpr:
				if lit, ok := ast.Unparen(s.Fun).(*ast.FuncLit); ok {
					inline[lit] = s != goCall
				}
				if spelling(s.Fun) == key {
					switch {
					case u.omitted(o.Pos.Filename, inline, s):
						left = true
					case s == goCall:
						started = true
					default:
						unreachable = true
					}
				}
			case *ast.FuncLit:
				_, called := inline[s]
				return called
			}
			return true
		})
	}
	return key, calls, unreachable, started, left
}

// omitted reports whether any enclosing goroutine literal has no actor.
func (u usage) omitted(file string, inline map[*ast.FuncLit]bool, n ast.Node) bool {
outer:
	for lit, here := range inline {
		if here || n.Pos() < lit.Pos() || n.End() > lit.End() {
			continue
		}
		offset := int(lit.Pos() - u.byPath[file].file.FileStart)
		for _, r := range u.literals {
			if r.offset == offset && filepath.Clean(r.File) == filepath.Clean(file) {
				continue outer
			}
		}
		return true
	}
	return false
}

// scoped returns the key that binds name inside the function scope: the one
// written "scope: name" when there is one.
func scoped[V any](bindings map[string]V, scope, name string) string {
	if _, ok := bindings[scope+": "+name]; ok {
		return scope + ": " + name
	}
	return name
}

// within returns bindings as they read inside the function scope. A key
// written "scope: key" overrides the plain key, including a binding in the
// other map. Clone only on the first change, to leave the author's map alone.
func within[V, W any](bindings map[string]V, other map[string]W, prefix string) map[string]V {
	var local map[string]V
	for key, value := range bindings {
		if rest, ok := strings.CutPrefix(key, prefix); ok {
			if local == nil {
				local = maps.Clone(bindings)
			}
			local[rest] = value
		}
	}
	for key := range other {
		rest, ok := strings.CutPrefix(key, prefix)
		if !ok {
			continue
		}
		if _, both := bindings[key]; both {
			continue
		}
		if local == nil {
			if _, present := bindings[rest]; !present {
				continue
			}
			local = maps.Clone(bindings)
		}
		delete(local, rest)
	}
	if local == nil {
		return bindings
	}
	return local
}

// A call can be followed from one function and bound everywhere else.
func (m Model) within(scope string) Model {
	prefix := scope + ": "
	m.Calls, m.Follow = within(m.Calls, m.Follow, prefix), within(m.Follow, m.Calls, prefix)
	var none map[string]string
	m.Assigns = within(m.Assigns, none, prefix)
	m.Conditions = within(m.Conditions, none, prefix)
	return m
}

// followedBy returns the Follow key whose function is fn, declared in file,
// or "" when no Follow entry runs it. A function is known by where it is
// declared, however a key spells it.
func (m Model) followedBy(seen usage, file string, fset *token.FileSet, fn *ast.FuncDecl) string {
	abs, _ := filepath.Abs(file)
	at := fset.Position(fn.Pos()).Offset
	for _, key := range slices.Sorted(maps.Keys(m.Follow)) {
		src, target, path, err := seen.followed(file, m.Follow[key])
		if err != nil {
			continue
		}
		if other, _ := filepath.Abs(path); other == abs && src.fset.Position(target.Pos()).Offset == at {
			return key
		}
	}
	return ""
}

// followed finds the function a Model.Follow value names for a call made in
// the file caller. The value is a selector, looked up in
// the caller's file and the other Go files beside it, or "path/file.go:selector".
func (u usage) followed(caller, target string) (*checked, *ast.FuncDecl, string, error) {
	file, selector := "", target
	if i := strings.LastIndexByte(target, ':'); i >= 0 {
		file, selector = target[:i], target[i+1:]
	}
	if selector == "" {
		return nil, nil, "", fmt.Errorf("Follow needs the function the call runs, such as %q", "Type.method")
	}
	if file == "" {
		dir := filepath.Dir(caller)
		files := u.byPath[caller].peers
		type choice struct {
			path string
			fn   *ast.FuncDecl
		}
		var found []choice
		for path, peer := range files {
			for _, fn := range matches(peer, selector) {
				if fn.Body != nil {
					found = append(found, choice{path, fn})
				}
			}
		}
		if !strings.Contains(selector, ".") {
			found = plain(found, func(c choice) *ast.FuncDecl { return c.fn })
		}
		switch len(found) {
		case 0:
			return nil, nil, "", fmt.Errorf("no function %q in %s", selector, dir)
		case 1:
			file, selector = found[0].path, Selector(found[0].fn)
		default:
			slices.SortStableFunc(found, func(a, b choice) int { return strings.Compare(a.path, b.path) })
			var choices []string
			for _, c := range found {
				choices = append(choices, strconv.Quote(c.path+":"+Selector(c.fn)))
			}
			return nil, nil, "", fmt.Errorf("function %q is ambiguous in %s; follow one of %s", selector, dir, strings.Join(choices, ", "))
		}
	}
	src, fn, err := u.lookup(file, selector)
	return src, fn, file, err
}

func (m Model) projectFunction(proc routine, seen usage) (*routineBody, error) {
	src, fn, err := seen.lookup(proc.File, proc.Function)
	if err != nil {
		return nil, err
	}
	fset, body := src.fset, fn.Body
	if proc.offset != 0 {
		if body = literalAt(fn, src.file.FileStart+token.Pos(proc.offset)); body == nil {
			return nil, fmt.Errorf("%s: the function literal started by a go statement in %s changed while it was read", proc.File, Selector(fn))
		}
	}
	if issues := process.Validate(body); len(issues) > 0 {
		return nil, unsupported(fset, fn, issues)
	}
	seen.in = proc.Process
	w := &walk{p: &routineBody{process: proc.Process}, m: m, seen: seen, next: 1, active: []string{where(fset, fn.Pos())}, walks: 1}
	if seen.mode == forConformance {
		w.p.probes = &probes{root: w.at(fset, body)}
	}
	f := frame{
		fset: fset, file: proc.File, scope: Selector(fn), fn: where(fset, fn.Pos()),
		body: body, decl: fn, proc: proc, names: names(src, fn), walk: 1,
	}
	defer f.names.restore()
	listed := len(seen.outlines)
	err = w.run(f, "")
	// A key has one meaning across the functions a caller runs.
	for i := listed; i < len(seen.outlines); i++ {
		seen.outlines[i].group = listed + 1
	}
	return w.p, err
}

// List the body after the walk has given parameters their caller's names.
// Only InspectModel and diagnostics for unmatched call keys need outlines.
// Once all keys have matched, later bodies cannot change those diagnostics.
func (w *walk) list(f *frame, graph *cfg.CFG, at int, call string) {
	seen := &w.seen
	if seen.mode != forInspection && len(seen.calls) == len(w.m.Calls) && len(seen.follows) == len(w.m.Follow) {
		return
	}
	o := outline(f.decl, f.names, graph)
	if seen.mode == forInspection {
		recognize(&o, seen.types.load(f.file), f.fset, f.decl)
		seen.offer(&o, f.names.src, f.decl)
	}
	o.Call, o.From = call, f.from
	seen.outlines = slices.Insert(seen.outlines, at, o)
}

// walk builds the program of one actor.
type walk struct {
	m    Model
	seen usage
	p    *routineBody
	// next is the next unused program counter. deferCount counts the deferred
	// calls numbered so far.
	next, deferCount int
	// active lists the declared functions being walked, outermost first.
	active []string
	// depth counts the bodies being walked, the actor's own first.
	depth int
	// walks counts the actor's own function and each followed call.
	walks    int
	original positions
}

// own records what a key of one kind, spelled as text, names where e uses it
// in the body being read, and reports a use of the key for something else.
// For two variables of one function it returns the first use, for the
// caller to report. In another function the caller runs it is an error here:
// the two functions spell different things alike, and the key must be
// limited to one of them. So is a second run of one function that was passed
// something else, and two functions of one name.
func (u usage) own(kind, key, text string, e ast.Expr, position token.Position, statement string) (*assignment, error) {
	f, table := u.at, u.owners[u.in]
	if table == nil {
		table = map[string]assignment{}
		u.owners[u.in] = table
	}
	owner, passed := f.names.resolve(baseIdent(e, kind != "Assigns"))
	first, ok := table[kind+" "+key]
	switch {
	case !ok:
		table[kind+" "+key] = assignment{owner: owner, passed: passed, scope: f.scope, fn: f.fn, pos: position, from: f.from, statement: statement}
	case first.owner == owner:
	case first.fn != f.fn && first.scope == f.scope:
		return nil, fmt.Errorf("%s key %q names one thing here in %s and another at %s in a different function also named %s; no key tells the two apart, so bind the calls to one of them instead of following it",
			kind, text, f.scope, first.pos, f.scope)
	case first.fn != f.fn:
		return nil, fmt.Errorf("%s key %q names one thing here in %s and another at %s in %s; limit the key to one function, as %q",
			kind, text, f.scope, first.pos, first.scope, f.scope+": "+text)
	case first.passed || passed:
		// Two runs of one function were passed different things that their
		// callers spell alike. Limiting the key to the function would bind
		// both again.
		return nil, fmt.Errorf("%s key %q names one thing in the run of %s called at %s and another in the run called at %s; no key tells the two apart, so give what the callers pass different names, or bind the calls to %s instead of following them",
			kind, text, f.scope, f.from, first.from, f.scope)
	default:
		return &first, nil
	}
	return nil, nil
}

// frame is one run of a function body: the function an actor executes, a
// function a followed call names, or a function literal called in place.
type frame struct {
	fset *token.FileSet
	file string
	// scope is the declared function the body is part of. A key written
	// "scope: key" applies here.
	scope string
	// fn is the place of that declaration, which tells two functions of one
	// name apart.
	fn   string
	body *ast.BlockStmt
	// decl is the declared function, and proc what an actor names it by, for
	// the go statements in the body.
	decl  *ast.FuncDecl
	proc  routine
	names naming
	// done is where a return goes. 0 ends the actor.
	done int
	// from is the call that runs the body, for a followed function.
	from token.Position
	// walk numbers this walk of a declared function. A function literal
	// called in place has the number of the function around it.
	walk int
}

// A site is a call the actor models. A defer keeps the same binding
// until the function returns.
type site struct {
	id           int
	key          string
	ops          []string // empty for a call whose body we enter
	registration int      // index of the edge that registers this call
	// call is the original call, and sync says Model.Sync gives its meaning.
	call   *ast.CallExpr
	sync   bool
	unkept bool // a deferred Try has no result for a recording to check
}

// A cursor belongs to one function invocation. Its bindings use the
// caller's names, but its returns and defer sites belong to this frame.
// Following a call suspends the cursor until the callee has been walked.
type cursor struct {
	*walk
	operands   operands
	scoped     *Model
	bindings   usage
	flow       controlFlow
	base       int
	goroutines map[*ast.GoStmt]string
	pending    []site
	returns    []int
	current    int
	pos        token.Position
}

func (w *walk) fresh() int {
	id := w.next
	w.next++
	return id
}

func (st *cursor) edge(from, to int, guard, effect, description string) {
	st.p.edges = append(st.p.edges, edge{from: from, to: to, guard: guard, effect: effect, description: description, pos: st.pos})
}

func (st *cursor) advance(e edge) {
	e.from, e.to, e.pos = st.current, st.fresh(), st.pos
	st.p.edges = append(st.p.edges, e)
	st.current = e.to
}

func (st *cursor) then(effect, description string) {
	st.advance(edge{effect: effect, description: description})
}

// Keep one step per action so other actors can run between them.
func (st *cursor) actions(ops []string, label string) error {
	for _, op := range ops {
		if !tla.Name(op) {
			return fmt.Errorf("%s: invalid TLA+ operator %q", st.pos, op)
		}
		st.then(op, label+" / "+op)
	}
	return nil
}

func (w *walk) run(f frame, call string) error {
	m, seen, fset, body := w.m.within(f.scope), w.seen, f.fset, f.body
	seen.at = &f
	graph := cfg.New(body, func(*ast.CallExpr) bool { return true })
	// Literals appear in the outline of their enclosing declaration.
	if body == f.decl.Body {
		defer w.list(&f, graph, len(seen.outlines), call)
	}
	// A branch on the result of a built-in call follows that result. m is
	// this body's copy, so the model's own Conditions stay as written.
	w.depth++
	defer func() { w.depth-- }()
	if seen.sync != nil {
		// A followed call runs this in the middle of its caller's body.
		defer func(caller reading) { seen.sync.reading = caller }(seen.sync.reading)
		if w.depth == 1 {
			seen.sync.scope = scope{params: parameters(fset, f.decl)}
			// A goroutine can capture whatever a followed call passed.
			if f.proc.offset != 0 {
				seen.sync.via = w.m.followedBy(seen, f.file, fset, f.decl)
			}
		}
		var err error
		if m.Conditions, err = seen.sync.conditions(m.Conditions, &f, graph, w.depth > 1); err != nil {
			return fmt.Errorf("%s: %w", fset.Position(body.Lbrace), err)
		}
	}
	st := cursor{walk: w, scoped: &m, bindings: seen, base: w.next}
	st.flow.index(body)
	first := len(w.p.edges)
	w.next += len(graph.Blocks)
	for _, b := range graph.Blocks {
		if !b.Live || st.flow.link(b) {
			continue
		}
		loop, ok := loopAt(b, fset, f.scope, m.Conditions)
		if ok && seen.loops != nil {
			seen.loops[seen.in] = append(seen.loops[seen.in], loop)
		}
		st.current = st.base + int(b.Index)
		st.pos = fset.Position(body.Lbrace)
		for _, n := range b.Nodes {
			st.pos = fset.Position(n.Pos())
			if err := st.statement(n); err != nil {
				return err
			}
		}
		if err := st.exit(b, loop); err != nil {
			return err
		}
	}
	st.markEntries(graph, first)
	return st.unwind()
}

// operands holds the binding for one statement and, if Sync is in use,
// the calls it must check after validating that binding.
type operands struct {
	started *ast.GoStmt
	direct  ast.Expr
	calls   []*ast.CallExpr
	site    site
	err     error
}

// Visit binds a call before its arguments. A rejected call hides its own
// arguments but leaves its siblings visible. A literal runs in its own frame.
func (st *cursor) Visit(n ast.Node) ast.Visitor {
	if _, ok := n.(*ast.FuncLit); ok {
		return nil
	}
	call, ok := n.(*ast.CallExpr)
	if !ok {
		return st
	}
	m, seen, o := st.scoped, st.bindings, &st.operands
	if seen.sync != nil {
		o.calls = append(o.calls, call)
	}
	// A function literal has no key. It is stepped through where it is
	// called, whatever the bindings say.
	name := "function literal"
	var actions []string
	var bound, followed bool
	_, literal := ast.Unparen(call.Fun).(*ast.FuncLit)
	if !literal && (len(m.Calls) > 0 || len(m.Follow) > 0) {
		name = spelling(call.Fun)
		actions, bound = m.Calls[name]
		_, followed = m.Follow[name]
	}
	if o.started != nil && o.started.Call == call {
		// The call runs in the actor the go statement starts, not in
		// this caller's order of steps.
		switch {
		case followed:
			o.err = fmt.Errorf("followed call %s is started by a go statement, so it runs in the actor the statement starts; give that actor the function in Processes and name it in Model.Go[%q]", name, name)
			return nil
		case bound:
			_, short := m.Go[name]
			if _, named := m.Go[qualified(seen.at.scope, name)]; short || named {
				return st
			}
			o.err = fmt.Errorf("bound call %s is started by a go statement, so it does not run in this caller's order of steps; name the actors it starts in Model.Go[%q]", name, name)
			return nil
		}
		return st
	}
	switch {
	case bound && followed:
		o.err = fmt.Errorf("call %s is both bound in Calls and followed: remove one", name)
	case bound && (call != o.direct || len(actions) == 0):
		o.err = fmt.Errorf("bound call %s must be a whole statement, the single value assigned or returned, or a whole condition, and needs at least one action", name)
	case (followed || literal) && call != o.direct:
		o.err = fmt.Errorf("followed call %s must be a whole statement, the single value assigned or returned, or a whole condition", name)
	case bound || followed || literal:
		o.site = site{key: name, ops: actions, call: call}
	}
	if o.err != nil {
		return nil
	}
	if key, actions, ok := m.closing(call, seen.at.names.src); ok {
		if call != o.direct || len(actions) == 0 {
			o.err = fmt.Errorf("bound close of %s must be a whole statement or deferred, and needs at least one action", key)
			return nil
		}
		if o.site.key != "" {
			o.err = fmt.Errorf("close(%s) is bound by both Model.Calls[\"close\"] and Model.Closes[%q]; keep one", key, key)
			return nil
		}
		o.site = site{key: "close(" + key + ")", ops: actions}
		seen.closes.add(key)
		if o.err = seen.one("channel", key, call.Args[0], st.pos); o.err != nil {
			return nil
		}
	}
	return st
}

func (st *cursor) statement(n ast.Node) error {
	ops := &st.operands
	*ops = operands{direct: process.DirectCall(n), calls: ops.calls[:0]}
	ops.started, _ = n.(*ast.GoStmt)
	ast.Walk(st, n)
	w, m, seen, f := st.walk, st.scoped, st.bindings, st.bindings.at
	if ops.err != nil {
		return fmt.Errorf("%s: %w", st.pos, ops.err)
	}
	s := ops.site
	header := st.flow.selectOf[n] != nil
	if header && s.key != "" {
		kind := "followed"
		if len(s.ops) > 0 {
			kind = "bound"
		}
		return fmt.Errorf("%s: %s call %s is part of a select case, where it has no place in the order of steps", st.pos, kind, s.key)
	}
	if len(s.ops) > 0 && s.call != nil {
		key := scoped(w.m.Calls, f.scope, s.key)
		seen.calls.add(key)
		if _, err := seen.own("Calls", key, s.key, s.call.Fun, st.pos, ""); err != nil {
			return fmt.Errorf("%s: %w", st.pos, err)
		}
	}
	use, err := seen.sync.at(ops)
	if err != nil {
		return fmt.Errorf("%s: %w", st.pos, err)
	}
	if header {
		// Go evaluates a case's operands whichever case is taken,
		// so a Sync call there changes its value before the choice.
		if use != nil {
			return fmt.Errorf("%s: %w", st.pos, &SyncPlaceError{Key: use.entry.key, message: fmt.Sprintf("%s (%s) is part of a select case, where Go evaluates it before the case is chosen and it has no place in the order of steps; leave %s out of Sync and bind its calls to actions in Calls", use.callee, use.label(), use.entry.key)})
		}
		// The case's own receive is bound where the case is taken.
		own := receivedFrom(ops.direct)
		if _, send := n.(*ast.SendStmt); send {
			own = nil
		}
		if err := m.misplaced(n, own); err != nil {
			return fmt.Errorf("%s: %w", st.pos, err)
		}
		return nil
	}
	switch deferred, ok := n.(*ast.DeferStmt); {
	case use != nil:
		// Actions on the same call can describe the function Once.Do runs.
		if err := st.syncCall(use, n, s.ops); err != nil {
			return err
		}
	case ok && s.key != "":
		s.call = deferred.Call
		if err := st.register(s, st.flow.looped[n]); err != nil {
			return err
		}
	case len(s.ops) > 0:
		if err := st.actions(s.ops, s.key); err != nil {
			return err
		}
	case s.call != nil:
		done := w.fresh()
		step := edge{from: st.current, description: "call " + s.key, pos: st.pos}
		if err := st.enter(s, step, done, n); err != nil {
			return err
		}
		st.current = done
	}
	// A send or receive follows the calls that produce its operands.
	if len(m.Receives)+len(m.Sends) > 0 {
		if err := st.operations(n, ops.direct); err != nil {
			return err
		}
	}
	if stmt := ops.started; stmt != nil {
		actors, err := st.start(stmt)
		if err != nil {
			return fmt.Errorf("%s: %w", st.pos, err)
		}
		if len(actors) > 0 {
			st.advance(edge{starts: actors, description: "go " + st.goroutines[stmt] + " (starts " + strings.Join(actors, ", then ") + ")"})
		}
	}
	// The right side is evaluated before the assignment happens.
	return st.assign(n)
}

// assign runs the actions bound to what n assigns. A key for the
// whole statement comes first.
func (st *cursor) assign(n ast.Node) error {
	m, seen := st.scoped, st.bindings
	if len(m.Assigns) == 0 {
		return nil
	}
	statement := statementKey(n)
	if ops, ok := m.Assigns[statement]; statement != "" && ok {
		if len(ops) == 0 {
			return fmt.Errorf("%s: bound assignment %s needs at least one action", st.pos, statement)
		}
		// A statement key names what the statement does, which the
		// author states, wherever the statement is.
		seen.assigns.add(scoped(st.walk.m.Assigns, seen.at.scope, statement))
		return st.actions(ops, statement)
	}
	for _, e := range process.Targets(n) {
		target := spelling(e)
		ops, ok := m.Assigns[target]
		if !ok {
			continue
		}
		if len(ops) == 0 {
			return fmt.Errorf("%s: bound assignment to %s needs at least one action", st.pos, target)
		}
		// One name can be two variables, such as an ok declared
		// again in an inner block, or in a function this one calls.
		// One action for both would mix what each holds.
		key := scoped(st.walk.m.Assigns, seen.at.scope, target)
		first, err := seen.own("Assigns", key, target, e, st.pos, statement)
		if err != nil {
			return fmt.Errorf("%s: %w", st.pos, err)
		}
		if first != nil {
			hint := ""
			if example := cmp.Or(first.statement, statement); example != "" {
				hint = fmt.Sprintf("; bind a whole statement instead, such as %q", example)
			}
			return fmt.Errorf("%s: Assigns key %q names 2 variables in this function, assigned here and at %s%s", st.pos, target, first.pos, hint)
		}
		seen.assigns.add(key)
		if err := st.actions(ops, target+" = ..."); err != nil {
			return err
		}
	}
	return nil
}

// syncCall emits the operation and ties its completion to the probe.
// A deferred operation registers its effect instead.
func (st *cursor) syncCall(use *builtinUse, n ast.Node, ops []string) error {
	seen, p := st.bindings, st.p
	// One spelling must name one thing in every function a caller
	// runs, as for any key: the callees' identity table says so.
	named := use.call.Fun
	if sel, ok := ast.Unparen(use.call.Fun).(*ast.SelectorExpr); ok {
		named = sel.X
	}
	if _, err := seen.own("Sync", use.entry.key, use.entry.key, named, st.pos, ""); err != nil {
		return fmt.Errorf("%s: %w; a Sync entry is one value in every function a caller runs, so spell the two differently or bind these calls in Calls", st.pos, err)
	}
	before, added := st.current, len(p.edges)
	effect, err := seen.sync.emit(st, use, n, ops)
	if err != nil {
		return fmt.Errorf("%s: %w", st.pos, err)
	}
	if effect != "" {
		s := site{key: use.callee, ops: []string{effect}, call: use.call, sync: true, unkept: use.spec.result && use.kept == ""}
		return st.register(s, st.flow.looped[n])
	}
	st.markSync(use, n, before, added)
	return nil
}

// Only the call is deferred. The statement still evaluates operands here.
func (st *cursor) register(s site, loops []ast.Stmt) error {
	// Each trip of a loop defers the call again. A loop that
	// can run any number of times then gives a search that does
	// not end, whatever the contract does.
	for _, loop := range loops {
		limit, key := "", ""
		switch l := loop.(type) {
		case *ast.RangeStmt:
			key = rangeKey(l)
			limit = st.scoped.Conditions[key]
		case *ast.ForStmt:
			if l.Cond != nil {
				key = spelling(l.Cond)
				if bound(l.Cond, key, st.scoped.Conditions) {
					limit = key
				}
			}
		}
		if limit != "" {
			continue
		}
		at := st.bindings.at.fset.Position(loop.Pos())
		if key == "" {
			return fmt.Errorf("%s: defer %s is in the loop at %s, which has no condition to bind, so the calls it defers have no limit and the search would not end: leave the call unbound, or defer it outside the loop", st.pos, s.key, at)
		}
		return fmt.Errorf("%s: defer %s is in the loop at %s, which can run any number of times, so the calls it defers have no limit and the search would not end: bind the condition %q in Conditions", st.pos, s.key, at, key)
	}
	for _, op := range s.ops {
		if !tla.Name(op) {
			return fmt.Errorf("%s: invalid TLA+ operator %q", st.pos, op)
		}
	}
	// Reserve the edge now. A later registration can turn a flag into a push.
	st.deferCount++
	st.p.stack = st.deferCount > 1 || st.bindings.at.done != 0 || len(loops) > 0 || len(s.ops) != 1
	s.id, s.registration = st.deferCount, len(st.p.edges)
	st.pending = append(st.pending, s)
	st.advance(edge{})
	return nil
}

// exit connects a block to its successors. A select or range can
// perform actions of its own on the way to the next block.
func (st *cursor) exit(b *cfg.Block, loopSite LoopSite) error {
	w, m, f, p := st.walk, st.scoped, st.bindings.at, st.p
	fset := f.fset
	switch len(b.Succs) {
	case 0:
		st.returns = append(st.returns, len(p.edges))
		p.edges = append(p.edges, edge{from: st.current, to: f.done, finish: f.done == 0, pos: st.pos, description: "return"})
	case 1:
		next := b.Succs[0]
		st.edge(st.current, st.base+int(next.Index), "", "", "")
		// A default or fallthrough enters the body without comparing a value.
		if entry := st.flow.caseBody(next); p.probes != nil && entry != nil {
			entry.steps = append(entry.steps, len(p.edges)-1)
		}
	case 2:
		if sel := st.flow.head(b); sel != nil {
			// Each case is a way out of the select: a step that takes
			// it, the rest of its actions, and what it assigns.
			arms, err := m.arms(sel, b, st.base, fset, st.bindings)
			if err != nil {
				return err
			}
			from := st.current
			for _, arm := range arms {
				st.pos = arm.pos
				st.current = w.fresh()
				taking := arm.label
				if arm.first != "" {
					taking += " / " + arm.first
				}
				st.edge(from, st.current, arm.guard, arm.first, taking)
				if err := st.actions(arm.rest, arm.label); err != nil {
					return err
				}
				if arm.clause.Comm != nil {
					if err := st.assign(arm.clause.Comm); err != nil {
						return err
					}
				}
				st.edge(st.current, arm.body, "", "", "")
				st.markTurn(arm.clause, len(p.edges)-1)
			}
			break
		}
		yes, no := st.base+int(b.Succs[0].Index), st.base+int(b.Succs[1].Index)
		if loop, ok := b.Stmt.(*ast.RangeStmt); ok && b.Kind == cfg.KindRangeLoop {
			// The graph has no node for "another element remains", and
			// none for the assignment of that element to the key and value.
			st.pos = fset.Position(loop.Pos())
			taken := w.fresh()
			st.branch(st.current, loopSite.Bound, loopSite.Key, taken, no)
			st.markTurn(loop, len(p.edges)-2)
			st.current = taken
			// Over a bound channel, taking another element is a receive.
			turn, err := m.turn(loop, loopSite.Key, st.pos, st.bindings)
			if err != nil {
				return fmt.Errorf("%s: %w", st.pos, err)
			}
			if len(turn) > 0 {
				first := &p.edges[len(p.edges)-2]
				first.effect, first.description = turn[0], first.description+" / "+turn[0]
				if err := st.actions(turn[1:], loopSite.Key); err != nil {
					return err
				}
			}
			if err := st.assign(loop); err != nil {
				return err
			}
			st.edge(st.current, yes, "", "", "")
			break
		}
		cond := b.Nodes[len(b.Nodes)-1].(ast.Expr)
		if entry := st.flow.caseBody(b.Succs[0]); entry != nil {
			key := caseKey(entry.tag, cond)
			st.branch(st.current, m.Conditions[key], key, yes, no)
			if p.probes != nil {
				// Keep the comparisons ahead of any fallthrough.
				entry.steps = slices.Insert(entry.steps, entry.values, len(p.edges)-2)
				entry.values++
			}
			break
		}
		if key, ok := st.flow.ifKey[cond]; ok {
			if g, ok := m.Conditions[key]; ok {
				st.condition(st.current, cond, g, spelling(cond), yes, no)
				break
			}
		}
		st.readCondition(st.current, cond, yes, no)
	}
	return nil
}

// branch adds the two ways out of a condition whose meaning is g.
// An empty g is an unbound condition, which may go either way.
func (st *cursor) branch(from int, g, name string, yes, no int) {
	negated := g
	if g != "" {
		negated = "~(" + g + ")"
	}
	st.edge(from, yes, g, "", name)
	st.edge(from, no, negated, "", name)
}

// A condition probe records the result of exactly one pair of edges.
func (st *cursor) condition(from int, e ast.Expr, guard, name string, yes, no int) {
	st.branch(from, guard, name, yes, no)
	st.markCondition(e)
}

// Go reads the operands of && and || one at a time, and another
// actor can run between two reads. A key for the whole of an
// expression makes it one read.
func (st *cursor) readCondition(from int, e ast.Expr, yes, no int) {
	f, bindings := st.bindings.at, st.scoped.Conditions
	name := spelling(e)
	st.pos = f.fset.Position(e.Pos())
	guard := bindings[name]
	if constant(name) && f.names.identity(e) == "go" {
		guard = strings.ToUpper(name)
	}
	if guard != "" {
		st.condition(from, e, guard, name, yes, no)
		return
	}
	switch x := splitCondition(e, bindings).(type) {
	case *ast.ParenExpr:
		st.readCondition(from, x.X, yes, no)
	case *ast.UnaryExpr:
		st.readCondition(from, x.X, no, yes)
	case *ast.BinaryExpr:
		second := st.fresh()
		if x.Op == token.LAND {
			st.readCondition(from, x.X, second, no)
		} else {
			st.readCondition(from, x.X, yes, second)
		}
		st.readCondition(second, x.Y, yes, no)
	default:
		st.condition(from, e, "", name, yes, no)
	}
}

func (st *cursor) unwind() error {
	f, p, sites, returns := st.bindings.at, st.p, st.pending, st.returns
	if len(sites) == 0 {
		return nil
	}
	if !p.stack {
		// One action registered at most once in the root needs only a flag.
		s := sites[0]
		p.cleanup = s.ops[0]
		reg := &p.edges[s.registration]
		reg.effect, reg.register = p.cleanup, true
		reg.description = "defer " + s.key + " (register " + p.cleanup + ")"
		if len(returns) > 0 && p.probes != nil {
			st.markDeferred(s, returns, true)
		}
		return nil
	}
	// Every return goes to one place, which runs the deferred calls this run
	// registered, newest first, and then leaves. The calls on top of the
	// stack are this run's until one of an outer function shows.
	unwind := st.fresh()
	for _, i := range returns {
		p.edges[i].to, p.edges[i].finish = unwind, false
	}
	var ids []string
	for _, s := range sites {
		ids = append(ids, strconv.Itoa(s.id))
		reg := &p.edges[s.registration]
		reg.description = "defer " + s.key
		reg.deferred = fmt.Sprintf("<<%d, goDeferred[self]>>", s.id)
		pop := edge{from: unwind, to: unwind, guard: fmt.Sprintf("goDeferred[self][1] = %d", s.id), deferred: "goDeferred[self][2]", pos: reg.pos}
		if len(s.ops) == 0 {
			pop.description = "run deferred " + s.key
			if err := st.enter(s, pop, unwind, nil); err != nil {
				return err
			}
			continue
		}
		for i, op := range s.ops {
			pop.effect, pop.description = op, "deferred "+s.key+" / "+op
			if i < len(s.ops)-1 {
				pop.to = st.fresh()
			}
			p.edges = append(p.edges, pop)
			if i == 0 && p.probes != nil {
				st.markDeferred(s, []int{len(p.edges) - 1}, false)
			}
			pop = edge{from: pop.to, to: unwind, pos: reg.pos}
		}
	}
	p.edges = append(p.edges, edge{
		from: unwind, to: f.done, finish: f.done == 0, pos: f.fset.Position(f.body.Rbrace), description: "deferred calls done",
		guard: fmt.Sprintf("goDeferred[self][1] \\notin {%s}", strings.Join(ids, ", ")),
	})
	return nil
}

// enter steps the actor through the function a call runs: the one
// Model.Follow names for it, or the literal it calls in place. step is the
// step that makes the call, and done is where the function's returns go.
// A deferred call has no current statement when the actor enters it.
func (st *cursor) enter(s site, step edge, done int, statement ast.Node) error {
	w, f := st.walk, st.bindings.at
	key, call, deferred := s.key, s.call, statement == nil
	callee := *f
	callee.done = done
	var run callable
	if lit, ok := ast.Unparen(call.Fun).(*ast.FuncLit); ok {
		callee.body = lit.Body
		run = callable{params: lit.Type.Params, body: lit.Body}
	} else {
		k := scoped(w.m.Follow, f.scope, key)
		w.seen.follows.add(k)
		if _, err := st.bindings.own("Follow", k, key, call.Fun, step.pos, ""); err != nil {
			return fmt.Errorf("%s: %w", step.pos, err)
		}
		src, fn, file, err := w.seen.followed(f.file, st.scoped.Follow[key])
		if err != nil {
			return fmt.Errorf("%s: follow %s: %w", step.pos, key, err)
		}
		fset := src.fset
		if issues := process.Validate(fn.Body); len(issues) > 0 {
			return fmt.Errorf("%s: follow %s: %w", step.pos, key, unsupported(fset, fn, issues))
		}
		id := where(fset, fn.Pos())
		if slices.Contains(w.active, id) {
			return fmt.Errorf("%s: follow %s: %s is already running, and a function cannot be followed into itself: bind the call in Calls, or prefix the Follow key with the one function that makes the first call", step.pos, key, Selector(fn))
		}
		w.active = append(w.active, id)
		defer func() { w.active = w.active[:len(w.active)-1] }()
		callee = frame{
			fset: fset, file: file, scope: Selector(fn), fn: id, body: fn.Body, decl: fn,
			proc: routine{Process: Process{File: file, Function: Selector(fn)}}, names: names(src, fn), done: done, from: step.pos,
		}
		defer callee.names.restore()
		w.walks++
		callee.walk = w.walks
		run = callable{recv: fn.Recv, params: fn.Type.Params, name: fn.Name.Name, method: process.Receiver(fn), body: fn.Body}
	}
	if w.p.probes != nil {
		if w.original == nil {
			w.original = positions{}
		}
		run.original = w.original
	}
	callee.names = f.names.adopt(callee.names, run, call, deferred)
	if x := callee.names.twice; x != "" {
		way := "bind the call in Calls instead"
		if _, literal := ast.Unparen(call.Fun).(*ast.FuncLit); literal {
			way = "move the function literal into a named function and bind its call in Calls"
		}
		return fmt.Errorf("%s: %s passes both %s, which start at one variable; the function could change one through the other, which is not followed: %s", step.pos, spelling(call.Fun), x, way)
	}
	// A call decides whether Sync gives its meaning in the body it runs.
	if w.seen.sync != nil {
		w.seen.sync.enterCall(call, run.recv, callee.fset)
	}
	step.to = w.next
	w.p.edges = append(w.p.edges, step)
	st.markCall(call, statement, &callee)
	return w.run(callee, key)
}

// unsupported reports every construct that keeps fn out of the modeled subset,
// so one run shows the whole distance to a function the generator accepts.
func unsupported(fset *token.FileSet, fn *ast.FuncDecl, issues []process.Issue) error {
	var b strings.Builder
	fmt.Fprintf(&b, "%s: cannot model %s", fset.Position(fn.Pos()), Selector(fn))
	for _, issue := range issues {
		fmt.Fprintf(&b, "\n  %s: %s", fset.Position(issue.Pos), issue.Message)
	}
	return errors.New(b.String())
}

// splitCondition returns the expression to decompose after the caller has
// ruled out a binding for the whole expression. The generator and loop
// diagnostics must agree on which reads can be interleaved. A condition
// with no bound operands is a single nondeterministic branch.
func splitCondition(e ast.Expr, bindings map[string]string) ast.Expr {
	switch x := e.(type) {
	case *ast.ParenExpr:
		return x
	case *ast.UnaryExpr:
		if x.Op == token.NOT && bound(x.X, spelling(x.X), bindings) {
			return x
		}
	case *ast.BinaryExpr:
		if (x.Op == token.LAND || x.Op == token.LOR) && bound(e, "", bindings) {
			return x
		}
	}
	return nil
}

// Pass the whole key when it may itself have a binding.
func bound(e ast.Expr, key string, bindings map[string]string) bool {
	if key != "" && (constant(key) || bindings[key] != "") {
		return true
	}
	for operand := range terms(e) {
		if operand == e {
			return false // the whole condition was a single term
		}
		if term := spelling(operand); constant(term) || bindings[term] != "" {
			return true
		}
	}
	return false
}

// predicate gives a callback's condition as one TLA+ expression, for
// ErrorGuard. Unmapped predicates make the branch nondeterministic. Boolean composition
// stays in Go, so moving or negating a guard changes the generated model.
func predicate(expr ast.Expr, bindings map[string]string) string {
	name := spelling(expr)
	if constant(name) {
		return strings.ToUpper(name)
	}
	if supplied := bindings[name]; supplied != "" {
		return supplied
	}
	switch e := expr.(type) {
	case *ast.ParenExpr:
		return predicate(e.X, bindings)
	case *ast.UnaryExpr:
		if e.Op == token.NOT {
			if inner := predicate(e.X, bindings); inner != "" {
				return "~(" + inner + ")"
			}
		}
	case *ast.BinaryExpr:
		if e.Op == token.LAND || e.Op == token.LOR {
			left, right := predicate(e.X, bindings), predicate(e.Y, bindings)
			if left != "" && right != "" {
				op := ` /\ `
				if e.Op == token.LOR {
					op = ` \/ `
				}
				return "(" + left + ")" + op + "(" + right + ")"
			}
		}
	}
	return ""
}
