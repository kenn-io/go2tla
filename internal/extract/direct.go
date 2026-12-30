package extract

import (
	"maps"
	"slices"
	"strconv"
	"strings"

	"go.kenn.io/go2tla/internal/tla"
)

// Direct compilation for acyclic synchronization steps.
//
// An action Actor<i>At<pc> normally wraps state in GoState, runs a chain of
// GoFrom operators through GoRun, and unpacks the result in GoCommit. When a
// step is acyclic and deterministic (or has bounded branching) without goroutine
// spawns, allocations, channels, or loops, compileDirect symbolically folds
// the step's instructions directly into a flat primed TLA+ action over goHeap,
// goLocals, goPC, goFatal, and goStop with UNCHANGED for untouched variables.
//
// This eliminates intermediate record/map cloning and lets Everystate compile
// the action natively and cache its transitions in the step cache.

const (
	maxDirectInstrs   = 80
	maxDirectBranches = 8
	maxDirectLeaves   = 16
)

// A nil action sends the entire step through GoRun. Defer writing until
// every path succeeds and the union of changed variables is known.
type directAction func(directCompiler, *strings.Builder)

type directLeaf struct {
	heapExpr    string
	heapClauses []heapClause
	reset       bool
	updates     []localWrite
	pc          int
	fatal, stop string
}

type heapClause struct {
	clause string // "![obj][\"f\"] = val"
	field  string // literal field name if single-field write, else ""
}

// The first read names the pre-step value. A write can restore that
// value, so compare the two only when the branch ends.
type localValue struct{ initial, current string }

type symEnv struct {
	locals      map[string]localValue
	heapExpr    string          // "goHeap" or a LET var name "h1"
	heapClauses []heapClause    // pending EXCEPT clauses on heapExpr
	known       map[string]bool // presence distinguishes a known false condition from an unknown one
	lets        [][2]string     // LET bindings emitted in the current scope
}

// Each branch inherits the values and facts at the split. Its new LET
// bindings belong inside that branch, so it starts with an empty list.
func (e *symEnv) clone() *symEnv {
	return &symEnv{
		locals:      maps.Clone(e.locals),
		heapExpr:    e.heapExpr,
		heapClauses: slices.Clone(e.heapClauses),
		known:       maps.Clone(e.known),
	}
}

func (e *symEnv) withLets(body directAction) directAction {
	bindings := e.lets
	if body == nil || len(bindings) == 0 {
		return body
	}
	return func(c directCompiler, out *strings.Builder) {
		out.WriteByte('(')
		writeLets(out, bindings)
		out.WriteByte(' ')
		body(c, out)
		out.WriteByte(')')
	}
}

type directCompiler struct {
	lay       *localLayout
	actorQ    string
	startPC   int
	changed   [len(variables)]bool // union of writes across completed branches
	varCount  int
	heapCount int
	branches  int
	leaves    int
	steps     int
}

func (c *directCompiler) freshVar() string {
	c.varCount++
	return "v" + strconv.Itoa(c.varCount)
}

func (c *directCompiler) freshHeap() string {
	c.heapCount++
	return "h" + strconv.Itoa(c.heapCount)
}

func (c *directCompiler) bind(env *symEnv, expr string) string {
	if tla.Atomic(expr) {
		return expr
	}
	name := c.freshVar()
	env.lets = append(env.lets, [2]string{name, expr})
	return name
}

func heapUpdate(base string, clauses []heapClause) string {
	parts := make([]string, len(clauses))
	for i, h := range clauses {
		parts[i] = h.clause
	}
	return "[" + base + " EXCEPT " + strings.Join(parts, ", ") + "]"
}

func (c *directCompiler) flushHeap(env *symEnv) {
	if len(env.heapClauses) == 0 {
		return
	}
	name := c.freshHeap()
	env.lets = append(env.lets, [2]string{name, heapUpdate(env.heapExpr, env.heapClauses)})
	env.heapExpr = name
	env.heapClauses = nil
}

// A slot outside the starting call stack is still at its zero value.
// Look it up only when the action touches it.
func (c *directCompiler) initialZero(key string) string {
	loc, ok := c.lay.slotOf[key]
	if ok && (c.startPC < loc.frame.startPC || c.startPC > loc.frame.endPC) {
		s, _ := loc.frame.slotAt(loc.index)
		return s.zero
	}
	return ""
}

