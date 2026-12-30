package modelcheck

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"os"
	"path/filepath"

	"golang.org/x/tools/go/cfg"

	"go.kenn.io/go2tla/internal/instrument"
	"go.kenn.io/go2tla/internal/process"
)

// probes records which Go nodes can witness a routine's steps. The
// generator needs the same edges but no source extents or recording checks.
type probes struct {
	root  extent
	marks []mark
}

// A mark ties steps of a program to a Go node whose execution a real run can
// show, so a recording of the code can name the steps it took. Conform reads
// them. The walk only appends them: they change no step, so a model generates
// the same module with or without them.
type mark struct {
	kind instrument.Kind
	// at is the node: a call, a condition, or a loop's body.
	at extent
	// frame is the walk of a declared function the node was read in. An
	// actor's own function is frame 1, and each followed call starts another.
	// A function followed at two calls is two frames, and a function literal
	// called in place belongs to the frame around it.
	frame int
	// steps index program.edges. For a condition they are the true step,
	// then the false step. For any other mark they are the steps one of
	// which the node's execution completes.
	steps []int
	// starts are the counters a caller can be at before a sync call runs.
	starts []int
	// optional says the steps also happen when the node does not run: the
	// returns of a function whose one deferred call was never registered.
	optional bool
	// values is how many values the case this mark is on has, when it has
	// several. The first values steps are theirs, in order. tag is the
	// value the switch is on, which the probed copy keeps so that the
	// probe in the case's body can say which of the values matched.
	values int
	tag    extent
	// deferred says the node is the call of a defer statement.
	deferred bool
	// multi says a followed call or a sync call has more or fewer results
	// than one, so no expression can wrap it where it stands.
	multi bool
	// result names where the model keeps what a Try call returned, so the
	// line of that step can state what the call really returned.
	result string
	// The rest is for a followed call: the body of the function it enters,
	// that function's frame, and the counter its returns go to.
	body   extent
	callee int
	done   int
	// refuse says why a recording could not rely on this mark, or is empty.
	refuse string
}

// extent is a Go node as its file has it on disk: a //line directive changes
// pos, which messages show, and never the bytes to rewrite.
type extent struct {
	file       string
	start, end int
	pos        token.Position
}

// Keep the original positions before adopt renames identifiers or
// replaces *p with the caller's variable. Only nodes that actually get
// probes need file paths, line numbers and byte offsets.
type span struct {
	start, end token.Pos
	deref      bool
}

type positions map[ast.Node]span

// Expressions and clauses can start or end at an identifier that
// changes length. Blocks mark the bodies we have already visited.
func (p positions) remember(n ast.Node) {
	switch n.(type) {
	case *ast.BlockStmt, *ast.CaseClause, *ast.CommClause, ast.Expr:
		if _, known := p[n]; !known {
			p[n] = span{start: n.Pos(), end: n.End()}
		}
		if star, ok := n.(*ast.StarExpr); ok {
			if id, ok := ast.Unparen(star.X).(*ast.Ident); ok {
				p[id] = span{start: star.Pos(), end: star.End(), deref: true}
			}
		}
	}
}

func (w *walk) at(fset *token.FileSet, n ast.Node) extent {
	pos, ok := w.original[n]
	if !ok {
		pos = span{start: n.Pos(), end: n.End()}
	}
	from, to := fset.PositionFor(pos.start, false), fset.PositionFor(pos.end, false)
	file := from.Filename
	if abs, err := filepath.Abs(file); err == nil {
		file = abs
	}
	return extent{file: file, start: from.Offset, end: to.Offset, pos: fset.Position(pos.start)}
}

