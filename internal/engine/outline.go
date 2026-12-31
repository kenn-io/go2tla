package engine

import (
	"go/ast"
	"go/token"
	"iter"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"go.kenn.io/go2tla/internal/process"
	"golang.org/x/tools/go/cfg"
)

// Outline is the result of [Inspect], [InspectFile], and [InspectModel], used
// by tooling such as cmd/go2tla to list what one function offers a [Model]:
// the exact keys for [Model.Calls], [Model.Assigns], and [Model.Conditions],
// channel and goroutine sites, sync types, and unsupported constructs.
type Outline struct {
	// Package is the Go package name declared in File.
	Package string
	// Function is the Model.Function value that selects this function. It is
	// also the prefix that limits a key to this function: "Function: key".
	Function string
	// Receiver is the name the function gives its receiver, such as "s". It
	// is empty for a plain function.
	Receiver string
	// Pos is the function declaration's position in the Go source.
	Pos token.Position
	// Call is the followed call that runs this function, as its caller writes
	// it, and From is where that call is. InspectModel sets them; they are
	// empty for a function an actor runs.
	Call string
	From token.Position
	// group is the caller whose functions this one is listed with.
	group int
	// Calls lists the callees found in the function for Model.Calls and
	// Model.Follow.
	Calls []CallSite
	// Assigns lists the assignment targets found in the function for
	// Model.Assigns.
	Assigns []AssignSite
	// Conditions lists the branch and loop conditions found in the function
	// for Model.Conditions.
	Conditions []ConditionSite
	// Channels lists the sends, receives and closes, and Goroutines the go
	// statements.
	Channels   []ChannelSite
	Goroutines []GoSite
	// Unsupported lists constructs that keep the function out of the subset
	// Model supports.
	Unsupported []Problem
	// Sync lists the values of Go sync types the function uses, as the
	// package's types identify them. Inspect fills it. InspectFile reads
	// syntax only and leaves it empty unless SyncHazards loaded the file.
	Sync []SyncSite
	// Untyped says why the types could not be relied on in full: the package
	// was not found, or does not type-check. It is empty when they could.
	// When the package was not found, Sync is empty. When it has errors,
	// Sync leaves out a method reached through an embedded field.
	Untyped string
}

// bodies includes the literals started by go statements, breadth first
// so suggestions keep the caller's keys before its children's.
func (o *Outline) bodies() []*Outline {
	bodies := []*Outline{o}
	for i := 0; i < len(bodies); i++ {
		for _, site := range bodies[i].Goroutines {
			if site.Body != nil {
				bodies = append(bodies, site.Body)
			}
		}
	}
	return bodies
}

// ChannelSite describes a channel operation reported in [Outline.Channels] by
// [Inspect], [InspectFile], and [InspectModel] for tooling such as cmd/go2tla.
type ChannelSite struct {
	// Op is "send", "receive" or "close". It selects Model.Sends,
	// Model.Receives or Model.Closes.
	Op string
	// Key is the key in that map: the channel as written.
	Key string
	// Pos is the first use. Uses counts every use.
	Pos  token.Position
	Uses int
	// Select reports a use as a case of a select.
	Select bool
	// Range reports a range loop with one variable or none, keyed
	// "range ch". The source does not say whether it ranges over a channel;
	// the binding makes each turn of the loop a receive.
	Range bool
	// Variables counts the variables the key names. Above one, such as a
	// done declared again in an inner block, the key cannot be bound.
	Variables int
	// Deferred reports a deferred close.
	Deferred bool
	// Nested reports a receive inside a larger expression. Binding it is an
	// error, because it has no single place in the order of steps.
	Nested bool
}

