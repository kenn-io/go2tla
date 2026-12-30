//go:build (linux && !android && (amd64 || arm64)) || (darwin && !ios && arm64) || (windows && (amd64 || arm64))

package extract_test

import (
	"fmt"
	"go/types"
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"

	"go.kenn.io/go2tla/internal/extract"
	"hegel.dev/go/hegel"
)

// Every emitted action must point back to the original caller and stop,
// whether GoNext names a stop directly or dispatches on the previous pc.
func TestTraceActions(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		extract.CheckTraceActions(ht, hegel.Draw(ht, hegel.Integers(1, 8)), hegel.Draw(ht, hegel.Integers(1, 12)))
	}, hegel.WithDatabase(t.TempDir()))
}

// Single states can run forward inline even when they pass the pc as
// data. A set comprehension hands all its destinations to GoMicro.
func TestFusedDispatchTargets(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		n := hegel.Draw(ht, hegel.Integers(1, 24))
		instructions := make([]string, n)
		want := map[int]bool{}
		// Work backwards so each forward destination has an answer.
		// A back edge or a set comprehension needs GoRun's limits.
		direct := make([]bool, n+1)
		direct[0] = true
		for i := n - 1; i >= 0; i-- {
			set := hegel.Draw(ht, hegel.Booleans())
			next := func() int {
				pc := hegel.Draw(ht, hegel.Integers(0, n))
				if pc > 0 && (set || pc <= i+1) {
					want[pc] = true
				}
				return pc
			}
			a := next()
			jump := fmt.Sprint(a)
			safe := direct[a]
			if hegel.Draw(ht, hegel.Booleans()) {
				b := next()
				jump = fmt.Sprintf("IF ready THEN %s ELSE %d", jump, b)
				// Without a forward destination the conditional stays
				// in the state and GoRun interprets the jump.
				safe = safe && direct[b] && (a != 0 || b != 0)
			}
			direct[i+1] = !set && safe
			// A quoted message is data even when it resembles an entire step.
			msg := hegel.Draw(ht, hegel.SampledFrom([]string{"", "!.x = ", "!.f = ", "UNION", "GoFrom1_999(s)", `"{[s EXCEPT !.pc = 1]}`, "!.pc = IF "}))
			state := `[s EXCEPT !.l["old"] = s.pc, !.l["msg"] = ` + strconv.Quote(msg) + ", !.pc = " + jump + "]"
			if set {
				state += ` : k \in {1, 2}`
			}
			instructions[i] = "{" + state + "}"
		}

		extract.CheckDispatchTargets(ht, instructions, direct, slices.Sorted(maps.Keys(want)), hegel.Draw(ht, hegel.Integers(0, n-1)))
	}, hegel.WithDatabase(t.TempDir()))
}

// Ask Go which modeled error shapes satisfy each generated interface.
func TestErrorMethodSets(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		text := hegel.Draw(ht, hegel.SampledFrom([]string{"", "error", "Error() string", "Error() text", "Error(int) string", "other()"}))
		unwrap := hegel.Draw(ht, hegel.SampledFrom([]string{"", "Unwrap() error", "Unwrap() []error", "Unwrap() alias", "Unwrap() list", "Unwrap()", "Unwrap() (error, bool)"}))
		methods := strings.Trim(text+"; "+unwrap, "; ")
		extract.CheckErrorMethodSets(ht, methods)
	}, hegel.WithDatabase(t.TempDir()))
}

// An EXCEPT update reads all its operands before writing any of them.
// A chain of swaps should therefore have the same result as Go's parallel
// assignments, even after it becomes a single step.
func TestCoalescedSwaps(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		swaps := hegel.Draw(ht, hegel.Lists(hegel.Integers(0, 2)).MinSize(1).MaxSize(30))
		extract.CheckCoalescedSwaps(ht, swaps, hegel.Draw(ht, hegel.Integers(2, len(swaps)+1)))
	}, hegel.WithDatabase(t.TempDir()))
}

