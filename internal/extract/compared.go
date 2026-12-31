package extract

import (
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"maps"
	"math"
	"slices"
	"strings"

	"go.kenn.io/go2tla/internal/process"
)

// This file finds which constants the code compares a number or a text with
// that the outside call policy makes up, so that the policy can try them (see
// samples.go). It follows such a value through variables, fields, elements,
// arguments, results, conversions and a constant added to it.
//
// The lowering records what this needs and cannot tell from the syntax: the
// functions that run, which of them each call runs, also through a function
// value, an interface or a stub, and the calls the policy makes a value up for.
//
// One variable stands for all of its values, and one field for that of every
// object, whatever the order of the statements. So it finds more constants
// than a value can meet, which costs states and hides nothing.
//
// It also finds the comparisons that those values do not settle, as n*10 > 25 or
// n > used, and the check ends where the model comes to one (see unsettled.go).

// callID names a call by its place. A call the lowerer writes itself, as that
// of a function a library runs, is a new node each time the scenario is read.
type callID struct{ pos, end token.Pos }

func idOf(call *ast.CallExpr) callID { return callID{call.Pos(), call.Rparen} }

// id is idOf the call as written, where the lowerer reads T.m(x) as x.m().
func (l *lowerer) id(call *ast.CallExpr) callID {
	id := idOf(call)
	if l.receivers != nil {
		if written, ok := l.receivers.facts.rewritten[id]; ok {
			return written
		}
	}
	return id
}

// madeUp names a number or a text the policy makes up: a result of a call by its
// place, or what the call writes through an argument, whose place writtenAt gives.
// In a struct it is a field, and otherwise field is nil. In a map it is the key or
// the value, which may be of two kinds.
type madeUp struct {
	call  callID
	at    int
	field *types.Var
	key   bool
}

func (l *lowerer) placeAt(call *ast.CallExpr, at int) madeUp {
	return madeUp{call: l.id(call), at: at}
}

// keyAt is the place of the key of a map the call makes up.
func (l *lowerer) keyAt(call *ast.CallExpr, at int) madeUp {
	return madeUp{call: l.id(call), at: at, key: true}
}

func writtenAt(argument int) int { return -1 - argument }

// flowFacts is what the lowering saw run. It only grows while the scenario is
// read again.
type flowFacts struct {
	bodies map[ast.Node]bool
	runs   map[callID][]ast.Node
	// made holds the types of the value made up at each place, and into the
	// arguments one is written through.
	made map[madeUp][]types.Type
	into map[madeUp]ast.Expr
	// own holds the values the policy itself gives a number or a text at each
	// place, and names the function each call names.
	own   map[madeUp]ownValues
	names map[callID]string
	// rewritten gives the call as written for one the lowerer writes for it.
	rewritten map[callID]callID
}

type ownValues struct {
	t      types.Type
	values []string
	// array is set for the elements of an array, which have one place, and
	// sometimes for a text that Go's own may stand in place of.
	array, sometimes bool
}

func newFlowFacts(rules []GoRule) flowFacts {
	facts := flowFacts{map[ast.Node]bool{}, map[callID][]ast.Node{}, map[madeUp][]types.Type{}, map[madeUp]ast.Expr{}, map[madeUp]ownValues{}, map[callID]string{}, map[callID]callID{}}
	for _, rule := range rules {
		facts.bodies[rule.Func] = true
	}
	return facts
}

// runsBody records that the scenario runs the function node, for the call where
// one runs it.
func (l *lowerer) runsBody(call *ast.CallExpr, node ast.Node) {
	if l.receivers == nil || l.receivers.facts.bodies == nil {
		return
	}
	l.receivers.facts.bodies[node] = true
	if call == nil {
		return
	}
	if id := l.id(call); !slices.Contains(l.receivers.facts.runs[id], node) {
		l.receivers.facts.runs[id] = append(l.receivers.facts.runs[id], node)
	}
}

// makesUp records that the policy makes up a value of type t at the place made,
// for a call of the function name.
func (l *lowerer) makesUp(made madeUp, name string, t types.Type) {
	// A method no value of the scenario has does not run (see mayRunLibrary).
	if l.receivers == nil || l.receivers.facts.made == nil || l.ownMethod {
		return
	}
	l.receivers.facts.names[made.call] = name
	all := l.receivers.facts.made
	if !slices.ContainsFunc(all[made], func(have types.Type) bool { return types.Identical(have, t) }) {
		all[made] = append(all[made], t)
	}
}

// makesUpIn records that the call writes what it makes up through its argument.
func (l *lowerer) makesUpIn(call *ast.CallExpr, argument int, t types.Type) {
	made := l.placeAt(call, writtenAt(argument))
	l.makesUp(made, l.supplierName(call), t)
	if l.receivers != nil && l.receivers.facts.into != nil && !l.ownMethod {
		l.receivers.facts.into[made] = call.Args[argument]
	}
}

// printedAt is the place of a text fmt prints for arg, which the policy makes up.
func printedAt(arg ast.Expr) madeUp { return madeUp{call: callID{arg.Pos(), arg.End()}} }

// makesUpText records such a text, which the policy makes up only sometimes where
// it depends on what an interface holds.
func (l *lowerer) makesUpText(arg ast.Expr, what string, sometimes bool) {
	if l.receivers == nil || l.receivers.facts.own == nil {
		return
	}
	t := types.Typ[types.String]
	l.makesUp(printedAt(arg), what, t)
	l.receivers.facts.own[printedAt(arg)] = ownValues{t: t, values: l.anyValues(t), sometimes: sometimes}
}

// demand is what the code compares one made-up value with.
type demand struct {
	// texts are the texts it is compared with.
	texts map[string]bool
	// points are the numbers it is equal to or not, and cuts part the numbers
	// into the ranges that < and its like tell apart: each is the first of one.
	points, cuts map[int64]bool
}

func (d demand) equal(other demand) bool {
	return maps.Equal(d.texts, other.texts) && maps.Equal(d.points, other.points) && maps.Equal(d.cuts, other.cuts)
}

// learnDemands finds what the scenario compares its made-up values with, and
// reports whether that is news, so that the scenario has to be read again.
func (l *lowerer) learnDemands() bool {
	if len(l.receivers.facts.made) == 0 {
		return false
	}
	demands, compared := l.findDemands()
	news := !maps.EqualFunc(demands, l.receivers.demands, demand.equal) || !maps.EqualFunc(compared, l.receivers.compared, comparedAt.equal)
	l.receivers.demands, l.receivers.compared = demands, compared
	return news
}

