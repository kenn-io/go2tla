//go:build (linux && !android && (amd64 || arm64)) || (darwin && !ios && arm64) || (windows && (amd64 || arm64))

package extract

import (
	"fmt"
	"go/ast"
	"go/types"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"go.kenn.io/go2tla/internal/process"
	"go.kenn.io/go2tla/internal/tla"
)

// Hegel generates inputs in extract_test so the compiler can build its
// generic strategies separately from the lowerer. These checks use the
// private representation without exporting it from the production package.
func CheckTraceActions(t testing.TB, instances, stops int) {
	t.Helper()
	r := &routine{index: 1, actor: "caller"}
	if instances > 1 {
		for i := range instances {
			r.instances = append(r.instances, fmt.Sprintf("worker %d", i))
		}
	}
	p := Program{routines: []*routine{{}, r}}
	var list []pcAction
	for pc := 1; pc <= stops; pc++ {
		r.instrs = append(r.instrs, &instr{stop: &Stop{Start: pc}})
		list = append(list, pcAction{pc, r.actionName(0, pc)})
	}
	actions := r.dispatch(new(strings.Builder), list)
	runners := r.runners()
	if len(actions) != instances && len(actions) != instances*stops {
		t.Fatalf("%d actions for %d runners with %d stops", len(actions), instances, stops)
	}
	for i, action := range actions {
		actor, pc := p.Action(action)
		if actor != runners[i%instances] {
			t.Fatalf("%s selects %q, want %q", action, actor, runners[i%instances])
		}
		if len(actions) == instances && stops > 1 {
			if pc != 0 {
				t.Fatalf("dispatcher %s selects a fixed pc %d", action, pc)
			}
			continue
		}
		if stop, ok := p.StopAt(actor, pc); !ok || stop.Actor != actor || stop.Start != i/instances+1 {
			t.Fatalf("%s resolves to %+v", action, stop)
		}
	}
	for _, bad := range []string{"Actor1", "Actor0Step", "Actor1At-1", fmt.Sprintf("Actor1_%dStep", instances+1)} {
		if actor, _ := p.Action(bad); actor != "" {
			t.Fatalf("%s selects %q", bad, actor)
		}
	}
	if _, ok := p.PosAt("missing", 1); ok {
		t.Fatal("missing actor has a position")
	}
	if _, ok := p.LoopAt(runners[0], stops+1); ok {
		t.Fatal("missing instruction has a loop")
	}
}

func CheckDispatchTargets(t testing.TB, instructions []string, direct []bool, want []int, opaque int) {
	t.Helper()
	r := routine{index: 1, instrs: make([]*instr, len(instructions))}
	for i, text := range instructions {
		r.instrs[i] = &instr{}
		r.instrs[i].body = text
	}
	flow := planRoutine(&r)
	if got := flow.microTargets(); !slices.Equal(got, want) {
		t.Fatalf("dispatch targets %v, want %v", got, want)
	}
	for pc := 1; pc <= len(instructions); pc++ {
		if got := flow.acyclicFused(fusedStep{nextPC: pc}); got != direct[pc] {
			t.Fatalf("entry %d bypasses GoRun = %t, want %t for %v", pc, got, direct[pc], instructions)
		}
	}
	// For every reachable counter, evaluate the generated dispatch.
	// The counters need not be consecutive after fusion.
	var module strings.Builder
	flow.needRun = true
	flow.write(&module)
	_, rest, _ := strings.Cut(module.String(), "GoMicro1(s) == ")
	tree, _, _ := strings.Cut(rest, "\n")
	for _, pc := range want {
		expr := tree
		for {
			cond, yes, no, ok := tla.SplitIf(tla.Unparen(expr))
			if !ok {
				break
			}
			pivot, err := strconv.Atoi(strings.TrimPrefix(cond, "s.pc < "))
			if err != nil {
				t.Fatalf("unknown dispatch condition %q", cond)
			}
			expr = no
			if pc < pivot {
				expr = yes
			}
		}
		if expr != fmt.Sprintf("GoFrom1_%d(s)", pc) {
			t.Fatalf("pc %d selected %s in %s", pc, expr, tree)
		}
	}
	r.instrs[opaque].body = "{[s EXCEPT !.pc = dest]}"
	flow = planRoutine(&r)
	if got := flow.microTargets(); len(got) != len(instructions) {
		t.Fatalf("unknown jump can only reach %v of %d instructions", got, len(instructions))
	}
}