// The last reset of a counter cuts all dependencies on earlier increments.
// A binding name inside a string never keeps a discarded increment alive.
func TestCoalescedBindings(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		n := hegel.Draw(ht, hegel.Integers(2, 32))
		reset := hegel.Draw(ht, hegel.Integers(1, n-1))
		malformed := hegel.Draw(ht, hegel.SampledFrom([]string{"", `!.l["incomplete"]`, `!.l["missing"] = `, ` = 1`, `!.l["bad")`, `!.l["open"`}))
		extract.CheckCoalescedBindings(ht, n, reset, malformed)
	}, hegel.WithDatabase(t.TempDir()))
}

// File positions identify fields across separate type checks. Vary the
// line and column independently, including another view of the same field.
func TestImportedFieldIdentity(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		a := hegel.Draw(ht, hegel.Integers(0, 99))
		b := hegel.Draw(ht, hegel.Integers(0, 99))
		if hegel.Draw(ht, hegel.Booleans()) {
			b = a
		}
		extract.CheckImportedFields(ht, a, b)
	}, hegel.WithDatabase(t.TempDir()))
}

func TestRangeReferenceDepth(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		layer := hegel.SampledFrom([]string{"[2]", "[]", "map[string]"})
		extract.CheckRangeDepth(ht, hegel.Draw(ht, hegel.Lists(layer).MinSize(1).MaxSize(8)))
	}, hegel.WithDatabase(t.TempDir()))
}

// An intersection can rule out references even when the embedded union
// includes them. The core type still requires agreement across all terms.
func TestConstraintTerms(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		term := hegel.SampledFrom([]string{"~int", "~string", "~[]byte", "~*int"})
		terms := hegel.Draw(ht, hegel.UniqueLists(term).MinSize(1).MaxSize(4))
		bound, allowed := "choices", terms
		if hegel.Draw(ht, hegel.Booleans()) {
			bound += "; " + terms[0]
			allowed = terms[:1]
		}
		src := "package p\ntype choices interface {" + strings.Join(terms, " | ") + "}\ntype box[T interface {" + bound + "}] struct{}"
		wantValues := !slices.Contains(allowed, "~[]byte") && !slices.Contains(allowed, "~*int")
		extract.CheckConstraintTerms(ht, src, len(terms) == 1, wantValues)
	}, hegel.WithDatabase(t.TempDir()))
}

// A missing import cannot supply a type, or hide a known local's type.
// Only a local whose value stays put can identify a method receiver.
func TestLocalReceiverTypes(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		init := hegel.Draw(ht, hegel.SampledFrom([]string{"x := box{}", "var x box", "var x = box{}", "x := &box{}", "var x = new(box)"}))
		n := hegel.Draw(ht, hegel.Integers(0, 5))
		pointer := strings.Contains(init, "&") || strings.Contains(init, "new(")
		reset := "x = box{}; "
		if pointer {
			reset = "x = &box{}; "
		}
		unresolved := hegel.Draw(ht, hegel.SampledFrom([]string{"y := missing.Value", "var y missing.Value", "var y missingType", "var y int", "var y hidden; hidden := 0; _ = hidden"}))
		embed := hegel.Draw(ht, hegel.SampledFrom([]string{"inner", "*inner"}))
		src := `package p
import "example.com/missing"
type inner struct{ value int }
type hidden struct{}
func (*inner) reset() {}
type box struct{ ` + embed + ` }
func run() { ` + init + "; " + strings.Repeat(reset, n) + unresolved + "; _, _ = x, y }"
		extract.CheckLocalReceiverTypes(ht, src, embed, n, pointer, hegel.Draw(ht, hegel.Booleans()))
	}, hegel.WithDatabase(t.TempDir()))
}

