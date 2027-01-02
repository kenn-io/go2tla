package extract

import (
	"fmt"
	"go/ast"
	"go/types"
	"strconv"

	"go.kenn.io/go2tla/internal/tla"
)

// The check reads these operations on slices and maps directly. It
// follows comparisons and predicates through the function values the
// caller gives them (see callbacks.go).
//
//   - slices.Clone gives nil for nil, and otherwise a new array that holds
//     the same elements, whose capacity Go does not say.
//   - slices.Equal says whether two slices have the same length and equal
//     elements, and slices.Contains and Index whether and where a slice
//     holds a value, for elements the model compares as values.
//   - maps.Clone gives nil for nil, and otherwise a new map with the same
//     entries.
//   - maps.Copy puts every entry of one map in another.
//   - slices.ContainsFunc and IndexFunc stop at the first match.
//   - slices.Collect, Sorted and SortedFunc take the keys or values of a map.
//   - sort and slices order elements by value, comparison or index.

// slicesFunction lowers a function of slices, and reports whether it was
// one the check reads.
func (l *lowerer) slicesFunction(call *ast.CallExpr, fn *types.Func) bool {
	switch name := fn.Name(); name {
	case "ContainsFunc", "IndexFunc", "DeleteFunc":
		return l.slicePredicate(call, fn)
	case "Delete":
		return l.deleteRange(call)
	case "SortFunc", "SortStableFunc":
		return l.sortSlice(call, byCompare)
	case "Sort":
		return l.sortSlice(call, byValue)
	case "Collect":
		return l.collectMap(call, -1)
	case "Sorted":
		return l.collectMap(call, byValue)
	case "SortedFunc":
		return l.collectMap(call, byCompare)
	case "Clone":
		st := l.sliceOf(call)
		if len(call.Args) != 1 || st == nil {
			return false
		}
		if l.copies(call.Args[0].Pos(), st.Elem(), "the elements of "+types.ExprString(call.Args[0])) {
			return true
		}
		from := l.value(call.Args[0], l.info.TypeOf(call))
		l.cloned(call, allocation{
			kind: arraySite, holds: st.Elem(), object: arrayObject(elementsOf(from), "-1"), result: sliceAt("new", "0", from+".n"),
			isNil: from + `.a = ""`, nilValue: nilSlice,
		})
	case "Contains", "Index", "Equal":
		t := l.param(call, 0)
		if len(call.Args) != 2 || t == nil {
			return false
		}
		st, ok := t.Underlying().(*types.Slice)
		if !ok {
			return false
		}
		if k, _ := l.kindOf(st.Elem()); k != boolean && k != integer && k != duration && k != text {
			return false
		}
		if name == "Equal" {
			a, b := l.value(call.Args[0], t), l.value(call.Args[1], t)
			l.knownElements(call.Pos(), st.Elem(), a)
			l.knownElements(call.Pos(), st.Elem(), b)
			l.give(call, types.Typ[types.Bool], "("+a+".n = "+b+".n /\\ \\A i \\in 1.."+a+".n : "+l.same(st.Elem(), elementAt(a, "i - 1").read(), elementAt(b, "i - 1").read())+")")
			return true
		}
		s, v := l.value(call.Args[0], t), l.numericAs(call.Args[1], st.Elem())
		l.knownElements(call.Pos(), st.Elem(), s)
		// The places of s that hold v, counted from 0.
		at := "{i \\in 0..(" + s + ".n - 1) : " + l.same(st.Elem(), elementAt(s, "i").read(), v) + "}"
		if name == "Contains" {
			l.give(call, types.Typ[types.Bool], "("+at+" # {})")
			return true
		}
		l.give(call, types.Typ[types.Int], "(LET at == "+at+" IN IF at = {} THEN -1 ELSE CHOOSE i \\in at : \\A j \\in at : i <= j)")
	default:
		return false
	}
	return true
}

