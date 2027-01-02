package extract

import (
	"context"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	otelattribute "go.opentelemetry.io/otel/attribute"
	"golang.org/x/tools/go/cfg"

	"go.kenn.io/go2tla/internal/oneway"
	"go.kenn.io/go2tla/internal/telemetry"
	"go.kenn.io/go2tla/internal/tla"
)

func newLowerer(pkg Package, p *Program) *lowerer {
	return &lowerer{home: pkg, pkg: pkg, p: p, info: typeView{base: pkg.Info}}
}

// lowerer turns the functions of a scenario into routines.
type lowerer struct {
	// branching is the condition being lowered, and behinds what runs only
	// through each part of one (see behind.go).
	branching  branching
	behinds    map[ast.Expr]oneway.Behind
	calleeCode map[*ast.BlockStmt]oneway.Code
	ruleFields map[*types.Var]bool
	// picked is the body of the function chosen for a call through a value.
	picked *ast.BlockStmt
	// contract is set where the scenario has no rules in Go: a TLA+ contract
	// reads the model.
	contract bool
	// minMaxes counts the calls of min and max, for the names in them.
	minMaxes int
	// keptOperands, holderEdges and holderWrites say what library objects
	// keep and which calls write through them (see effects.go).
	keptOperands []keptOperand
	// hiddenOperands may lead to memory through an interface inside them.
	hiddenOperands []keptOperand
	holderEdges    []holderEdge
	// changeRuns names the operators judgeChanges writes, and heldBox is the
	// interface a method outside the package is being called on.
	changeRuns   []changeRun
	heldBox      string
	holderTypes  map[string]types.Type
	holderCalls  []func()
	globalWrites []globalWrite
	// outsideFuncs holds the functions outside the package the code calls.
	outsideFuncs []*types.Func
	// usesMemory is what the package reads and writes (see observed.go).
	usesMemory   *memoryUse
	holderWrites []holderWrite
	plan         *admission
	// sealedReads holds the sealed structs the scenario looks into (see
	// noteSealedRead).
	sealedReads map[*types.TypeName]bool
	followed    map[*ast.CallExpr]*ast.FuncDecl
	origins     origins
	giving      giving
	// throughSlice is set where a search for the functions a value can hold
	// has looked into a slice.
	throughSlice   bool
	inOnce         bool
	oncePanic      token.Pos
	treeDepth      int
	fatalAdmission bool
	expanded       int
	receivers      *receiverSet
	retryDispatch  bool
	// secondsConverted holds each d.Seconds() of a time.Duration that an
	// integer conversion is given.
	secondsConverted map[*ast.CallExpr]bool
	// ctx holds the span of the function being lowered.
	ctx context.Context
	// home is the scenario's package, which names, stubs and package
	// variables belong to. pkg is the one whose body is being read, and
	// info what the names in that body mean. The two change together.
	home, pkg Package
	info      typeView
	// packages holds the other packages the check reads bodies of, and
	// checked finds one by its type check.
	packages map[*types.Package]Package
	checked  map[*types.Info]*types.Package
	// heldTypes lets a decoder check and fill an interface with one
	// search of its callers. A nil result means the types are unknown.
	heldTypes map[heldKey][]types.Type
	// source holds the files read for imported variables and outside writes.
	source moduleSource
	// Only the lowerer needs the variables and code selected for Setup.
	inits        map[*types.Var]bool
	initRuns     map[ast.Node]bool // initializer expressions and init functions
	initializing bool
	// Which init functions may change a variable depends on the scenario's stubs.
	initWriters map[*types.Var][]*ast.FuncDecl
	// seams are the functions that stand for the stubbed variables of
	// other packages that hold functions, one for each variable.
	seams          map[*types.Var]*types.Func
	last           specialization
	valueInstances []functionInstance

	p *Program
	// bodies caches both successful reads and their refusal reasons.
	bodies map[*types.Func]bodyResult
	// runs lists the library calls given an interface, whose operators
	// judgeRuns writes.
	runs []libraryRun
	// recovers is set where a recover may stop a panic of a value with methods
	// (see judgeRecovered).
	recovers bool
	// supplier is the function whose results the policy makes up, where a call
	// reaches it through a variable.
	supplier *types.Func
	// ownMethod is set while the policy stands in for a method of another
	// package that no interface of the scenario can hold (see mayRunLibrary).
	ownMethod bool
	// keeping is the condition under which the value the policy makes up
	// may keep something the call was given, and keepers lists the methods
	// whose operators judgeKeepers writes.
	keeping string
	keepers []keeper
	// madeSelections holds the selectors of calls the lowerer writes
	// itself, as fmt's call of a String method.
	madeSelections map[*ast.SelectorExpr]*types.Selection
	// A literal may run after its enclosing generic call returns.
	literalInstances map[*ast.FuncLit][]*instance
	variableOrigins  map[*types.Var]*types.Var
	// literals lists the function literals running through a value, for
	// the check that one does not reach itself.
	literals []*ast.FuncLit
	// declaredWith holds, for each variable of another package read as a
	// library value, whether its source declares it with a value.
	declaredWith map[*types.Var]bool
	// The same source position can run in several routines.
	sites     map[siteKey]*site
	locations map[siteLocation]*site
	// typeLabels labels types, and instanceLabels lists of type arguments.
	typeLabels, instanceLabels typeLabels
	refused                    []Refusal
	// refusals counts the calls of refuse, so code can tell whether what it
	// just read was refused.
	refusals int
	// began is what refusals was when the statement whose calls are being
	// read began, so a call can tell whether one before it in the statement
	// was refused.
	began int
	// whole holds the extents of the statements refused as a whole.
	whole [][2]token.Pos
	// dir is the directory positions are named from.
	dir string

	// r is the routine being built and f the function being walked in it.
	r *routine
	f *frame
	// stating is the statement being read, which a stop in Setup names.
	stating token.Pos
	// reading holds the map types whose kind is being found.
	reading map[types.Type]bool
	// Each struct has one heap layout for the duration of a lowering.
	layouts map[*types.Struct]cellLayout
	// ranges holds the range loops of the function being walked.
	ranges map[*ast.RangeStmt]*ranging
	// checks are the tests the next instruction makes before its effect,
	// in the order Go would reach them.
	checks []check
	// guards are the conditions under which the expression being read is
	// evaluated at all: the left sides of the && and || around it.
	guards []string
	// labels gives each label of the routine its program counter, once
	// the instruction it names exists.
	labels []int
	// around is the innermost loop around the code being walked, as an
	// index into p.loops counted from 1.
	around int
	statementValues
	// stubs are the functions that stand in for calls, by the call's name,
	// and stubbing the names of the stubs being read.
	stubs     map[string]ast.Node
	qualified map[string]string // bare qualified key to import path
	// stubOwners gives, for each bare name a call can have, the packages
	// that declare it, over the packages in admitted.
	stubOwners map[string]map[string]bool
	admitted   map[*types.Package]bool
	stubbing   []string
	// asked holds the names the check asked for a stub under: those of
	// the calls it read.
	asked       map[string]bool
	stubTargets map[string]functionInstance
	// stubInstances gives the method each stub named with type arguments
	// stands in for, and typeScopes what those names are read in.
	stubInstances map[string]functionInstance
	typeScopes    []*types.Package
	// dynamic keeps what dynamicMethods found, and withMethods the types it
	// looks at.
	dynamic     map[*types.Func][]*types.Func
	withMethods []types.Type
	// Calls through stubs and stored functions do not name the body
	// that receives the callback in the package's index of direct calls.
	callbackArgs map[*types.Var]callbackArg
	// spawns are the routines of the go statements met so far, which are
	// built after the callers, numbered on from callers.
	spawns  []*spawn
	callers int
	// trying counts the methods of interfaces being read as attempts,
	// which a goroutine they start is part of.
	trying int
	// captured holds the variables a goroutine's function literal
	// captures, which live in objects of their own, and declared those a
	// statement being read declared, whose objects it makes at its end.
	captured map[*types.Var]bool
	unshared map[*types.Var]string
	declared []*types.Var
	// active lists the declared functions being walked, outermost first.
	active []*types.Func
	// deferring is the deferred call being lowered, which recover reads,
	// and recovery what a recover may stop: see recovers.go.
	deferring *deferring
	recovery  recovery
}