// A direct assignment can identify a function value after its declaration.
// A reader must also have been created there. Neither is stable once the
// function stores to the variable again or exposes its address.
func TestSingleAssignment(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		const later = "var f func(); f = g"
		const ranged = "for _, f := range fs { f(); f = g"
		const multi = "var f, _ = pair(g); f(); f = g"
		init := hegel.Draw(ht, hegel.SampledFrom([]string{
			"f := g", "var f = g", later, "_, f := 0, g", "var f, _ = g, 0", ranged, multi,
		}))
		read := hegel.SampledFrom([]string{"f()", "{ f := g; f() }"})
		edits := hegel.Draw(ht, hegel.Lists(read).MaxSize(6))
		stable := hegel.Draw(ht, hegel.Booleans())
		if !stable {
			write := hegel.Draw(ht, hegel.SampledFrom([]string{"f = g", "(f) = g", "_ = &f", "for _, f = range fs {}", "_, f = 0, g", "for _, (f) = range fs {}"}))
			edits = slices.Insert(edits, hegel.Draw(ht, hegel.Integers(0, len(edits))), write)
		}
		src := "package p; func pair(g func()) (func(), int) { return g, 0 }; func run(g func(), fs []func()) { " + init + "; f(); " + strings.Join(edits, "; ") + " }"
		if init == ranged {
			src += " }"
		}
		extract.CheckSingleAssignment(ht, src, stable && init != ranged && init != multi, init != later)
	}, hegel.WithDatabase(t.TempDir()))
}

// Two callbacks pass through a factory and a method. Neither a different
// declaration form nor an explicit receiver can swap their identities.
func TestCallbackSources(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		names := []string{"first", "second"}
		if hegel.Draw(ht, hegel.Booleans()) {
			slices.Reverse(names)
		}
		supply := hegel.Draw(ht, hegel.SampledFrom([]string{
			"var a, b = pair(); s.run(a, b)", "a, b := pair(); S.run(s, a, b)",
			"var i I = s; i.run(pair())", "s.run(pair())", "var a, b func(); a, b = pair(); s.run(a, b)",
		}))
		src := `package p
func first(){}
func second(){}
func pair()(func(),func()){return ` + strings.Join(names, ", ") + `}
type I interface { run(func(),func()) }
type S struct{}
func (S) run(x,y func()){ x(); y() }
func invoke(s S){ ` + supply + ` }`
		extract.CheckCallbackSources(ht, src, names)
	}, hegel.WithDatabase(t.TempDir()))
}

// A pointer returned alongside a scalar keeps its origin regardless of
// result order, declaration form or how many locals copy its address.
func TestResultOrigins(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		results, names, values := "*int, int", "x, n", "p, 0"
		if hegel.Draw(ht, hegel.Booleans()) {
			results, names, values = "int, *int", "n, x", "0, p"
		}
		form := hegel.Draw(ht, hegel.SampledFrom([]string{"var %s = pair(p)", "%s := pair(p)", "var x *int; var n int; %s = pair(p)"}))
		var src strings.Builder
		fmt.Fprintf(&src, "package p; func pair(p *int) (%s) { return %s }; func run(p *int) { %s; _ = n; var dst *int; a0 := &dst;", results, values, fmt.Sprintf(form, names))
		copies := hegel.Draw(ht, hegel.Integers(0, 6))
		for i := range copies {
			fmt.Fprintf(&src, "a%d := a%d;", i+1, i)
		}
		fmt.Fprintf(&src, "*a%d = x }", copies)
		extract.CheckResultOrigins(ht, src.String())
	}, hegel.WithDatabase(t.TempDir()), hegel.WithTestCases(16))
}

// Specialization must agree with Go's type checker and keep each reference
// bound to the parameter in its own copy of the signature.
func TestGenericSubstitution(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		layer := hegel.SampledFrom([]string{"*%s", "[]%s", "[2]%s", "map[string]%s", "chan %s", "box[%s]"})
		shape := "%s"
		for _, outer := range hegel.Draw(ht, hegel.Lists(layer).MaxSize(6)) {
			shape = fmt.Sprintf(outer, shape)
		}
		arg := hegel.Draw(ht, hegel.SampledFrom([]string{"byte", "rune"}))
		extract.CheckGenericSubstitution(ht, arg, shape)
	}, hegel.WithDatabase(t.TempDir()))
}

