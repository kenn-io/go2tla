package extract

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"strconv"
)

// ranging is a range loop being read: what it ranges over, kept once
// before the first turn, and what it has done so far.
type ranging struct {
	// over is the slot of the map, or of the number of turns.
	over string
	// seen is the slot of the keys a loop over a map has produced, and of
	// the next turn of a loop over a number.
	seen string
	// mark names a loop over a map, among the loops of the program.
	mark int
	// slice is set for a loop over a slice. Its slot over holds the slice,
	// and seen the next turn.
	slice bool
	// channel is set for a loop over a channel, whose slot over holds it.
	channel *types.Chan
	// backward is set for a loop over slices.Backward(s), which produces
	// the elements of s from the last.
	backward bool
	// offset is set for a loop over a string, whose slot over holds what
	// is left of the string. offset holds the index of the next
	// character's first byte.
	offset string
	// parts is set for a loop over strings.SplitSeq or strings.FieldsSeq:
	// over holds the sequence of the parts, and seen the next turn.
	parts bool
}

// named reports a variable of a range clause that is given a value.
func named(e ast.Expr) bool {
	id, ok := e.(*ast.Ident)
	return e != nil && (!ok || id.Name != "_")
}

// ranged reads what a range loop ranges over, once, before the first turn.
// A loop over a map takes its mark off the map: an entry created from here
// on puts it back, and the loop then cannot say what Go produces.
func (l *lowerer) ranged(s *ast.RangeStmt) {
	if call, name, ok := l.splitSeq(s.X); ok {
		l.rangedParts(s, call, name)
		return
	}
	over, backward := s.X, false
	if x, ok := backwardOf(l.info, s.X); ok {
		over, backward = x, true
		call := ast.Unparen(s.X).(*ast.CallExpr)
		l.refuseUnrun(call, l.functionOf(unindexed(call.Fun)))
	}
	t := l.info.TypeOf(over)
	under := t.Underlying()
	_, isMap := under.(*types.Map)
	_, slice := under.(*types.Slice)
	ct, _ := under.(*types.Chan)
	number, text := isInteger(under) && !isDuration(t), isString(under)
	switch {
	case !isMap && !slice && !number && ct == nil && !text:
		l.refuse(s.Pos(), "a scenario check does not read a range over a %s yet", types.TypeString(types.Default(t), l.qualify))
		return
	case s.Tok == token.ASSIGN && (named(s.Key) || named(s.Value)):
		l.refuse(s.Pos(), "a scenario check does not read a range that assigns to a variable declared before the loop yet. This is a limit of the tool, not something to change in the code")
		return
	case !l.held(over.Pos(), t, types.ExprString(over)) || !l.ready(over.Pos(), []ast.Expr{over}, nil):
		return
	case named(s.Value) && l.copies(s.Value.Pos(), l.info.TypeOf(s.Value), "the value of "+types.ExprString(s.Value)):
		// Each turn copies an element into the variable.
		return
	}
	value := l.direct(over, t)
	r := &ranging{over: l.temporary("ranged", l.zero(t)), channel: ct, backward: backward}
	clauses := []string{write(r.over) + " = " + value}
	switch {
	case ct != nil:
		// Each turn receives from the channel, until it is closed and
		// empty.
	case text:
		// The slot over holds what is left of the string.
		r.offset = l.temporary("offset", "0")
		clauses = append(clauses, write(r.offset)+" = 0")
	case number || slice:
		r.seen, r.slice = l.temporary("turn", "0"), slice
		clauses = append(clauses, write(r.seen)+" = 0")
	default:
		l.p.ranges++
		r.seen, r.mark = l.temporary("seen", "{}"), l.p.ranges
		clauses = append(clauses, write(r.seen)+" = {}",
			fmt.Sprintf(`!.w = IF %[1]s = "" THEN s.w ELSE [s.w EXCEPT ![%[1]s] = s.w[%[1]s] \ {%[2]d}]`, value, r.mark))
	}
	if l.ranges == nil {
		l.ranges = map[*ast.RangeStmt]*ranging{}
	}
	l.ranges[s] = r
	l.update(s.X.Pos(), clauses...)
}

