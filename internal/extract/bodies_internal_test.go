package extract

import (
	"fmt"
	"go/ast"
	"go/build"
	"go/types"
	"slices"
	"strings"
	"testing"
)

// importer.Default needs the toolchain directory even under -trimpath.
func init() {
	build.Default.GOROOT = goRoot()
}

// bodyOfSource type-checks src, a package p, and gives the body of the
// function name.
func bodyOfSource(t testing.TB, src, name string) *body {
	t.Helper()
	pkg := typed(t, src)
	fd := declaration(t, pkg, name)
	fn := pkg.Info.Defs[fd.Name].(*types.Func)
	return &body{decl: fd, info: typeView{base: pkg.Info}, pkg: pkg.Pkg, fset: pkg.Fset, fn: fn}
}

// varNamed gives the variable b declares with the name, the first one in
// source order.
func varNamed(t testing.TB, b *body, name string) *types.Var {
	t.Helper()
	for n := range ast.Preorder(b.decl) {
		if id, ok := n.(*ast.Ident); ok && id.Name == name {
			if v, ok := b.info.def(id).(*types.Var); ok {
				return v
			}
		}
	}
	t.Fatalf("no variable %s", name)
	return nil
}

// A closure holds its captured variable, a method value holds its
// receiver, and a method expression holds neither.
func CheckCallableRoots(t testing.TB, aliases int) {
	t.Helper()
	var src strings.Builder
	src.WriteString(`package p
type Counter struct{ N int }
func (c *Counter) Bump() { c.N++ }
func each(xs []*Counter, f func(*Counter)) {
	for _, x := range xs { f(x) }
}
func run(xs []*Counter, c0 *Counter) {
	each(xs, func(e *Counter) { e.N++ })
`)
	for i := range aliases {
		fmt.Fprintf(&src, "c%d := c%d\n", i+1, i)
	}
	fmt.Fprintf(&src, `get := func() *Counter { return c%[1]d }
	p := get()
	p.N++
	bound := c%[1]d.Bump
	bound()
	bump := (*Counter).Bump
	bump(c%[1]d)
}`, aliases)
	b := bodyOfSource(t, src.String(), "run")
	for root, reaches := range map[string][]string{"xs": {"e"}, "c0": {"p", "bound"}} {
		held := b.rootsFrom(varNamed(t, b, root), 1)
		for _, name := range []string{"e", "p", "bound", "bump"} {
			want := slices.Contains(reaches, name)
			if got := held[varNamed(t, b, name)].ok; got != want {
				t.Errorf("%s reaches %s = %t, want %t in %s", root, name, got, want, src.String())
			}
		}
	}
}

func TestRootsReachClosuresAndWhatTheyGiveBack(t *testing.T) {
	CheckCallableRoots(t, 0)
}

// A variable of another package is a place that starts from that
// variable, reached through no pointer.
func TestPlaceOfAVariableOfAnotherPackage(t *testing.T) {
	const src = `package p

import "io"

func set() { io.EOF = nil }
`
	b := bodyOfSource(t, src, "set")
	lhs := b.decl.Body.List[0].(*ast.AssignStmt).Lhs[0]
	v, indirect := b.place(lhs)
	if v == nil || v.Name() != "EOF" || v.Pkg().Path() != "io" || indirect {
		t.Errorf("place of io.EOF = %v, %v; want the variable io.EOF, reached directly", v, indirect)
	}
}

// Array elements are inline. Every enclosing map or slice adds an
// indirection between a range variable and the int it can write.
func CheckRangeDepth(t testing.TB, layers []string) {
	t.Helper()
	var src strings.Builder
	fmt.Fprintf(&src, "package p\nfunc run(x0 %s*int, other *int) {", strings.Join(layers, ""))
	for i := range layers {
		fmt.Fprintf(&src, "for _, x%d := range x%d {", i+1, i)
	}
	fmt.Fprintf(&src, "var last = x%d; *last++; %s}", len(layers), strings.Repeat("}", len(layers)))
	b := bodyOfSource(t, src.String(), "run")
	depth := make([]int, len(layers)+1)
	depth[len(layers)] = 1
	for i, layer := range slices.Backward(layers) {
		depth[i] = depth[i+1]
		if layer != "[2]" {
			depth[i]++
		}
	}
	held := b.rootsFrom(varNamed(t, b, "x0"), depth[0])
	for i := range layers {
		name := fmt.Sprintf("x%d", i+1)
		if got, want := held[varNamed(t, b, name)], depth[i+1]; !got.ok || got.depth != want {
			t.Fatalf("%s has reach %+v, want depth %d in %s", name, got, want, src.String())
		}
	}
	last := varNamed(t, b, "last")
	if held[last].depth != 1 || b.rootsFrom(varNamed(t, b, "other"), 1)[last].ok {
		t.Fatalf("last must reach only x0's integer in %s", src.String())
	}
}

func TestRangeOverArrayOfSlices(t *testing.T) {
	CheckRangeDepth(t, []string{"[2]", "[]"})
}