// flowRef is one way a value gets somewhere. from is a *types.Var, a resultOf, a
// madeUp, a flowConst or unseen. steps is what constants did to it on the way,
// and computed is set where something else changed it.
type flowRef struct {
	from     any
	steps    *flowStep
	computed bool
	// key is set for a key of the map from, and asKey for a value that goes
	// into a map as a key of it.
	key, asKey bool
	// inPlace is set for what a statement as n++ makes of a variable's own
	// value. A way takes one such step, since each more would ask for another
	// value: a branch that only a second one leads to may be left out.
	inPlace bool
	// size is set for the length of a []byte. It depends on what the code made the
	// bytes from, as a text, and not on the value of an element.
	size bool
	// either is set for what min or max gives of two operands that are no constants.
	// One may stand in place of the other, so arithmetic on it is computed.
	either bool
}

type resultOf struct {
	node ast.Node
	i    int
}

type flowConst struct {
	number int64
	text   string
	isText bool
}

// unseen is a value the analysis knows nothing of, as one the code computes.
type unseen struct{}

// flowStep is one operation on a value and a constant, after the steps before.
// Two equal ways have one pointer (see step).
type flowStep struct {
	before *flowStep
	op     token.Token
	by     flowConst
	// left is set where the constant is the left operand.
	left bool
	// kind is the type a min, a max or a conversion gives, and from the type it
	// converts.
	kind, from types.BasicKind
	n          int
}

// lengthOf is len of a text, a step with no constant.
const lengthOf = token.ILLEGAL

// smallerOf and largerOf are min and max of a value and a constant.
const (
	smallerOf = token.LSS
	largerOf  = token.GTR
)

// convertedTo is a conversion to a type that does not hold every number of the other.
const convertedTo = token.TYPE

// maxFlowSteps bounds the steps, which a loop would add to without end.
const maxFlowSteps = 4

func (f *flow) step(s flowStep) *flowStep {
	if s.op == convertedTo && s.before != nil {
		if least, most := s.before.within(types.Typ[s.from]); keeps(s.from, s.kind, least, most) {
			return s.before // It changes no number, as byte(int(b)).
		}
	}
	s.n = 1
	if s.before != nil {
		s.n = s.before.n + 1
	}
	if have := f.steps[s]; have != nil {
		return have
	}
	f.steps[s] = &s
	return &s
}

// after gives the steps first and then those of next.
func (f *flow) after(first, next *flowStep) *flowStep {
	if next == nil {
		return first
	}
	s := *next
	s.before = f.after(first, next.before)
	return f.step(s)
}

// changed gives refs after one more step.
func (f *flow) changed(refs []flowRef, s flowStep) []flowRef {
	out := slices.Clone(refs)
	for i, r := range out {
		switch {
		case r.either && !s.bounds():
			out[i].steps, out[i].computed = nil, true
		case !r.computed:
			out[i].steps = f.after(r.steps, &s)
		}
	}
	return out
}

// apply gives what the steps make of v, or false where Go gives none, or one the
// analysis does not hold.
func (s *flowStep) apply(v flowConst) (flowConst, bool) {
	if s == nil {
		return v, true
	}
	v, ok := s.before.apply(v)
	if !ok {
		return v, false
	}
	if s.op == convertedTo {
		least, most := bounds(types.Typ[s.kind])
		return v, !v.isText && least <= v.number && v.number <= most
	}
	if s.op == lengthOf {
		return flowConst{number: int64(len(v.text))}, v.isText
	}
	if v.isText != s.by.isText {
		return v, false
	}
	x, y := v, s.by
	if s.op == smallerOf || s.op == largerOf {
		if y.holds(s.op, x) {
			x = y
		}
		return x, true
	}
	if s.left {
		x, y = y, x
	}
	if v.isText {
		return flowConst{text: x.text + y.text, isText: true}, s.op == token.ADD
	}
	op := s.op
	switch op {
	case token.QUO, token.REM:
		if y.number == 0 {
			return v, false
		}
		if op == token.QUO {
			op = token.QUO_ASSIGN // The quotient of integers.
		}
	case token.ADD, token.SUB, token.MUL, token.AND, token.OR, token.XOR, token.AND_NOT:
	case token.SHL, token.SHR:
		if y.number < 0 || y.number > 63 {
			return v, false
		}
		n, exact := constant.Int64Val(constant.Shift(constant.MakeInt64(x.number), op, uint(y.number)))
		return flowConst{number: n}, exact
	default:
		return v, false
	}
	n, exact := constant.Int64Val(constant.BinaryOp(constant.MakeInt64(x.number), op, constant.MakeInt64(y.number)))
	return flowConst{number: n}, exact
}

// added gives the constant k where the steps are sums that come to x + k, for an x
// that no min or max among them cuts off.
func (s *flowStep) added() (int64, bool) {
	total := int64(0)
	for ; s != nil; s = s.before {
		by := s.by.number
		switch {
		case s.bounds() || s.op == convertedTo:
		case s.by.isText || by > math.MaxInt32 || by < math.MinInt32:
			return 0, false
		case s.op == token.ADD:
			total += by
		case s.op == token.SUB && !s.left:
			total -= by
		default:
			return 0, false
		}
	}
	return total, true
}

// then gives the way through r and next, which is nearer the origin.
func (f *flow) then(r, next flowRef) flowRef {
	next.inPlace = next.inPlace || r.inPlace
	next.size = next.size || r.size
	next.computed = r.computed || next.computed || next.either && r.steps.moves()
	next.either = next.either || r.either
	if !next.computed {
		next.steps = f.after(next.steps, r.steps)
		next.computed = next.steps != nil && next.steps.n > maxFlowSteps
	}
	if next.computed {
		next.steps = nil
	}
	return next
}

type flow struct {
	l     *lowerer
	info  *types.Info
	facts flowFacts
	// in holds, for a variable or a result, what may be in it.
	in       map[any][]flowRef
	steps    map[flowStep]*flowStep
	compared []flowComparison
	// turns holds the comparisons in the condition of a for statement.
	turns map[ast.Node]bool
}

// flowComparison compares x and y. node is the expression the model compares
// them at, or nil where it does so in another way, as in a lookup.
type flowComparison struct {
	node ast.Node
	op   token.Token
	x, y []flowRef
}

// comparedAt is a comparison a made-up value comes to.
type comparedAt struct {
	op   token.Token
	x, y flowOrigins
}

func (c comparedAt) equal(other comparedAt) bool {
	return c.op == other.op && c.x.equal(other.x) && c.y.equal(other.y)
}