// mapsFunction lowers a function of maps, and reports whether it was one
// the check reads.
func (l *lowerer) mapsFunction(call *ast.CallExpr, name string) bool {
	switch name {
	case "DeleteFunc":
		return l.deleteMapFunc(call, l.functionOf(unindexed(call.Fun)))
	case "Clone":
		mt := l.mapOf(call)
		if len(call.Args) != 1 || mt == nil {
			return false
		}
		if l.copies(call.Args[0].Pos(), mt.Elem(), "the values of "+types.ExprString(call.Args[0])) {
			return true
		}
		from := l.value(call.Args[0], l.info.TypeOf(call))
		l.cloned(call, allocation{
			kind: mapSite, holds: mt, object: "s.h[" + from + "]", result: "new",
			isNil: from + ` = ""`, nilValue: `""`,
		})
	case "Copy":
		t := l.param(call, 1)
		if len(call.Args) != 2 || t == nil {
			return false
		}
		mt, ok := t.Underlying().(*types.Map)
		if !ok {
			return false
		}
		if l.copies(call.Args[1].Pos(), mt.Elem(), "the values of "+types.ExprString(call.Args[1])) {
			return true
		}
		dst, src := l.value(call.Args[0], l.param(call, 0)), l.value(call.Args[1], t)
		// Go writes each entry as dst[k] = v does, so a nil dst stops the
		// program where src holds an entry.
		l.panics(call.Pos(), dst+` = "" /\ `+src+` # "" /\ DOMAIN s.h[`+src+"] # {}", "panic: assignment to entry in nil map")
		// A key dst did not hold is an entry created, which every loop that
		// ranges over dst is told of, as mapStore does.
		none := "(" + src + ` = "" \/ ` + dst + ` = "")`
		l.update(call.Pos(),
			"!.h = IF "+none+" THEN @ ELSE [@ EXCEPT !["+dst+"] = s.h["+src+"] @@ @]",
			"!.w = IF "+none+" THEN @ ELSE IF DOMAIN s.h["+src+"] \\subseteq DOMAIN s.h["+dst+"] THEN @ ELSE [@ EXCEPT !["+dst+"] = GoRanges]")
	default:
		return false
	}
	return true
}

// param gives the type of a generic call's parameter i, as the call
// instantiates it, or nil.
func (l *lowerer) param(call *ast.CallExpr, i int) types.Type {
	sig := callableSig(l.info.TypeOf(call.Fun))
	if sig == nil || i >= sig.Params().Len() {
		return nil
	}
	return sig.Params().At(i).Type()
}

// cloned gives the call a fresh copy of a collection, or nil.
func (l *lowerer) cloned(call *ast.CallExpr, a allocation) {
	if !l.canAllocate(call) {
		return
	}
	key := l.local("new", l.info.TypeOf(call))
	l.makeObject(call.Pos(), key, a)
	l.setResults(call, key)
}

// How a sort finds that two neighbouring elements are out of order.
const (
	// byCompare runs a comparison given the two elements, as
	// slices.SortFunc does: a result above 0 puts the first after the
	// second.
	byCompare = iota
	// byLess runs a function given the two indexes, as sort.Slice does:
	// true puts the element at the first index before the one at the second.
	byLess
	// byValue compares the elements, as slices.Sort does.
	byValue
)

// sortSlice lowers a sort of the slice the call is given first. Go sorts
// the elements in place, in an order the comparison decides, and does not
// say which comparisons it makes. The model sorts by insertion: it moves
// each element left while the comparison says it belongs before the one to
// its left. That gives a sorted slice, and, where elements compare equal,
// one of the orders Go may give.
//
// Integers compare as numbers and strings by their bytes, as Go compares
// them. Where the check cannot compare the elements, as floats, which the
// model holds only to tell equal from not, or a comparison that is a
// function of another package, it refuses the sort: keeping the order the
// elements had would hide the branches that sorted order takes.
func (l *lowerer) sortSlice(call *ast.CallExpr, by int) bool {
	if len(call.Args) == 0 {
		return false
	}
	st := l.sliceOf(call.Args[0])
	if st == nil {
		return false
	}
	pos := call.Pos()
	name := types.ExprString(call.Args[0])
	what := "an element of " + name
	if !l.held(call.Args[0].Pos(), st.Elem(), what) || l.copies(call.Args[0].Pos(), st.Elem(), what) {
		return true
	}
	var compare ast.Expr
	if by != byValue {
		if len(call.Args) != 2 {
			return false
		}
		compare = call.Args[1]
		if l.comparesValues(compare, st.Elem()) {
			// slices.SortFunc(names, strings.Compare) sorts by value.
			compare, by = nil, byValue
		}
	}
	l.setResults(call)
	if why := l.unordered(st.Elem(), compare, by); why != "" {
		l.refuse(pos, "%s sorts %s, %s", types.ExprString(call.Fun), name, why)
		return true
	}
	l.sortIn(call, l.expr(call.Args[0]), st.Elem(), compare, by, name)
	return true
}