// A pointer to a local type has a fixed size even when the type itself
// depends on T. Seeing the pointer first must not hide an inline use.
func TestGenericLocalLayout(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		layer := hegel.SampledFrom([]string{"[2]", "[3]", "*", "[]", "map[int]"})
		layers := hegel.Draw(ht, hegel.Lists(layer).MaxSize(6))
		src := `package p
func run[T any]() {
 type local struct { value T }
 var x struct { ref *local; data ` + strings.Join(layers, "") + `local }
 _ = x
}`
		inline := !slices.ContainsFunc(layers, func(s string) bool { return s == "*" || s == "[]" || s == "map[int]" })
		extract.CheckGenericLocalLayout(ht, src, inline)
	}, hegel.WithDatabase(t.TempDir()))
}

// A recursive chain can write only globals reachable from its entry.
// A reference can escape by value, while reading a scalar is harmless.
func TestInitializerReachability(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		n := hegel.Draw(ht, hegel.Integers(1, 10))
		next := make([]int, n)
		var src strings.Builder
		src.WriteString("package p\nfunc init(){ f0(true) }\n")
		for i := range n {
			next[i] = hegel.Draw(ht, hegel.Integers(0, n-1))
			fmt.Fprintf(&src, `var v%[1]d, read%[1]d int
var ref%[1]d *int
func f%[1]d(again bool) {
 if again { f%[2]d(false) }
 v%[1]d++
 _, _ = read%[1]d, ref%[1]d
}
`, i, next[i])
		}
		// Initialization conservatively follows all named functions, even
		// where a runtime condition would cut the chain short.
		reached := make([]bool, n)
		for i := 0; !reached[i]; i = next[i] {
			reached[i] = true
		}
		extract.CheckInitializerReachability(ht, src.String(), reached)
	}, hegel.WithDatabase(t.TempDir()))
}

// Resolving a generic call during initialization must either find the
// matching stub's write or refuse the unresolved instance.
func TestInitializerStub(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		arg := strings.Repeat("*", hegel.Draw(ht, hegel.Integers(0, 6))) + "int"
		extract.CheckInitializerStub(ht, arg)
	}, hegel.WithDatabase(t.TempDir()))
}

// The same field on another type never supplies callees. Every store on
// the owner must be visible, unless the field can escape or start out nil.
func TestFunctionFieldOwner(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		arg := hegel.Draw(ht, hegel.SampledFrom([]string{"int", "string", "[]byte", "*int"}))
		padding := strings.Repeat("_ int; ", hegel.Draw(ht, hegel.Integers(0, 8)))
		owner, instance, param := "task", "task", arg
		if hegel.Draw(ht, hegel.Booleans()) {
			owner, instance, param = "task[T any]", "task["+arg+"]", "T"
		}
		var src strings.Builder
		fmt.Fprintf(&src, `package p
type callback func(%s)
type other struct { call callback }
type %s struct { %scall func(%s) }
type instance = %s
var unused = other{}
`, arg, owner, padding, param, instance)
		n := hegel.Draw(ht, hegel.Integers(1, 6))
		for i := range n {
			fmt.Fprintf(&src, "func accept%d(%s) {}\n", i, arg)
		}
		src.WriteString("var ready = instance{call: accept0}\nfunc run() {\n")
		for i := 1; i < n; i++ {
			fmt.Fprintf(&src, "ready.call = accept%d\n", i)
		}
		src.WriteString(hegel.Draw(ht, hegel.SampledFrom([]string{"", "if ready.call != nil {}", "if nil == (ready.call) {}"})) + "}\n")
		unknown := hegel.Draw(ht, hegel.Booleans())
		if unknown {
			src.WriteString(hegel.Draw(ht, hegel.SampledFrom([]string{
				"var zero instance", "var zero = instance{}", "var zero = new(instance)",
				"var copied = ready.call", "var escaped = &ready.call", "var batch []instance",
				"func result() (zero instance) { return }",
				"type outer struct{ instance }\nvar promoted = outer{call: accept0}",
			})))
		}
		extract.CheckFunctionFieldOwner(ht, src.String(), n, unknown)
	}, hegel.WithDatabase(t.TempDir()))
}