// check is a test an instruction makes before its effect. When cond holds
// the step ends in the state then gives.
type check struct{ cond, then string }

// frame is one run of a function: the actor's own, or a walked call. Calls
// are read in place and nothing recurses, so each has slots of its own.
type frame struct {
	id     int
	name   string
	parent *frame
	depth  int // stack slot, shared with the parent for an empty frame
	// startPC and endPC are the 1-based instruction range of this frame
	// within its routine. Outside [startPC, endPC] the frame is inactive
	// and all of its slots hold their zero values.
	startPC, endPC int
	// node is the function, whose extent says which variables are its own.
	node ast.Node
	// followed is set for a library body the check follows, and known holds
	// the parameters that keep a constant in this run of it.
	followed bool
	// inTest is set for a function of a test file.
	inTest bool
	// at is the position of the call.
	at    token.Position
	known map[*types.Var]constant.Value
	call  *ast.CallExpr
	// An empty key marks a declaration already refused at its first use.
	vars map[*types.Var]string
	keys []slot
	// results are the slots a return fills, returns their types, and exit
	// is where a return goes.
	results  []string
	returns  []types.Type
	exit     int
	transfer *resultTransfer
	// owned holds the named results that live in objects of their own, by
	// their place among the results (see escapes.go).
	owned map[int]*types.Var
	// deferrals are the frame's defer statements, in the order they are
	// written.
	deferrals []deferral
	// aliases are the locals and parameters that are other names for a
	// place: see places.go.
	aliases map[*types.Var]place
	// panic is the slot that holds the message of a panic a deferred
	// recover may stop, or "": see recovers.go.
	panic string
	// recovers is set where a defer statement of the function runs code that
	// calls recover, so a panic of a call it makes may stop at its exit.
	recovers bool
}