func (l *lowerer) findDemands() (map[madeUp]demand, map[ast.Node]comparedAt) {
	f := &flow{l: l, info: l.home.Info, facts: l.receivers.facts, in: map[any][]flowRef{}, steps: map[flowStep]*flowStep{}, turns: map[ast.Node]bool{}}
	for _, file := range l.home.Files {
		for _, d := range file.Decls {
			if d, ok := d.(*ast.GenDecl); ok {
				f.read(d, nil)
			}
		}
	}
	for node := range f.facts.bodies {
		if body := frameBody(node); body != nil {
			f.read(body, node)
		}
	}
	for made, all := range f.facts.made {
		if made.field != nil {
			f.edge(made.field, []flowRef{{from: made}})
			continue
		}
		for _, t := range all {
			for _, field := range l.madeFields(t) {
				v := field.v.Origin()
				f.edge(v, []flowRef{{from: madeUp{call: made.call, at: made.at, field: v}}})
			}
		}
	}
	for made, e := range f.facts.into {
		for _, to := range f.places(e) {
			f.edge(to, []flowRef{{from: made}})
		}
	}
	demands, compared := map[madeUp]demand{}, map[ast.Node]comparedAt{}
	for _, c := range f.compared {
		x, y := f.origins(c.x), f.origins(c.y)
		x.meets(c.op, y, demands)
		y.meets(flipped(c.op), x, demands)
		if c.node != nil && !f.turns[c.node] && len(x.made)+len(y.made) > 0 {
			compared[c.node] = comparedAt{c.op, x, y}
		}
	}
	return demands, compared
}

// madeField is a number or a text in a struct the policy fills. path leads to it
// through the structs held by value, so two of one type are told apart.
type madeField struct {
	path string
	v    *types.Var
}

// madeFields lists those of the struct a value of type t is, points to or holds as
// an element.
func (l *lowerer) madeFields(t types.Type) []madeField {
	seen := map[types.Type]bool{}
	for !seen[t] {
		seen[t] = true
		switch u := t.Underlying().(type) {
		case *types.Pointer:
			t = u.Elem()
		case *types.Slice:
			t = u.Elem()
		case *types.Map:
			t = u.Elem()
		}
	}
	return l.structFields(t, "")
}

func (l *lowerer) structFields(t types.Type, path string) []madeField {
	st, ok := t.Underlying().(*types.Struct)
	if k, _ := l.kindOf(t); !ok || k != record {
		return nil
	}
	var fields []madeField
	for field := range st.Fields() {
		at := path + "." + field.Name()
		switch k, _ := l.kindOf(field.Type()); k {
		case integer, text:
			fields = append(fields, madeField{at, field})
		case record:
			fields = append(fields, l.structFields(field.Type(), at)...)
		}
	}
	return fields
}

// flipped gives the operator of y op x for x op y.
func flipped(op token.Token) token.Token {
	switch op {
	case token.LSS:
		return token.GTR
	case token.GTR:
		return token.LSS
	case token.LEQ:
		return token.GEQ
	case token.GEQ:
		return token.LEQ
	}
	return op
}

// flowOrigins is where the values on one side of a comparison come from. other
// says that some come from elsewhere than a constant or a made-up value.
type flowOrigins struct {
	made   []flowMade
	consts []flowConst
	other  bool
}

// flowMade is a made-up value, and what the code did to it since.
type flowMade struct {
	madeUp
	steps    *flowStep
	computed bool
	either   bool
}

// equal compares them as sets: they are found in no order.
func (x flowOrigins) equal(y flowOrigins) bool {
	same := func(a, b flowMade) bool {
		return a.madeUp == b.madeUp && a.computed == b.computed && a.either == b.either && a.steps.equal(b.steps)
	}
	within := func(x, y flowOrigins) bool {
		return !slices.ContainsFunc(x.consts, func(c flowConst) bool { return !slices.Contains(y.consts, c) }) &&
			!slices.ContainsFunc(x.made, func(a flowMade) bool {
				return !slices.ContainsFunc(y.made, func(b flowMade) bool { return same(a, b) })
			})
	}
	return x.other == y.other && within(x, y) && within(y, x)
}

func (s *flowStep) equal(other *flowStep) bool {
	if s == nil || other == nil {
		return s == other
	}
	return s.op == other.op && s.by == other.by && s.left == other.left && s.kind == other.kind && s.from == other.from && s.before.equal(other.before)
}

func (x flowOrigins) meets(op token.Token, y flowOrigins, demands map[madeUp]demand) {
	for _, made := range x.made {
		by, sum := made.steps.added()
		if made.computed || !sum {
			continue
		}
		d, ok := demands[made.madeUp]
		if !ok {
			d = demand{map[string]bool{}, map[int64]bool{}, map[int64]bool{}}
			demands[made.madeUp] = d
		}
		for _, c := range y.consts {
			if c.isText {
				d.texts[c.text] = true
				if op != token.EQL && op != token.NEQ {
					// One after it.
					d.texts[c.text+" "] = true
				}
				continue
			}
			n := c.number - by
			if by != 0 && (by > 0) != (n < c.number) {
				continue // Past the ends of int64.
			}
			switch op {
			case token.EQL, token.NEQ:
				d.points[n] = true
			case token.LSS, token.GEQ:
				d.cuts[n] = true
			default:
				if n+1 > n {
					d.cuts[n+1] = true
				}
			}
		}
	}
}

// origins follows refs back to the constants and the made-up values.
func (f *flow) origins(refs []flowRef) flowOrigins {
	var out flowOrigins
	seen := map[flowRef]bool{}
	queue := slices.Clone(refs)
	for len(queue) > 0 {
		r := queue[0]
		queue = queue[1:]
		if seen[r] {
			continue
		}
		seen[r] = true
		switch from := r.from.(type) {
		case unseen:
			out.other = true
			continue
		case flowConst:
			v, ok := r.steps.apply(from)
			switch {
			case r.key: // An element, where a key is asked for.
			case r.computed || !ok:
				out.other = true
			case !slices.Contains(out.consts, v):
				out.consts = append(out.consts, v)
			}
			continue
		case madeUp:
			from.key = from.key || r.key
			if own, ok := f.facts.own[from]; !ok || r.size && !r.computed && !isString(own.t) {
				out.other = true // Not a number or a text, as an iterator.
				continue
			}
			// Bytes of a text may stand beside others, so their length is not the text's.
			out.made = append(out.made, flowMade{from, r.steps, r.computed || r.size, r.either})
			continue
		case *types.Var:
			// A field nothing gives a value holds zero.
			if from.IsField() && !r.key {
				queue = append(queue, f.then(r, flowRef{from: flowConst{isText: isString(from.Type())}}))
			}
		}
		if len(f.in[r.from]) == 0 {
			if v, ok := r.from.(*types.Var); !ok || !v.IsField() {
				out.other = true // As a parameter a library gives a value.
			}
		}
		for _, next := range f.in[r.from] {
			switch {
			case next.inPlace && r.inPlace:
				continue
			case next.asKey != r.key && (next.asKey || next.key):
				continue // A key where an element is asked for, or the reverse.
			case next.asKey:
				next.asKey = false
			default:
				next.key = next.key || r.key
			}
			queue = append(queue, f.then(r, next))
		}
	}
	return out
}