// GoSite describes a go statement reported in [Outline.Goroutines] by
// [Inspect], [InspectFile], and [InspectModel] for tooling such as cmd/go2tla.
type GoSite struct {
	// Key is the Model.Go key: the callee as written, or "func" for a
	// function literal, whose body the started actor runs.
	Key string
	// Qualified is a second key, with the name of the function the statement
	// is in: "manager.begin func". A model needs it when two of its functions
	// have a go statement with the same Key.
	Qualified string
	// Pos is the first use. Uses counts every use.
	Pos  token.Position
	Uses int
	// Literal reports that the go statement starts a function literal.
	Literal bool
	// Variables counts the variables the callee's name starts with, such as
	// the w of w.Run. Above one the key cannot be bound.
	Variables int
	// Body outlines the function literal: what the started actor offers a
	// Model. It is nil for a named callee, whose function is inspected by name.
	Body *Outline
	// Bind reports a go statement that is refused until Model.Go names
	// what it starts: its callee may run code of this package, and the
	// model does not read which. An empty list says it starts nothing
	// modeled. InspectModel and Inspect set it.
	Bind bool
}

// CallSite describes a callee reported in [Outline.Calls] by [Inspect],
// [InspectFile], and [InspectModel] for tooling such as cmd/go2tla.
type CallSite struct {
	// Key is the Model.Calls key.
	Key string
	// Pos is the first use. Uses counts every use.
	Pos  token.Position
	Uses int
	// Deferred reports a use in a defer statement.
	Deferred bool
	// Nested reports a use inside another expression. Binding such a call is
	// an error, because it has no single place in the order of steps.
	Nested bool
	// Ambiguous reports that another function the same caller runs uses this
	// key for something else. The generator rejects the plain key: write
	// "Function: key". InspectModel sets it.
	Ambiguous bool
	// Conflict reports that two calls run this function and pass it
	// different things that their callers spell alike. No key tells the two
	// apart, and the generator rejects a binding of it. InspectModel sets it.
	Conflict bool
	// owners are the variables the call's receiver names at its uses.
	owners []string
	// runs lists local targets by absolute file and selector. An unresolved
	// use requires searching by name, even if other uses resolved.
	runs       []Process
	unresolved bool
	// Follow lists the Model.Follow values that could follow this call: the
	// function the type check says each use runs, when it is a function of
	// the package beside the file. When the check could not resolve a use,
	// it lists the functions beside the file with the name the call uses,
	// and several mean several types have a method of that name. A function
	// the generator cannot model is left out.
	Follow []string
	// Sync is the Model.Sync key that gives this call a built-in meaning, or
	// empty. See Outline.Sync.
	Sync string
}

// AssignSite describes an assignment target reported in [Outline.Assigns] by
// [Inspect], [InspectFile], and [InspectModel] for tooling such as cmd/go2tla.
// A local counts: it is where a caller keeps what it read from shared state
// before acting on it.
type AssignSite struct {
	// Key is the Model.Assigns key.
	Key string
	// Pos is the first assignment. Uses counts every one.
	Pos  token.Position
	Uses int
	// Variables counts the variables the key names. Above one, the name is
	// declared again in an inner block, and the generator rejects the key:
	// bind one of Statements instead.
	Variables int
	// Statements are the keys that each select one whole assignment.
	Statements []string
	// Ambiguous reports that another function the same caller runs assigns
	// to another variable under this key. The generator rejects the plain
	// key: write "Function: key". InspectModel sets it.
	Ambiguous bool
	// Conflict is as for a CallSite.
	Conflict bool
	owners   []string
}

// ConditionSite describes a branch or loop condition reported in
// [Outline.Conditions] by [Inspect], [InspectFile], and [InspectModel] for
// tooling such as cmd/go2tla.
type ConditionSite struct {
	// Key is the Model.Conditions key for the whole condition. An if
	// statement with an initializer includes it: "err := f(); err != nil".
	Key string
	// Pos is the condition's position in the Go source.
	Pos token.Position
	// Terms are the operands of &&, || and ! that can be bound one at a time
	// instead. It is empty when the condition has no such operators.
	Terms []string
	// Sync is the Model.Sync key whose call gives this condition its value,
	// such as "j.mu" for "!j.mu.TryLock()". With that entry declared the
	// branch follows what the call returned, and binding Key too is an error.
	Sync string
}