// unordered says why the check cannot compare two elements of type elem by
// how, with the function compare where it is given one, or gives "" where
// it can.
func (l *lowerer) unordered(elem types.Type, compare ast.Expr, by int) string {
	if by == byValue {
		if isFloat(elem) {
			return "and the model holds a float only to tell it equal to another or not, not which is less, so a scenario check does not sort floats"
		}
		if !l.ordered(elem) {
			return "and a scenario check sorts by value only integers, strings and durations"
		}
		return ""
	}
	if name := l.unfollowed(compare, elem); name != "" {
		return "with " + name + ", a comparison of another package the check does not follow, so it cannot tell the order: write the comparison as a function of the package"
	}
	return ""
}

// ordered reports a type orderedBefore orders: an integer, a duration or a
// string.
func (l *lowerer) ordered(t types.Type) bool {
	k, _ := l.kindOf(t)
	return k == integer || k == duration || isString(t)
}

// comparesValues reports a comparison that is cmp.Compare, or
// strings.Compare, given as a function, of elements of type elem the
// model orders by value.
func (l *lowerer) comparesValues(compare ast.Expr, elem types.Type) bool {
	fn := l.functionOf(unindexed(compare))
	if fn == nil || fn.Pkg() == nil {
		return false
	}
	switch packagePath(fn.Pkg()) + "." + fn.Name() {
	case "cmp.Compare", "strings.Compare":
		// Ordering by value would silently skip the replacement.
		if l.callStub(&ast.CallExpr{Fun: compare}, fn) != nil {
			l.refuse(compare.Pos(), "a scenario check cannot sort with a stub for %s: write the comparison as a function of the package", types.ExprString(compare))
			return false
		}
		return l.ordered(elem)
	}
	return false
}

// orderedBefore gives the condition that a, of type t, orders before b: < for
// integers, GoSpanLess for durations, and for strings GoBefore, which
// compares their bytes as Go does.
func orderedBefore(t types.Type, a, b string) string {
	switch {
	case isString(t):
		return "GoBefore(" + a + ", " + b + ")"
	case isDuration(t):
		return "GoSpanLess(" + a + ", " + b + ")"
	}
	return a + " < " + b
}

// sortIn sorts the slice whose value is slice, spelled name, of elements of
// type elem, by insertion, as sortSlice says.
func (l *lowerer) sortIn(call *ast.CallExpr, slice string, elem types.Type, compare ast.Expr, by int, name string) {
	pos := call.Pos()
	over := l.temporary("ranged", nilSlice)
	turn := l.temporary("turn", "0")
	moving := l.temporary("at", "0")
	clear := []string{write(over) + " = " + nilSlice, write(turn) + " = 0", write(moving) + " = 0"}
	start := []string{write(over) + " = " + slice, write(turn) + " = 1"}
	callee := ""
	if by != byValue {
		callee = l.temporary("callee", nilFunc)
		start = append(start, write(callee)+" = "+l.expr(compare))
		clear = append(clear, write(callee)+" = "+nilFunc)
	}
	l.update(pos, start...)
	outer, inner, step, swap, next, done := l.label(), l.label(), l.label(), l.label(), l.label(), l.label()
	left := elementAt(read(over), read(moving)+" - 1")
	right := elementAt(read(over), read(moving))
	l.mark(outer)
	begin := tla.Transition(at(inner), write(moving)+" = "+read(turn))
	l.emit(pos, tla.If(read(turn)+" < "+read(over)+".n", begin, tla.Transition(at(done))))
	l.mark(inner)
	advance := tla.Transition(at(outer), write(turn)+" = @ + 1")
	l.emit(pos, tla.If(read(moving)+" > 0", tla.Transition(at(step)), advance))
	l.mark(step)
	var after string
	switch by {
	case byValue:
		l.knownSpans(pos, elem, left.read())
		l.knownSpans(pos, elem, right.read())
		after = l.before(elem, right.read(), left.read())
	case byCompare:
		a, b := l.temporary("element", l.zero(elem)), l.temporary("element", l.zero(elem))
		l.update(pos, write(a)+" = "+left.read(), write(b)+" = "+right.read())
		after = l.runOn(call, compare, callee, []string{a, b}, []string{name + "[j-1]", name + "[j]"}) + " > 0"
		clear = append(clear, write(a)+" = "+l.zero(elem), write(b)+" = "+l.zero(elem))
	case byLess:
		i, j := l.temporary("index", "0"), l.temporary("index", "0")
		l.update(pos, write(i)+" = "+read(moving), write(j)+" = "+read(moving)+" - 1")
		after = l.runOn(call, compare, callee, []string{i, j}, []string{"j", "j-1"})
		clear = append(clear, write(i)+" = 0", write(j)+" = 0")
	}
	l.branch(pos, after, swap, next)
	l.mark(swap)
	l.emit(pos, tla.Transition(at(inner),
		"!"+left.path()+" = "+right.read(),
		"!"+right.path()+" = "+left.read(),
		write(moving)+" = @ - 1"))
	l.mark(next)
	l.emit(pos, advance)
	l.mark(done)
	l.update(pos, clear...)
}