// valuesRefusal explains a case with several values whose matching value a
// probe cannot name, or returns "". The probe in the case's body compares
// each value with the switch's own, which the probed copy keeps in a
// variable. That needs a place to declare the variable, and values that
// can be read a second time with nothing happening. The comparisons are
// written in the copy, so whatever Go compares in the case it compares
// there, and the kinds of the values need no check here.
func (w *walk) valuesRefusal(src *checked, sw *ast.SwitchStmt, clause *ast.CaseClause) string {
	const which = "a recording cannot tell which value of this case matched: "
	if sw.Init != nil {
		return which + "the switch has a statement before its value, " + spelling(sw.Init) + ", which leaves the probed copy no place to keep that value. Give each value a case of its own, or move the statement out of the switch"
	}
	for _, value := range clause.List {
		// A constant, or a plain name, reads the same twice and does nothing.
		constant := src.info.Types[value].Value != nil
		plain := false
		switch x := ast.Unparen(value).(type) {
		case *ast.Ident:
			plain = true
		case *ast.SelectorExpr:
			if id, ok := x.X.(*ast.Ident); ok {
				_, plain = src.object(id).(*types.PkgName)
			}
		}
		written := spelling(value)
		// The probe repeats the original *p, even after adoption.
		if expr := ast.Unparen(value); w.original[expr].deref {
			at := w.at(src.fset, expr)
			plain, written = false, "*"+written
			// The message names it as the file does.
			if file, err := os.ReadFile(at.file); err == nil && at.end <= len(file) {
				written = string(file[at.start:at.end])
			}
		}
		if !constant && !plain {
			return which + "the probe would have to read " + written + " a second time, and only a constant or a plain name reads the same twice with nothing else happening. Give that value a case of its own"
		}
	}
	return ""
}

// followRefusal explains a followed call that the types do not say runs
// the function the model follows, or returns "". A recording sees that
// function entered after the call's probe. It does not see who entered it:
// a function with no probes that the call really runs, and that calls the
// followed one, would pass for it. So the call must be one whose function
// the types name, and that function must be the one followed.
func followRefusal(src *checked, call *ast.CallExpr, fset *token.FileSet, followed *ast.FuncDecl) string {
	fun, obj, _ := src.callee(call.Fun)
	what := "the followed call " + spelling(call.Fun)
	runs, ok := obj.(*types.Func)
	switch {
	case obj == nil:
		return what + " is one the types do not resolve, so they do not say it runs " + Selector(followed) + ", and a recording cannot tell a call that runs it from one that runs something else that calls it"
	case !ok:
		return what + " calls a function held in " + spelling(fun) + ", so the types do not say it runs " + Selector(followed) + ", and a recording cannot tell a call that runs it from one that runs something else that calls it"
	case dispatched(runs):
		return what + " goes through an interface, so the types do not say it runs " + Selector(followed) + ", and a recording cannot tell a call that runs it from one that runs something else that calls it"
	}
	runs = runs.Origin()
	// The two are read by different checks of the source, so they are
	// compared by where they are declared.
	at := src.fset
	if runs.Pkg() != src.pkg {
		at = importedFiles()
	}
	want := fset.Position(followed.Name.Pos())
	if at != nil {
		if got := at.Position(runs.Pos()); got.IsValid() && got.Filename != "" {
			// Two functions can share a line, so the names count too.
			named := runs.Name() == followed.Name.Name
			if recv := runs.Signature().Recv(); recv != nil || followed.Recv != nil {
				t := types.Type(nil)
				if recv != nil {
					t = recv.Type()
					if p, ok := t.(*types.Pointer); ok {
						t = p.Elem()
					}
				}
				// The name is the one the declaration has, which can be
				// another name for the type.
				on, _ := t.(interface{ Obj() *types.TypeName })
				named = named && on != nil && on.Obj().Name() == process.Receiver(followed)
			}
			if named && samePath(got.Filename, want.Filename) && got.Line == want.Line {
				return ""
			}
			return fmt.Sprintf("the model follows the call %s into %s, and the types say the call runs %s, declared at %s:%d", spelling(call.Fun), Selector(followed), funcName(runs), got.Filename, got.Line)
		}
	}
	return what + " runs " + funcName(runs) + ", and the types do not say where that is declared, so they do not say it is " + Selector(followed)
}