func (c *directCompiler) readLocal(env *symEnv, key string) string {
	if v, ok := env.locals[key]; ok {
		return v.current
	}
	if z := c.initialZero(key); z != "" {
		return z
	}
	name := c.freshVar()
	access := "goLocals[" + c.actorQ + "]" + c.lay.slotIndex(key)
	env.lets = append(env.lets, [2]string{name, access})
	env.locals[key] = localValue{name, name}
	return name
}

func (c *directCompiler) writeLocal(env *symEnv, key, val string) {
	slot, ok := env.locals[key]
	if !ok {
		slot.initial = c.initialZero(key)
		if val == slot.initial {
			return // the frame is already at its zero value
		}
	}
	slot.current = val
	env.locals[key] = slot
}

// compileDirect attempts to compile the synchronization point at startPC of
// routine r (for the named actor) directly into a flat primed TLA+ action.
// Returns the full action body (everything after `Name == `) and true on
// success, or "", false when the step should use GoRun.
func (r *routine) compileDirect(actor string, startPC int, lay *localLayout) (string, bool) {
	in := r.instrs[startPC-1]
	if in.stop == nil {
		return "", false
	}
	c := &directCompiler{lay: lay, actorQ: quote(actor), startPC: startPC}
	env := &symEnv{
		locals:   map[string]localValue{},
		heapExpr: "goHeap",
		known:    map[string]bool{},
	}

	var guardExpr string
	if in.guard != "" {
		g, ok := c.evalExpr(env, in.guard, nil)
		if !ok {
			return "", false
		}
		guardExpr = g
		// Record facts implied by the guard holding (such as a pointer already
		// dereferenced via goHeap[v] being non-nil, since "" is never a heap key).
		for conj := range tla.Split(guardExpr, " /\\ ") {
			conj = tla.Unparen(strings.TrimSpace(conj))
			if conj == "" {
				continue
			}
			env.known[conj] = true
			if before, ok := strings.CutSuffix(conj, ` # ""`); ok && tla.Atomic(before) {
				env.record(before+` = ""`, false)
			}
			if !strings.Contains(conj, "IF ") && !strings.Contains(conj, " \\/ ") {
				for rest := conj; ; {
					at := tla.Index(rest, "goHeap[")
					if at < 0 {
						break
					}
					end := tla.Closing(rest, at+len("goHeap"))
					if end < 0 {
						break
					}
					key := strings.TrimSpace(rest[at+len("goHeap[") : end])
					if tla.Atomic(key) && !strings.HasPrefix(key, `"`) {
						env.record(key+` = ""`, false)
					}
					rest = rest[end+1:]
				}
			}
		}
	}
	guardLets := env.lets
	env.lets = nil

	body := env.withLets(c.execBody(env, in.body, startPC, nil))
	if body == nil {
		return "", false
	}
	return c.render(guardExpr, guardLets, body), true
}

func (c *directCompiler) makeLeaf(env *symEnv, pc int, fatal, stop string) directAction {
	c.leaves++
	if c.leaves > maxDirectLeaves {
		return nil
	}
	leaf := directLeaf{
		heapExpr: env.heapExpr, heapClauses: env.heapClauses,
		reset: pc == 0 && fatal == "" && stop == "",
		pc:    pc, fatal: fatal, stop: stop,
	}
	if !leaf.reset {
		for key, slot := range env.locals {
			if slot.current != slot.initial {
				leaf.updates = append(leaf.updates, localWrite{key, slot.current})
			}
		}
	}
	c.changed[heapVar] = c.changed[heapVar] || env.heapExpr != "goHeap" || len(env.heapClauses) != 0
	c.changed[localsVar] = c.changed[localsVar] || leaf.reset || len(leaf.updates) != 0 || c.lay.nested && c.lay.top(c.startPC) != c.lay.top(pc)
	c.changed[pcVar] = c.changed[pcVar] || pc != c.startPC
	c.changed[fatalVar] = c.changed[fatalVar] || fatal != ""
	c.changed[stopVar] = c.changed[stopVar] || stop != ""
	return leaf.render
}

func (c *directCompiler) execPC(env *symEnv, curPC, nextPC int) directAction {
	if nextPC == 0 {
		return c.makeLeaf(env, 0, "", "")
	}
	if nextPC <= curPC || nextPC > len(c.lay.r.instrs) {
		return nil
	}
	in := c.lay.r.instrs[nextPC-1]
	if in.stop != nil {
		return c.makeLeaf(env, nextPC, "", "")
	}
	if in.loop != 0 {
		return nil
	}
	c.steps++
	if c.steps > maxDirectInstrs {
		return nil
	}
	return c.execBody(env, in.body, nextPC, nil)
}