func CheckErrorMethodSets(t testing.TB, methods string) {
	t.Helper()
	p := typed(t, `package p
type text string
type alias = []error
type list []error
type plain struct{}
func (plain) Error() string { return "" }
type wrapped struct{ plain }
func (wrapped) Unwrap() error { return nil }
type joined struct{ plain }
func (joined) Unwrap() []error { return nil }
type target interface { `+methods+` }`)
	scope := p.Pkg.Scope()
	iface := scope.Lookup("target").Type().Underlying().(*types.Interface)
	got := errorsImplementing(iface)
	for name, matches := range map[string]bool{"plain": got.plain, "wrapped": got.wrapped, "joined": got.joined} {
		if matches != types.Implements(scope.Lookup(name).Type(), iface) {
			t.Fatalf("%s implements interface{%s} = %t, Go disagrees", name, methods, matches)
		}
	}
}

func CheckCoalescedSwaps(t testing.TB, swaps []int, join int) {
	t.Helper()
	for _, nested := range []bool{false, true} {
		slots := [3]string{`["a"]`, `["b"]`, `["c"]`}
		initial := `!.l["a"] = 1, !.l["b"] = 2, !.l["c"] = 3`
		result := `!.l["a"] = %d, !.l["b"] = %d, !.l["c"] = %d`
		if nested {
			slots = [3]string{"[1][1]", "[1][2]", "[1][3]"}
			initial = "!.l[1] = [GoFrame1_1 EXCEPT ![1] = 1, ![2] = 2, ![3] = 3]"
			result = "!.l[1] = [GoFrame1_1 EXCEPT ![1] = %d, ![2] = %d, ![3] = %d]"
		}
		r := routine{index: 1, frames: []*frame{{id: 1, keys: make([]slot, 3)}}}
		r.instrs = make([]*instr, len(swaps)+2)
		for i := range r.instrs {
			r.instrs[i] = &instr{}
		}
		r.instrs[0].body = "{[s EXCEPT " + initial + ", !.pc = 2]}"
		values := [3]int{1, 2, 3}
		for k, i := range swaps {
			j := (i + 1) % 3
			values[i], values[j] = values[j], values[i]
			swap := fmt.Sprintf("!.l%s = s.l%s, !.l%s = s.l%s", slots[i], slots[j], slots[j], slots[i])
			r.instrs[k+1].body = fmt.Sprintf("{[s EXCEPT %s, !.pc = %d]}", swap, k+3)
		}
		r.instrs[len(swaps)+1].body = "{[s EXCEPT !.pc = 0]}"
		flow := planRoutine(&r)
		if nested {
			flow.lay.nested = true
			for _, in := range r.instrs {
				flow.lay.rewritten = append(flow.lay.rewritten, in.instructionText)
			}
		}
		for i := range r.instrs {
			flow.body(i + 1)
		}
		// A second entry into the chain must leave the suffix shared.
		shared := flow
		shared.steps = slices.Clone(flow.steps)
		shared.coalesceFroms([]int{1, join})
		var live []int
		for pc, step := range shared.steps {
			if step.live {
				live = append(live, pc)
			}
		}
		if !slices.Equal(live, []int{1, join}) || !strings.HasPrefix(shared.steps[1].render(&r), fmt.Sprintf("GoFrom1_%d(", join)) {
			t.Fatalf("swaps %v with entry %d left %v and first step %s", swaps, join, live, shared.steps[1].render(&r))
		}
		flow.coalesceFroms([]int{1})
		want := fmt.Sprintf("{[s EXCEPT "+result+", !.pc = 0]}", values[0], values[1], values[2])
		if got := flow.steps[1].render(&r); got != want {
			t.Fatalf("swaps %v gave %s, want %s", swaps, got, want)
		}
		if !nested {
			// Direct compilation reads flat slots before layout rewriting.
			r.instrs[0].stop, r.instrs[len(swaps)+1].stop = &Stop{}, &Stop{}
			action, ok := r.compileDirect("A", 1, &localLayout{r: &r})
			want := fmt.Sprintf(`goLocals' = [goLocals EXCEPT !["A"]["a"] = %d, !["A"]["b"] = %d, !["A"]["c"] = %d]`, values[0], values[1], values[2])
			if !ok || !strings.Contains(action, want) {
				t.Fatalf("direct swaps %v gave %s, want %s", swaps, action, want)
			}
		}
	}
}

func CheckCoalescedBindings(t testing.TB, n, reset int, malformed string) {
	t.Helper()
	r := routine{index: 1}
	st := newCoalesceState(&localLayout{r: &r})
	for i := range n {
		update := `!.l["n"] = s.l["n"] + 1`
		if i == reset {
			update = fmt.Sprintf(`!.l["n"] = Len("gv%d")`, reset)
		}
		if !st.apply(fusedStep{text: "{[s EXCEPT " + update + "]}"}) {
			t.Fatalf("could not merge %s", update)
		}
	}
	// An unreadable trailing clause must leave even the earlier writes
	// of this step unapplied. The live chain still ends at its original pc.
	bad := fusedStep{text: `{[s EXCEPT !.l["n"] = 0, !.pc = 8, ` + malformed + "]}"}
	if st.apply(bad) || st.lastPC != 0 {
		t.Fatal("partially applied an unreadable step")
	}
	got := st.emit(0)
	for i := 1; i <= n; i++ {
		if strings.Contains(got, fmt.Sprintf("gv%d == ", i)) != (i > reset) {
			t.Fatalf("reset after %d increments left unexpected bindings in %s", reset, got)
		}
	}
}

