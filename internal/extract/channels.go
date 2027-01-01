package extract

import (
	"go/ast"
	"go/token"
	"go/types"
	"strconv"
	"strings"

	"golang.org/x/tools/go/cfg"

	"go.kenn.io/go2tla/internal/tla"
)

// A channel is an object in the heap, as a map is:
//
//	[buf |-> <<>>, cap |-> n, closed |-> FALSE, rq |-> <<>>, sq |-> <<>>]
//
// buf holds what was sent and not yet received, up to cap. rq lists the
// callers waiting to receive, each as [g |-> caller, c |-> case], and sq
// those waiting to send, with what they send in v. A caller waits as Go's
// runtime has it wait: it puts itself on the queue of every channel its
// select names and stops. The caller that completes one of its operations
// takes it off every queue, says in goWake which case went ahead, and goes
// on. A send on a channel with no room, as every send on an unbuffered one
// is, so meets a receiver at the moment the second of the two arrives.
//
// Every channel operation is a select: a send or a receive is one with one
// case and no default. A select is a synchronization point. When a case can
// go ahead, one of those that can does, as Go picks one at random. With
// none, the default runs, or the caller waits.

// chanSite is the name of a place that makes channels, in an object's
// identity. It is no type's name, so GoObjects does not take it.
const chanSite = "chan"

// awake is a caller that no channel operation woke.
const awake = "<<>>"

// makeChan reads make(chan T) and make(chan T, n).
func (l *lowerer) makeChan(call *ast.CallExpr) string {
	t := l.info.TypeOf(call)
	if !l.held(call.Pos(), t, types.ExprString(call)) {
		return `""`
	}
	if len(l.guards) > 0 {
		l.refuse(call.Pos(), "%s makes a channel on the right of && or ||, which a scenario check does not read yet: make it on a line of its own", types.ExprString(call))
		return `""`
	}
	size := "0"
	if len(call.Args) > 1 {
		size = l.value(call.Args[1], types.Typ[types.Int])
		l.panics(call.Pos(), size+" < 0", "panic: makechan: size out of range")
	}
	key := l.local("new", t)
	made := "[buf |-> <<>>, cap |-> " + size + ", closed |-> FALSE, rq |-> <<>>, sq |-> <<>>]"
	l.objectAt(call.Pos(), key, made, chanSite, t)
	return read(key)
}

// comm is one case of a select: a send or a receive. ch, and value for a
// send, are slots read before the select, as Go reads them once. A receive
// puts what it got, and whether the channel gave it, in the slots got and
// ok, where they are not "".
type comm struct {
	send      bool
	ch, value string
	elem      types.Type
	got, ok   string
	// to is the label the case goes on at.
	to int
}

// woken is what goWake holds for a caller a channel operation woke. The case
// comes first. Within one step a caller waits at one select, so its case
// tells what kind of value the channel gave.
func woken(c, v, ok, closed string) string {
	return "<<" + strings.Join([]string{c, v, ok, closed}, ", ") + ">>"
}

// result gives the writes before the program counter update. Sends
// and receives whose values are discarded have no result slots.
func (c comm) result(value, ok string) string {
	if c.got == "" {
		return ""
	}
	got := write(c.got) + " = " + value + ", "
	if c.ok != "" {
		got += write(c.ok) + " = " + ok + ", "
	}
	return got
}