// branch explores both outcomes of a condition the compiler cannot
// decide. A terminal panic or halt check does not use the branch budget.
func (c *directCompiler) branch(env *symEnv, cond string, isCheck bool, run func(*symEnv, bool) directAction) directAction {
	if !isCheck {
		c.branches++
		if c.branches > maxDirectBranches {
			return nil
		}
	}
	// Both arms end the current path. The second can take ownership of
	// its maps and pending writes, with its own scope for new LET bindings.
	arm := func(child *symEnv, truth bool) directAction {
		fact := tla.Unparen(strings.TrimSpace(cond))
		child.record(fact, truth)
		if negated, ok := strings.CutPrefix(fact, "~"); ok {
			child.record(tla.Unparen(strings.TrimSpace(negated)), !truth)
		}
		return child.withLets(run(child, truth))
	}
	then := arm(env.clone(), true)
	if then == nil {
		return nil
	}
	other := *env
	other.lets = nil
	otherwise := arm(&other, false)
	if otherwise == nil {
		return nil
	}
	return func(c directCompiler, out *strings.Builder) {
		out.WriteString("(IF " + cond + " THEN ")
		then(c, out)
		out.WriteString(" ELSE ")
		otherwise(c, out)
		out.WriteByte(')')
	}
}

func (c *directCompiler) execBody(env *symEnv, text string, pc int, renames map[string]string) directAction {
	text = tla.Unparen(strings.TrimSpace(text))
	if text == "" {
		return nil
	}
	// GoPanic(s, msg)
	if arg, ok := matchTwoArgCall(text, "GoPanic"); ok {
		msg, ok := c.evalExpr(env, arg, renames)
		if !ok {
			return nil
		}
		return c.makeLeaf(env, pc, msg, "")
	}
	// GoHalt(s, reason)
	if arg, ok := matchTwoArgCall(text, "GoHalt"); ok {
		reason, ok := c.evalExpr(env, arg, renames)
		if !ok {
			return nil
		}
		return c.makeLeaf(env, pc, "", reason)
	}
	// IF cond THEN a ELSE b
	if condRaw, thenRaw, elseRaw, ok := tla.SplitIf(text); ok {
		cond, ok := c.evalExpr(env, condRaw, renames)
		if !ok {
			return nil
		}
		run := func(e *symEnv, truth bool) directAction {
			if truth {
				return c.execBody(e, thenRaw, pc, renames)
			}
			return c.execBody(e, elseRaw, pc, renames)
		}
		if val, known := evalStaticBool(cond, env); known {
			return run(env, val)
		}
		isCheck := isTerminalStop(thenRaw) || isTerminalStop(elseRaw)
		return c.branch(env, cond, isCheck, run)
	}
	// LET name == expr IN body
	if name, expr, body, ok := tla.SplitLet(text); ok {
		val, ok := c.evalExpr(env, expr, renames)
		if !ok {
			return nil
		}
		scope := make(map[string]string, len(renames)+1)
		maps.Copy(scope, renames)
		scope[name] = c.bind(env, val)
		return c.execBody(env, body, pc, scope)
	}
	if state, ok := tla.SingleState(text); ok {
		return c.execExcept(env, state.Clauses, pc, renames)
	}
	return nil
}

func isTerminalStop(text string) bool {
	t := tla.Unparen(strings.TrimSpace(text))
	return strings.HasPrefix(t, "GoPanic(") || strings.HasPrefix(t, "GoHalt(") ||
		stopped(t)
}

type localWrite struct {
	key string
	val string
}

type heapWrite struct {
	path   string // empty for a whole heap replacement
	val    string
	usesAt bool
}

type directUpdate struct {
	resets []*frame
	locals []localWrite
	heap   []heapWrite
	fatal  string
	stop   string
	jump   tla.Jump
}