func CheckConstraintTerms(t testing.TB, src string, wantCore, wantValues bool) {
	t.Helper()
	pkg := typed(t, src)
	param := pkg.Pkg.Scope().Lookup("box").Type().(*types.Named).TypeParams().At(0)
	if (coreOf(param) != param) != wantCore || valuesOnly(param) != wantValues {
		t.Fatalf("core %v, values only %v in %s", coreOf(param), valuesOnly(param), src)
	}
}

func CheckLocalReceiverTypes(t testing.TB, src, embed string, n int, pointer, missing bool) {
	t.Helper()
	pkg := incompletePackage(t, src)
	// Export data can omit even the placeholder for a missing import.
	if missing {
		pkg.Pkg.SetImports(nil)
	}
	fn := declaration(t, pkg, "run")
	locals, _ := localNames(fn)
	r := reader{pkg: pkg.Pkg, imports: importPaths(pkg.Pkg, pkg.Files[0]), locals: locals}
	for name, local := range r.locals {
		local.unique = local.count == 1
		r.locals[name] = local
	}
	want := pkg.Pkg.Scope().Lookup("box").Type()
	field, _, indirect := r.member(want, "value")
	_, method, _ := r.member(want, "reset")
	if field != types.Typ[types.Int] || indirect != (embed == "*inner") || method == nil {
		t.Fatalf("promoted field %v, indirect %t, method %v in %s", field, indirect, method, src)
	}
	if n > 0 {
		want = nil
	} else if pointer {
		want = types.NewPointer(want)
	}
	if !types.Identical(r.exprType(ast.NewIdent("x")), want) || r.exprType(ast.NewIdent("y")) != nil {
		t.Fatalf("unexpected receiver type in %s", src)
	}
}

func CheckSingleAssignment(t testing.TB, src string, stable, declared bool) {
	t.Helper()
	pkg := typed(t, src)
	l := newLowerer(pkg, nil)
	b := &body{decl: declaration(t, pkg, "run"), info: l.info}
	f := varNamed(t, b, "f")
	if l.stable(f) != (stable && declared) {
		t.Fatalf("incorrect stability for f in %s", src)
	}
	for _, atDeclaration := range []bool{false, true} {
		value := b.singleAssignment(f, atDeclaration)
		want := stable && (!atDeclaration || declared)
		if (value != nil) != want || value != nil && types.ExprString(value) != "g" {
			t.Fatalf("at declaration %t, got %v in %s", atDeclaration, value, src)
		}
	}
}

func CheckCallbackSources(t testing.TB, src string, want []string) {
	t.Helper()
	pkg := typed(t, src).indexed()
	l := newLowerer(pkg, nil)
	run := declaration(t, pkg, "run")
	for i, id := range process.NamedFields(run.Type.Params) {
		param := pkg.Info.Defs[id].(*types.Var)
		got, why := l.setTo(param, map[types.Object]bool{})
		if why != "" || len(got) != 1 || got[0].fn != pkg.Pkg.Scope().Lookup(want[i]) {
			t.Fatalf("callback %s: got %v (%s), want %s in %s", id, got, why, want[i], src)
		}
	}
}

func CheckResultOrigins(t testing.TB, src string) {
	t.Helper()
	b := bodyOfSource(t, src, "run")
	held := b.rootsFrom(varNamed(t, b, "p"), 1)
	if !held[varNamed(t, b, "x")].ok || !held[varNamed(t, b, "dst")].ok || held[varNamed(t, b, "n")].ok {
		t.Fatalf("unexpected origins %v in %s", held, src)
	}
}