// rangeRefusal explains a range loop a recording cannot rely on, or returns
// "". Go runs the body of a range over a function inside that function, as
// the function it hands it to call. A recording leaves out what happens
// inside a function the model does not follow, so when the function ranged
// over has probes of its own, the body's steps would be left out with it.
// No other loop runs its body anywhere but in the function that holds it.
// A loop whose kind the types do not give may be one over a function.
func rangeRefusal(src *checked, loop *ast.RangeStmt) string {
	t := src.typeOf(loop.X)
	// A walk that spelled *p as the caller's x left the pointer's type on it.
	for t != nil {
		pointer, ok := t.Underlying().(*types.Pointer)
		if !ok {
			break
		}
		t = pointer.Elem()
	}
	if t == nil {
		return fmt.Sprintf("the types do not say what %s ranges over, and it may be a function, whose loop body Go runs inside that function where a recording does not look", rangeKey(loop))
	}
	switch kind := t.Underlying().(type) {
	case *types.Basic:
		// Go ranges over an integer and a string. Any other basic kind
		// here is the types' word for a type they could not read.
		if kind.Info()&(types.IsInteger|types.IsString) != 0 {
			return ""
		}
	case *types.Slice, *types.Array, *types.Map, *types.Chan:
		return ""
	case *types.Signature:
		return fmt.Sprintf("%s ranges over a function, and Go runs the loop body inside that function, where a recording does not look", rangeKey(loop))
	}
	return fmt.Sprintf("the types do not say that %s ranges over no function, and Go runs the body of a range over a function inside that function, where a recording does not look", rangeKey(loop))
}

// intervening names a call that runs between the probe of a followed call
// and the entry to the function it follows, or returns "". Such a call could
// enter that function first, and a recording could not tell which entry is
// the followed one. A probe wraps a call with one result where it stands, so
// only the calls in its function expression and arguments run after it. A
// call with several results cannot be wrapped: its probe goes before the
// statement, and every other call of the statement runs after it. A
// conversion or a call of a built-in enters nothing.
func intervening(src *checked, stmt ast.Node, call *ast.CallExpr, multi bool) string {
	var found string
	harmless := func(c *ast.CallExpr) bool {
		if src == nil || src.info == nil {
			return false
		}
		tv, ok := src.info.Types[c.Fun]
		return ok && (tv.IsType() || tv.IsBuiltin())
	}
	look := func(root ast.Node) {
		ast.Inspect(root, func(n ast.Node) bool {
			switch c := n.(type) {
			case *ast.FuncLit:
				// Declaring a function literal runs nothing.
				return false
			case *ast.CallExpr:
				if c == call {
					// Its own parts are looked at below.
					return false
				}
				if found == "" && !harmless(c) {
					found = spelling(c)
				}
			}
			return found == ""
		})
	}
	look(call.Fun)
	for _, arg := range call.Args {
		look(arg)
	}
	if multi && stmt != nil {
		look(stmt)
	}
	return found
}

// severalResults reports whether a call has more or fewer results than one. The
// type check says so when it resolved the call. Otherwise the statement
// does: a call that gives several variables their values, or is a whole
// statement, is not a single value.
func severalResults(src *checked, stmt ast.Node, call *ast.CallExpr) (multi bool) {
	if src != nil && src.info != nil {
		if tv, ok := src.info.Types[call]; ok && tv.Type != nil {
			tuple, isTuple := tv.Type.(*types.Tuple)
			return isTuple && tuple.Len() != 1
		}
	}
	switch s := stmt.(type) {
	case *ast.AssignStmt:
		return len(s.Lhs) > 1 && len(s.Rhs) == 1
	case *ast.ValueSpec:
		return len(s.Names) > 1 && len(s.Values) == 1
	}
	return false
}