func (f *flow) edge(to any, from []flowRef) {
	if to == nil {
		return
	}
	for _, r := range from {
		if r.from == to {
			if r.steps == nil && !r.computed {
				continue
			}
			r.inPlace = true
		}
		if !slices.Contains(f.in[to], r) {
			f.in[to] = append(f.in[to], r)
		}
	}
}

// assign records that e is given to the variable or the result to. What a
// pointer, a map, a slice or a channel leads to is one with what it leads to
// from there, so a write through either is read through the other.
func (f *flow) assign(to any, e ast.Expr) { f.give(to, f.from(e), f.info.TypeOf(e)) }

func (f *flow) give(to any, refs []flowRef, t types.Type) {
	if len(refs) == 0 {
		refs = []flowRef{{from: unseen{}}}
	}
	f.edge(to, refs)
	if t == nil || to == nil {
		return
	}
	switch t.Underlying().(type) {
	case *types.Pointer, *types.Map, *types.Slice, *types.Chan:
		for _, r := range refs {
			switch r.from.(type) {
			case *types.Var, resultOf:
				if r.steps == nil && !r.computed && !r.key && !r.asKey {
					f.edge(r.from, []flowRef{{from: to}})
				}
			}
		}
	}
}

// places gives the variables, fields and results that lead to what e does, also
// where e is a call, as one that returns a field.
func (f *flow) places(e ast.Expr) []any {
	if to := f.root(e); to != nil {
		return []any{to}
	}
	var out []any
	for _, r := range f.from(e) {
		switch r.from.(type) {
		case *types.Var, resultOf:
			if r.steps == nil && !r.computed && !r.key && !r.asKey {
				out = append(out, r.from)
			}
		}
	}
	return out
}

// root gives the variable or the field that x, x[i], *x, &x, x.f or append(x, v)
// names.
func (f *flow) root(e ast.Expr) any {
	switch x := ast.Unparen(e).(type) {
	case *ast.Ident:
		if v, ok := f.info.ObjectOf(x).(*types.Var); ok {
			return v.Origin()
		}
	case *ast.SelectorExpr:
		if v, ok := f.info.Uses[x.Sel].(*types.Var); ok {
			return v.Origin()
		}
	case *ast.IndexExpr:
		return f.root(x.X)
	case *ast.SliceExpr:
		return f.root(x.X)
	case *ast.StarExpr:
		return f.root(x.X)
	case *ast.UnaryExpr:
		return f.root(x.X)
	case *ast.TypeAssertExpr:
		return f.root(x.X)
	case *ast.CallExpr:
		// append writes into the array it is given, where that has room.
		if builtinName(f.info, x.Fun) == "append" {
			return f.root(x.Args[0])
		}
	}
	return nil
}

func computed(refs []flowRef) []flowRef {
	out := slices.Clone(refs)
	for i := range out {
		out[i].steps, out[i].computed = nil, true
	}
	return out
}

// from gives what the value of e may be.
func (f *flow) from(e ast.Expr) []flowRef {
	e = ast.Unparen(e)
	if v := f.info.Types[e].Value; v != nil {
		return constantFlow(v)
	}
	switch x := e.(type) {
	case *ast.Ident, *ast.SelectorExpr:
		if v := f.root(e); v != nil {
			return []flowRef{{from: v}}
		}
	case *ast.IndexExpr:
		if isString(f.info.TypeOf(x.X)) {
			return computed(f.from(x.X))
		}
		return f.from(x.X)
	case *ast.SliceExpr:
		if isString(f.info.TypeOf(x.X)) {
			return computed(f.from(x.X))
		}
		return f.from(x.X)
	case *ast.StarExpr:
		return f.from(x.X)
	case *ast.TypeAssertExpr:
		return f.from(x.X)
	case *ast.UnaryExpr:
		switch x.Op {
		case token.AND, token.ARROW, token.ADD:
			return f.from(x.X)
		case token.SUB:
			return f.changed(f.from(x.X), flowStep{op: token.SUB, left: true})
		}
		return computed(f.from(x.X))
	case *ast.BinaryExpr:
		return f.arithmetic(x)
	case *ast.CompositeLit:
		return f.elements(x)
	case *ast.CallExpr:
		return f.result(x, 0)
	}
	return nil
}

func constantFlow(v constant.Value) []flowRef {
	switch v.Kind() {
	case constant.String:
		return []flowRef{{from: flowConst{text: constant.StringVal(v), isText: true}}}
	case constant.Int:
		if n, exact := constant.Int64Val(v); exact {
			return []flowRef{{from: flowConst{number: n}}}
		}
	}
	return nil
}

// arithmetic follows an operation on a value and a constant.
func (f *flow) arithmetic(x *ast.BinaryExpr) []flowRef {
	switch x.Op {
	case token.EQL, token.NEQ, token.LSS, token.LEQ, token.GTR, token.GEQ, token.LAND, token.LOR:
		return nil
	}
	return f.combine(x.Op, x.X, x.Y)
}

func (f *flow) combine(op token.Token, x, y ast.Expr) []flowRef {
	constantOf := func(e ast.Expr) (flowConst, bool) {
		if v := f.info.Types[e].Value; v != nil {
			if by := constantFlow(v); len(by) == 1 {
				return by[0].from.(flowConst), true
			}
		}
		return flowConst{}, false
	}
	if by, ok := constantOf(y); ok {
		return f.changed(f.from(x), flowStep{op: op, by: by})
	}
	if by, ok := constantOf(x); ok {
		return f.changed(f.from(y), flowStep{op: op, by: by, left: true})
	}
	return append(computed(slices.Concat(f.from(x), f.from(y))), flowRef{from: unseen{}})
}