// Problem describes an unsupported Go construct reported in
// [Outline.Unsupported] by [Inspect], [InspectFile], and [InspectModel] for
// tooling such as cmd/go2tla.
type Problem struct {
	// Pos is the construct's position in the Go source.
	Pos token.Position
	// Kind is a short stable name, such as "goto" or "select". Message
	// explains why the construct is rejected.
	Kind, Message string
}

// pure lists the built-in functions that change nothing a contract could
// track. close, copy, delete and clear do, and can be bound like any other
// call. A close is also listed with the channel it closes, as a Model.Closes
// key.
var pure = []string{
	"append", "cap", "complex", "imag", "len", "make",
	"max", "min", "new", "panic", "print", "println", "real", "recover",
}

// Inspect outlines one function for tooling such as go2tla inspect, returning
// what the function offers a [Model]. An empty function selects the single
// function marked //tla:process in file. It loads the package's types to
// recognize the sync types the function uses; see [Outline.Sync].
func Inspect(file, function string) (Outline, error) {
	seen := Model{}.usage(forInspection)
	src, fn, err := seen.lookup(file, function)
	if err != nil {
		return Outline{}, err
	}
	named := names(src, fn)
	o := outline(fn, named, nil)
	recognize(&o, seen.types.load(file), src.fset, fn)
	named.restore()
	seen.offer(&o, src, fn)
	return o, nil
}

// InspectModel outlines every function a [Model]'s actors run, for tooling
// such as go2tla inspect -follow: each selected function, then the functions
// its followed calls run, in call order. A followed function is listed once
// for each call that runs it, with its keys spelled as the model must spell
// them for that call.
func InspectModel(model Model) ([]Outline, error) {
	// A go statement the model must bind is listed, not refused, so the
	// author sees it with everything else the functions offer.
	seen, err := model.project(forInspection)
	if err != nil {
		return nil, err
	}
	markConflicts(seen.outlines)
	return seen.outlines, nil
}

// A key has to be scoped if two functions use it for different things.
// If even a single function changes owners across calls, scoping cannot
// rescue that function's binding.
func markConflicts(outlines []Outline) {
	if len(outlines) < 2 {
		return
	}
	type key struct {
		group int
		name  string
		call  bool
	}
	type use struct {
		function            string
		owners              []string
		ambiguous, conflict *bool
	}
	uses := map[key][]use{}
	for _, o := range outlines {
		for i := range o.Calls {
			c := &o.Calls[i]
			k := key{o.group, c.Key, true}
			uses[k] = append(uses[k], use{o.Function, c.owners, &c.Ambiguous, &c.Conflict})
		}
		for i := range o.Assigns {
			a := &o.Assigns[i]
			k := key{o.group, a.Key, false}
			uses[k] = append(uses[k], use{o.Function, a.owners, &a.Ambiguous, &a.Conflict})
		}
	}
	for _, runs := range uses {
		if len(runs) < 2 {
			continue
		}
		first := map[string][]string{}
		conflict := map[string]bool{}
		var different bool
		for _, r := range runs {
			owners := r.owners
			if !slices.IsSorted(owners) {
				owners = slices.Sorted(slices.Values(owners))
			}
			if prev, ok := first[r.function]; !ok {
				first[r.function] = owners
			} else if !slices.Equal(prev, owners) {
				conflict[r.function] = true
			}
			different = different || !slices.Equal(first[runs[0].function], owners)
		}
		for _, r := range runs {
			*r.ambiguous = len(first) > 1 && different
			*r.conflict = conflict[r.function]
		}
	}
}

