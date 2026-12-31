package extract

import (
	"cmp"
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"math"
	"slices"
	"strings"
)

// The values the policy tries for a number or a text (see samples.go) settle a
// comparison with a constant: some make it true and some false, where Go can do
// both. They do not settle every one. No value the check tries makes n*10 > 25
// true, or n > used after used += 2, or n > 1<<40. A branch such a comparison
// guards would never run, and the check would pass without it. So the check ends
// where the model comes to one, and asks for a stub.
//
// A comparison of two made-up values goes both ways, and the condition of a for
// statement is left alone: a loop that turns as often as a call says turns once.

// seen gives what the lowering learned of the scenario, for a rule from the program.
func (l *lowerer) seen() *receiverSet {
	if l.receivers == nil && l.p != nil {
		return l.p.made
	}
	return l.receivers
}

// tried gives what the values the policy tries for a made-up one are at a
// comparison, or false where the analysis does not know.
func (l *lowerer) tried(made flowMade) ([]flowConst, bool) {
	own, ok := l.seen().facts.own[made.madeUp]
	if !ok || made.computed {
		return nil, false
	}
	var out []flowConst
	add := func(v flowConst) {
		// A value the steps have no result for, as 1/n of zero, comes to none.
		if v, ok := made.steps.apply(v); ok && !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	for _, value := range own.values {
		if isString(own.t) {
			add(flowConst{text: strings.Trim(value, `"`), isText: true})
		} else {
			add(flowConst{number: parsed(value)})
		}
	}
	for _, v := range l.seen().demands[made.madeUp].values(own.t, own.values) {
		add(v)
	}
	return out, len(out) > 0
}

// holds reports x op y of two constants of one kind.
func (x flowConst) holds(op token.Token, y flowConst) bool {
	if x.isText {
		return constant.Compare(constant.MakeString(x.text), op, constant.MakeString(y.text))
	}
	return constant.Compare(constant.MakeInt64(x.number), op, constant.MakeInt64(y.number))
}

// splits reports that x op y is true for one x of values and false for another.
func splits(values []flowConst, op token.Token, y flowConst) bool {
	return slices.ContainsFunc(values, func(x flowConst) bool { return x.holds(op, y) }) &&
		slices.ContainsFunc(values, func(x flowConst) bool { return !x.holds(op, y) })
}

// oneAnswer reports that x op y has one answer for every x the steps make of a
// value of the type t, as n < 0 of an unsigned n, or min(n, 100) > 100.
func oneAnswer(t types.Type, steps *flowStep, op token.Token, y flowConst) bool {
	if y.isText {
		return steps == nil && y.text == "" && (op == token.LSS || op == token.GEQ)
	}
	least, most := steps.within(t)
	if y.number == math.MaxInt64 && (steps != nil || t.Underlying().(*types.Basic).Info()&types.IsUnsigned != 0) {
		return false // Go holds larger ones in 64 bits, and the model does not.
	}
	near := []flowConst{{number: least}, {number: most}}
	for _, n := range []int64{y.number - 1, y.number, y.number + 1} {
		if least <= n && n <= most {
			near = append(near, flowConst{number: n})
		}
	}
	return !splits(near, op, y)
}

// unsettled says when the comparison at node, of a and b of the type t, is one the
// tried values do not settle: the condition over the state, and why. It gives ""
// where they do.
func (l *lowerer) unsettled(node ast.Node, t types.Type, a, b string) (cond, why string) {
	seen := l.seen()
	if seen == nil {
		return "", ""
	}
	c, ok := seen.compared[node]
	if !ok {
		return "", ""
	}
	var conds, calls []string
	var shown []flowConst
	computed := false
	add := func(made flowMade, values []flowConst, when string) {
		conds = append(conds, when)
		for _, v := range values {
			if !slices.Contains(shown, v) {
				shown = append(shown, v)
			}
		}
		computed = computed || values == nil
		if name := seen.facts.names[made.call]; !slices.Contains(calls, name) {
			calls = append(calls, name)
		}
	}
	side := func(x, y flowOrigins, op token.Token, a, b string) {
		for _, made := range x.made {
			values, known := l.tried(made)
			known = known && values[0].isText == isString(t)
			var others []flowConst
			for _, other := range y.made {
				// Where one of the two is unknown, its side ends the check.
				against, ok := l.tried(other)
				if !ok || !known || against[0].isText != isString(t) {
					continue
				}
				others = append(others, against...)
				// Two made-up values go every way against each other, unless
				// the code computed with one, or they are elements of one array,
				// which are equal here.
				elements := made.madeUp == other.madeUp && seen.facts.own[made.madeUp].array
				if elements || !slices.ContainsFunc(against, func(v flowConst) bool { return splits(values, op, v) }) &&
					!slices.ContainsFunc(values, func(v flowConst) bool { return splits(against, flipped(op), v) }) {
					add(made, values, "("+l.reached(made, values, x, t, a)+" /\\ "+l.reached(other, against, y, t, b)+")")
				}
			}
			if known && len(y.consts) == 0 && !y.other {
				continue
			}
			when := "TRUE"
			if seen.facts.own[made.madeUp].sometimes && isString(t) {
				// The policy's own text shows that it made this one up.
				when = `(\E goAt \in 1..(Len(` + a + `) - 5) : SubSeq(` + a + `, goAt, goAt + 5) = "{text}")`
			} else if known {
				if when = l.settles(made, values, t, op, y, l.reached(made, values, x, t, a), b); when == "" {
					continue
				}
			}
			if len(others) > 0 {
				when = "(" + when + " /\\ ~" + l.among(t, b, others) + ")"
			}
			add(made, values, when)
		}
	}
	side(c.x, c.y, c.op, a, b)
	side(c.y, c.x, flipped(c.op), b, a)
	if len(conds) == 0 {
		return "", ""
	}
	// The origins are found in no order, and the module is the same each time.
	slices.Sort(calls)
	slices.Sort(conds)
	slices.SortFunc(shown, func(a, b flowConst) int {
		return cmp.Or(cmp.Compare(a.number, b.number), cmp.Compare(a.text, b.text))
	})
	from := "what a call outside the package gives (" + strings.Join(calls, ", ") + ")"
	if computed {
		why = " compares what the code computes from " + from + ", and the check does not know if a result it does not try goes the other way"
	} else {
		texts := make([]string, len(shown))
		for i, v := range shown {
			texts[i] = v.shown()
		}
		why = " goes one way for every value the check tries there, " + strings.Join(texts, ", ") + ", made from " + from + ", and another may go the other way"
	}
	return strings.Join(conds, " \\/ "), l.shownAt(node) + why + ": add a stub for that call, or for the function it is in, to the scenario's Stubs, and return the value that matters."
}

func (v flowConst) shown() string {
	if v.isText {
		return fmt.Sprintf("%q", v.text)
	}
	return fmt.Sprint(v.number)
}

// reached gives the condition that a, whose origins are x, comes from made, which
// is one of values there. After a min or max it may be another operand, chosen in
// place of the value.
func (l *lowerer) reached(made flowMade, values []flowConst, x flowOrigins, t types.Type, a string) string {
	if made.steps.chosen() {
		if x.other {
			return "TRUE"
		}
		values = slices.Clone(values)
		for _, c := range x.consts {
			if c.isText == isString(t) {
				values = append(values, c)
			}
		}
	}
	return l.among(t, a, values)
}

// settles gives the condition reached, and that a op b has one answer for all of
// values, or "" where that never holds.
func (l *lowerer) settles(made flowMade, values []flowConst, t types.Type, op token.Token, y flowOrigins, reached, b string) string {
	own := l.seen().facts.own[made.madeUp].t
	var open []flowConst
	for _, c := range y.consts {
		if !splits(values, op, c) && !oneAnswer(own, made.steps, op, c) {
			open = append(open, c)
		}
	}
	if !y.other {
		if len(open) == 0 {
			return ""
		}
		return "(" + reached + " /\\ " + l.among(t, b, open) + ")"
	}
	holds := l.same(t, "goTried", b)
	if op != token.EQL && op != token.NEQ {
		holds = l.inOrder(t, op, "goTried", b)
	}
	set := literals(values)
	return "(" + reached + " /\\ ~((\\E goTried \\in " + set + " : " + holds + ") /\\ (\\E goTried \\in " + set + " : ~(" + holds + "))))"
}

func literals(values []flowConst) string {
	each := make([]string, len(values))
	for i, v := range values {
		each[i] = v.literal()
	}
	return "{" + strings.Join(each, ", ") + "}"
}

// among gives the condition that a, of the type t, is one of values.
func (l *lowerer) among(t types.Type, a string, values []flowConst) string {
	each := make([]string, len(values))
	for i, v := range values {
		each[i] = l.same(t, a, v.literal())
	}
	return "(" + strings.Join(each, " \\/ ") + ")"
}

// decided ends the check at a comparison unsettled finds.
func (l *lowerer) decided(node ast.Node, t types.Type, a, b string) {
	if cond, why := l.unsettled(node, t, a, b); cond != "" {
		l.check(cond, "GoHalt(s, "+quote(why)+")")
	}
}

// shownAt names a comparison, or a case of a switch, and its place.
func (l *lowerer) shownAt(node ast.Node) string {
	what := "case "
	if x, ok := node.(*ast.BinaryExpr); ok && (x.Op == token.EQL || flipped(x.Op) != x.Op || x.Op == token.NEQ) {
		what = ""
	}
	return what + types.ExprString(node.(ast.Expr)) + " at " + l.position(node.Pos()).String()
}

// Unsettled starts the checker's message for a rule with such a comparison.
const Unsettled = "GoUnsettled: "

// decided gives value, the answer of a comparison in a rule, or ends the check.
func (t *translator) decided(x *ast.BinaryExpr, a, b, value string) string {
	cond, why := t.model.unsettled(x, t.info.TypeOf(x.X), a, b)
	if cond == "" {
		return value
	}
	return "(IF " + cond + " THEN Assert(FALSE, " + quote(Unsettled+why) + ") ELSE " + value + ")"
}