// refusal explains a followed call a recording cannot rely on.
func refusal(src *checked, stmt ast.Node, call *ast.CallExpr, multi bool) string {
	other := intervening(src, stmt, call, multi)
	if other == "" {
		return ""
	}
	return fmt.Sprintf("the followed call %s runs %s first, which could enter the followed function before it does, and a recording could not tell the two entries apart", spelling(call.Fun), other)
}

// unmarkedCycle looks for a way to go around through steps a recording
// cannot see: those in no mark, and those of an optional one. It returns
// where one such step is. Between two probes a caller takes only these
// steps, so with no cycle the path of them from one probe to the next ends.
func (p *routineBody) unmarkedCycle() (token.Position, bool) {
	seen := make([]bool, len(p.edges))
	for _, m := range p.probes.marks {
		if !m.optional {
			for _, step := range m.steps {
				seen[step] = true
			}
		}
	}
	next := map[int][]int{}
	for i, e := range p.edges {
		if !seen[i] {
			next[e.from] = append(next[e.from], i)
		}
	}
	// Only nodes with outgoing steps are in next. While visiting a node
	// its entry is nil, so a second visit finds a back edge. Once all its
	// paths have ended we can forget the node altogether.
	var at token.Position
	var visit func(pc int) bool
	visit = func(pc int) bool {
		steps, pending := next[pc]
		if steps == nil {
			return pending
		}
		next[pc] = nil
		for _, i := range steps {
			if visit(p.edges[i].to) {
				if !at.IsValid() {
					at = p.edges[i].pos
				}
				return true
			}
		}
		delete(next, pc)
		return false
	}
	for pc := range next {
		if visit(pc) {
			return at, true
		}
	}
	return at, false
}

// funcName writes a function as FullName does, with each package by its name
// rather than its import path, as the code under check spells it.
func funcName(fn *types.Func) string {
	byName := func(p *types.Package) string { return p.Name() }
	recv := fn.Signature().Recv()
	switch {
	case recv == nil && fn.Pkg() != nil:
		return fn.Pkg().Name() + "." + fn.Name()
	case recv == nil:
		return fn.Name()
	}
	if pointer, ok := recv.Type().(*types.Pointer); ok {
		return "(*" + types.TypeString(pointer.Elem(), byName) + ")." + fn.Name()
	}
	return types.TypeString(recv.Type(), byName) + "." + fn.Name()
}

// Start a mark in the frame where this Go node executes. Finish filling
// it before appending the next mark, which may grow the slice.
func (st *cursor) probe(kind instrument.Kind, node ast.Node, steps ...int) *mark {
	f, p := st.bindings.at, st.p.probes
	p.marks = append(p.marks, mark{kind: kind, at: st.at(f.fset, node), frame: f.walk, steps: steps})
	return &p.marks[len(p.marks)-1]
}

func unkeptTry(name string) string {
	return fmt.Sprintf("a recording cannot check what %s returned: the model keeps the result of such a call only where a condition, a switch or a local of its own reads it, and here nothing does", name)
}

// A single optional defer shares the frame's return steps. A stacked
// defer has its own step, observed when it is popped.
func (st *cursor) markDeferred(s site, steps []int, optional bool) {
	kind := instrument.Run
	if s.sync {
		kind = instrument.Sync
	}
	m := st.probe(kind, s.call, steps...)
	m.deferred, m.optional = true, optional
	if s.unkept {
		m.refuse = unkeptTry(s.key)
	}
	if optional || s.sync {
		m.starts = make([]int, len(steps))
		for i, step := range steps {
			m.starts[i] = st.p.edges[step].from
		}
	}
}