// followNames indexes each call by the declaration names it can reach.
// Only unresolved calls use their spelling at the call site.
func (o *Outline) followNames(parsed *ast.File, fn *ast.FuncDecl) map[string][]int {
	// A call through a package, a parameter or a local variable does not
	// run a function declared beside the file under that name.
	elsewhere := map[string]bool{}
	for _, spec := range parsed.Imports {
		name := strings.Trim(spec.Path.Value, `"`)
		name = name[strings.LastIndexByte(name, '/')+1:]
		if spec.Name != nil {
			name = spec.Name.Name
		}
		elsewhere[name+"."] = true
	}
	for _, name := range process.NamedFields(fn.Type.Params) {
		elsewhere[name.Name] = true
	}
	for _, a := range o.Assigns {
		elsewhere[a.Key] = true
	}
	wanted := map[string][]int{}
	for i, c := range o.Calls {
		if c.unresolved {
			dot := strings.LastIndexByte(c.Key, '.')
			if !elsewhere[c.Key] && !elsewhere[c.Key[:dot+1]] {
				name := c.Key[dot+1:]
				wanted[name] = append(wanted[name], i)
			}
			continue
		}
		for _, run := range c.runs {
			name := run.Function[strings.LastIndexByte(run.Function, '.')+1:]
			if !slices.Contains(wanted[name], i) {
				wanted[name] = append(wanted[name], i)
			}
		}
	}
	return wanted
}