// turn lowers the head of a range loop: one more turn, to body, or the end
// of the loop, to done. Go does not say in which order a loop over a map
// produces its keys, so a turn takes any key the map holds that the loop has
// not produced. A key deleted before its turn is not produced.
func (l *lowerer) turn(s *ast.RangeStmt, body, done int) {
	r := l.ranges[s]
	if r == nil {
		// Refused where the loop starts.
		l.jump(s.Pos(), done)
		return
	}
	// A variable of the turn that lives in an object of its own gets a new
	// one each turn, before the body.
	var moved []*types.Var
	for _, e := range []ast.Expr{s.Key, s.Value} {
		if id, ok := e.(*ast.Ident); ok {
			if v, ok := l.info.def(id).(*types.Var); ok && l.escapes(v) {
				moved = append(moved, v)
			}
		}
	}
	if len(moved) > 0 {
		inner := body
		body = l.label()
		defer func() {
			l.mark(body)
			l.boxed(s.Pos(), moved)
			l.jump(s.Pos(), inner)
		}()
	}
	// variable gives the clause that hands a value to a variable of the
	// loop.
	variable := func(e ast.Expr, value string) []string {
		id, ok := e.(*ast.Ident)
		if !ok || id.Name == "_" {
			return nil
		}
		v, ok := l.info.def(id).(*types.Var)
		if !ok {
			return nil
		}
		key, ok := l.slot(id, v)
		if !ok {
			return nil
		}
		return []string{write(key) + " = " + value}
	}
	join := func(clauses []string, pc int) string {
		text := ""
		for _, c := range clauses {
			text += c + ", "
		}
		return "[s EXCEPT " + text + "!.pc = " + at(pc) + "]"
	}
	if r.channel != nil {
		// Each turn receives. A receive that gets nothing because the
		// channel is closed ends the loop.
		c := comm{ch: read(r.over), elem: r.channel.Elem(), got: l.temporary("got", l.zero(r.channel.Elem())), ok: l.temporary("ok", "FALSE")}
		after := l.label()
		c.to = after
		l.commute(s, "Chan.receive", "range "+types.ExprString(s.X), []comm{c}, -1, nil)
		l.mark(after)
		wipe := []string{write(c.got) + " = " + l.zero(c.elem), write(c.ok) + " = FALSE"}
		more := append(variable(s.Key, read(c.got)), wipe...)
		end := append([]string{write(r.over) + ` = ""`}, wipe...)
		l.emit(s.Pos(), "IF "+read(c.ok)+" THEN {"+join(more, body)+"} ELSE {"+join(end, done)+"}")
		return
	}
	if r.offset != "" {
		// Each turn takes the first character of what is left: the index
		// of its first byte, and its code. The model's text is UTF-8, so
		// Go's U+FFFD for a byte that is not does not arise.
		char := "SubSeq(" + read(r.over) + ", 1, 1)"
		more := append(variable(s.Key, read(r.offset)), variable(s.Value, "GoCode("+char+")")...)
		more = append(more, write(r.over)+" = Tail(@)", write(r.offset)+" = @ + Len(GoUTF8["+char+"])")
		end := []string{write(r.offset) + " = 0"}
		l.emit(s.Pos(), "IF "+read(r.over)+` # "" THEN {`+join(more, body)+"} ELSE {"+join(end, done)+"}")
		return
	}
	if r.parts {
		// Each turn takes the next part.
		more := append(variable(s.Key, read(r.over)+"["+read(r.seen)+" + 1]"), write(r.seen)+" = @ + 1")
		end := []string{write(r.over) + " = <<>>", write(r.seen) + " = 0"}
		l.emit(s.Pos(), "IF "+read(r.seen)+" < Len("+read(r.over)+") THEN {"+join(more, body)+"} ELSE {"+join(end, done)+"}")
		return
	}
	if r.slice {
		// Go reads the slice once, before the first turn, so its length is
		// fixed. Each turn reads its element from the array when the turn
		// starts, so a store or an append into that array before then is
		// seen.
		index := read(r.seen)
		if r.backward {
			index = "(" + read(r.over) + ".n - 1 - " + read(r.seen) + ")"
		}
		more := append(variable(s.Key, index), variable(s.Value, elementAt(read(r.over), index).read())...)
		more = append(more, write(r.seen)+" = @ + 1")
		end := []string{write(r.over) + " = " + nilSlice, write(r.seen) + " = 0"}
		l.emit(s.Pos(), "IF "+read(r.seen)+" < "+read(r.over)+".n THEN {"+join(more, body)+"} ELSE {"+join(end, done)+"}")
		return
	}
	if r.mark == 0 {
		// The number was read once, and the variable is the turn's own:
		// what the body stores in it changes no later turn.
		more := append(variable(s.Key, read(r.seen)), write(r.seen)+" = @ + 1")
		end := []string{write(r.over) + " = 0", write(r.seen) + " = 0"}
		l.emit(s.Pos(), "IF "+l.before(l.info.TypeOf(s.X), read(r.seen), read(r.over))+" THEN {"+join(more, body)+"} ELSE {"+join(end, done)+"}")
		return
	}
	more := append(variable(s.Key, "one"), variable(s.Value, "s.h[ranged][one]")...)
	more = append(more, write(r.seen)+" = @ \\cup {one}")
	end := []string{write(r.over) + ` = ""`, write(r.seen) + " = {}"}
	// Go may produce an entry created during the loop, or skip it. The
	// model does not guess which.
	halt := "GoHalt(s, " + quote("an entry was created in the map while the loop ranged over it, and Go may produce that entry in the loop or skip it, at "+l.position(s.Pos()).String()) + ")"
	l.emit(s.Pos(), "LET ranged == "+read(r.over)+
		` rest == IF ranged = "" THEN {} ELSE DOMAIN s.h[ranged] \ `+read(r.seen)+
		` IN IF ranged # "" /\ `+strconv.Itoa(r.mark)+` \in s.w[ranged] THEN `+halt+
		" ELSE IF rest = {} THEN {"+join(end, done)+"} ELSE {"+join(more, body)+" : one \\in rest}")
}