// compareOrdered lowers cmp.Compare, or cmp.Less where less is set, of two
// integers or two strings, which the model orders, and strings.Compare.
// Other types follow the policy.
func (l *lowerer) compareOrdered(call *ast.CallExpr, less bool) bool {
	t := l.param(call, 0)
	if len(call.Args) != 2 || t == nil {
		return false
	}
	if !l.ordered(t) {
		return false
	}
	a, b := l.numericAs(call.Args[0], t), l.numericAs(call.Args[1], t)
	if less {
		l.give(call, types.Typ[types.Bool], "("+l.before(t, a, b)+")")
		return true
	}
	l.give(call, types.Typ[types.Int], "IF "+l.before(t, a, b)+" THEN -1 ELSE IF "+l.before(t, b, a)+" THEN 1 ELSE 0")
	return true
}

// slicePredicate evaluates the slice and predicate once, then calls the
// predicate on successive elements. A search stops at the first match.
// DeleteFunc scans the whole slice, compacting it in place.
func (l *lowerer) slicePredicate(call *ast.CallExpr, fn *types.Func) bool {
	sig := callableSig(l.info.TypeOf(call.Fun))
	if len(call.Args) != 2 || sig == nil || sig.Params().Len() != 2 || sig.Results().Len() != 1 {
		return false
	}
	t := sig.Params().At(0).Type()
	st, ok := t.Underlying().(*types.Slice)
	if !ok {
		return false
	}
	name := types.ExprString(call.Args[0])
	what := "an element of " + name
	if !l.held(call.Args[0].Pos(), st.Elem(), what) || l.copies(call.Args[0].Pos(), st.Elem(), what) {
		return true
	}
	if !l.followable(call, fn, call.Args[1]) {
		return true
	}
	pos := call.Pos()
	result := l.local("result", sig.Results().At(0).Type())
	over := l.temporary("ranged", nilSlice)
	turn := l.temporary("turn", "0")
	kept := ""
	if fn.Name() == "DeleteFunc" {
		kept = l.temporary("kept", "0")
	}
	zero := l.zero(st.Elem())
	element := l.temporary("element", zero)
	callee := l.temporary("callee", nilFunc)
	start := make([]string, 0, 4)
	start = append(start, write(over)+" = "+l.value(call.Args[0], t), write(turn)+" = 0")
	if kept != "" {
		start = append(start, write(kept)+" = 0")
	}
	l.update(pos, append(start, write(callee)+" = "+l.expr(call.Args[1]))...)
	head, body, exhausted := l.label(), l.label(), l.label()
	l.mark(head)
	visit := tla.Transition(at(body), write(element)+" = "+elementAt(read(over), read(turn)).read(), write(turn)+" = @ + 1")
	l.emit(pos, tla.If(read(turn)+" < "+read(over)+".n", visit, tla.Transition(at(exhausted))))
	l.mark(body)
	ran := l.runOn(call, call.Args[1], callee, []string{element}, []string{name + "[i]"})
	if kept == "" {
		found, end := l.label(), l.label()
		l.branch(pos, ran, found, head)
		yes, no := "TRUE", "FALSE"
		if fn.Name() == "IndexFunc" {
			yes, no = read(turn)+" - 1", "-1"
		}
		// Both exits discard the same temporaries.
		exit := []string{"", write(over) + " = " + nilSlice, write(turn) + " = 0", write(element) + " = " + zero, write(callee) + " = " + nilFunc}
		l.mark(found)
		exit[0] = write(result) + " = " + yes
		l.update(pos, exit...)
		l.jump(pos, end)
		l.mark(exhausted)
		exit[0] = write(result) + " = " + no
		l.update(pos, exit...)
		l.mark(end)
		l.setResults(call, result)
		return true
	}
	keep, next := l.label(), l.label()
	l.branch(pos, ran, next, keep)
	l.mark(keep)
	// Go moves an element only once one before it was deleted: an element
	// of the prefix it keeps is never written, so what the function wrote
	// into it stays.
	l.update(pos, "!"+elementAt(read(over), read(kept)).path()+" = IF "+read(kept)+" = "+read(turn)+" - 1 THEN @ ELSE "+read(element), write(kept)+" = @ + 1")
	l.mark(next)
	l.jump(pos, head)
	l.mark(exhausted)
	// The elements past the kept ones take their zero value. A nil slice
	// gives nil.
	elems := ".h[" + read(over) + ".a]." + ArrayElements
	tail := "!" + elems + " = [k \\in DOMAIN s" + elems + " |-> IF " + read(over) + ".o + " + read(kept) + " < k /\\ k <= " + read(over) + ".o + " + read(over) + ".n THEN " + zero + " ELSE s" + elems + "[k]]"
	clear := write(over) + " = " + nilSlice + ", " + write(turn) + " = 0, " + write(kept) + " = 0, " + write(element) + " = " + zero + ", " + write(callee) + " = " + nilFunc
	done := l.label()
	unchanged := tla.Transition(at(done), write(result)+" = "+read(over), clear)
	shortened := tla.Transition(at(done), tail, write(result)+" = "+sliceAt(read(over)+".a", read(over)+".o", read(kept)), clear)
	l.emit(pos, tla.If(read(over)+`.a = ""`, unchanged, shortened))
	l.mark(done)
	l.setResults(call, result)
	return true
}