// offer sets the package of an outline and what each of its calls could
// follow.
func (u usage) offer(o *Outline, src *checked, fn *ast.FuncDecl) {
	parsed := src.file
	o.Package = parsed.Name.Name
	if !slices.ContainsFunc(o.Calls, func(c CallSite) bool { return c.unresolved || len(c.runs) > 0 }) {
		return
	}
	wanted := o.followNames(parsed, fn)
	if len(wanted) == 0 {
		return
	}
	bare := src.peers
	// Keep the original path for bare targets. A test can also call
	// another test file, which Follow only finds by explicit file name.
	paths := map[string]string{}
	for path := range bare {
		abs, _ := filepath.Abs(path)
		paths[abs] = path
	}
	for _, c := range o.Calls {
		for _, run := range c.runs {
			if paths[run.File] == "" {
				paths[run.File] = run.File
			}
		}
	}
	// Count every declaration Follow searches, including unsupported ones.
	// Validate a body only once and only if a call could reach it.
	declared := map[string]int{}
	choices := map[string]map[int][]string{}
	for abs, path := range paths {
		file := bare[path]
		if file == nil {
			var err error
			if file, err = u.syntax(path); err != nil {
				continue
			}
		}
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil || wanted[fn.Name.Name] == nil {
				continue
			}
			selector := Selector(fn)
			if bare[path] != nil {
				declared[selector]++
			}
			if selector == o.Function && filepath.Clean(path) == filepath.Clean(o.Pos.Filename) {
				continue
			}
			valid := false
			for _, i := range wanted[fn.Name.Name] {
				c := &o.Calls[i]
				if c.unresolved && (fn.Recv != nil) != strings.Contains(c.Key, ".") ||
					!c.unresolved && !slices.Contains(c.runs, Process{File: abs, Function: selector}) {
					continue
				}
				if !valid && len(process.Validate(fn.Body)) != 0 {
					break
				}
				valid = true
				if choices[selector] == nil {
					choices[selector] = map[int][]string{}
				}
				choices[selector][i] = append(choices[selector][i], path)
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(choices)) {
		for i, paths := range choices[name] {
			if len(paths) == 1 && declared[name] == 1 && bare[paths[0]] != nil {
				o.Calls[i].Follow = append(o.Calls[i].Follow, name)
				continue
			}
			slices.Sort(paths)
			for _, path := range paths {
				o.Calls[i].Follow = append(o.Calls[i].Follow, path+":"+name)
			}
		}
	}
}

// InspectFile outlines every function with a body in file, in source order,
// for tooling such as go2tla scan and inspect. Call [SyncHazards] first to
// populate [Outline.Sync].
func InspectFile(file string) ([]Outline, error) {
	src, err := parse(file)
	if err != nil {
		return nil, err
	}
	fset, parsed := src.fset, src.file
	// Types are used when SyncHazards already read them. Loading them here
	// would run the go command once per file.
	types := loaded(file)
	var all []Outline
	for _, decl := range parsed.Decls {
		if fn, ok := decl.(*ast.FuncDecl); ok && fn.Body != nil {
			// What a call could follow is left out: InspectFile serves a scan
			// of many files, and finding it reads every file beside this one.
			o := outline(fn, names(src, fn), nil)
			o.Package = parsed.Name.Name
			if types != nil {
				recognize(&o, types, fset, fn)
			} else {
				o.Untyped = "the package's types were not loaded"
			}
			all = append(all, o)
		}
	}
	return all, nil
}

// A function and the goroutines it starts share binding keys. Count
// distinct owners across bodies and remember any use that is nested.
type outlineBuilder struct {
	naming
	function   string
	goroutines map[*ast.GoStmt]string
	called     map[*ast.FuncLit]bool
	counted    map[[2]string][]string
	nested     map[[2]string]bool
}

func outline(fn *ast.FuncDecl, named naming, graph *cfg.CFG) Outline {
	b := outlineBuilder{
		naming: named, function: Selector(fn),
		counted: map[[2]string][]string{}, nested: map[[2]string]bool{},
	}
	b.goroutines, b.called = indexCalls(fn.Body, &b.naming)
	o := b.outlineBody(fn.Body, graph)
	o.Function, o.Pos = b.function, b.fset.Position(fn.Pos())
	if fn.Recv != nil && len(fn.Recv.List) > 0 && len(fn.Recv.List[0].Names) > 0 {
		o.Receiver = fn.Recv.List[0].Names[0].Name
	}
	b.finish(&o)
	return o
}

func (b *outlineBuilder) finish(o *Outline) {
	for i, site := range o.Calls {
		o.Calls[i].Nested = b.nested[[2]string{"call", site.Key}]
	}
	for i, site := range o.Assigns {
		o.Assigns[i].Variables = len(b.counted[[2]string{"assign", site.Key}])
	}
	for i, site := range o.Channels {
		key := [2]string{site.Op, site.Key}
		o.Channels[i].Variables = len(b.counted[key])
		o.Channels[i].Nested = b.nested[key]
	}
	for i, site := range o.Goroutines {
		o.Goroutines[i].Variables = max(len(b.counted[[2]string{"go", site.Key}]), 1)
		if site.Body != nil {
			b.finish(site.Body)
		}
	}
}

func (b *outlineBuilder) outlineBody(body *ast.BlockStmt, graph *cfg.CFG) Outline {
	fset := b.fset
	// own records what a key of one kind names, as the generator tells it:
	// an assignment by the variable it starts with, a channel or go statement
	// also through a call.
	own := func(kind, key string, e ast.Expr) string {
		id := [2]string{kind, key}
		owner, _ := b.resolve(baseIdent(e, kind != "assign"))
		if !slices.Contains(b.counted[id], owner) {
			b.counted[id] = append(b.counted[id], owner)
		}
		return owner
	}
	var o Outline
	for _, issue := range process.Validate(body) {
		o.Unsupported = append(o.Unsupported, Problem{Pos: fset.Position(issue.Pos), Kind: issue.Kind, Message: issue.Message})
	}
	direct := map[*ast.CallExpr]bool{}
	// A go or defer statement visits its call next. Each call has one parent.
	var started, deferred *ast.CallExpr
	calls := map[string]int{}
	assigns := map[string]int{}
	// The generator reads only the statements control can reach. List the
	// same ones, so every key offered is one it will match.
	if graph == nil {
		graph = cfg.New(body, func(*ast.CallExpr) bool { return true })
	}
	dead := deadNodes(graph)
	// Each whole receive maps its channel expression to whether a select chose it.
	whole := map[ast.Expr]bool{}
	channels := map[[2]string]int{}
	channel := func(op, key string, ch ast.Expr, at ast.Node, nested bool) *ChannelSite {
		own(op, key, ch)
		id := [2]string{op, key}
		if nested {
			b.nested[id] = true
		}
		i, ok := channels[id]
		if !ok {
			i = len(o.Channels)
			channels[id] = i
			o.Channels = append(o.Channels, ChannelSite{Op: op, Key: id[1], Pos: fset.Position(at.Pos())})
		}
		o.Channels[i].Uses++
		return &o.Channels[i]
	}
	starts := map[string]int{}
	condition := func(e ast.Expr, init ast.Stmt, tag string) {
		if dead[e] {
			return
		}
		site := ConditionSite{Pos: fset.Position(e.Pos())}
		if tag != "" {
			site.Key = caseKey(tag, e)
			o.Conditions = append(o.Conditions, site)
			return
		}
		site.Key = ifKey(init, e)
		// The generator reads true and false as themselves and never looks
		// them up, so they are no keys. A condition of nothing else offers
		// nothing to bind.
		var operands []string
		for operand := range terms(e) {
			name := spelling(operand)
			if !constant(name) && !slices.Contains(operands, name) {
				operands = append(operands, name)
			}
		}
		if len(operands) == 0 {
			return
		}
		if len(operands) > 1 || operands[0] != site.Key {
			site.Terms = operands
		}
		o.Conditions = append(o.Conditions, site)
	}
	assignment := func(n ast.Node) {
		for _, e := range process.Targets(n) {
			key := spelling(e)
			if key == "_" {
				continue
			}
			i, ok := assigns[key]
			if !ok {
				i = len(o.Assigns)
				assigns[key] = i
				o.Assigns = append(o.Assigns, AssignSite{Key: key, Pos: fset.Position(n.Pos())})
			}
			site := &o.Assigns[i]
			site.Uses++
			if owner := own("assign", key, e); !slices.Contains(site.owners, owner) {
				site.owners = append(site.owners, owner)
			}
			if statement := statementKey(n); statement != "" && !slices.Contains(site.Statements, statement) {
				site.Statements = append(site.Statements, statement)
			}
		}
	}
	// A select evaluates its operands before making a choice. Only its
	// own receive has a place in the order of steps.
	var comm ast.Stmt
	evaluated := func(n ast.Node) {
		expr := process.DirectCall(n)
		selected := n == comm
		if call, ok := expr.(*ast.CallExpr); ok && !selected {
			direct[call] = true
		}
		_, send := n.(*ast.SendStmt)
		if ch := receivedFrom(expr); ch != nil && !(selected && send) {
			whole[ch] = selected
		}
	}
	ast.Inspect(body, func(n ast.Node) bool {
		if n == nil || dead[n] {
			return false
		}
		switch s := n.(type) {
		case *ast.FuncLit:
			return b.called[s]
		case *ast.CommClause:
			comm = s.Comm
		case *ast.DeferStmt:
			deferred = s.Call
		case *ast.IfStmt:
			condition(s.Cond, s.Init, "")
		case *ast.SwitchStmt:
			var tag string
			if s.Tag != nil {
				tag = spelling(s.Tag)
			}
			for _, clause := range s.Body.List {
				for _, e := range clause.(*ast.CaseClause).List {
					condition(e, nil, tag)
					evaluated(e)
				}
			}
		case *ast.ForStmt:
			if s.Cond != nil {
				condition(s.Cond, nil, "")
			}
		case *ast.RangeStmt:
			if dead[s.X] {
				return false
			}
			key := rangeKey(s)
			o.Conditions = append(o.Conditions, ConditionSite{Key: key, Pos: fset.Position(s.Pos())})
			if s.Value == nil {
				channel("receive", key, s.X, s, false).Range = true
			}
		case *ast.GenDecl:
			if s.Tok != token.VAR {
				return false // a const or type declaration runs nothing
			}
		case *ast.SendStmt:
			site := channel("send", spelling(s.Chan), s.Chan, s, false)
			site.Select = site.Select || s == comm
		case *ast.UnaryExpr:
			if s.Op == token.ARROW {
				chosen, ok := whole[s.X]
				site := channel("receive", spelling(s.X), s.X, s, !ok)
				site.Select = site.Select || chosen
			}
		case *ast.GoStmt:
			key := b.goroutines[s]
			i, ok := starts[key]
			if !ok {
				i = len(o.Goroutines)
				starts[key] = i
				site := GoSite{Key: key, Pos: fset.Position(s.Pos()), Qualified: qualified(b.function, key)}
				if lit, ok := ast.Unparen(s.Call.Fun).(*ast.FuncLit); ok {
					inner := b.outlineBody(lit.Body, nil)
					inner.Function, inner.Pos = "go "+key, site.Pos
					site.Literal, site.Body = true, &inner
				}
				o.Goroutines = append(o.Goroutines, site)
			}
			if _, literal := ast.Unparen(s.Call.Fun).(*ast.FuncLit); !literal && b.mayRun(s.Call.Fun) {
				o.Goroutines[i].Bind = true
			}
			o.Goroutines[i].Uses++
			started = s.Call
			if !o.Goroutines[i].Literal {
				own("go", key, s.Call.Fun)
			}
		case *ast.CallExpr:
			// The callee of a go statement is listed as what it starts.
			if _, lit := ast.Unparen(s.Fun).(*ast.FuncLit); lit || s == started {
				return true
			}
			key := spelling(s.Fun)
			// A name the file declares is that function, not the built-in.
			id, _ := ast.Unparen(s.Fun).(*ast.Ident)
			builtin := id != nil && b.src.builtin(id)
			// A close is listed twice: by its channel, as a Model.Closes
			// key, and below as the call "close", which binds every close.
			if builtin && id.Name == "close" && len(s.Args) == 1 {
				site := channel("close", spelling(s.Args[0]), s.Args[0], s, !direct[s])
				site.Deferred = site.Deferred || s == deferred
			}
			if builtin && slices.Contains(pure, key) {
				return true
			}
			i, ok := calls[key]
			if !ok {
				i = len(o.Calls)
				calls[key] = i
				o.Calls = append(o.Calls, CallSite{Key: key, Pos: fset.Position(s.Pos())})
			}
			site := &o.Calls[i]
			site.Uses++
			if owner, _ := b.resolve(baseIdent(s.Fun, true)); !slices.Contains(site.owners, owner) {
				site.owners = append(site.owners, owner)
			}
			site.Deferred = site.Deferred || s == deferred
			if !direct[s] {
				b.nested[[2]string{"call", key}] = true
			}
			if runs, known := b.runs(s.Fun); !known {
				site.unresolved = true
			} else if runs.File != "" && !slices.Contains(site.runs, runs) {
				site.runs = append(site.runs, runs)
			}
		}
		switch n.(type) {
		case ast.Stmt, *ast.ValueSpec:
			evaluated(n)
			assignment(n)
		}
		return true
	})
	return o
}

func constant(term string) bool { return term == "true" || term == "false" }

// terms yields the operands joined by &&, || and ! in source order.
func terms(e ast.Expr) iter.Seq[ast.Expr] {
	return func(yield func(ast.Expr) bool) {
		var walk func(ast.Expr) bool
		walk = func(e ast.Expr) bool {
			e = ast.Unparen(e)
			switch x := e.(type) {
			case *ast.UnaryExpr:
				if x.Op == token.NOT {
					return walk(x.X)
				}
			case *ast.BinaryExpr:
				if x.Op == token.LAND || x.Op == token.LOR {
					return walk(x.X) && walk(x.Y)
				}
			}
			return yield(e)
		}
		walk(e)
	}
}

// nearest suggests the calls a mistyped Model.Calls key most likely meant:
// those that end in the same method or function name.
func nearest(key string, available []string) []string {
	last := key[strings.LastIndexByte(key, '.')+1:]
	var close []string
	for _, a := range available {
		if strings.EqualFold(a[strings.LastIndexByte(a, '.')+1:], last) && !slices.Contains(close, a) {
			close = append(close, a)
		}
	}
	return close
}