// lowering counts and traces the lowering of the function called name, and
// returns what ends the trace.
func (l *lowerer) lowering(name string) func() {
	l.p.lowered++
	outer := l.ctx
	ctx, span := telemetry.StartChild(outer, "go2tla.lower.function",
		otelattribute.String("go2tla.function", name), otelattribute.String("go2tla.actor", l.r.actor))
	l.ctx = ctx
	return func() {
		l.ctx = outer
		span.End()
	}
}

// routine starts a routine and makes it the one being built.
func (l *lowerer) routine(index int, actor string) {
	l.r = &routine{index: index, actor: actor}
	l.p.routines = append(l.p.routines, l.r)
	l.labels, l.checks, l.guards, l.f, l.around = nil, nil, nil, nil, 0
	l.statementValues = statementValues{}
}

// finish assigns stack depths and resolves labels to program counters.
func (l *lowerer) finish() {
	// All the slots are now known, including ones declared after a call.
	// Children follow their parents, and siblings share a stack slot.
	for _, f := range l.r.frames {
		f.depth = 1
		if f.parent != nil {
			f.depth = f.parent.depth
			if len(f.keys) != 0 {
				f.depth++
			}
		}
	}
	for _, in := range l.r.instrs {
		in.body = l.resolve(in, in.body)
		in.guard = l.resolve(in, in.guard)
	}
}

func (l *lowerer) resolve(in *instr, text string) string {
	if !strings.Contains(text, "\x00") {
		return text
	}
	parts := strings.Split(text, "\x00")
	for i := 1; i < len(parts); i += 2 {
		n, _ := strconv.Atoi(parts[i])
		// A label nothing marked would read as program counter 0, which
		// means the caller has returned. That must never be a guess.
		if l.labels[n] == 0 && len(l.refused) == 0 {
			l.refused = append(l.refused, Refusal{Pos: in.pos, Message: "internal error: this code jumps to code the check did not generate; please report it"})
		}
		parts[i] = strconv.Itoa(l.labels[n])
	}
	return strings.Join(parts, "")
}

// label makes a label. at writes one into an instruction, and mark says
// that the next instruction is the one it names.
func (l *lowerer) label() int {
	l.labels = append(l.labels, 0)
	return len(l.labels) - 1
}

// nextTurn gives each variable a for loop declares that lives in an
// object of its own a new object for the next turn, a copy of this turn's,
// before the post statement runs: Go gives each turn a variable of its own.
func (l *lowerer) nextTurn(loop *ast.ForStmt) {
	init, ok := loop.Init.(*ast.AssignStmt)
	if !ok || init.Tok != token.DEFINE {
		return
	}
	for _, e := range init.Lhs {
		if id, ok := e.(*ast.Ident); ok {
			if v, ok := l.info.def(id).(*types.Var); ok && l.escapes(v) {
				if key := l.f.vars[v]; key != "" {
					l.heap(loop.Post.Pos(), key, v.Type(), true)
				}
			}
		}
	}
}

// settle makes the objects of the variables the statement just declared
// that live in objects of their own.
func (l *lowerer) settle(pos token.Pos) {
	declared := l.declared
	l.declared = nil
	l.boxed(pos, declared)
}

// callIn returns a call of a function in the expressions, or nil. A
// conversion and a built-in, as len, are read in place.
func (l *lowerer) callIn(exprs []ast.Expr) *ast.CallExpr {
	var found *ast.CallExpr
	for _, e := range exprs {
		ast.Inspect(e, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || found != nil {
				return found == nil
			}
			if l.info.value(call.Fun).IsType() {
				return true
			}
			if id, ok := ast.Unparen(call.Fun).(*ast.Ident); ok {
				if _, builtin := l.info.use(id).(*types.Builtin); builtin {
					return true
				}
			}
			found = call
			return false
		})
	}
	return found
}

func at(label int) string { return "\x00" + strconv.Itoa(label) + "\x00" }

func (l *lowerer) mark(label int) { l.labels[label] = len(l.r.instrs) + 1 }

// next is the program counter of the instruction after the one about to be
// added.
func (l *lowerer) next() string { return strconv.Itoa(len(l.r.instrs) + 2) }

// emit adds an instruction whose effect is body, the set of states that
// follow s. The pending checks run first.
func (l *lowerer) emit(pos token.Pos, body string) *instr {
	// Charge before any instruction fusion, across all actors and branches.
	if l.treeDepth > 0 {
		l.expanded++
		if l.expanded == l.plan.instructions+1 {
			l.fatalAdmission = true
			l.refuse(pos, "%s: expansion exceeds %d instructions", l.callPath(nil), l.plan.instructions)
		}
	}
	if len(l.checks) > 0 {
		size := len(body)
		for _, c := range l.checks {
			size += len("IF  THEN  ELSE ") + len(c.cond) + len(c.then)
		}
		var out strings.Builder
		out.Grow(size)
		for _, c := range l.checks {
			out.WriteString("IF ")
			out.WriteString(c.cond)
			out.WriteString(" THEN ")
			out.WriteString(c.then)
			out.WriteString(" ELSE ")
		}
		out.WriteString(body)
		body, l.checks = out.String(), nil
	}
	in := &instr{pos: l.position(pos), body: body, loop: l.around, frame: l.f}
	l.r.instrs = append(l.r.instrs, in)
	return in
}