// commute lowers a select at node, whose cases are cases and whose default
// goes to the label dflt, or that has none where dflt is -1. wipe puts back
// the slots the select read its operands into.
func (l *lowerer) commute(node ast.Node, kind, text string, cases []comm, dflt int, wipe []string) {
	// Every outcome advances to a label and releases the operand slots.
	suffix := "]}"
	if len(wipe) != 0 {
		suffix = ", " + strings.Join(wipe, ", ") + suffix
	}
	resume := func(to int, changes string) string {
		return "{[s EXCEPT " + changes + "!.pc = " + at(to) + suffix
	}
	var lets, some, each, arms []string
	var panicSend string
	for i, c := range cases {
		n := strconv.Itoa(i + 1)
		name := "ready" + n
		q := "s.h[" + c.ch + "]"
		var ready, effect string
		if c.send {
			if panicSend == "" {
				panicSend = l.syncPanic(node, "panic: send on closed channel")
			}
			ready = q + `.closed \/ ` + q + `.rq # <<>> \/ Len(` + q + ".buf) < " + q + ".cap"
			// A waiting receiver takes the value directly.
			meet := resume(c.to, "!.h = GoUnwait(@, {w.g}), !.k[w.g] = "+woken("w.c", c.value, "TRUE", "FALSE")+", ")
			buffer := resume(c.to, "!.h["+c.ch+"].buf = Append(@, "+c.value+"), ")
			effect = "IF " + q + ".closed THEN " + panicSend + " ELSE IF " + q + ".rq # <<>> THEN LET w == Head(" + q + ".rq) IN " + meet + " ELSE " + buffer
		} else {
			ready = q + `.buf # <<>> \/ ` + q + `.sq # <<>> \/ ` + q + ".closed"
			// A waiting sender refills a full buffer or hands the value
			// directly to the receiver on an unbuffered channel.
			head := c.result("Head("+q+".buf)", "TRUE")
			sender := "LET w == Head(" + q + ".sq) IN "
			wake := "!.k[w.g] = " + woken("w.c", "w.v", "TRUE", "FALSE") + ", "
			shift := resume(c.to, "!.h = [GoUnwait(@, {w.g}) EXCEPT !["+c.ch+"].buf = Append(Tail(@), w.v)], "+wake+head)
			take := resume(c.to, "!.h["+c.ch+"].buf = Tail(@), "+head)
			meet := resume(c.to, "!.h = GoUnwait(@, {w.g}), "+wake+c.result("w.v", "TRUE"))
			closed := resume(c.to, c.result(l.zero(c.elem), "FALSE"))
			effect = "IF " + q + ".buf # <<>> THEN IF " + q + ".sq # <<>> THEN " + sender + shift + " ELSE " + take +
				" ELSE IF " + q + ".sq # <<>> THEN " + sender + meet + " ELSE " + closed
		}
		lets = append(lets, name+" == ("+c.ch+` # "" /\ (`+ready+"))")
		some = append(some, name)
		each = append(each, "(IF "+name+" THEN "+effect+" ELSE {})")
		if dflt < 0 && l.r.index != 0 {
			// A caller woken by another resumes at the selected case.
			arm := resume(c.to, "!.k[self] = "+awake+", "+c.result("r[2]", "r[3]"))
			if c.send {
				arm = "IF r[4] THEN " + panicSend + " ELSE " + arm
			}
			arms = append(arms, "r[1] = "+n+" -> "+arm)
		}
	}
	var none string
	wait := l.label()
	switch {
	case dflt >= 0:
		none = resume(dflt, "")
	case l.r.index == 0:
		none = l.setupBlocked(node.Pos())
	default:
		// The caller waits on every channel its select names.
		heap := "s.h"
		var lets []string
		for i, c := range cases {
			n := strconv.Itoa(i + 1)
			entry := "[g |-> self, c |-> " + n + "]"
			queue := "rq"
			if c.send {
				entry, queue = "[g |-> self, c |-> "+n+", v |-> "+c.value+"]", "sq"
			}
			next := "waiting" + n
			lets = append(lets, next+" == IF "+c.ch+` # "" THEN [`+heap+" EXCEPT !["+c.ch+"]."+queue+" = Append(@, "+entry+")] ELSE "+heap)
			heap = next
		}
		none = resume(wait, "!.h = "+heap+", ")
		if len(lets) > 0 {
			none = "LET " + strings.Join(lets, "\n      ") + " IN " + none
		}
	}
	effect := none
	if len(cases) > 0 {
		effect = "LET " + strings.Join(lets, "\n      ") + " IN IF " + strings.Join(some, " \\/ ") + " THEN " + strings.Join(each, " \\cup ") + " ELSE " + none
	}
	stop := l.stopAt(node, kind, text)
	l.syncStep(node.Pos(), stop, "", effect)
	if stop == nil || dflt >= 0 {
		return
	}
	// The caller goes on where another woke it, at the case that went
	// ahead.
	l.mark(wait)
	back := l.stopAt(node, kind, text+" goes on")
	back.Cases = len(cases)
	l.syncStep(node.Pos(), back, "s.k[self] # "+awake, "LET r == s.k[self] IN CASE "+strings.Join(arms, "\n    [] "))
}