// elements gives what a slice, an array or a map literal holds.
func (f *flow) elements(x *ast.CompositeLit) []flowRef {
	t := f.info.TypeOf(x)
	if t == nil {
		return nil
	}
	_, isMap := t.Underlying().(*types.Map)
	switch t.Underlying().(type) {
	case *types.Slice, *types.Array, *types.Map:
	default:
		return nil
	}
	var out []flowRef
	for _, element := range x.Elts {
		if pair, ok := element.(*ast.KeyValueExpr); ok {
			element = pair.Value
			if isMap {
				out = append(out, asKeys(f.from(pair.Key))...)
			}
		}
		out = append(out, f.from(element)...)
	}
	return out
}

// asKeys marks what goes into a map as a key.
func asKeys(refs []flowRef) []flowRef {
	out := slices.Clone(refs)
	for i := range out {
		out[i].asKey = true
	}
	return out
}

// keysOf gives the keys of the map m.
func (f *flow) keysOf(m ast.Expr) []flowRef {
	var out []flowRef
	for _, r := range f.from(m) {
		switch {
		case r.asKey: // The key of a literal.
			r.asKey = false
			out = append(out, r)
		case !r.key:
			if _, literal := r.from.(flowConst); !literal {
				r.key = true
				out = append(out, r)
			}
		}
	}
	return out
}

// result gives what the result of a call at i may be.
func (f *flow) result(call *ast.CallExpr, i int) []flowRef {
	if f.info.Types[call.Fun].IsType() {
		if len(call.Args) != 1 {
			return nil
		}
		refs := f.from(call.Args[0])
		if from, to := f.info.TypeOf(call.Args[0]), f.info.TypeOf(call); from != nil && to != nil && isString(from) != isString(to) && !isInterface(from) && !isInterface(to) {
			return computed(refs) // The code may change the bytes between.
		}
		return f.converted(refs, f.info.TypeOf(call.Args[0]), f.info.TypeOf(call))
	}
	id := idOf(call)
	var out []flowRef
	for _, node := range f.facts.runs[id] {
		out = append(out, flowRef{from: resultOf{node, i}})
	}
	if _, made := f.facts.made[madeUp{call: id, at: i}]; made {
		out = append(out, flowRef{from: madeUp{call: id, at: i}})
		// The text of a library's error may also be one the code gave it. A stub, or
		// an Error of the package, says which it is.
		if fun, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr); ok && fun.Sel.Name == "Error" && isInterface(f.info.TypeOf(fun.X)) {
			out = append(out, f.unread(call)...)
		}
	}
	if out != nil {
		return out
	}
	// What the check reads exactly and only moves its operands.
	switch builtinName(f.info, call.Fun) {
	case "append":
		return f.operands(call.Args)
	case "min":
		return f.chosen(call, smallerOf)
	case "max":
		return f.chosen(call, largerOf)
	case "len":
		arg := ast.Unparen(call.Args[0])
		if bytes, ok := arg.(*ast.CallExpr); ok && f.info.Types[bytes.Fun].IsType() && isBytes(f.info.TypeOf(bytes)) {
			arg = bytes.Args[0] // len([]byte(s)) is len(s).
		}
		if isString(f.info.TypeOf(arg)) {
			return f.changed(f.from(arg), flowStep{op: lengthOf})
		} else if isBytes(f.info.TypeOf(arg)) {
			refs := f.changed(f.from(arg), flowStep{op: lengthOf})
			for i := range refs {
				refs[i].size = true
			}
			return append(refs, flowRef{from: unseen{}})
		}
		return nil
	case "new":
		if !f.info.Types[call.Args[0]].IsType() {
			return f.from(call.Args[0])
		}
		return constantFlow(constant.MakeInt64(0))
	case "":
	default:
		return nil
	}
	fn := f.l.functionOf(unindexed(call.Fun))
	if fn == nil {
		return f.unread(call)
	}
	switch path, name := packagePath(fn.Pkg()), fn.Name(); path {
	case "cmp":
		return nil // What it compares is recorded as compared.
	case "strings":
		if name == "Compare" {
			return nil
		}
	case "sync/atomic":
		on, args := atomicOperands(call, fn)
		if on == nil {
			return nil
		}
		if strings.HasPrefix(name, "Add") && len(args) == 1 {
			// The result is the value after it.
			return f.combine(token.ADD, on, args[0])
		}
		return f.from(on)
	case "slices", "maps":
		if len(call.Args) == 0 || isInteger(f.info.TypeOf(call)) && !f.sameKind(call, call.Args[0]) {
			return nil // An index, which no element settles.
		}
		if name == "Keys" || name == "All" && isMap(f.info.TypeOf(call.Args[0])) && i == 0 {
			return f.keysOf(call.Args[0])
		}
		return f.from(call.Args[0])
	}
	return f.unread(call)
}

// chosen gives the result of min or max: one of its operands, which its constants
// bound.
func (f *flow) chosen(call *ast.CallExpr, op token.Token) []flowRef {
	var refs []flowRef
	var bounds []flowConst
	others := 0
	for _, arg := range call.Args {
		if v := f.info.Types[arg].Value; v != nil {
			if by := constantFlow(v); len(by) == 1 {
				bounds = append(bounds, by[0].from.(flowConst))
				refs = append(refs, by...)
				continue
			}
		}
		others++
		from := f.from(arg)
		if len(from) == 0 {
			from = []flowRef{{from: unseen{}}}
		}
		refs = append(refs, from...)
	}
	kind := types.Invalid
	if t, ok := f.info.TypeOf(call).Underlying().(*types.Basic); ok {
		kind = t.Kind()
	}
	for _, by := range bounds {
		refs = f.changed(refs, flowStep{op: op, by: by, kind: kind})
	}
	if others > 1 {
		for i := range refs {
			refs[i].either = true
		}
	}
	return refs
}

// converted adds the conversion of a number that may wrap.
func (f *flow) converted(refs []flowRef, from, to types.Type) []flowRef {
	if from == nil || to == nil {
		return refs
	}
	x, ok := from.Underlying().(*types.Basic)
	y, basic := to.Underlying().(*types.Basic)
	if !ok || !basic || !isInteger(x) || !isInteger(y) {
		return refs
	}
	if least, most := bounds(x); keeps(x.Kind(), y.Kind(), least, most) {
		return refs
	}
	return f.changed(refs, flowStep{op: convertedTo, from: x.Kind(), kind: y.Kind()})
}