// deleteRange implements slices.Delete(s, i, j). Go checks s[i:j:len(s)]
// against length, even when the array has spare capacity. Read the suffix
// from the old array, and clear only the tail inside the original slice.
func (l *lowerer) deleteRange(call *ast.CallExpr) bool {
	st := l.sliceOf(call)
	if len(call.Args) != 3 || st == nil {
		return false
	}
	pos := call.Pos()
	t := l.info.TypeOf(call)
	if !l.held(pos, t, types.ExprString(call)) || l.copies(pos, st.Elem(), "the elements of "+types.ExprString(call.Args[0])) {
		return true
	}
	s := l.value(call.Args[0], t)
	i := l.value(call.Args[1], types.Typ[types.Int])
	j := l.value(call.Args[2], types.Typ[types.Int])
	const out = `"panic: runtime error: slice bounds out of range [`
	l.stops(pos, j+" < 0", out+`:" \o ToString(`+j+`) \o ":]"`)
	l.stops(pos, j+" > "+s+".n", out+`:" \o ToString(`+j+`) \o ":" \o ToString(`+s+`.n) \o "]"`)
	l.stops(pos, i+" < 0", out+`" \o ToString(`+i+`) \o "::]"`)
	l.stops(pos, i+" > "+j, out+`" \o ToString(`+i+`) \o ":" \o ToString(`+j+`) \o ":]"`)
	result := l.local("result", t)
	next := l.next()
	l.emit(pos, "LET src == "+s+" first == "+i+" removed == ("+j+") - first kept == src.n - removed\n"+
		" IN IF removed = 0 THEN "+tla.Transition(next, write(result)+" = src")+"\n"+
		" ELSE "+tla.Transition(next, "!.h[src.a]."+ArrayElements+" = [k \\in DOMAIN @ |-> IF k <= src.o + first \\/ k > src.o + src.n THEN @[k] ELSE IF k <= src.o + kept THEN @[k + removed] ELSE "+l.zero(st.Elem())+"]",
		write(result)+" = "+sliceAt("src.a", "src.o", "kept")))
	l.setResults(call, result)
	return true
}