func CheckGenericSubstitution(t testing.TB, arg, shape string) {
	t.Helper()
	p := typed(t, `package p
type box[A any] struct { Value A }
type instance = box[argument]
type key = `+arg+`
type argument = `+fmt.Sprintf(shape, "key")+`
func nested[U any](u U) U { return u }
func use[T any](x `+fmt.Sprintf(shape, "T")+`, f func(T) T, rest ...T) (int, T) { _ = x; return 0, nested(f(rest[0])) }`)
	scope := p.Pkg.Scope()
	fn := scope.Lookup("use").(*types.Func)
	decl := declaration(t, p, "use")
	args := []types.Type{scope.Lookup("argument").Type()}
	want, err := types.Instantiate(nil, fn.Signature(), args, true)
	if err != nil {
		t.Fatal(err)
	}
	l := newLowerer(p, nil)
	// Only the declaring package can model an instantiated struct's fields.
	ptr := types.NewPointer(scope.Lookup("instance").Type())
	if k, why := l.kindOf(ptr); k != pointer {
		t.Fatalf("local %v: %s", ptr, why)
	}
	other := newLowerer(Package{Pkg: types.NewPackage("other", "other")}, nil)
	if k, why := other.kindOf(ptr); k != unheld || !strings.Contains(why, "generic types") {
		t.Fatalf("imported %v: got kind %v, reason %q", ptr, k, why)
	}
	got, why := l.specialize(l.info, fn, decl, args)
	if why != "" {
		t.Fatal(why)
	}
	if !types.Identical(got.sig, want) {
		t.Fatalf("specialization gave %v, want %v", got.sig, want)
	}
	x := decl.Body.List[0].(*ast.AssignStmt).Rhs[0].(*ast.Ident)
	if got.info.use(x) != got.sig.Params().At(0) || p.Info.Uses[x] != fn.Signature().Params().At(0) {
		t.Fatalf("lost binding for x in %v", got.sig)
	}
	// The inner call resolves its type argument through the outer scope.
	defer l.useTypes(got.info)()
	call := decl.Body.List[1].(*ast.ReturnStmt).Results[1].(*ast.CallExpr)
	inner, why := l.instantiate(call, scope.Lookup("nested").(*types.Func), declaration(t, p, "nested"))
	if why != "" || !types.Identical(inner.sig.Results().At(0).Type(), args[0]) {
		t.Fatalf("nested call lost %v (%s)", args[0], why)
	}
	if inner.info.ObjectOf(x) != got.sig.Params().At(0) || !types.Identical(inner.info.TypeOf(x), got.sig.Params().At(0).Type()) {
		t.Fatalf("nested call lost its caller's x in %v", got.sig)
	}
	base := map[string]string{"byte": "uint8", "rune": "int32"}[arg]
	if wantKey := fmt.Sprintf(strings.ReplaceAll(shape, "box[", "p.box["), base); got.key != wantKey {
		t.Fatalf("instance key %q, want %q", got.key, wantKey)
	}
}

func CheckGenericLocalLayout(t testing.TB, src string, inline bool) {
	t.Helper()
	typ := varNamed(t, bodyOfSource(t, src, "run"), "x").Type()
	if parameterIn(typ) || holdsParameter(typ, true, map[types.Type]bool{}) != inline {
		t.Fatalf("layout of %v should depend on T only when stored inline (%t)", typ, inline)
	}
}

func CheckInitializerReachability(t testing.TB, src string, reached []bool) {
	t.Helper()
	p := typed(t, src).indexed()
	l := newLowerer(p, nil)
	for i, hit := range reached {
		for prefix, want := range map[string]bool{"v": hit, "read": false, "ref": hit} {
			v := p.Pkg.Scope().Lookup(fmt.Sprint(prefix, i)).(*types.Var)
			if l.initWritesThrough(v).IsValid() != want || l.mayChange(p.initDecls[0].Body, v) != want {
				t.Fatalf("want possible change to %s = %t in %s", v.Name(), want, src)
			}
		}
	}
}

func CheckInitializerStub(t testing.TB, arg string) {
	t.Helper()
	p := typed(t, `package p
var n int
func init() { run[`+arg+`]() }
func run[T any]() {}
func replacement() { n++ }
`).indexed()
	l := newLowerer(p, nil)
	l.stubs = map[string]ast.Node{"run[int]": declaration(t, p, "replacement")}
	changed := l.mayChange(p.initDecls[0].Body, p.Pkg.Scope().Lookup("n").(*types.Var))
	if arg == "int" {
		if !changed || l.refusal() != nil {
			t.Fatalf("missed write in matching stub: %v", l.refusal())
		}
	} else if err := l.refusal(); err == nil || !strings.Contains(err.Error(), "cannot resolve its instance stub") {
		t.Fatalf("unmatched run[%s] must be refused, got %v", arg, err)
	}

	// An initializer selected for execution supplies the concrete type
	// argument to its nested call, even when the helper is generic.
	p = typed(t, `package p
type box struct{ x int }
func setup() *box { return &box{} }
func read[T any]() int { return 1 }
func load[T any]() int { return read[T]() }
func replacement() int { return 2 }
var n = load[`+arg+`]()
func (b *box) use(){ b.x = n }
`).indexed()
	check := scenarioOf(t, p, "use")
	check.Stubs = []Stub{{Name: "read[" + arg + "]", Func: declaration(t, p, "replacement")}}
	if _, err := Compile(t.Context(), p, check); err != nil {
		t.Fatalf("load[%s] should resolve read[%s]: %v", arg, arg, err)
	}
}