// update adds an instruction that changes the state as the EXCEPT clauses
// say and goes on to the next one.
func (l *lowerer) update(pos token.Pos, clauses ...string) {
	if wipe := l.settled(); len(wipe) > 0 {
		clauses = slices.Concat(clauses, wipe)
	}
	l.emit(pos, tla.Transition(l.next(), clauses...))
}

func (l *lowerer) jump(pos token.Pos, label int) {
	l.emit(pos, tla.Transition(at(label)))
}

const nilPointerPanic = "panic: runtime error: invalid memory address or nil pointer dereference"

func (l *lowerer) checkNil(pos token.Pos, value string) {
	l.panics(pos, value+` = ""`, nilPointerPanic)
}

// halts adds a check for a state the model cannot follow, which ends the
// check as unfinished.
func (l *lowerer) halts(pos token.Pos, cond, reason string) {
	l.check(cond, "GoHalt(s, "+quote(reason+" at "+l.position(pos).String())+")")
}

// check adds a test to the next instruction. It applies only where Go
// evaluates the expression being read.
func (l *lowerer) check(cond, then string) {
	if len(l.guards) > 0 {
		cond = "(" + strings.Join(l.guards, " /\\ ") + ") /\\ (" + cond + ")"
	}
	l.checks = append(l.checks, check{cond, then})
}

// The lowering reserves NUL for labels. Strings represent it with nulRune.
var tlaEscapes = strings.NewReplacer(
	`\`, `\\`, `"`, `\"`, "\n", `\n`, "\t", `\t`, "\r", `\r`, "\f", `\f`, "\x00", string(nulRune),
)

// quote writes a Go string as a TLA+ string.
func quote(s string) string {
	if !utf8.ValidString(s) {
		s = string([]rune(s))
	}
	return `"` + tlaEscapes.Replace(s) + `"`
}

// enter makes a frame for a run of the function node and makes it current.
func (l *lowerer) enter(name string, node ast.Node) *frame {
	f := &frame{id: len(l.r.frames) + 1, name: name, parent: l.f, startPC: len(l.r.instrs) + 1, node: node}
	if node != nil {
		f.inTest = strings.HasSuffix(l.position(node.Pos()).Filename, "_test.go")
	}
	l.r.frames = append(l.r.frames, f)
	l.f = f
	return f
}

// local makes a slot of the current frame that holds a value of type t.
func (l *lowerer) local(name string, t types.Type) string {
	key := l.localWith(name, l.zero(t))
	l.f.keys[len(l.f.keys)-1].typ = t
	return key
}

// localWith makes a slot of the current frame with the zero value given.
func (l *lowerer) localWith(name, zero string) string {
	base := strconv.Itoa(l.f.id) + "." + name
	key := base
	for n := 2; slices.ContainsFunc(l.f.keys, func(s slot) bool { return s.key == key }); n++ {
		key = base + "#" + strconv.Itoa(n)
	}
	return l.addSlot(key, zero)
}

// temporary keeps a value for the duration of a statement.
func (l *lowerer) temporary(name, zero string) string {
	return l.addSlot(strconv.Itoa(l.f.id)+"."+name+"#"+strconv.Itoa(len(l.f.keys)+1), zero)
}

func (l *lowerer) addSlot(key, zero string) string {
	l.f.keys = append(l.f.keys, slot{key: key, zero: zero, order: l.r.slotCount})
	l.r.slotCount++
	return key
}

func (f *frame) bind(v *types.Var, key string) string {
	if f.vars == nil {
		f.vars = make(map[*types.Var]string)
	}
	f.vars[v] = key
	return key
}

// slot returns the slot of a variable of the function being walked.
func (l *lowerer) slot(id *ast.Ident, v *types.Var) (string, bool) {
	if key, ok := l.f.vars[v]; ok {
		return key, key != ""
	}
	if v.Pos() < l.f.node.Pos() || v.Pos() >= l.f.node.End() {
		l.refuse(id.Pos(), "%s is a variable of the function around this one, and the check cannot know what it holds: write the value here, or make it a constant", id.Name)
		return "", false
	}
	if !l.held(id.Pos(), v.Type(), "variable "+id.Name) {
		return l.f.bind(v, ""), false
	}
	// A variable that holds a sync value lives in an object of its own,
	// and the slot holds that object, as a pointer would.
	if l.escapes(v) {
		return l.f.bind(v, l.localWith(v.Name(), `""`)), true
	}
	return l.f.bind(v, l.local(v.Name(), v.Type())), true
}

// The CFG breaks compound statements into their parts. Index the parts
// that need their enclosing statement and check the syntax in the same
// walk. A function literal gets its own index when the call is lowered.
type roles struct {
	parent   map[ast.Node]ast.Stmt
	loops    []ast.Stmt               // outer loops precede their children
	switches map[ast.Node]*typeSwitch // assignment and clauses
}