// deleteMapFunc lowers maps.DeleteFunc: a loop over the entries of the map,
// in any order, as a range over a map takes them, that runs the function
// on each key and value and deletes the entry where it returns true. A nil
// map holds no entry.
func (l *lowerer) deleteMapFunc(call *ast.CallExpr, fn *types.Func) bool {
	if len(call.Args) != 2 {
		return false
	}
	mt := l.mapOf(call.Args[0])
	if mt == nil || fn == nil {
		return false
	}
	what := "a value of " + types.ExprString(call.Args[0])
	if !l.held(call.Args[0].Pos(), mt.Elem(), what) || l.copies(call.Args[0].Pos(), mt.Elem(), what) {
		return true
	}
	if !l.followable(call, fn, call.Args[1]) {
		return true
	}
	pos := call.Pos()
	over := l.temporary("ranged", `""`)
	seen := l.temporary("seen", "{}")
	key := l.temporary("key", l.zero(mt.Key()))
	value := l.temporary("element", l.zero(mt.Elem()))
	callee := l.temporary("callee", nilFunc)
	// Go evaluates the map and the function once, before the first entry.
	// As for a range over a map, the map's mark comes off, and an entry
	// created from here on puts it back: Go may then visit that entry or
	// skip it, and the model does not guess.
	l.p.ranges++
	mark := l.p.ranges
	m := l.expr(call.Args[0])
	l.update(pos, write(over)+" = "+m, write(seen)+" = {}", write(callee)+" = "+l.expr(call.Args[1]),
		fmt.Sprintf(`!.w = IF %[1]s = "" THEN s.w ELSE [s.w EXCEPT ![%[1]s] = s.w[%[1]s] \ {%[2]d}]`, m, mark))
	head, body, drop, end := l.label(), l.label(), l.label(), l.label()
	l.mark(head)
	halt := "GoHalt(s, " + quote("an entry was created in the map while maps.DeleteFunc ranged over it, and Go may visit that entry or skip it, at "+l.position(pos).String()) + ")"
	l.emit(pos, "LET rest == IF "+read(over)+` = "" THEN {} ELSE DOMAIN s.h[`+read(over)+"] \\ "+read(seen)+
		" IN IF "+read(over)+` # "" /\ `+strconv.Itoa(mark)+" \\in s.w["+read(over)+"] THEN "+halt+
		" ELSE IF rest = {} THEN "+tla.Transition(at(end))+
		" ELSE "+tla.Choices(at(body), "one", "rest",
		write(key)+" = one", write(value)+" = s.h["+read(over)+"][one]", write(seen)+" = @ \\cup {one}"))
	l.mark(body)
	ran := l.runOn(call, call.Args[1], callee, []string{key, value}, []string{"k", "v"})
	l.branch(pos, ran, drop, head)
	l.mark(drop)
	l.update(pos, "!.h["+read(over)+"] = [k \\in DOMAIN @ \\ {"+read(key)+"} |-> @[k]]")
	l.jump(pos, head)
	l.mark(end)
	l.update(pos, write(over)+` = ""`, write(seen)+" = {}", write(key)+" = "+l.zero(mt.Key()), write(value)+" = "+l.zero(mt.Elem()), write(callee)+" = "+nilFunc)
	l.setResults(call)
	return true
}