func CheckFunctionFieldOwner(t testing.TB, src string, n int, unknown bool) {
	t.Helper()
	p := typed(t, src)
	scope := p.Pkg.Scope()
	field, _, _ := types.LookupFieldOrMethod(scope.Lookup("instance").Type(), false, p.Pkg, "call")
	if owner := fieldOwner(p.Pkg, field.(*types.Var).Origin()); owner != scope.Lookup("task").Type() {
		t.Fatalf("field %v belongs to %v, want task", field, owner)
	}
	c := certifier{l: newLowerer(p, nil)}
	b := body{info: typeView{base: p.Info}, pkg: p.Pkg, fset: p.Fset}
	values := c.fieldValues(&b, field.(*types.Var))
	if unknown {
		if values != nil {
			t.Fatalf("resolved an unknown callback in %s", src)
		}
		return
	}
	if len(values) != n {
		t.Fatalf("got %d functions, want %d in %s", len(values), n, src)
	}
	for i := range n {
		fn := scope.Lookup(fmt.Sprintf("accept%d", i))
		if !slices.ContainsFunc(values, func(v fieldValue) bool { return v.fn == fn }) {
			t.Fatalf("missing %v in %s", fn, src)
		}
	}
}

func CheckForwardedTableReads(t testing.TB, src string, writes bool) {
	t.Helper()
	pkg := typed(t, src)
	l := newLowerer(pkg.indexed(), nil)
	for name, want := range map[string]bool{"cells": true, "table": writes} {
		if pos := l.usedOtherwise(pkg.Pkg.Scope().Lookup(name).(*types.Var)); pos.IsValid() != want {
			t.Fatalf("non-read use of %s at %v, want present=%t in %s", name, pos, want, src)
		}
	}
}

func CheckQuotedText(t testing.TB, text string) {
	t.Helper()
	// A byte conversion keeps invalid UTF-8 verbatim. Quoting replaces it.
	decimal := strings.Fields(strings.Trim(fmt.Sprint([]byte(text)), "[]"))
	if tuple := byteTuple(text); tuple != "<<"+strings.Join(decimal, ", ")+">>" {
		t.Fatalf("bytes of %q gave %s, want %v", text, tuple, decimal)
	}
	encoded := quote(text)
	got, err := strconv.Unquote(encoded)
	want := strings.ReplaceAll(string([]rune(text)), "\x00", string(nulRune))
	if err != nil || got != want {
		t.Fatalf("quoted %q as %s, decoded to %q (%v), want %q", text, encoded, got, err, want)
	}
}

func CheckObjectFieldPaths(t testing.TB, names []string, i int) {
	t.Helper()
	// Give one intermediate record and the leaf their own addresses.
	names = append(slices.Clone(names), "N")
	src := "int"
	for _, name := range slices.Backward(names) {
		src = "struct { " + name + " " + src + " }"
	}
	pkg := typed(t, "package p; type Box "+src+`
 func rule(m map[int]struct{ P *Box }) bool { return m[0].P.`+strings.Join(names, ".")+` == 0 }`)
	l := newLowerer(pkg, &Program{fieldCells: map[string]bool{}})
	box := pkg.Pkg.Scope().Lookup("Box").Type()
	typ := box
	var fields []*types.Var
	for j := range names {
		f := typ.Underlying().(*types.Struct).Field(0)
		if j == i || j == len(names)-1 {
			l.p.fieldCells[l.fieldKey(f)] = true
		}
		fields, typ = append(fields, f), f.Type()
	}

	root, element := l.recordPlace("obj", box), elementAt("rows", "i")
	leaf := root
	for _, f := range fields {
		leaf.selectField(f)
		element.selectField(f)
	}
	id := `(obj) \o "/` + strings.Join(names[:i+1], ".") + `"`
	if i+1 < len(names) {
		id = "(" + id + `) \o "/` + strings.Join(names[i+1:], ".") + `"`
	}
	want := ".h[" + id + `]["var"]`
	if leaf.path() != want || leaf.base != "obj" || element.base != "" {
		t.Fatalf("field %s, want %s based on obj, slice element %s", leaf.path(), want, element.path())
	}
	if !strings.Contains(root.read(), "s"+want) || !strings.Contains(strings.Join(root.store("x"), ", "), "!"+want+" = ") {
		t.Fatalf("copy of %v failed to read and write %s", names, want)
	}

	// A rule must look up the pointer with nil as its missing-key value,
	// then resolve exactly the same cell relative to that pointer.
	rules, err := RuleExprs(pkg, []GoRule{{Name: "Check", Func: declaration(t, pkg, "rule")}}, nil, l.p)
	if err != nil {
		t.Fatal(err)
	}
	lookup := `(IF goRoot # "" /\ 0 \in DOMAIN goHeap[goRoot] THEN goHeap[goRoot][0]["P"] ELSE "")`
	wantID := strings.Replace(id, "obj", lookup, 1)
	if !strings.Contains(rules[0].Expr, "goHeap["+wantID+`]["var"]`) {
		t.Fatalf("rule %s missed cell %s", rules[0].Expr, wantID)
	}
}