// keeps reports that the type to holds the numbers of the type from between least and
// most. The largest a uint64 has here stands for all above it too (see bounds).
func keeps(from, to types.BasicKind, least, most int64) bool {
	low, high := bounds(types.Typ[to])
	past := most == math.MaxInt64 && types.Typ[from].Info()&types.IsUnsigned != 0 && types.Typ[to].Info()&types.IsUnsigned == 0
	return low <= least && most <= high && !past
}

// bounds reports a step that is min or max.
func (s *flowStep) bounds() bool { return s.op == smallerOf || s.op == largerOf }

// moves reports a step that is not.
func (s *flowStep) moves() bool { return s != nil && (!s.bounds() || s.before.moves()) }

// within gives the least and the largest number of the type t the steps come to. A
// bound counts where t holds all it leaves, since a conversion may wrap the rest.
func (s *flowStep) within(t types.Type) (least, most int64) {
	least, most = math.MinInt64, math.MaxInt64
	if b, ok := t.Underlying().(*types.Basic); ok && b.Kind() != types.Invalid {
		least, most = bounds(b)
	}
	if s == nil {
		return least, most
	}
	from, to := least, most
	switch s.op {
	case lengthOf:
		from, to = 0, math.MaxInt64
	case convertedTo:
		from, to = s.before.within(types.Typ[s.from])
		if !keeps(s.from, s.kind, from, to) {
			from, to = bounds(types.Typ[s.kind])
		}
	case smallerOf:
		from, to = s.before.within(types.Typ[s.kind])
		from, to = min(from, s.by.number), min(to, s.by.number)
	case largerOf:
		from, to = s.before.within(types.Typ[s.kind])
		from, to = max(from, s.by.number), max(to, s.by.number)
	}
	if from < least || to > most {
		return least, most
	}
	return from, to
}

// sameKind reports a call as slices.Max(xs), whose result is an element.
func (f *flow) sameKind(call *ast.CallExpr, xs ast.Expr) bool {
	slice, ok := f.info.TypeOf(xs).Underlying().(*types.Slice)
	return ok && types.Identical(slice.Elem(), f.info.TypeOf(call)) && !strings.HasPrefix(f.l.functionOf(unindexed(call.Fun)).Name(), "Index")
}

// unread gives the result of a call this analysis has no rule for, as fmt.Sprintf
// or strconv.Itoa: something the code computed from all it was given. A value
// from a library then stays known as one, and a comparison of it ends the check
// where nothing settles it. To forget where it came from would let the check pass.
func (f *flow) unread(call *ast.CallExpr) []flowRef {
	refs := computed(f.operands(call.Args))
	if fun, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr); ok && f.info.Selections[fun] != nil {
		refs = append(refs, computed(f.from(fun.X))...)
	}
	for _, arg := range call.Args {
		if _, made := f.facts.made[printedAt(arg)]; made {
			refs = append(refs, flowRef{from: printedAt(arg), computed: true})
		}
		// A String or Error of the package, which fmt calls (see callStringer).
		for _, node := range f.facts.runs[printedAt(arg).call] {
			refs = append(refs, flowRef{from: resultOf{node, 0}, computed: true})
		}
	}
	return append(refs, flowRef{from: unseen{}})
}

// convertFields gives the fields of a struct type what those of another hold, for a
// conversion between the two.
func (f *flow) convertFields(from, to types.Type) {
	if from == nil || to == nil {
		return
	}
	x, ok := from.Underlying().(*types.Struct)
	y, isStruct := to.Underlying().(*types.Struct)
	if !ok || !isStruct || x == y || x.NumFields() != y.NumFields() {
		return
	}
	for i := range x.NumFields() {
		f.give(y.Field(i).Origin(), []flowRef{{from: x.Field(i).Origin()}}, x.Field(i).Type())
		f.convertFields(x.Field(i).Type(), y.Field(i).Type())
	}
}

func (f *flow) operands(all []ast.Expr) []flowRef {
	var out []flowRef
	for _, e := range all {
		out = append(out, f.from(e)...)
	}
	return out
}

// read records what a body, or a declaration, gives its variables and
// compares. A function literal in it is a body of its own, if it runs.
func (f *flow) read(root, node ast.Node) {
	f.namedResults(node)
	ast.Inspect(root, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.AssignStmt:
			f.assignment(x)
		case *ast.IncDecStmt:
			op := token.ADD
			if x.Tok == token.DEC {
				op = token.SUB
			}
			f.inPlace(f.root(x.X), op, constantFlow(constant.MakeInt64(1)))
		case *ast.ForStmt:
			if x.Cond != nil {
				ast.Inspect(x.Cond, func(n ast.Node) bool {
					if n != nil {
						f.turns[n] = true
					}
					return true
				})
			}
		case *ast.ValueSpec:
			f.declaration(x)
		case *ast.ReturnStmt:
			f.returned(x, node)
		case *ast.SendStmt:
			f.assign(f.root(x.Chan), x.Value)
		case *ast.RangeStmt:
			f.ranged(x)
		case *ast.TypeSwitchStmt:
			f.typeSwitch(x)
		case *ast.CompositeLit:
			f.literal(x)
		case *ast.CallExpr:
			f.call(x)
		case *ast.SelectorExpr:
			f.method(x)
		case *ast.IndexExpr:
			// m[k] compares k with the keys of m.
			if isMap(f.info.TypeOf(x.X)) {
				f.compare(nil, token.EQL, f.from(x.Index), f.keysOf(x.X))
			}
		case *ast.BinaryExpr:
			switch x.Op {
			case token.EQL, token.NEQ, token.LSS, token.LEQ, token.GTR, token.GEQ:
				if f.ordered(x.X) && f.ordered(x.Y) {
					f.compare(f.scalars(x, x.X, x.Y), x.Op, f.from(x.X), f.from(x.Y))
				}
			}
		case *ast.SwitchStmt:
			if x.Tag == nil {
				break
			}
			for _, clause := range x.Body.List {
				for _, e := range clause.(*ast.CaseClause).List {
					if f.ordered(x.Tag) && f.ordered(e) {
						f.compare(f.scalars(e, x.Tag, e), token.EQL, f.from(x.Tag), f.from(e))
					}
				}
			}
		}
		return true
	})
}

func isMap(t types.Type) bool {
	if t == nil {
		return false
	}
	_, ok := t.Underlying().(*types.Map)
	return ok
}

func (f *flow) compare(node ast.Node, op token.Token, x, y []flowRef) {
	if len(x) == 0 {
		x = []flowRef{{from: unseen{}}}
	}
	if len(y) == 0 {
		y = []flowRef{{from: unseen{}}}
	}
	f.compared = append(f.compared, flowComparison{node, op, x, y})
}