// backwardOf gives s of slices.Backward(s) of a slice, which a range reads as
// a loop over s from its last element.
func backwardOf(info typeView, e ast.Expr) (ast.Expr, bool) {
	call, ok := ast.Unparen(e).(*ast.CallExpr)
	if !ok || len(call.Args) != 1 {
		return nil, false
	}
	// A package whose imports fail to type-check leaves some expressions
	// without a type, and such a call is not one this reads.
	arg := info.TypeOf(call.Args[0])
	if arg == nil {
		return nil, false
	}
	if _, ok := arg.Underlying().(*types.Slice); !ok {
		return nil, false
	}
	sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr)
	if !ok {
		return nil, false
	}
	fn, ok := info.use(sel.Sel).(*types.Func)
	if !ok || fn.Pkg() == nil || fn.Pkg().Path() != "slices" || fn.Name() != "Backward" {
		return nil, false
	}
	return call.Args[0], true
}

// splitSeq gives the call, and the name of the function, where e is
// strings.SplitSeq or strings.FieldsSeq of a string.
func (l *lowerer) splitSeq(e ast.Expr) (*ast.CallExpr, string, bool) {
	call, ok := ast.Unparen(e).(*ast.CallExpr)
	if !ok {
		return nil, "", false
	}
	fn := l.functionOf(call.Fun)
	if fn == nil || fn.Pkg() == nil || fn.Pkg().Path() != "strings" || l.stubFor(fn) != nil {
		return nil, "", false
	}
	switch fn.Name() {
	case "SplitSeq":
		return call, "strings.SplitSeq", len(call.Args) == 2
	case "FieldsSeq":
		return call, "strings.FieldsSeq", len(call.Args) == 1
	}
	return nil, "", false
}

// rangedParts reads a range over strings.SplitSeq(s, sep) or
// strings.FieldsSeq(s): the parts Go gives, worked out from the text before
// the first turn, as Go's iterator gives the same parts in the same order.
// SplitSeq splits at each sep, and between characters where sep is "";
// FieldsSeq splits around runs of whitespace. A sep that is not a constant
// is refused, and so is text in which FieldsSeq would find whitespace
// other than ASCII, which ends the check.
func (l *lowerer) rangedParts(s *ast.RangeStmt, call *ast.CallExpr, name string) {
	switch {
	case s.Value != nil:
		// The type check allows one variable only.
		return
	case s.Tok == token.ASSIGN && named(s.Key):
		l.refuse(s.Pos(), "a scenario check does not read a range that assigns to a variable declared before the loop yet. This is a limit of the tool, not something to change in the code")
		return
	}
	var sep string
	if name == "strings.SplitSeq" {
		tv := l.info.value(call.Args[1])
		if tv.Value == nil || tv.Value.Kind() != constant.String {
			l.refuse(call.Args[1].Pos(), "%s splits at %s, which is not a constant, and a scenario check splits only at a constant", name, types.ExprString(call.Args[1]))
			return
		}
		// Read as any constant is, so one the model cannot hold as text,
		// as bytes that are not UTF-8, is refused, not changed.
		sep = l.value(call.Args[1], types.Typ[types.String])
	}
	if !l.ready(call.Pos(), call.Args[:1], nil) {
		return
	}
	text := l.value(call.Args[0], types.Typ[types.String])
	parts := "GoSplit(" + text + ", " + sep + ")"
	if name == "strings.FieldsSeq" {
		parts = "GoFields(" + text + ")"
		l.halts(call.Pos(), "GoWideSpace("+text+")", types.ExprString(call)+" splits text with whitespace other than ASCII, which a scenario check does not split,")
	}
	r := &ranging{over: l.temporary("ranged", "<<>>"), seen: l.temporary("turn", "0"), parts: true}
	if l.ranges == nil {
		l.ranges = map[*ast.RangeStmt]*ranging{}
	}
	l.ranges[s] = r
	l.update(s.X.Pos(), write(r.over)+" = "+parts, write(r.seen)+" = 0")
}