func CheckPromotedPrintMethod(t testing.TB, src, want string) {
	t.Helper()
	p := typed(t, src)
	scope := p.Pkg.Scope()
	// A targeted lookup must pick exactly the same method and path as
	// Go's full method set, even when a field hides a promoted method.
	for _, name := range scope.Names() {
		typ := scope.Lookup(name).Type()
		for _, recv := range []types.Type{typ, types.NewPointer(typ)} {
			set := types.NewMethodSet(recv)
			for _, method := range []string{"Error", "String", "Format"} {
				got, want := methodSelection(recv, nil, method), set.Lookup(nil, method)
				if (got == nil) != (want == nil) || got != nil && (got.Obj() != want.Obj() || !slices.Equal(got.Index(), want.Index())) {
					t.Fatalf("%s.%s: got %v, want %v in %s", recv, method, got, want, src)
				}
			}
		}
	}
	sel := stringMethod(scope.Lookup("x").Type())
	if sel == nil || sel.Obj().Name() != want || len(sel.Index()) != 2 {
		t.Fatalf("got %v, want promoted %s in %s", sel, want, src)
	}
	method := sel.Obj().(*types.Func)
	decl := findDecl(p.Files, want, funcReceiverName(method))
	if decl == nil || p.Info.Defs[decl.Name] != method.Origin() {
		t.Fatalf("source lookup for %v did not find its defining method", method)
	}
}

func CheckLocalSlotIdentity(t testing.TB, frames [][]string) {
	t.Helper()
	l := lowerer{r: &routine{}}
	seen := map[string]bool{}

	for _, locals := range frames {
		f := l.enter("run", nil)
		for _, name := range locals {
			var key string
			if name == "temp" {
				key = l.temporary("x", "0")
			} else {
				key = l.localWith(name, "0")
			}
			if seen[key] || !strings.HasPrefix(key, fmt.Sprintf("%d.", f.id)) {
				t.Fatalf("invalid slot %q in frame %d after %v", key, f.id, f.keys)
			}
			seen[key] = true
		}
	}
}

func CheckOutsideArrayValues(t testing.TB, n int, name string) {
	t.Helper()
	row := types.NewStruct([]*types.Var{
		types.NewField(0, nil, "ok", types.Typ[types.Bool], false),
		types.NewField(0, nil, "_", types.Typ[types.String], false),
		types.NewField(0, nil, name, types.Typ[types.Int], false),
	}, nil)
	format := `("ok" :> %s @@ "` + name + `" :> %d)`
	if name == "num" || name == "N_2" {
		format = "[ok |-> %s, " + name + " |-> %d]"
	}
	rows := make([]string, n)
	for i := range rows {
		rows[i] = fmt.Sprintf(format, "FALSE", 0)
	}
	want := []string{"<<" + strings.Join(rows, ", ") + ">>"}
	if n > 0 {
		rows[0] = fmt.Sprintf(format, "TRUE", -1)
		want = append(want, "<<"+strings.Join(rows, ", ")+">>")
	}
	var l lowerer
	if got := l.anyValues(types.NewArray(row, int64(n))); !slices.Equal(got, want) {
		t.Fatalf("outside call returning %d rows: got %v, want %v", n, got, want)
	}
}

func CheckAliasingUnderValueCopies(t testing.TB, ref, elem types.Type) {
	t.Helper()
	opaque := types.Universe.Lookup("any").Type()
	slice := types.NewSlice(elem)
	if !mayAlias(ref, slice) || !mayAlias(slice, ref) || mayAlias(ref, types.NewPointer(types.Typ[types.Float64])) ||
		mayAlias(ref, elem) || mayAlias(ref, opaque) || !mayAlias(opaque, ref) {
		t.Fatalf("wrong alias relation for %v holding a reference to %v", ref, elem)
	}
}

func CheckRecursiveReferences(t testing.TB, shape string, supported bool) {
	t.Helper()
	p := typed(t, `package p
type link `+shape+`link
type box struct { next link }
func setup() *box { return &box{} }
func (b *box) run() { b.next = nil }`)
	_, err := Compile(t.Context(), p, scenarioOf(t, p, "run"))
	if supported && err != nil || !supported && (err == nil || !strings.Contains(err.Error(), "field next: a scenario check does not read recursive pointer or channel types")) {
		t.Fatalf("link %slink, supported=%t, got %v", shape, supported, err)
	}
}