func (l *lowerer) indexBody(body *ast.BlockStmt) roles {
	r := roles{parent: make(map[ast.Node]ast.Stmt)}
	ast.Inspect(body, func(n ast.Node) bool {
		switch s := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.BranchStmt:
			if s.Tok == token.GOTO {
				l.refuse(s.Pos(), "a scenario check does not read goto")
			}
		case *ast.DeclStmt:
			if decl, ok := s.Decl.(*ast.GenDecl); ok && decl.Tok == token.VAR {
				for _, spec := range decl.Specs {
					r.parent[spec] = s
				}
			}
		case *ast.ForStmt:
			r.loops = append(r.loops, s)
			if s.Post != nil {
				r.parent[s.Post] = s
			}
		case *ast.SelectStmt:
			if len(s.Body.List) == 0 {
				l.refuse(s.Pos(), "a scenario check does not read select {}, which waits for good: a caller that is to wait for good is a deadlock")
				l.whole = append(l.whole, [2]token.Pos{s.Pos(), s.End()})
				return false
			}
			for _, cc := range s.Body.List {
				clause := cc.(*ast.CommClause)
				r.parent[clause] = s
				if clause.Comm != nil {
					r.parent[clause.Comm] = clause
					if a, ok := clause.Comm.(*ast.AssignStmt); ok {
						r.parent[a.Lhs[0]] = clause
					}
				}
			}
		case *ast.RangeStmt:
			r.loops = append(r.loops, s)
			for _, e := range []ast.Expr{s.X, s.Key, s.Value} {
				if e != nil {
					r.parent[e] = s
				}
			}
		case *ast.SwitchStmt:
			if s.Tag != nil {
				r.parent[s.Tag] = s
				for _, clause := range s.Body.List {
					r.parent[clause] = s
				}
			}
		case *ast.TypeSwitchStmt:
			if r.switches == nil {
				r.switches = make(map[ast.Node]*typeSwitch)
			}
			sw := &typeSwitch{stmt: s}
			r.switches[s.Assign] = sw
			for _, clause := range s.Body.List {
				r.switches[clause] = sw
			}
		}
		return true
	})
	return r
}

// body walks the statements of the current frame's function. Its returns
// go to the frame's exit.
func (l *lowerer) body(body *ast.BlockStmt) {
	if body != l.picked {
		l.p.marks.Entered(l.position(body.Pos()))
	}
	roles := l.indexBody(body)
	graph := cfg.New(body, func(*ast.CallExpr) bool { return true })
	defer func(outer branching) { l.branching = outer }(l.branching)
	tags := map[*ast.SwitchStmt]string{}
	tests := roles.typeTests(graph)
	blocks := make([]int, len(graph.Blocks))
	for i := range blocks {
		blocks[i] = l.label()
	}
	outer := l.around
	// A call walked in the middle of a statement comes back to it.
	defer func(stating token.Pos) { l.stating = stating }(l.stating)
	// The branches between a select's cases hold nothing of their own.
	skip := map[int32]bool{}
	l.prune(graph, skip)
	for _, b := range graph.Blocks {
		if !b.Live || skip[b.Index] {
			continue
		}
		l.mark(blocks[b.Index])
		l.around = l.loopOf(roles.loops, b, outer)
		pos := body.Lbrace
		if b.Stmt != nil {
			pos = b.Stmt.Pos()
		}
		nodes := b.Nodes
		var cond ast.Expr
		if len(b.Succs) == 2 {
			if loop, ok := b.Stmt.(*ast.RangeStmt); ok && b.Kind == cfg.KindRangeLoop {
				l.stating = loop.Pos()
				l.turn(loop, blocks[b.Succs[0].Index], blocks[b.Succs[1].Index])
				continue
			}
			// The last node is the condition, except where the branch is
			// of a statement refused as a whole, as a select is.
			if len(nodes) > 0 {
				if last, ok := nodes[len(nodes)-1].(ast.Expr); ok {
					cond, nodes = last, nodes[:len(nodes)-1]
				}
			}
		}
		returned := false
		for _, n := range nodes {
			// A select reads its cases itself, and a case assigns what it
			// received before its body.
			parent := roles.parent[n]
			if _, skipped := parent.(*ast.CommClause); skipped {
				continue
			}
			pos = n.Pos()
			l.stating = pos
			switch s := parent.(type) {
			case *ast.ForStmt:
				l.nextTurn(s)
			case *ast.DeclStmt, *ast.RangeStmt, *ast.SwitchStmt:
				l.stating = s.Pos()
			}
			if sw := roles.switches[n]; sw != nil {
				l.switchedOn(sw)
				continue
			}
			returned = l.node(n, parent, tags)
		}
		if len(b.Succs) == 2 && b.Succs[0].Kind == cfg.KindSelectCaseBody {
			if sel, ok := roles.parent[b.Succs[0].Stmt].(*ast.SelectStmt); ok {
				l.stating = sel.Pos()
				l.results, l.temps = nil, nil
				l.lowerSelect(sel, b, blocks, skip)
				continue
			}
		}
		switch len(b.Succs) {
		case 0:
			if !returned {
				// The function's closing brace: a return with no values.
				l.jump(body.Rbrace, l.f.exit)
			}
		case 1:
			l.jump(pos, blocks[b.Succs[0].Index])
		case 2:
			yes, no := blocks[b.Succs[0].Index], blocks[b.Succs[1].Index]
			if t, ok := tests[b.Succs[1]]; ok && cond == nil {
				l.typeCase(t, yes, no)
				continue
			}
			if cond == nil {
				l.refuse(pos, "a scenario check does not read this statement")
				l.jump(pos, yes)
				continue
			}
			l.branching = branching{graph, b, cond}
			// The true edge enters the body of the if, for or case.
			stmt := b.Succs[0].Stmt
			l.stating = stmt.Pos()
			if sw, ok := roles.parent[stmt].(*ast.SwitchStmt); ok {
				l.results, l.temps = nil, nil
				if !l.ready(cond.Pos(), []ast.Expr{cond}, nil) {
					l.jump(cond.Pos(), yes)
					continue
				}
				// Where the case is an interface and the tag is not, Go puts
				// the tag in the case's interface, as in a comparison.
				tagged, tag := l.info.TypeOf(sw.Tag), read(tags[sw])
				if t := l.info.TypeOf(cond); isInterface(t) && !isInterface(tagged) {
					tagged, tag = t, l.box(cond.Pos(), tag, tagged, t)
				}
				other := l.comparand(cond, tagged)
				match := "FALSE"
				if k, ok := l.comparisonKind(cond.Pos(), tagged); ok {
					match = l.equal(cond.Pos(), tagged, k, tag, other)
				}
				l.branch(cond.Pos(), l.markedCase(sw, cond, match), yes, no)
				continue
			}
			if !l.settledBranch(cond, yes, no) {
				l.condition(cond, yes, no)
			}
		}
	}
	l.around = outer
}