// An element method may write its receiver. The calls computing the
// index, however, only write a table if a forwarded parameter can do so.
func TestForwardedTableReads(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		n := hegel.Draw(ht, hegel.Integers(0, 8))
		writes := hegel.Draw(ht, hegel.Booleans())
		var src strings.Builder
		src.WriteString(`package p
type cell int
func (c *cell) bump() { *c++ }
var cells [2]cell
var table = []int{0}
func index0(x []int) int {
`)
		if writes {
			mutation := hegel.SampledFrom([]string{
				"x[0] = 1", "x[0]++", "_ = &x[0]", "for x[0] = range 2 {}", "for _, x[0] = range [2]int{} {}",
			})
			src.WriteString(hegel.Draw(ht, mutation) + "\n")
		}
		src.WriteString("return x[0] }\n")
		for i := range n {
			fmt.Fprintf(&src, "func index%d(x []int) int { return index%d(x) }\n", i+1, i)
		}
		fmt.Fprintf(&src, "func run() { cells[index%d(table)].bump() }", n)
		extract.CheckForwardedTableReads(ht, src.String(), writes)
	}, hegel.WithDatabase(t.TempDir()))
}

func TestQuotedText(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		chars := hegel.SampledFrom([]string{"a", "Δ", "\x00", "\xff", "\r", "\t", "\f", "\n", `\`, `"`})
		extract.CheckQuotedText(ht, strings.Join(hegel.Draw(ht, hegel.Lists(chars).MaxSize(40)), ""))
	}, hegel.WithDatabase(t.TempDir()))
}

// Selecting a field directly and copying its containing record must
// address the same cell. A slice element keeps the same fields inline.
func TestObjectFieldPaths(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		field := hegel.Text().Alphabet("abZ_ç").MinSize(1).MaxSize(8)
		names := hegel.Draw(ht, hegel.Lists(field).MaxSize(8))
		for i := range names {
			names[i] = "F" + names[i]
		}
		extract.CheckObjectFieldPaths(ht, names, hegel.Draw(ht, hegel.Integers(0, len(names))))
	}, hegel.WithDatabase(t.TempDir()))
}

// A promoted Error takes precedence over String only when its receiver
// and signature make it callable by fmt on the actual argument.
func TestPromotedPrintMethod(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		star := hegel.SampledFrom([]string{"", "*"})
		recv, embed, arg := hegel.Draw(ht, star), hegel.Draw(ht, star), hegel.Draw(ht, star)
		result := hegel.Draw(ht, hegel.SampledFrom([]string{"string", "int"}))
		param, receiver, instance := "inner", "inner", "inner"
		switch hegel.Draw(ht, hegel.Integers(0, 2)) {
		case 1:
			param, receiver, instance = "inner[T any]", "inner[T]", "inner[int]"
		case 2:
			param, receiver, instance = "inner[T, U any]", "inner[T, U]", "inner[int, string]"
		}
		src := `package p
type ` + param + ` int
func (` + recv + receiver + `) Error() ` + result + ` { panic(0) }
func (` + receiver + `) String() string { return "" }
type outer struct { ` + embed + instance + ` }
var x ` + arg + `outer
type alias = outer
type shadow struct { alias; Error int }
type hidden struct { alias; shadow; String func() string }
type other struct { alias }
type ambiguous struct { shadow; other }
type plain struct { String string }
type nested struct { x alias }
type I interface { Error() string }
type via struct { I }`
		want := "String"
		if result == "string" && (recv == "" || embed == "*" || arg == "*") {
			want = "Error"
		}
		extract.CheckPromotedPrintMethod(ht, src, want)
	}, hegel.WithDatabase(t.TempDir()))
}

func TestCallableRootsThroughAliases(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		extract.CheckCallableRoots(ht, hegel.Draw(ht, hegel.Integers(0, 12)))
	}, hegel.WithDatabase(t.TempDir()))
}