// Every clause of [s EXCEPT ...], including the jump condition, reads the
// old state. Both successors start with the writes from this instruction.
func (c *directCompiler) execExcept(env *symEnv, clauses string, pc int, renames map[string]string) directAction {
	u, ok := c.evalExcept(env, clauses, pc, renames)
	if !ok {
		return nil
	}
	c.applyWrites(env, &u)
	if u.fatal != "" || u.stop != "" {
		return c.makeLeaf(env, pc, u.fatal, u.stop)
	}
	j := u.jump
	if j.Cond == "" {
		return c.execPC(env, pc, j.Target)
	}
	return c.branch(env, j.Cond, false, func(e *symEnv, truth bool) directAction {
		if truth {
			return c.execPC(e, pc, j.Target)
		}
		return c.execPC(e, pc, j.ElsePC)
	})
}

func (c *directCompiler) evalExcept(env *symEnv, clauses string, pc int, renames map[string]string) (directUpdate, bool) {
	var u directUpdate
	var pcExpr string
	for update, ok := range tla.Updates(clauses) {
		lhs, rhs := update.Target, update.Value
		if !ok {
			return u, false
		}
		switch {
		case lhs == "!.pc":
			pcExpr = rhs
		case lhs == "!.f":
			u.fatal, ok = c.evalExpr(env, rhs, renames)
			if !ok {
				return u, false
			}
		case lhs == "!.x":
			u.stop, ok = c.evalExpr(env, rhs, renames)
			if !ok {
				return u, false
			}
		case lhs == "!.l":
			f, back := c.lay.r.frameReset(rhs)
			if f == nil {
				return u, false
			}
			u.resets = append(u.resets, f)
			for i, key := range back {
				u.locals = append(u.locals, localWrite{key, c.readLocal(env, f.results[i])})
			}
		case strings.HasPrefix(lhs, "!.l["):
			w, ok := c.evalLocalWrite(env, lhs, rhs, renames)
			if !ok {
				return u, false
			}
			u.locals = append(u.locals, w)
		case lhs == "!.h" || strings.HasPrefix(lhs, "!.h["):
			w, ok := c.evalHeapWrite(env, lhs[len("!.h"):], rhs, renames)
			if !ok {
				return u, false
			}
			u.heap = append(u.heap, w)
		default:
			return u, false // Leave other state fields to GoRun.
		}
	}
	var ok bool
	u.jump, ok = c.evalJump(env, pcExpr, pc, renames)
	return u, ok
}

func (c *directCompiler) evalLocalWrite(env *symEnv, lhs, rhs string, renames map[string]string) (localWrite, bool) {
	key, next, ok := flatIndexAt(lhs, len("!.l"))
	if !ok {
		return localWrite{}, false
	}
	if next == len(lhs) {
		if tla.HasOldValue(rhs) {
			rhs = tla.ReplaceOldValue(rhs, c.readLocal(env, key))
		}
		val, ok := c.evalExpr(env, rhs, renames)
		return localWrite{key: key, val: val}, ok
	}
	// A nested write updates the value already in the slot.
	path, ok := c.evalExpr(env, lhs[next:], renames)
	if !ok {
		return localWrite{}, false
	}
	val, ok := c.evalExpr(env, rhs, renames)
	if !ok {
		return localWrite{}, false
	}
	cur := c.readLocal(env, key)
	return localWrite{key: key, val: "[" + cur + " EXCEPT !" + path + " = " + val + "]"}, true
}

func (c *directCompiler) evalHeapWrite(env *symEnv, path, rhs string, renames map[string]string) (heapWrite, bool) {
	if path == "" {
		c.flushHeap(env)
		if tla.HasOldValue(rhs) {
			rhs = tla.ReplaceOldValue(rhs, env.heapExpr)
		}
		val, ok := c.evalExpr(env, rhs, renames)
		return heapWrite{val: val}, ok
	}
	path, ok := c.evalExpr(env, path, renames)
	if !ok {
		return heapWrite{}, false
	}
	val, ok := c.evalExpr(env, rhs, renames)
	return heapWrite{path: path, val: val, usesAt: tla.HasOldValue(rhs)}, ok
}

func (c *directCompiler) evalJump(env *symEnv, expr string, pc int, renames map[string]string) (tla.Jump, bool) {
	if expr == "" {
		return tla.Jump{Target: pc}, true
	}
	j, ok := tla.ParseJump(expr)
	if !ok || j.Cond == "" {
		return j, ok
	}
	cond, ok := c.evalExpr(env, j.Cond, renames)
	if !ok {
		return tla.Jump{}, false
	}
	if truth, known := evalStaticBool(cond, env); known {
		if !truth {
			j.Target = j.ElsePC
		}
		return tla.Jump{Target: j.Target}, true
	}
	j.Cond = cond
	return j, true
}