// scalars gives node where x and y are numbers or texts, and nil where one is an
// interface, which the model holds in another form.
func (f *flow) scalars(node ast.Node, x, y ast.Expr) ast.Node {
	if isInterface(f.info.TypeOf(x)) || isInterface(f.info.TypeOf(y)) {
		return nil
	}
	return node
}

// ordered reports an expression whose values are numbers or texts, or may hold
// one, as an interface.
func (f *flow) ordered(e ast.Expr) bool {
	t := f.info.TypeOf(e)
	if t == nil {
		return false
	}
	if _, generic := types.Unalias(t).(*types.TypeParam); generic {
		return true
	}
	return isString(t) || isInteger(t) && !isDuration(t) || isInterface(t)
}

func (f *flow) namedResults(node ast.Node) {
	var results *ast.FieldList
	switch fn := node.(type) {
	case *ast.FuncDecl:
		results = fn.Type.Results
	case *ast.FuncLit:
		results = fn.Type.Results
	}
	if results == nil {
		return
	}
	for i, id := range process.NamedFields(results) {
		if v, ok := f.info.Defs[id].(*types.Var); ok {
			f.give(resultOf{node, i}, []flowRef{{from: v}, {from: flowConst{isText: isString(v.Type())}}}, v.Type())
		}
	}
}

// inPlace records x op= y, where y is what by gives.
func (f *flow) inPlace(to any, op token.Token, by []flowRef) {
	if to == nil {
		return
	}
	self := []flowRef{{from: to}}
	if len(by) == 1 && by[0].steps == nil {
		if v, ok := by[0].from.(flowConst); ok {
			f.edge(to, append(f.changed(self, flowStep{op: op, by: v}), flowRef{from: unseen{}}))
			return
		}
	}
	f.edge(to, slices.Concat(computed(self), computed(by), []flowRef{{from: unseen{}}}))
}

// assignedOperator gives the operator of an assignment as +=.
func assignedOperator(tok token.Token) token.Token {
	if op, ok := operators[tok]; ok {
		return op
	}
	return bitOperators[tok]
}

func (f *flow) assignment(x *ast.AssignStmt) {
	if x.Tok != token.ASSIGN && x.Tok != token.DEFINE {
		if len(x.Lhs) == 1 && len(x.Rhs) == 1 {
			f.inPlace(f.root(x.Lhs[0]), assignedOperator(x.Tok), f.from(x.Rhs[0]))
		}
		return
	}
	for _, lhs := range x.Lhs {
		// The key of m[k] = v is one of m.
		if index, ok := ast.Unparen(lhs).(*ast.IndexExpr); ok && isMap(f.info.TypeOf(index.X)) {
			f.edge(f.root(index.X), asKeys(f.from(index.Index)))
		}
	}
	f.values(x.Lhs, x.Rhs)
}

// values gives the variables what a list of expressions, or one with several
// results, holds.
func (f *flow) values(to, from []ast.Expr) {
	if len(from) == 1 && len(to) > 1 {
		if call, ok := ast.Unparen(from[0]).(*ast.CallExpr); ok {
			for i, e := range to {
				f.give(f.root(e), f.result(call, i), f.info.TypeOf(e))
			}
			return
		}
		// v, ok := m[k], x.(T) or <-ch
		f.assign(f.root(to[0]), from[0])
		return
	}
	for i, e := range from {
		if i < len(to) {
			f.assign(f.root(to[i]), e)
		}
	}
}

func (f *flow) declaration(x *ast.ValueSpec) {
	names := make([]ast.Expr, len(x.Names))
	for i, name := range x.Names {
		names[i] = name
		if v, ok := f.info.Defs[name].(*types.Var); ok && len(x.Values) == 0 {
			f.edge(v, []flowRef{{from: flowConst{isText: isString(v.Type())}}})
		}
	}
	f.values(names, x.Values)
}

func (f *flow) returned(x *ast.ReturnStmt, node ast.Node) {
	if len(x.Results) == 1 {
		if call, ok := ast.Unparen(x.Results[0]).(*ast.CallExpr); ok {
			if results, ok := f.info.TypeOf(call).(*types.Tuple); ok {
				for i := range results.Len() {
					f.give(resultOf{node, i}, f.result(call, i), results.At(i).Type())
				}
				return
			}
		}
	}
	for i, e := range x.Results {
		f.assign(resultOf{node, i}, e)
	}
}

// typeSwitch gives the variable of switch v := x.(type), which is another one in
// each case, what x holds.
func (f *flow) typeSwitch(x *ast.TypeSwitchStmt) {
	assign, ok := x.Assign.(*ast.AssignStmt)
	if !ok || len(assign.Rhs) != 1 {
		return
	}
	for _, clause := range x.Body.List {
		if v, ok := f.info.Implicits[clause].(*types.Var); ok {
			f.give(v, f.from(assign.Rhs[0]), v.Type())
		}
	}
}

func (f *flow) ranged(x *ast.RangeStmt) {
	over := f.info.TypeOf(x.X)
	if over == nil {
		return
	}
	first, second := f.root(x.Key), f.root(x.Value)
	switch over.Underlying().(type) {
	case *types.Map:
		f.edge(first, f.keysOf(x.X))
		f.give(second, f.from(x.X), f.info.TypeOf(x.Value))
	case *types.Basic:
		if isString(over) {
			f.edge(first, computed(f.from(x.X)))
			f.edge(second, computed(f.from(x.X)))
		} else {
			// range n counts to n, and the loop turns as a for statement's does.
			f.edge(first, []flowRef{{from: unseen{}}})
		}
	case *types.Chan:
		f.give(first, f.from(x.X), f.info.TypeOf(x.Key))
	case *types.Slice, *types.Array, *types.Pointer:
		f.give(second, f.from(x.X), f.info.TypeOf(x.Value))
	case *types.Signature:
		// slices.Values and maps.Keys give the elements, as one value.
		f.edge(first, f.from(x.X))
		f.edge(second, f.from(x.X))
	}
}

func (f *flow) literal(x *ast.CompositeLit) {
	t := f.info.TypeOf(x)
	if t == nil {
		return
	}
	if p, ok := t.Underlying().(*types.Pointer); ok {
		t = p.Elem()
	}
	st, ok := t.Underlying().(*types.Struct)
	if !ok {
		return
	}
	for i, element := range x.Elts {
		if pair, ok := element.(*ast.KeyValueExpr); ok {
			f.assign(f.root(pair.Key), pair.Value)
		} else if i < st.NumFields() {
			f.assign(st.Field(i).Origin(), element)
		}
	}
}