// Reusing names across a call must never alias a live slot. A temporary
// can already occupy the next suffix when a local shadows an earlier one.
func TestLocalSlotIdentity(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		names := hegel.Lists(hegel.SampledFrom([]string{"x", "y", "temp"})).MinSize(1).MaxSize(24)
		extract.CheckLocalSlotIdentity(ht, hegel.Draw(ht, hegel.Lists(names).MinSize(1).MaxSize(5)))
	}, hegel.WithDatabase(t.TempDir()))
}

// An outside call can change only the first row. A field name that
// requires quoting changes the representation of the entire row.
func TestOutsideArrayValues(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		n := hegel.Draw(ht, hegel.Integers(0, 32))
		name := hegel.Draw(ht, hegel.SampledFrom([]string{"num", "N_2", "IF", "WF_x", "SF_x", "Δ", "_n"}))
		extract.CheckOutsideArrayValues(ht, n, name)
	}, hegel.WithDatabase(t.TempDir()))
}

// Copying arrays and structs preserves references already in their fields.
// Only an opaque result can hide an arbitrary reference to the argument.
func TestAliasingUnderValueCopies(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		elem := hegel.Draw(ht, hegel.SampledFrom([]types.Type{types.Typ[types.Int], types.Typ[types.String]}))
		ref := hegel.Draw(ht, hegel.SampledFrom([]types.Type{
			types.NewPointer(elem), types.NewSlice(elem), types.NewChan(types.SendRecv, elem),
			types.NewMap(types.Typ[types.Bool], elem), types.NewMap(elem, types.Typ[types.Bool]),
		}))
		for _, array := range hegel.Draw(ht, hegel.Lists(hegel.Booleans()).MaxSize(12)) {
			if array {
				ref = types.NewArray(ref, 2)
			} else {
				ref = types.NewStruct([]*types.Var{types.NewField(0, nil, "v", ref, false)}, nil)
			}
		}
		extract.CheckAliasingUnderValueCopies(ht, ref, elem)

		// A pointer to a named array can share its elements with a slice
		// even when the same type also occurs by value.
		size := hegel.Draw(ht, hegel.Integers(1, 32))
		buffer := types.NewNamed(types.NewTypeName(0, nil, "Buffer", nil), types.NewArray(elem, int64(size)), nil)
		fields := []*types.Var{types.NewField(0, nil, "Copy", buffer, false), types.NewField(0, nil, "Shared", types.NewPointer(buffer), false)}
		if hegel.Draw(ht, hegel.Booleans()) {
			slices.Reverse(fields)
		}
		extract.CheckAliasingUnderValueCopies(ht, types.NewStruct(fields, nil), elem)
	}, hegel.WithDatabase(t.TempDir()))
}

// A map or slice gives the cycle a representation. A chain made
// exclusively of pointers and channels must stop at a refusal.
func TestRecursiveReferences(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		layers := hegel.Draw(ht, hegel.Lists(hegel.SampledFrom([]string{"*", "chan "})).MinSize(1).MaxSize(8))
		extract.CheckRecursiveReferences(ht, strings.Join(layers, ""), false)
		boundary := hegel.Draw(ht, hegel.SampledFrom([]string{"[]", "map[int]"}))
		supported := strings.Repeat("chan ", hegel.Draw(ht, hegel.Integers(0, 4))) + strings.Repeat("*", hegel.Draw(ht, hegel.Integers(0, 4))) + boundary
		extract.CheckRecursiveReferences(ht, supported, true)
	}, hegel.WithDatabase(t.TempDir()))
}

// Calls finish inside out, with arguments evaluated left to right. Vary
// which calls are nested, guarded, or inside unevaluated expressions.
func TestOperandOrder(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		expr := "next(0)"
		ops := hegel.Draw(ht, hegel.Lists(hegel.SampledFrom([]string{
			"next(%s)", "join(%s, next(1))", "join(next(1), %s)", "int(%s)",
			"len(m) + %s", "%s + len([1]int{1})", "choose(flag && %s > 0 || next(2) > 0)",
		})).MaxSize(10))
		for _, op := range ops {
			expr = fmt.Sprintf(op, expr)
		}
		extract.CheckOperandOrder(ht, expr)
	}, hegel.WithDatabase(t.TempDir()))
}