// Each evaluated call in this grammar ends at its closing parenthesis.
// Use source offsets as the oracle independently of AST traversal order.
func CheckOperandOrder(t testing.TB, expr string) {
	t.Helper()
	p := typed(t, `package p
func next(x int) int { return x }
func join(x, y int) int { return x+y }
func choose(b bool) int { return 0 }
func run(flag bool, m map[int]int) int { return `+expr+` }`)
	e := declaration(t, p, "run").Body.List[0].(*ast.ReturnStmt).Results[0]
	order := plan{l: newLowerer(p.indexed(), &Program{})}
	ast.Walk(&order, e)
	last := e.Pos()
	count := 0
	for _, a := range order.acts {
		if a.kind != invoke && a.kind != mapLength {
			continue
		}
		if a.expr.End() <= last {
			t.Fatalf("out of order at %s in %s", types.ExprString(a.expr), expr)
		}
		last = a.expr.End()
		count++
	}
	want := strings.Count(expr, "next(") + strings.Count(expr, "join(") + strings.Count(expr, "choose(") + strings.Count(expr, "len(m)")
	if count != want {
		t.Fatalf("planned %d calls, want %d in %s", count, want, expr)
	}
}

func CheckPackageViews(t testing.TB, branches []bool) {
	t.Helper()
	left, right := types.NewPackage("m/a", "a"), types.NewPackage("m/b", "b")
	first, second := types.NewPackage("m/shared", "shared"), types.NewPackage("m/shared", "shared")
	external := types.NewPackage("m2/outside", "outside")
	external.SetImports([]*types.Package{types.NewPackage("m/hidden", "hidden")})
	want := []*types.Package{left, right}
	for i, fromLeft := range branches {
		p := types.NewPackage(fmt.Sprintf("m/c%02d", i), "c")
		root, dep := right, second
		if fromLeft {
			root, dep = left, first
		}
		p.SetImports([]*types.Package{dep, external})
		root.SetImports(append(root.Imports(), p))
		want = append(want, p)
	}
	left.SetImports(append(left.Imports(), first))
	right.SetImports(append(right.Imports(), second))
	l := newLowerer(Package{Pkg: left}, nil)
	l.source = moduleSource{located: true, modulePath: "m"}
	r := typedReader{c: &certifier{moduleSource: &l.source, l: l}, b: &body{pkg: right}}
	got := r.modulePackages()
	if len(got) != len(want)+2 || !slices.Equal(got[:len(want)], want) || !slices.Contains(got, first) || !slices.Contains(got, second) {
		t.Fatalf("imports through %v gave %v, want %v and both shared views", branches, got, want)
	}
}

func CheckImportedCallbacks(t testing.TB, name string, method bool) {
	t.Helper()
	fn := "plain"
	if method {
		fn = "box(0).run"
	}
	p := typed(t, "package p; type box int; func (box) run(x int) int {return x}; func plain(x int) int {return x}; var "+name+", Other = "+fn+", "+fn)
	scope := p.Pkg.Scope()
	l := newLowerer(Package{Pkg: types.NewPackage("main", "main")}, nil)
	l.asked = map[string]bool{}
	stub := declaration(t, p, "plain")
	l.stubs = map[string]ast.Node{"other.Other": stub, "p." + name: stub}
	if l.seamOf(scope.Lookup("Other").(*types.Var)) != nil {
		t.Fatal("unrelated stub replaced p.Other")
	}
	v := scope.Lookup(name).(*types.Var)
	got := l.seamOf(v)
	if got == nil || got.Signature().Recv() != nil || !types.Identical(got.Type(), v.Type()) || l.seamOf(v) != got {
		t.Fatalf("stub resolved %v to %v", v, got)
	}
}