// operands reads, once and in order, the channels and the values to send
// of a select's cases into slots of their own, and returns the cases and
// the clauses that put those slots back.
func (l *lowerer) operands(pos token.Pos, ops []ast.Stmt) ([]comm, []string, bool) {
	var exprs []ast.Expr
	for _, op := range ops {
		switch s := op.(type) {
		case *ast.SendStmt:
			exprs = append(exprs, s.Chan, s.Value)
		default:
			exprs = append(exprs, received(op).X)
		}
	}
	if !l.ready(pos, exprs, nil) {
		return nil, nil, false
	}
	cases := make([]comm, 0, len(ops))
	var clauses, wipe []string
	for _, op := range ops {
		var ch ast.Expr
		var c comm
		if s, ok := op.(*ast.SendStmt); ok {
			ch, c.send = s.Chan, true
		} else {
			ch = received(op).X
		}
		ct, _ := l.underlying(ch).(*types.Chan)
		if ct == nil || !l.held(ch.Pos(), ct, types.ExprString(ch)) {
			return nil, nil, false
		}
		c.elem = ct.Elem()
		c.ch = l.temporary("chan", `""`)
		clauses, wipe = append(clauses, write(c.ch)+" = "+l.expr(ch)), append(wipe, write(c.ch)+` = ""`)
		c.ch = read(c.ch)
		if s, ok := op.(*ast.SendStmt); ok {
			value := l.temporary("sent", l.zero(c.elem))
			clauses, wipe = append(clauses, write(value)+" = "+l.carried(s.Value, c.elem)), append(wipe, write(value)+" = "+l.zero(c.elem))
			c.value = read(value)
		}
		cases = append(cases, c)
	}
	l.update(pos, clauses...)
	// Receive results follow all the operand slots, in source order.
	for i, op := range ops {
		if a, ok := op.(*ast.AssignStmt); ok {
			cases[i].got = l.temporary("got", l.zero(cases[i].elem))
			if len(a.Lhs) == 2 {
				cases[i].ok = l.temporary("ok", "FALSE")
			}
		}
	}
	return cases, wipe, true
}

// received returns the receive of a select case or of a statement: <-ch,
// v := <-ch, or v, ok = <-ch. It returns nil for anything else.
func received(s ast.Node) *ast.UnaryExpr {
	var e ast.Expr
	switch s := s.(type) {
	case *ast.ExprStmt:
		e = s.X
	case *ast.AssignStmt:
		if len(s.Rhs) == 1 {
			e = s.Rhs[0]
		}
	case ast.Expr:
		e = s
	}
	if x, ok := ast.Unparen(e).(*ast.UnaryExpr); ok && x.Op == token.ARROW {
		return x
	}
	return nil
}

// A standalone send or receive is a select with one case. Its probe
// names the operation itself, even when a receive is in an assignment.
func (l *lowerer) communicate(op ast.Stmt) *comm {
	var node ast.Node
	var kind, text string
	if send, ok := op.(*ast.SendStmt); ok {
		node, kind, text = send, "Chan.send", types.ExprString(send.Chan)+" <- "+types.ExprString(send.Value)
	} else {
		x := received(op)
		node, kind, text = x, "Chan.receive", types.ExprString(x)
	}
	cases, wipe, ok := l.operands(node.Pos(), []ast.Stmt{op})
	if !ok {
		return nil
	}
	cases[0].to = l.label()
	l.commute(node, kind, text, cases, -1, wipe)
	l.mark(cases[0].to)
	return &cases[0]
}