// loopOf returns the innermost loop of the function that holds the block,
// or the loop around the call that runs the function.
func (l *lowerer) loopOf(loops []ast.Stmt, b *cfg.Block, outer int) int {
	if len(loops) == 0 {
		return outer
	}
	at := token.NoPos
	switch {
	case len(b.Nodes) > 0:
		at = b.Nodes[0].Pos()
	case b.Stmt != nil:
		at = b.Stmt.Pos()
	}
	var innermost ast.Stmt
	for _, loop := range slices.Backward(loops) {
		if loop.Pos() <= at && at < loop.End() {
			innermost = loop
			break
		}
	}
	if innermost == nil {
		return outer
	}
	loop := Loop{Function: l.f.name, Pos: l.position(innermost.Pos())}
	for i, known := range l.p.loops {
		if known == loop {
			return i + 1
		}
	}
	l.p.loops = append(l.p.loops, loop)
	return len(l.p.loops)
}

// when skips a block unless cond holds. Mark the returned label after
// the block. Unlike a statement branch, this leaves pending writes alone.
func (l *lowerer) when(pos token.Pos, cond string) int {
	after := l.label()
	l.emit(pos, tla.Transition(tla.If(cond, l.next(), at(after))))
	return after
}

// branch adds an instruction that goes one of two ways on a condition.
func (l *lowerer) branch(pos token.Pos, cond string, yes, no int) {
	to := tla.If(cond, at(yes), at(no))
	l.emit(pos, tla.Transition(to, l.settled()...))
}

// condition branches on a Go condition. Go reads the operands of && and ||
// one at a time and stops when the result is known, so each operand is a
// branch of its own.
func (l *lowerer) condition(e ast.Expr, yes, no int) {
	switch x := ast.Unparen(e).(type) {
	case *ast.UnaryExpr:
		if x.Op == token.NOT {
			l.condition(x.X, no, yes)
			return
		}
	case *ast.BinaryExpr:
		if x.Op == token.LAND || x.Op == token.LOR {
			second := l.label()
			if x.Op == token.LAND {
				l.condition(x.X, second, no)
			} else {
				l.condition(x.X, yes, second)
			}
			l.mark(second)
			l.condition(x.Y, yes, no)
			return
		}
	}
	l.results, l.temps = nil, nil
	if !l.ready(e.Pos(), []ast.Expr{e}, nil) {
		// Refused. The branch is written so the rest of the code is read.
		l.jump(e.Pos(), yes)
		return
	}
	l.branch(e.Pos(), l.marked(e, l.direct(e, types.Typ[types.Bool])), yes, no)
}