// collectMap lowers slices.Collect, Sorted or SortedFunc of the keys or the
// values of a map, as maps.Keys and maps.Values give them, and reports
// whether the call was one. Go gives the entries in any order, and the
// model takes them in any order too, one at a time, as a range over the
// map does. The slice is nil where the map holds no entry. by is how
// Sorted and SortedFunc then sort it, as sortSlice says, or -1 for
// Collect.
func (l *lowerer) collectMap(call *ast.CallExpr, by int) bool {
	if len(call.Args) == 0 {
		return false
	}
	inner, ok := ast.Unparen(call.Args[0]).(*ast.CallExpr)
	if !ok || len(inner.Args) != 1 {
		return false
	}
	fun, ok := ast.Unparen(inner.Fun).(*ast.SelectorExpr)
	if !ok {
		return false
	}
	from, ok := l.info.use(fun.Sel).(*types.Func)
	if !ok || from.Pkg() == nil || from.Pkg().Path() != "maps" || (from.Name() != "Keys" && from.Name() != "Values") {
		return false
	}
	mt := l.mapOf(inner.Args[0])
	st := l.sliceOf(call)
	if mt == nil || st == nil {
		return false
	}
	keys := from.Name() == "Keys"
	pos := call.Pos()
	what := "a value of " + types.ExprString(inner.Args[0])
	if keys {
		what = "a key of " + types.ExprString(inner.Args[0])
	}
	if !l.held(pos, st.Elem(), what) || l.copies(pos, st.Elem(), what) {
		return true
	}
	var compare ast.Expr
	if by == byCompare {
		if len(call.Args) != 2 {
			return false
		}
		compare = call.Args[1]
		if l.comparesValues(compare, st.Elem()) {
			compare, by = nil, byValue
		}
	}
	if by >= 0 {
		if why := l.unordered(st.Elem(), compare, by); why != "" {
			l.refuse(pos, "%s sorts %s, %s", types.ExprString(call.Fun), what, why)
			return true
		}
	}
	if !l.canAllocate(call) {
		return true
	}
	over := l.temporary("ranged", `""`)
	seen := l.temporary("seen", "{}")
	filled := l.temporary("turn", "0")
	l.update(pos, write(over)+" = "+l.expr(inner.Args[0]), write(seen)+" = {}", write(filled)+" = 0")
	domain := "DOMAIN s.h[" + read(over) + "]"
	count := "Cardinality(" + domain + ")"
	// The sorted keys of a map of integers are one slice, which the model
	// makes at once: the ith is the key with i - 1 keys below it.
	direct := keys && by == byValue && l.ordered(st.Elem())
	elements := "[i \\in 1.." + count + " |-> " + l.zero(st.Elem()) + "]"
	if direct {
		elements = "[i \\in 1.." + count + " |-> CHOOSE x \\in " + domain + " : Cardinality({y \\in " + domain + " : " + orderedBefore(st.Elem(), "y", "x") + "}) = i - 1]"
	}
	// Go grows the slice as it appends, so its capacity is open, as
	// slices.Clone's is.
	l.cloned(call, allocation{
		kind: arraySite, holds: st.Elem(), object: arrayObject(elements, "-1"), result: sliceAt("new", "0", count),
		isNil: read(over) + ` = "" \/ ` + domain + " = {}", nilValue: nilSlice,
	})
	result := l.results[call][0]
	if direct {
		l.update(pos, write(over)+` = ""`, write(seen)+" = {}", write(filled)+" = 0")
		l.setResults(call, result)
		return true
	}
	// Each turn takes an entry the slice does not hold yet. Another caller
	// that changes the map meanwhile races with this one in Go; the turns
	// stop where the slice is full.
	head, done := l.label(), l.label()
	element := "one"
	if !keys {
		element = "s.h[" + read(over) + "][one]"
	}
	l.mark(head)
	l.emit(pos, "LET rest == IF "+read(over)+` = "" THEN {} ELSE DOMAIN s.h[`+read(over)+"] \\ "+read(seen)+
		" IN IF rest = {} \\/ "+read(filled)+" >= "+read(result)+".n THEN "+tla.Transition(at(done))+
		" ELSE "+tla.Choices(at(head), "one", "rest",
		"!"+elementAt(read(result), read(filled)).path()+" = "+element, write(seen)+" = @ \\cup {one}", write(filled)+" = @ + 1"))
	l.mark(done)
	l.update(pos, write(over)+` = ""`, write(seen)+" = {}", write(filled)+" = 0")
	if by >= 0 {
		l.sortIn(call, read(result), st.Elem(), compare, by, types.ExprString(call.Args[0]))
	}
	l.setResults(call, result)
	return true
}