// Only edges that reach the continuation complete a sync call. For
// Once.Do the function's own probe distinguishes running from waiting.
func (st *cursor) markSync(use *builtinUse, n ast.Node, before, added int) {
	if st.p.probes == nil {
		return
	}
	once := use.kind() == Once && use.op == "Do"
	var ran []int
	var ends []int
	for i := added; i < len(st.p.edges); i++ {
		e := &st.p.edges[i]
		if e.to == st.current {
			ends = append(ends, i)
		} else if once && !use.holder && e.from == before {
			ran = append(ran, i)
		}
	}
	if once && !use.holder && len(use.call.Args) == 1 {
		st.probe(instrument.Ran, use.call.Args[0], ran...)
	}
	done := st.probe(instrument.Sync, use.call, ends...)
	done.starts, done.result = []int{before}, use.kept
	done.multi = severalResults(st.bindings.at.names.src, n, use.call)
	switch {
	case once && use.holder:
		done.refuse = fmt.Sprintf("a recording cannot tell whether the call %s ran its function or found it done: the function was given to sync.OnceFunc, OnceValue or OnceValues where the variable was made, and no probe goes there yet", use.callee)
	case use.spec.result && use.kept == "":
		done.refuse = unkeptTry(use.callee)
	}
}

func (st *cursor) markEntries(graph *cfg.CFG, first int) {
	if st.p.probes == nil {
		return
	}
	f := st.bindings.at
	// One probe per case body, including any fallthrough into the case.
	for _, b := range graph.Blocks {
		entry := st.flow.caseBody(b)
		if !b.Live || entry == nil {
			continue
		}
		clause := b.Stmt.(*ast.CaseClause)
		in := st.probe(instrument.Turn, clause, entry.steps...)
		if entry.values > 1 {
			in.values, in.tag = entry.values, st.at(f.fset, entry.sw.Tag)
			in.refuse = st.valuesRefusal(f.names.src, entry.sw, clause)
		}
	}
	// A for without a condition starts a trip on every edge into its body.
	for _, b := range graph.Blocks {
		loop, ok := b.Stmt.(*ast.ForStmt)
		if !ok || !b.Live || b.Kind != cfg.KindForBody || loop.Cond != nil {
			continue
		}
		turn := st.probe(instrument.Turn, loop.Body)
		for i := first; i < len(st.p.edges); i++ {
			if st.p.edges[i].to == st.base+int(b.Index) {
				turn.steps = append(turn.steps, i)
			}
		}
	}
}

func (st *cursor) markTurn(node ast.Node, step int) {
	if st.p.probes == nil {
		return
	}
	if loop, ok := node.(*ast.RangeStmt); ok {
		st.probe(instrument.Turn, loop.Body, step).refuse = rangeRefusal(st.bindings.at.names.src, loop)
	} else {
		st.probe(instrument.Turn, node, step)
	}
}

func (st *cursor) markCondition(e ast.Expr) {
	if st.p.probes != nil {
		n := len(st.p.edges)
		st.probe(instrument.Cond, e, n-2, n-1)
	}
}

func (st *cursor) markCall(call *ast.CallExpr, statement ast.Node, callee *frame) {
	if st.p.probes == nil {
		return
	}
	step := len(st.p.edges) - 1
	if callee.body != callee.decl.Body {
		// An inline literal stays in its caller's frame. Only a deferred
		// literal needs a separate observation at the caller's return.
		if statement == nil {
			st.probe(instrument.Run, call, step).deferred = true
		}
		return
	}
	src := st.bindings.at.names.src
	m := st.probe(instrument.Call, call, step)
	m.body = st.at(callee.fset, callee.body)
	m.callee, m.done, m.deferred = callee.walk, callee.done, statement == nil
	// A deferred call already evaluated its arguments at registration.
	if !m.deferred {
		m.multi = severalResults(src, statement, call)
		m.refuse = refusal(src, statement, call, m.multi)
	}
	// Seeing the entry identifies a call only when the types agree.
	if why := followRefusal(src, call, callee.fset, callee.decl); why != "" {
		m.refuse = why
	}
}