func CheckPlatformBodies(t testing.TB, variants []string, unique, readOnly bool) {
	t.Helper()
	dir := t.TempDir()
	platforms := []string{"linux", "darwin", "windows", "freebsd", "openbsd", "netbsd"}
	for i, body := range variants {
		name := filepath.Join(dir, "use_"+platforms[i]+".go")
		if err := os.WriteFile(name, []byte("package p\nfunc use(x []int)"+body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	src := moduleSource{modulePath: "p", absRoot: dir}
	files := src.readDir(sourceQuery{dir: dir, pkg: "p"})
	if (findDecl(files, "use", "") != nil) != unique {
		t.Fatalf("wrong callback resolution for %q", variants)
	}
	got := src.certifier().enter(types.NewPackage("p", "p"), "", "use", 0, types.NewSlice(types.Typ[types.Int]))
	if got.ok != readOnly {
		t.Fatalf("read only = %t at %s for %q", got.ok, got.at, variants)
	}
}

func CheckCallStack(t testing.TB, levels []bool, siblings int) {
	t.Helper()
	var src strings.Builder
	src.WriteString(`package p
type Box struct{ a,b int }
func setup() *Box { return &Box{} }
func pair(x int) (int,int) { if x < 0 { panic("bad") }; return x, x+1 }
`)
	call := "_,_ = pair(1)"
	for i, local := range levels {
		if local {
			call = "_,_ = pair(0); " + call
		}
		fmt.Fprintf(&src, "func f%d(){ %s }\n", i, call)
		call = fmt.Sprintf("f%d()", i)
	}
	fmt.Fprintf(&src, "func (b *Box) run(){ defer func(){ recover() }(); %s }", strings.Repeat(call+";", siblings))
	pkg := typed(t, src.String())
	p, err := Compile(t.Context(), pkg, scenarioOf(t, pkg, "run"))
	if err != nil {
		t.Fatal(err)
	}
	r := p.routines[1]
	layout := buildLocalLayout(r)
	if layout.nested != (r.slotCount > nestedLocalThreshold) {
		t.Fatal("lost the nested layout", src.String())
	}
	for pc := 1; pc <= len(r.instrs); pc++ {
		// Independently reconstruct the live stack from the intervals.
		want := []int{0, 1}
		for _, f := range r.frames[1:] {
			if f.startPC < pc && pc <= f.endPC && len(f.keys) > 0 {
				want = append(want, f.id)
			}
		}
		got := layout.stack(pc)
		for len(got) > 0 && got[len(got)-1] == 0 {
			got = got[:len(got)-1]
		}
		if layout.top(pc).id != want[len(want)-1] || !slices.Equal(got, want) {
			t.Fatalf("pc %d: stack %v, want %v in %s", pc, got, want, src.String())
		}
	}
}

func CheckBoundMethodWrites(t testing.TB, src, name string, writes bool) {
	t.Helper()
	p := typed(t, src).indexed()
	l := newLowerer(p, nil)
	l.source = moduleSource{located: true, modulePath: p.Pkg.Path()}
	c := l.source.certifier()
	c.l = l
	result := c.writeFunc(p.Pkg.Scope().Lookup("run").(*types.Func), 0, 1)
	if result.ok == writes || writes && !strings.Contains(result.at, name) {
		t.Fatalf("write check %+v for %s", result, src)
	}
}

func CheckAllocationIdentities(t testing.TB, calls int, loop bool) {
	t.Helper()
	body, count := strings.Repeat("b.make();", calls), min(poolSize, calls)
	if loop {
		body, count = fmt.Sprintf("for i:=0; i<%d; i++ { b.make() }", calls), poolSize
	}
	p := typed(t, `package p
type box struct{ p *box; text string }
func setup()*box {return &box{}}
func(b *box) make(){b.p=&box{}}
func(b *box) run(){ b.text="GoPool2_1"; `+body+` }
type Alias = box
type Unused struct{}`)
	m, err := Compile(t.Context(), p, scenarioOf(t, p, "run"))
	if err != nil {
		t.Fatal(err)
	}
	op, empty, ok := m.TypeSet("box")
	if !ok || empty {
		t.Fatal("missing box identities")
	}
	if got := m.Types(); !slices.Equal(got, []string{"Alias", "Unused", "box"}) {
		t.Fatalf("unexpected type names %v", got)
	}
	if alias, _, _ := m.TypeSet("Alias"); alias != op {
		t.Fatalf("box and Alias refer to %s and %s", op, alias)
	}
	if _, empty, ok := m.TypeSet("Unused"); !ok || !empty {
		t.Fatal("an unused type must have an empty set")
	}
	if _, _, ok := m.TypeSet("Missing"); ok {
		t.Fatal("accepted an unknown type")
	}
	want := []string{`"box@p.go:3#1"`}
	for _, actor := range []string{"a", "b"} {
		for i := 1; i <= count; i++ {
			want = append(want, fmt.Sprintf(`"box@p.go:4#%s.%d"`, actor, i))
		}
	}
	for _, set := range m.typeSets {
		if set.op == op && slices.Equal(set.ids, want) {
			return
		}
	}
	t.Fatalf("want box identities %v, got %v", want, m.typeSets)
}

func CheckReachableInterfaces(t testing.TB, path, names string) {
	t.Helper()
	p := typed(t, "package p; type Slot interface{ Run() }; type Node struct{ Next *Node; "+names+" "+path+"Slot }")
	root := p.Pkg.Scope().Lookup("Node").Type()
	slot := p.Pkg.Scope().Lookup("Slot").Type()
	var got []types.Type
	visitInterfaces(root, func(it types.Type) bool {
		got = append(got, it)
		return false
	})
	var want []types.Type
	if names != "x, y" {
		want = []types.Type{slot}
	}
	if !slices.Equal(got, want) || !mayHoldInterface(root) || holdsAny(root) {
		t.Fatalf("%v: reachable interfaces %v, want %v", root.Underlying(), got, want)
	}
}