// call gives the functions a call runs what it passes them.
func (f *flow) call(call *ast.CallExpr) {
	if f.info.Types[call.Fun].IsType() {
		if len(call.Args) == 1 {
			f.convertFields(f.info.TypeOf(call.Args[0]), f.info.TypeOf(call))
		}
		return
	}
	for _, node := range f.facts.runs[idOf(call)] {
		f.pass(node, call)
	}
	if builtinName(f.info, call.Fun) == "copy" {
		for _, to := range f.places(call.Args[0]) {
			f.assign(to, call.Args[1])
		}
		return
	}
	fn := f.l.functionOf(unindexed(call.Fun))
	if fn == nil {
		return
	}
	path, name := packagePath(fn.Pkg()), fn.Name()
	switch {
	case path == "sync/atomic":
		f.atomic(call, fn)
	case len(call.Args) != 2:
	case (path == "cmp" || path == "strings") && (name == "Compare" || name == "Less"):
		// Its result tells apart what is below, equal and above.
		f.compare(nil, token.LSS, f.from(call.Args[0]), f.from(call.Args[1]))
		f.compare(nil, token.GTR, f.from(call.Args[0]), f.from(call.Args[1]))
	case path == "maps" && name == "Copy":
		for _, to := range f.places(call.Args[0]) {
			f.assign(to, call.Args[1])
		}
	case path == "slices" && (name == "Contains" || name == "Index" || name == "Equal"):
		f.compare(nil, token.EQL, f.from(call.Args[1]), f.from(call.Args[0]))
	case path == "slices" || path == "maps":
		// The function of ContainsFunc and its like gets the elements. The
		// lowering runs it in a call it writes for the purpose (see runFor).
		for _, node := range f.facts.runs[callID{call.Args[1].Pos(), call.Rparen}] {
			// The receiver of a method is the first, as limit.reached has it. One
			// of a method value gets the elements too, which costs states only.
			lists := parameterLists(node)
			for i, id := range process.NamedFields(lists...) {
				if v, ok := f.info.Defs[id].(*types.Var); ok {
					f.give(v, f.from(call.Args[0]), v.Type())
					if path == "maps" && i <= len(lists)-1 {
						f.give(v, f.keysOf(call.Args[0]), v.Type())
					}
				}
			}
		}
	}
}

// method gives the receiver of x.m the value of x, also where the code keeps the
// method as a value and calls it later.
func (f *flow) method(x *ast.SelectorExpr) {
	sel := f.info.Selections[x]
	if sel == nil || sel.Kind() != types.MethodVal {
		return
	}
	fn, _ := sel.Obj().(*types.Func)
	if fn == nil {
		return
	}
	decl := f.l.home.decls[fn.Origin()]
	if decl == nil || !f.facts.bodies[decl] {
		return
	}
	for _, id := range process.NamedFields(decl.Recv) {
		if v, ok := f.info.Defs[id].(*types.Var); ok {
			f.assign(v, x.X)
		}
	}
}

// atomicOperands gives the atomic a call of sync/atomic works on, and the other
// arguments.
func atomicOperands(call *ast.CallExpr, fn *types.Func) (on ast.Expr, args []ast.Expr) {
	if fn.Signature().Recv() == nil {
		if len(call.Args) == 0 {
			return nil, nil
		}
		return call.Args[0], call.Args[1:]
	}
	if fun, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr); ok {
		return fun.X, call.Args
	}
	return nil, nil
}

// atomic gives an atomic what Store, Swap, Add or CompareAndSwap writes, and
// compares what the last looks for.
func (f *flow) atomic(call *ast.CallExpr, fn *types.Func) {
	on, args := atomicOperands(call, fn)
	if on == nil || len(args) == 0 {
		return
	}
	last := args[len(args)-1]
	if strings.HasPrefix(fn.Name(), "Add") {
		f.inPlace(f.root(on), token.ADD, f.from(last))
		return
	}
	if len(args) == 2 {
		f.compare(nil, token.EQL, f.from(on), f.from(args[0]))
	}
	f.assign(f.root(on), last)
}

// pass gives the parameters of the function node what a call passes them.
func (f *flow) pass(node ast.Node, call *ast.CallExpr) {
	lists := parameterLists(node)
	count, last := 0, (*ast.Field)(nil)
	for _, list := range lists {
		count += list.NumFields()
		if n := len(list.List); n > 0 {
			last = list.List[n-1]
		}
	}
	if count == 0 {
		return
	}
	_, variadic := last.Type.(*ast.Ellipsis)
	// skip is how many parameters come ahead of the arguments: what a method is
	// called on, which a stub for one takes first too.
	args, skip := call.Args, 0
	fun, _ := ast.Unparen(call.Fun).(*ast.SelectorExpr)
	switch sel := f.info.Selections[fun]; {
	case fun != nil && sel != nil && sel.Kind() == types.MethodVal:
		args = append([]ast.Expr{fun.X}, args...)
	case fun != nil && sel != nil && sel.Kind() == types.MethodExpr:
	case len(lists) == 2 && len(args) < count:
		skip = 1 // A method value, which holds what it is called on.
	}
	if len(call.Args) == 1 {
		if results, ok := f.info.TypeOf(call.Args[0]).(*types.Tuple); ok {
			if inner, ok := ast.Unparen(call.Args[0]).(*ast.CallExpr); ok {
				skip = count - results.Len()
				for i, id := range process.NamedFields(lists...) {
					if v, ok := f.info.Defs[id].(*types.Var); ok && i >= skip {
						f.give(v, f.result(inner, i-skip), v.Type())
					}
				}
			}
			return
		}
	}
	for i, id := range process.NamedFields(lists...) {
		v, ok := f.info.Defs[id].(*types.Var)
		at := i - skip
		switch {
		case !ok || at < 0 || at >= len(args):
		case variadic && i == count-1 && !call.Ellipsis.IsValid():
			for _, arg := range args[at:] {
				f.assign(v, arg)
			}
		default:
			f.assign(v, args[at])
		}
	}
}

// parameterLists gives the parameters of a function, after its receiver.
func parameterLists(node ast.Node) []*ast.FieldList {
	switch fn := node.(type) {
	case *ast.FuncDecl:
		if fn.Recv != nil {
			return []*ast.FieldList{fn.Recv, fn.Type.Params}
		}
		return []*ast.FieldList{fn.Type.Params}
	case *ast.FuncLit:
		return []*ast.FieldList{fn.Type.Params}
	}
	return nil
}