// lowerSelect lowers a select whose cases the control flow graph starts at
// the block b: each case clause is a branch to its body, and the last
// branch goes on to the default, where there is one. It marks the blocks of
// the branches, which hold nothing of their own, for the walk to pass over.
func (l *lowerer) lowerSelect(s *ast.SelectStmt, b *cfg.Block, blocks []int, skip map[int32]bool) {
	var ops []ast.Stmt
	hasDefault := false
	for _, cc := range s.Body.List {
		clause := cc.(*ast.CommClause)
		if clause.Comm == nil {
			hasDefault = true
			continue
		}
		ops = append(ops, clause.Comm)
	}
	// The branches the control flow graph chains the cases with.
	var bodies []int
	cur := b
	for range ops {
		if len(cur.Succs) != 2 {
			l.refuse(s.Pos(), "the control flow of this select is not what a scenario check reads")
			return
		}
		bodies = append(bodies, blocks[cur.Succs[0].Index])
		cur = cur.Succs[1]
		skip[cur.Index] = true
	}
	dflt := -1
	if hasDefault {
		dflt = blocks[cur.Index]
		skip[cur.Index] = false
	}
	for _, op := range ops {
		if _, ok := op.(*ast.SendStmt); !ok && received(op) == nil {
			l.refuse(op.Pos(), "a scenario check does not read this case of a select")
			return
		}
	}
	cases, wipe, ok := l.operands(s.Pos(), ops)
	if !ok {
		return
	}
	// A case that assigns what it received does so before its body.
	for i := range cases {
		cases[i].to = bodies[i]
		if cases[i].got != "" {
			cases[i].to = l.label()
		}
	}
	l.commute(s, "select", "select", cases, dflt, wipe)
	for i, op := range ops {
		a, ok := op.(*ast.AssignStmt)
		if !ok {
			continue
		}
		l.mark(cases[i].to)
		// The channel operands' call results survive into the assignment.
		l.temps = nil
		l.assign(a, &cases[i])
		l.settle(a.End())
		l.jump(a.Pos(), bodies[i])
	}
}

// closeChannel lowers close(ch). Go stops a program that closes a nil
// channel or one already closed. Every caller waiting to receive from it
// goes on with the zero value, and every one waiting to send stops the
// program.
func (l *lowerer) closeChannel(call *ast.CallExpr) {
	ct, _ := l.underlying(call.Args[0]).(*types.Chan)
	if ct == nil || !l.held(call.Args[0].Pos(), ct, types.ExprString(call.Args[0])) {
		return
	}
	ch := l.temporary("closing", `""`)
	l.update(call.Pos(), write(ch)+" = "+l.expr(call.Args[0]))
	c, zero := read(ch), l.zero(ct.Elem())
	from := func(queue string) string {
		return "{q." + queue + "[i] : i \\in DOMAIN q." + queue + "}"
	}
	choose := func(queue string) string {
		return "(CHOOSE e \\in " + from(queue) + " : e.g = a).c"
	}
	closed := "!.h = [GoUnwait(@, rg \\cup sg) EXCEPT ![" + c + "].closed = TRUE]"
	wake := "!.k = [a \\in DOMAIN @ |-> IF a \\in rg THEN " + woken(choose("rq"), zero, "FALSE", "FALSE") +
		" ELSE IF a \\in sg THEN " + woken(choose("sq"), zero, "FALSE", "TRUE") + " ELSE @[a]]"
	effect := "IF " + c + ` = "" THEN ` + l.syncPanic(call, "panic: close of nil channel") +
		" ELSE IF s.h[" + c + "].closed THEN " + l.syncPanic(call, "panic: close of closed channel") +
		" ELSE LET q == s.h[" + c + "]\n      rg == {e.g : e \\in " + from("rq") + "}\n      sg == {e.g : e \\in " + from("sq") + "} IN " +
		tla.Transition(l.next(), closed, wake, write(ch)+` = ""`)
	l.syncStep(call.Pos(), l.stopAt(call, "Chan.close", types.ExprString(call)), "", effect)
}