func (c *directCompiler) applyWrites(env *symEnv, u *directUpdate) {
	for _, f := range u.resets {
		for _, sl := range f.keys {
			c.writeLocal(env, sl.key, sl.zero)
		}
	}
	for _, lw := range u.locals {
		c.writeLocal(env, lw.key, c.bind(env, lw.val))
	}
	for _, hw := range u.heap {
		if hw.path == "" {
			name := c.freshHeap()
			env.lets = append(env.lets, [2]string{name, hw.val})
			env.heapExpr = name
			env.heapClauses = nil
		} else {
			if hw.usesAt {
				c.flushHeap(env)
			}
			field, end, ok := heapField(hw.path)
			if !ok || end != len(hw.path) {
				field = ""
			}
			env.heapClauses = append(env.heapClauses, heapClause{
				clause: "!" + hw.path + " = " + hw.val,
				field:  field,
			})
		}
	}
}

// evalExpr rewrites a TLA+ expression written over state record s to read from
// the symbolic environment env (goHeap, LET locals, and concrete actor name).
func (c *directCompiler) evalExpr(env *symEnv, expr string, renames map[string]string) (string, bool) {
	out := edits{text: expr}
	for pos := 0; pos < len(expr); {
		i, end, ok := tla.NextIdent(expr, pos)
		if !ok {
			return "", false
		}
		pos = end
		if i == len(expr) || i > 0 && expr[i-1] == '.' {
			continue
		}
		ident := expr[i:end]
		if ident != "s" {
			// Record field names before |-> retain their spelling.
			if ren, ok := renames[ident]; ok && !strings.HasPrefix(strings.TrimLeft(expr[end:], " "), "|->") {
				out.replace(i, end, ren)
			}
			continue
		}
		// Passing the entire state to an operator requires GoRun.
		if end == len(expr) || expr[end] != '.' {
			return "", false
		}
		pos++
		for pos < len(expr) && tla.IdentChar(expr[pos]) {
			pos++
		}
		switch expr[end+1 : pos] {
		case "me":
			out.replace(i, pos, c.actorQ)
		case "l":
			key, next, ok := flatIndexAt(expr, pos)
			if !ok {
				return "", false
			}
			out.replace(i, next, c.readLocal(env, key))
			pos = next
		case "h":
			if len(env.heapClauses) > 0 && !c.canReadHeapWithoutFlush(env, expr, i, pos) {
				c.flushHeap(env)
			}
			out.replace(i, pos, env.heapExpr)
		default:
			return "", false
		}
	}
	return out.result(), true
}

func (c *directCompiler) canReadHeapWithoutFlush(env *symEnv, expr string, startIdx, afterH int) bool {
	// Never skip flush if preceded by DOMAIN.
	before := strings.TrimRight(expr[:startIdx], " (")
	if strings.HasSuffix(before, "DOMAIN") {
		return false
	}
	field, _, ok := heapField(expr[afterH:])
	if !ok {
		return false
	}
	for _, hc := range env.heapClauses {
		if hc.field == "" || hc.field == field {
			return false
		}
	}
	return true
}

// heapField recognizes [object]["field"] at the start of a heap path.
func heapField(path string) (string, int, bool) {
	_, next := indexAt(path, 0)
	if next == 0 {
		return "", 0, false
	}
	return flatIndexAt(path, next)
}

func evalStaticBool(cond string, env *symEnv) (bool, bool) {
	c := tla.Unparen(strings.TrimSpace(cond))
	switch c {
	case "TRUE":
		return true, true
	case "FALSE":
		return false, true
	}
	if val, ok := env.known[c]; ok {
		return val, true
	}
	if strings.HasPrefix(c, "~") {
		if inner, ok := evalStaticBool(c[1:], env); ok {
			return !inner, true
		}
	}
	// Constant equality: `"a" = ""` -> FALSE, `"" = ""` -> TRUE
	if l, r, ok := tla.Pair(c, " = "); ok {
		if l == r && tla.Atomic(l) {
			return true, true
		}
		ls, lok := tla.Unquote(l)
		rs, rok := tla.Unquote(r)
		if lok && rok {
			return ls == rs, true
		}
	}
	return false, false
}

// As in evalStaticBool, a condition established by the guard takes
// precedence over an inference to the contrary on an unreachable path.
func (e *symEnv) record(cond string, val bool) {
	e.known[cond] = val || e.known[cond]
}