// node lowers one statement, and reports whether it was a return.
func (l *lowerer) node(n ast.Node, parent ast.Stmt, tags map[*ast.SwitchStmt]string) (returned bool) {
	// A variable the statement declared that lives in an object of its
	// own gets it once the statement has given it its value.
	defer l.settle(n.End())
	l.results, l.temps = nil, nil
	switch s := n.(type) {
	case *ast.EmptyStmt:
	case *ast.ExprStmt:
		l.statement(s)
	case *ast.AssignStmt:
		l.assign(s, nil)
	case *ast.IncDecStmt:
		op := token.ADD
		if s.Tok == token.DEC {
			op = token.SUB
		}
		if !l.ready(s.Pos(), []ast.Expr{s.X}, nil) {
			break
		}
		if p, ok := l.place(s.X); ok {
			one := &ast.BasicLit{ValuePos: s.TokPos, Kind: token.INT, Value: "1"}
			by := "1"
			if isDuration(p.typ) {
				by = spanOne
			}
			l.knownPlace(s.Pos(), p)
			value := l.arithmetic(s.Pos(), op, p.typ, p.read(), by, one)
			l.markChange(s.X, p)
			l.update(s.Pos(), p.store(value)...)
		}
	case *ast.ValueSpec:
		l.declare(s)
	case *ast.ReturnStmt:
		l.returns(s)
		return true
	case ast.Expr:
		if loop, ok := parent.(*ast.RangeStmt); ok {
			// What the loop ranges over is read once, here. Its variables
			// are given their values turn by turn.
			if s == loop.X {
				l.ranged(loop)
			}
			break
		}
		sw, ok := parent.(*ast.SwitchStmt)
		if !ok {
			l.refuse(s.Pos(), "a scenario check does not read this expression as a statement")
			break
		}
		if t := l.info.TypeOf(s); l.held(s.Pos(), t, "the value of this switch") && l.ready(s.Pos(), []ast.Expr{s}, nil) {
			tags[sw] = l.local("switch", t)
			l.update(s.Pos(), write(tags[sw])+" = "+l.direct(s, t))
		}
	case *ast.DeferStmt:
		l.deferred(s)
	case *ast.SendStmt:
		l.communicate(s)
	case *ast.GoStmt:
		l.launch(s, s.Call, nil)
	default:
		l.refuse(n.Pos(), "a scenario check does not read this statement (%T)", n)
	}
	return false
}

// statement lowers a call made for its effect alone.
func (l *lowerer) statement(s *ast.ExprStmt) {
	if received(s) != nil {
		l.communicate(s)
		return
	}
	call, ok := ast.Unparen(s.X).(*ast.CallExpr)
	if !ok {
		l.refuse(s.Pos(), "a scenario check does not read this expression as a statement")
		return
	}
	switch {
	case !l.ready(s.Pos(), []ast.Expr{s.X}, nil):
	case !l.call(call):
		// A conversion, read for what it may stop on.
		l.expr(call)
		l.update(s.Pos())
	case len(l.wipe) > 0:
		l.update(s.Pos())
	}
}

// declare lowers a var declaration. One without a value sets its variable
// to the zero value each time it runs, as Go does.
func (l *lowerer) declare(s *ast.ValueSpec) {
	var keys []string
	var declared []types.Type
	for _, name := range s.Names {
		if name.Name == "_" {
			keys, declared = append(keys, ""), append(declared, nil)
			continue
		}
		v, _ := l.info.def(name).(*types.Var)
		if v == nil {
			l.refuse(name.Pos(), "the type check did not resolve %s", name.Name)
			return
		}
		key, ok := l.slot(name, v)
		if !ok {
			return
		}
		keys, declared = append(keys, key), append(declared, v.Type())
	}
	var values []string
	if len(s.Values) > 0 {
		for i, t := range declared {
			if t != nil && l.copies(s.Names[i].Pos(), t, "the value of "+s.Names[i].Name) {
				return
			}
		}
		if !l.ready(s.Pos(), s.Values, nil) {
			return
		}
		var ok bool
		if values, ok = l.values(s.Pos(), s.Values, declared); !ok {
			return
		}
	}
	var clauses []string
	for i, key := range keys {
		switch {
		case key == "":
		case values != nil:
			clauses = append(clauses, write(key)+" = "+values[i])
		default:
			clauses = append(clauses, write(key)+" = "+l.zero(declared[i]))
		}
	}
	l.update(s.Pos(), clauses...)
	for _, name := range s.Names {
		if v, ok := l.info.def(name).(*types.Var); ok && l.escapes(v) {
			l.declared = append(l.declared, v)
		}
	}
}

// returns lowers a return: it fills the function's results and goes to its
// exit.
func (l *lowerer) returns(s *ast.ReturnStmt) {
	if len(s.Results) == 0 {
		l.jump(s.Pos(), l.f.exit)
		return
	}
	if !l.ready(s.Pos(), s.Results, nil) {
		return
	}
	values, ok := l.values(s.Pos(), s.Results, l.f.returns)
	if !ok {
		return
	}
	clauses := l.settled()
	for i, key := range l.f.results {
		if v, own := l.f.owned[i]; own {
			clauses = append(clauses, l.escaped(l.f.vars[v], v.Type()).store(values[i])...)
			continue
		}
		clauses = append(clauses, write(key)+" = "+values[i])
	}
	l.emit(s.Pos(), tla.Transition(at(l.f.exit), clauses...))
}