// Separate type checks of a shared dependency can expose different types.
// A path without source must preserve both views, even in a diamond.
func TestPackageViews(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		branches := hegel.Draw(ht, hegel.Lists(hegel.Booleans()).MinSize(1).MaxSize(12))
		extract.CheckPackageViews(ht, branches)
	}, hegel.WithDatabase(t.TempDir()))
}

// A function variable can hold a bound method. Only the package-qualified
// variable name selects its stub, and the receiver is already bound.
func TestImportedCallbacks(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		method := hegel.Draw(ht, hegel.Booleans())
		name := hegel.Draw(ht, hegel.Text().Alphabet("abcXY").MinSize(1).MaxSize(8))
		extract.CheckImportedCallbacks(ht, "Hook"+name, method)
	}, hegel.WithDatabase(t.TempDir()))
}

// A callback needs one body. A read proof needs at least one body, and
// every platform's implementation must preserve the input.
func TestPlatformBodies(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		const write = "{ x[0]++ }"
		bodies := hegel.Draw(ht, hegel.Lists(hegel.SampledFrom([]string{"", "{ _ = len(x) }", write})).MinSize(1).MaxSize(6))
		n := 0
		for _, body := range bodies {
			if body != "" {
				n++
			}
		}
		extract.CheckPlatformBodies(ht, bodies, n == 1, n > 0 && !slices.Contains(bodies, write))
	}, hegel.WithDatabase(t.TempDir()), hegel.WithTestCases(24))
}

// Nest calls with and without slots, then reuse the same stack for
// siblings. Some of the calls can panic before carrying two results back.
func TestCallStack(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		levels := hegel.Draw(ht, hegel.Lists(hegel.Booleans()).MinSize(1).MaxSize(7))
		extract.CheckCallStack(ht, levels, hegel.Draw(ht, hegel.Integers(1, 5)))
	}, hegel.WithDatabase(t.TempDir()))
}

// A method saved in a local retains its receiver. A refusal should
// name the function value at the call site.
func TestBoundMethodWrites(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		name := "bound" + hegel.Draw(ht, hegel.Text().Alphabet("ab01").MaxSize(10))
		access := hegel.Draw(ht, hegel.SampledFrom([]string{"_ = c.n", "c.n++", "_ = other.n"}))
		bind := hegel.Draw(ht, hegel.SampledFrom([]string{name + " :=", "var " + name + " ="}))
		src := "package p\ntype counter struct{n int}\nfunc(c *counter) act(other *counter){ " + access + " }\nfunc run(x, other *counter) { " + bind + " x.act; " + name + "(other) }"
		extract.CheckBoundMethodWrites(ht, src, name, strings.HasSuffix(access, "++"))
	}, hegel.WithDatabase(t.TempDir()))
}

// Calls of one allocator share a site. Straight-line calls consume one
// identity each, a loop may use the whole pool, and callers never alias.
func TestAllocationIdentities(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		extract.CheckAllocationIdentities(ht, hegel.Draw(ht, hegel.Integers(1, 19)), hegel.Draw(ht, hegel.Booleans()))
	}, hegel.WithDatabase(t.TempDir()))
}

// A library can reach an interface through any exported path into
// recursive storage. Two paths to the same type still give one slot.
func TestReachableInterfaces(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		fields := hegel.Lists(hegel.SampledFrom([]string{"*", "[]", "map[int]", "chan ", "[1]"})).MaxSize(10)
		path := strings.Join(hegel.Draw(ht, fields), "")
		names := hegel.Draw(ht, hegel.SampledFrom([]string{"x, y", "X, y", "x, Y", "X, Y"}))
		extract.CheckReachableInterfaces(ht, path, names)
	}, hegel.WithDatabase(t.TempDir()))
}