// values reads the right side of an assignment, a declaration or a return
// into places of the types want: that many expressions, or one call with
// that many results. A nil type is a value nothing keeps.
func (l *lowerer) values(pos token.Pos, exprs []ast.Expr, want []types.Type) ([]string, bool) {
	// v, ok := m[k]: the value, and whether the map holds the key, read
	// at one moment.
	if x, ok := ast.Unparen(exprs[0]).(*ast.IndexExpr); ok && len(exprs) == 1 && len(want) == 2 {
		if mt := l.mapOf(x.X); mt != nil && l.held(x.Pos(), mt.Elem(), types.ExprString(x)) {
			m, k := l.expr(x.X), l.lookupKey(x.Index, mt)
			if want[1] == nil {
				// The code drops whether the map holds the key.
				l.knownEntry(x.Pos(), mt, m, k)
			}
			return []string{l.box(x.Pos(), l.mapRead(mt, m, k, l.zero(mt.Elem())), mt.Elem(), want[0]), l.box(x.Pos(), l.mapHolds(mt, m, k), types.Typ[types.Bool], want[1])}, true
		}
	}
	if x := received(exprs[0]); len(exprs) == 1 && len(want) == 2 && x != nil {
		l.refuse(pos, "a scenario check reads v, ok := <-ch only as a statement of its own or as a case of a select")
		return nil, false
	}
	// v, ok := x.(*T): the value and whether the interface holds a T,
	// read at one moment.
	if x, ok := ast.Unparen(exprs[0]).(*ast.TypeAssertExpr); ok && len(exprs) == 1 && len(want) == 2 && x.Type != nil {
		return l.asserted(x, want)
	}
	if len(exprs) == 1 && len(want) > 1 {
		call, ok := ast.Unparen(exprs[0]).(*ast.CallExpr)
		if !ok || !l.call(call) || len(l.results[call]) != len(want) {
			l.refuse(pos, "a scenario check reads several values only from a call of a function it walks")
			return nil, false
		}
		var values []string
		results, _ := l.info.TypeOf(call).(*types.Tuple)
		for i, key := range l.results[call] {
			value := read(key)
			if results != nil && i < results.Len() {
				value = l.box(call.Pos(), value, results.At(i).Type(), want[i])
			}
			values = append(values, value)
		}
		return values, true
	}
	if len(exprs) != len(want) {
		l.refuse(pos, "the type check did not resolve this statement")
		return nil, false
	}
	var values []string
	for i, e := range exprs {
		values = append(values, l.direct(e, want[i]))
	}
	return values, true
}

// direct reads an expression that may be, as a whole, a call, as a value of
// the type to. Such a call has one place in the order of steps. A call
// inside a larger expression has none that Go fixes against the reads beside
// it.
func (l *lowerer) direct(e ast.Expr, to types.Type) string {
	call, ok := ast.Unparen(e).(*ast.CallExpr)
	if !ok || inlineBuiltin(builtinName(l.info.base, call.Fun)) {
		return l.carried(e, to)
	}
	before := l.refusals
	if !l.call(call) {
		return l.carried(e, to)
	}
	if len(l.results[call]) == 1 {
		return l.box(e.Pos(), read(l.results[call][0]), l.info.TypeOf(call), to)
	}
	// A call that was refused gives nothing. Any other call here gives one
	// value, or the package would not compile.
	if l.refusals == before {
		l.refuse(e.Pos(), "%s gives %d values where one is used", types.ExprString(call.Fun), len(l.results[call]))
	}
	return "FALSE"
}

// asserted reads v, ok := x.(T) for a type T of a name the model gives the
// values an interface holds: the value where the interface holds a T, and
// T's zero value and false where it holds another type or nil. A T that is
// itself an interface is refused, since which types implement it is not
// what the model holds.
func (l *lowerer) asserted(x *ast.TypeAssertExpr, want []types.Type) ([]string, bool) {
	t := l.info.TypeOf(x.Type)
	if types.IsInterface(t) {
		return l.assertedInterface(x.Pos(), l.expr(x.X), t, want), true
	}
	name, ok := spelled(t)
	if !ok || !l.held(x.Pos(), t, types.ExprString(x)) {
		l.refuse(x.Pos(), "%s asserts a %s, which a scenario check does not read", types.ExprString(x), types.TypeString(t, l.qualify))
		return nil, false
	}
	box := l.expr(x.X)
	// What a call outside the package returned holds a type the check does
	// not know: it may be the one asked for.
	for _, made := range []string{outsideError, outsideValue} {
		l.halts(x.Pos(), boxedType(box)+" = "+quote(made), "this type assertion asks what a call outside the package returned, whose type the check does not know: give the call a stub,")
	}
	holds := "(" + boxedType(box) + " = " + quote(name) + ")"
	value := "(IF " + holds + " THEN " + boxedValue(box) + " ELSE " + l.zero(t) + ")"
	return []string{l.box(x.Pos(), value, t, want[0]), l.box(x.Pos(), holds, types.Typ[types.Bool], want[1])}, true
}
