package effects_test

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"go/types"
	"maps"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"go.kenn.io/go2tla/internal/effects"
)

var (
	generateSeed  = flag.Uint64("effects.seed", 1, "the first seed of TestGeneratedFunctions")
	generateRuns  = flag.Int("effects.runs", 1, "how many packages TestGeneratedFunctions makes")
	generateFuncs = flag.Int("effects.funcs", 300, "how many functions each package has")
)

// TestGeneratedFunctions makes a package of functions that change, keep and
// give back what they are given, through fields, slices, maps, closures,
// interfaces, results and package state. It runs each one and fails where Go
// did something the summary of the function rules out.
func TestGeneratedFunctions(t *testing.T) {
	for i := range *generateRuns {
		seed := *generateSeed + uint64(i)
		t.Run(fmt.Sprint("seed ", seed), func(t *testing.T) {
			t.Parallel()
			compareWithGo(t, seed)
		})
	}
}

// event is what testdata/generate/lib/report.go reports.
type event struct {
	Func, Mode, What, Type, Field string
	Near, Far                     []int
	New                           bool
}

func compareWithGo(t *testing.T, seed uint64) {
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS("testdata/generate")); err != nil {
		t.Fatal(err)
	}
	g := newGenerator(seed)
	source := g.file(*generateFuncs)
	if err := os.WriteFile(filepath.Join(dir, "lib", "generated.go"), []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	// A program that never ends must not take the machine with it (see also
	// guard in the fixture).
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	binary := filepath.Join(dir, "gen")
	build := exec.CommandContext(ctx, "go", "build", "-o", binary, ".")
	build.Dir, build.Env = dir, append(os.Environ(), "GOWORK=off", "GOFLAGS=-mod=mod")
	if out, err := build.CombinedOutput(); err != nil {
		keep := filepath.Join(os.TempDir(), fmt.Sprintf("effects-seed-%d.go", seed))
		_ = os.WriteFile(keep, []byte(source), 0o600)
		t.Fatalf("the functions do not build (see %s): %v\n%s", keep, err, out[:min(len(out), 2000)])
	}
	program := exec.CommandContext(ctx, binary)
	program.Dir, program.Env = dir, append(os.Environ(), "GOWORK=off", "GOFLAGS=-mod=mod")
	program.Stderr = &strings.Builder{}
	started := time.Now()
	out, err := program.Output()
	t.Logf("the functions ran for %v", time.Since(started).Round(time.Millisecond))
	if err != nil {
		keep := filepath.Join(os.TempDir(), fmt.Sprintf("effects-seed-%d.go", seed))
		_ = os.WriteFile(keep, []byte(source), 0o600)
		problem := program.Stderr.(*strings.Builder).String()
		t.Fatalf("the functions do not run (see %s): %v\n%s", keep, err, problem[:min(len(problem), 2000)])
	}

	a, pkg := loadIn(t, dir, "./lib")
	everyRowRuns(t, dir)
	summaries := map[string]*effects.Summary{}
	for _, name := range pkg.Scope().Names() {
		if strings.HasPrefix(name, "Seed") || strings.HasPrefix(name, "Known") {
			g.names[name] = "// in testdata/generate/lib/seeds.go\n"
		}
	}
	for name := range g.names {
		summaries[name] = a.Of(pkg.Scope().Lookup(name).(*types.Func))
	}
	if large := summaries["FuncLarge"]; len(large.GlobalWrites) == 0 {
		t.Error("FuncLarge: the analysis gave up on it, and says it leaves the package state alone")
	}
	if failed := a.Failures(); len(failed) > 0 {
		t.Errorf("seed %d: the analysis failed: %v", seed, failed)
	}
	c := comparer{pkg: pkg, analysis: a}
	touched, missed := map[string]bool{}, map[string]bool{}
	finished := false
	for line := range strings.Lines(string(out)) {
		var e event
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			t.Fatal(err)
		}
		if e.What == "done" {
			finished = true
			continue
		}
		s := summaries[e.Func]
		if s == nil {
			t.Fatalf("no summary of %s", e.Func)
		}
		for _, o := range append(slices.Clone(e.Near), e.Far...) {
			touched[fmt.Sprint(e.Func, " ", o)] = true
		}
		if !missed[e.Func] && !c.says(s, e) {
			missed[e.Func] = true
			if strings.HasPrefix(e.Func, "Known") {
				continue
			}
			t.Errorf("seed %d: %s, operands %s: Go %s %s.%s of operands %v and %v, which the analysis rules out\n%s",
				seed, e.Func, e.Mode, e.What, e.Type, e.Field, e.Near, e.Far, g.names[e.Func])
		}
	}
	for name := range summaries {
		if strings.HasPrefix(name, "Known") && !missed[name] {
			t.Errorf("%s: the analysis finds the write now, so make it a seed, and take it off the list in docs/reference.md", name)
		}
	}
	if !finished {
		t.Error("the functions did not all run")
	}
	// The comparison means little if the analysis says every function writes
	// what it is given, or if few do anything.
	quiet, all := 0, 0
	for _, s := range summaries {
		for o := range 4 {
			all++
			_, lost := s.Unknown(o)
			if len(s.Writes(o)) == 0 && !lost {
				quiet++
			}
		}
	}
	t.Logf("seed %d: Go touched %d of %d operands, and the analysis says %d are left as they were", seed, len(touched), all, quiet)
	if len(touched) < all/20 || quiet < all/20 {
		t.Errorf("seed %d: the functions show too little: %d of %d operands touched, %d left alone", seed, len(touched), all, quiet)
	}
}

type comparer struct {
	pkg      *types.Package
	analysis *effects.Analysis
}

// says reports whether the summary allows for the event through any operand
// that leads to the memory.
func (c comparer) says(s *effects.Summary, e event) bool {
	cells := c.cells(e)
	for _, o := range append(slices.Clone(e.Near), e.Far...) {
		mem := effects.Memory{Cells: cells}
		if slices.Contains(e.Far, o) {
			mem.Beyond = cells
		}
		if c.allows(s, e, o, mem) {
			return true
		}
		if e.Mode == "apart" || len(s.Keepers(o)) == 0 {
			continue
		}
		// The call left it in an operand that shares memory with the others, so
		// what the summary says of any of them holds for it. A scenario follows
		// what keeps an object in the same way.
		for other := range 4 {
			if c.allows(s, e, other, effects.Memory{Cells: cells, Beyond: cells}) {
				return true
			}
		}
	}
	return false
}

func (c comparer) allows(s *effects.Summary, e event, o int, mem effects.Memory) bool {
	if _, lost := s.Loses(o, mem, true); lost {
		return true
	}
	switch e.What {
	case "changed later":
		// A caller learns only that something keeps it. It is told of memory the
		// call made and hung on an operand by the write of that.
		_, _, ok := s.Global(o)
		return ok || e.New && len(s.Writes(o)) > 0
	case "changed":
		shared := e.Mode != "apart"
		return s.Changed(o, shared || slices.Contains(e.Near, o), shared || slices.Contains(e.Far, o), mem.Cells) || c.runs(s, o, mem)
	case "kept":
		_, _, ok := s.Global(o)
		return ok
	}
	var i int
	_, err := fmt.Sscanf(e.What, "given %d", &i)
	return err == nil && s.Results[i].Gives(o)
}

// runs reports whether a method the function calls on what operand o leads to
// may do it. A scenario looks at each type an interface may hold.
func (c comparer) runs(s *effects.Summary, o int, mem effects.Memory) bool {
	itself, inside := s.Runs(o)
	for _, runs := range []map[effects.Run]effects.Why{itself, inside} {
		for run := range runs {
			for _, name := range []string{"Node", "Holder"} {
				m, sum := c.analysis.MethodOf(types.NewPointer(c.pkg.Scope().Lookup(name).Type()), run)
				if m == nil {
					continue
				}
				if _, _, ok := effects.Touches(sum.Writes(0), mem.Cells); ok {
					return true
				}
				if _, lost := sum.Unknown(0); lost {
					return true
				}
			}
		}
	}
	return false
}

// cells names the memory of an event as the analysis does. A field is also a
// location of its type, which a pointer to it writes.
func (c comparer) cells(e event) map[effects.Cell]bool {
	find := func(name string) types.Type {
		if name, ok := strings.CutPrefix(name, "lib."); ok {
			return c.pkg.Scope().Lookup(name).Type()
		}
		return types.Universe.Lookup(name).Type()
	}
	node := types.NewPointer(find("lib.Node"))
	var t types.Type
	switch e.Type {
	case "*lib.Node":
		t = node
	case "map[string]*lib.Node":
		t = types.NewMap(types.Typ[types.String], node)
	case "chan *lib.Node":
		t = types.NewChan(types.SendRecv, node)
	case "lib.Inner.Deep":
		st := find("lib.Inner").Underlying().(*types.Struct)
		t = st.Field(1).Type()
	default:
		t = find(e.Type)
	}
	if st, ok := t.Underlying().(*types.Struct); ok {
		for f := range st.Fields() {
			if f.Name() == e.Field {
				return map[effects.Cell]bool{effects.FieldOf(t, f): true, effects.Location(f.Type()): true}
			}
		}
	}
	return map[effects.Cell]bool{effects.Location(t): true}
}

// A generator writes functions from a seed.
type generator struct {
	*rand.Rand
	b strings.Builder
	// names holds the source of each function a table lists, and helpers those
	// a later function may call.
	names   map[string]string
	helpers []helper
	// vars holds the variables in scope by kind.
	vars map[kind][]string
	last int
}

type helper struct {
	name    string
	in, out []kind
}

// A kind is a type the functions use.
type kind string

const (
	node    kind = "*Node"
	list    kind = "[]*Node"
	byKey   kind = "map[string]*Node"
	holder  kind = "*Holder"
	doing   kind = "Doer"
	getting kind = "func() *Node"
	running kind = "func()"
	data    kind = "[]byte"
	failure kind = "error"
	twin    kind = "*Twin"
	slot    kind = "**Node"
	boxed   kind = "*Box[*Node]"
	channel kind = "chan *Node"
	number  kind = "*int"
	sender  kind = "chan<- *Node"
	source  kind = "<-chan *Node"
	array   kind = "*[2]int"
	nodes   kind = "*[2]*Node"
	inner   kind = "*Inner"
	numbers kind = "[]int"
	filler  kind = "func(*Node)"
	option  kind = "Option"
)

var kinds = []kind{node, node, node, list, byKey, holder, holder, doing, getting, running, data, failure, twin, slot, boxed, channel, number, sender, source, array, nodes, inner, numbers, filler, filler, option}

func newGenerator(seed uint64) *generator {
	return &generator{Rand: rand.New(rand.NewPCG(seed, 0)), names: map[string]string{}}
}

// file gives the source of a file of n functions, and lists them with the
// seeds that a table in the fixture holds.
func (g *generator) file(n int) string {
	var body strings.Builder
	var table []string
	for i := range n {
		if g.IntN(3) > 0 {
			h := helper{name: fmt.Sprint("help", i)}
			for range 1 + g.IntN(3) {
				h.in = append(h.in, g.kind())
			}
			for range g.IntN(3) {
				h.out = append(h.out, g.kind())
			}
			body.WriteString(g.function(h, 1+g.IntN(3)))
			g.helpers = append(g.helpers, h)
		}
		h := helper{name: fmt.Sprint("Func", i), in: []kind{node, node, holder, list}, out: []kind{node, holder}}
		source := g.function(h, 1+g.IntN(4))
		g.names[h.name] = source
		table = append(table, fmt.Sprintf("{%q, %s}", h.name, h.name))
		body.WriteString(source)
	}
	// One makes more objects than the analysis follows in a body. It still has
	// to say what the function does to its operands and the package state.
	large := "func FuncLarge(a, b *Node, h *Holder, l []*Node) (*Node, *Holder) {\n	count++; state = b\n" +
		strings.Repeat("	h.In = &Holder{Node: &Node{}}\n", 250) + "	a.N++\n	return nil, nil\n}\n"
	g.names["FuncLarge"] = "// 500 objects\n"
	table = append(table, `{"FuncLarge", FuncLarge}`)
	body.WriteString(large)
	rows := rowFunctions()
	for _, name := range slices.Sorted(maps.Keys(rows)) {
		g.names[name] = rows[name]
		table = append(table, fmt.Sprintf("{%q, %s}", name, name))
		body.WriteString(rows[name])
	}
	return `package lib

import ("bufio"; "bytes"; "compress/flate"; "compress/gzip"; "context"; "crypto/sha256"; "encoding/csv"; "encoding/hex"; "encoding/json"; "encoding/json/jsontext"; jsonv2 "encoding/json/v2"; "errors"; "fmt"; "io"; "log"; "log/slog"; "maps"; "net/http"; "reflect"; "regexp"; "runtime"; "slices"; "sort"; "strconv"; "strings"; "sync"; "sync/atomic"; "time"; "unsafe"; "crypto/md5"; "crypto/sha1"; "crypto/sha512"; "crypto/ecdsa"; "crypto/ed25519"; "crypto/rand"; "crypto/elliptic"; "encoding/asn1"; "crypto/x509"; "math/big"; "crypto/aes"; "unique"; "os"; "database/sql"; "encoding/base64"; "github.com/cespare/xxhash/v2")

var _ = []any{bufio.NewReader, bytes.NewReader, flate.NewWriter, gzip.NewWriter, context.Background, sha256.New, csv.NewReader, hex.Dump, json.Marshal, jsontext.NewEncoder, errors.New, fmt.Sprint, io.Copy, log.New, slog.New, maps.Clone[map[string]int], reflect.ValueOf, regexp.Compile, slices.Clone[[]int], sort.Slice, strconv.Itoa, sync.OnceFunc, atomic.AddInt64, unsafe.Pointer(nil), jsonv2.Marshal, http.Get, runtime.GC, strings.Clone, time.Now, md5.New, sha1.New, sha512.New, ecdsa.Verify, ed25519.Verify, rand.Reader, elliptic.P256, asn1.Marshal, x509.MarshalPKIXPublicKey, x509.ParseCertificate, big.NewInt, aes.NewCipher, unique.Make[int], os.Getenv, sql.Open, base64.StdEncoding, xxhash.Sum64}

var generated = []entry{` + strings.Join(table, ",\n") + `}
` + body.String()
}

func (g *generator) kind() kind { return kinds[g.IntN(len(kinds))] }

func (g *generator) name() string { g.last++; return fmt.Sprint("v", g.last) }

// function writes a function of statements on its parameters.
func (g *generator) function(h helper, statements int) string {
	g.vars = map[kind][]string{}
	names := []string{"a", "b", "h", "l"}
	var in, out []string
	for i, k := range h.in {
		in = append(in, names[i]+" "+string(k))
		g.vars[k] = append(g.vars[k], names[i])
	}
	for _, k := range h.out {
		out = append(out, string(k))
	}
	var body strings.Builder
	body.WriteString("	enter()\n")
	for range statements {
		body.WriteString("	" + g.statement(2) + "\n")
	}
	if h.name[0] == 'h' && g.IntN(4) == 0 {
		// It calls itself, a few times.
		body.WriteString("	if depth < 9 { " + g.call(h, 2) + " }\n")
	}
	if len(out) > 0 {
		var given []string
		for _, k := range h.out {
			if g.IntN(3) == 0 && h.name[0] == 'F' {
				given = append(given, "nil")
			} else {
				given = append(given, g.expr(k, 2))
			}
		}
		body.WriteString("	return " + strings.Join(given, ", ") + "\n")
	}
	return "func " + h.name + "(" + strings.Join(in, ", ") + ") (" + strings.Join(out, ", ") + ") {\n" + body.String() + "}\n\n"
}

// block writes statements in a scope of their own.
func (g *generator) block(n, depth int) string {
	saved := map[kind][]string{}
	for k, v := range g.vars {
		saved[k] = slices.Clone(v)
	}
	var out []string
	for range n {
		out = append(out, g.statement(depth))
	}
	g.vars = saved
	return strings.Join(out, "\n")
}

func (g *generator) closure(depth int) string {
	return "func() { enter(); " + g.block(1+g.IntN(2), depth-1) + " }"
}

func pickOne[T any](g *generator, from ...T) T { return from[g.IntN(len(from))] }

// with runs f where a variable of a kind is in scope.
func (g *generator) with(k kind, f func(name string) string) string {
	v := g.name()
	before := g.vars[k]
	g.vars[k] = append(slices.Clone(before), v)
	out := f(v)
	g.vars[k] = before
	return out
}

func (g *generator) call(h helper, depth int) string {
	var args []string
	for _, k := range h.in {
		args = append(args, g.expr(k, depth-1))
	}
	return h.name + "(" + strings.Join(args, ", ") + ")"
}

func (g *generator) statement(depth int) string {
	d := depth - 1
	e := func(k kind) string { return g.expr(k, depth) }
	if depth <= 0 {
		return pickOne(g, func() string { return e(node) + ".N++" }, func() string { return e(node) + ".Next = " + e(node) }, func() string { return "_ = " + e(node) }, func() string { return "_ = " + e(holder) })()
	}
	declare := func() string {
		k := g.kind()
		value := e(k)
		v := g.name()
		g.vars[k] = append(g.vars[k], v)
		return "var " + v + " " + string(k) + " = " + value + "; _ = " + v
	}
	again := func(k kind) string {
		vs := g.vars[k]
		if len(vs) == 0 {
			return "_ = " + e(k)
		}
		return pickOne(g, vs...) + " = " + e(k)
	}
	local := func(k kind, value string) string {
		v := g.name()
		g.vars[k] = append(g.vars[k], v)
		return v + " := " + value + "; _ = " + v
	}
	helping := func() string {
		if len(g.helpers) == 0 {
			return declare()
		}
		h := pickOne(g, g.helpers...)
		if len(h.out) == 0 {
			return g.call(h, depth)
		}
		call := g.call(h, depth)
		var names, uses []string
		for _, k := range h.out {
			v := g.name()
			names, uses = append(names, v), append(uses, "_ = "+v)
			g.vars[k] = append(g.vars[k], v)
		}
		return strings.Join(names, ", ") + " := " + call + "; " + strings.Join(uses, "; ")
	}
	return pickOne(g,
		declare, declare, declare, declare, declare,
		helping, helping, helping, helping, helping, helping,
		func() string { return "_ = " + e(node) + ".N" },
		func() string { return "_ = " + e(holder) + ".Node" },
		func() string { return e(node) + ".N++" },
		func() string { return e(twin) + ".K++" },
		func() string { return e(node) + ".Next = " + e(node) },
		func() string { return e(node) + ".Any = " + pickOne(g, node, holder, doing, failure).in(e) },
		func() string { return e(node) + ".Kids[0] = " + e(node) },
		func() string { return "*" + e(node) + " = *" + e(node) },
		func() string { return "*" + e(slot) + " = " + e(node) },
		func() string { return "*" + e(number) + " = 7" },
		func() string { return e(list) + "[0] = " + e(node) },
		func() string { return e(byKey) + `["k"] = ` + e(node) },
		func() string { return "delete(" + e(byKey) + `, "k")` },
		func() string { return "clear(" + pickOne(g, list, byKey).in(e) + ")" },
		func() string { return e(data) + "[0]++" },
		func() string { return "copy(" + e(list) + ", " + e(list) + ")" },
		func() string { return "slices.Reverse(" + e(list) + ")" },
		func() string { return e(holder) + ".Node = " + e(node) },
		func() string { return e(holder) + ".In = " + e(holder) },
		func() string { return e(holder) + ".Get = " + e(getting) },
		func() string { return e(holder) + ".Doer = " + e(doing) },
		func() string { return e(boxed) + ".Put(" + e(node) + ")" },
		func() string { return e(node) + ".Link(" + e(node) + ")" },
		func() string { return "(*Node).Link(" + e(node) + ", " + e(node) + ")" },
		func() string { return e(doing) + ".Do()" },
		func() string { return "{ var d Doer = " + pickOne(g, "", "&") + "Bumps{" + e(node) + "}; d.Do() }" },
		func() string {
			return "{ args := [2]any{1}; fillArg(args[:], OnString{" + e(node) + "}); _ = fmt.Sprintf(\"%T %v\", args[:]...) }"
		},
		func() string { return "_, _ = readerFrom.ReadFrom(&OnRead{Node: " + e(node) + "})" },
		func() string { return "_, _ = writerTo.WriteTo(OnWrite{" + e(node) + "})" },
		func() string { return "{ _, err := readerFrom.ReadFrom(FailRead{" + e(node) + "}); bumpError(err) }" },
		func() string { return "{ _, err := writerTo.WriteTo(FailWrite{" + e(node) + "}); bumpError(err) }" },
		func() string { return e(running) + "()" },
		// Go's recovery can spin for good where a deferred function is nil.
		func() string { return "if f := " + e(running) + "; f != nil { defer f() }" },
		func() string {
			return "{ done := make(chan bool); go func() { defer close(done); defer func() { _ = recover() }(); " + g.block(1, d) + " }(); <-done }"
		},
		func() string {
			from := e(node)
			return g.with(node, func(v string) string {
				return "for " + v + " := range map[*Node]bool{" + from + ": true} { _ = " + v + "; " + g.block(1, d) + " }"
			})
		},
		func() string {
			from := e(node)
			return g.with(node, func(v string) string {
				return "_ = func(" + v + " *Node) *Node { enter(); " + g.block(1, d) + "; return " + g.expr(node, d) + " }(" + from + ")"
			})
		},
		func() string { return "each(func(n *Node) { n.K++ }, " + e(node) + ", " + e(node) + ")" },
		func() string { return "each(func(n *Node) { n.K++ }, " + e(list) + "...)" },
		func() string { return "struct{ Doer }{" + e(doing) + "}.Do()" },
		func() string {
			return "{ var x any = *" + e(node) + "; c := x.(Node); c.Next = nil; c.Kids[0] = " + e(node) + " }"
		},
		func() string { return "{ var x any = " + e(node) + "; switch n := x.(type) { case *Node: n.N++ } }" },
		func() string { return "{ f := " + e(node) + ".Link; f(" + e(node) + ") }" },
		func() string { return "{ x := " + e(node) + "; x, y := " + e(node) + ", x; x.Next, y.Next = y, x }" },
		func() string { return "for n := " + e(node) + "; n != nil; n = n.Next { enter(); n.K++ }" },
		// A channel, whole, or as one end of it.
		func() string { return "select { case " + e(sender) + " <- " + e(node) + ": default: }" },
		func() string { return "select { case <-" + e(source) + ": default: }" },
		func() string { return "select { case <-" + e(channel) + ": default: }" },
		func() string { return "if c := " + e(channel) + "; len(c) > 0 { <-c }" },
		func() string { return "if c := " + e(source) + "; len(c) > 0 { (<-c).K++ }" },
		func() string { return "func() { defer func() { _ = recover() }(); close(" + e(sender) + ") }()" },
		// Arrays and structs, by element, through a pointer and whole.
		func() string { return "*" + e(array) + " = [2]int{8, 9}" },
		func() string { return "*" + e(array) + " = *" + e(array) },
		func() string { return e(array) + "[1]++" },
		func() string { return "*" + e(nodes) + " = [2]*Node{" + e(node) + "}" },
		func() string { return e(nodes) + "[0] = " + e(node) },
		func() string { return "for i := range " + e(array) + " { " + e(array) + "[i] = 0 }" },
		func() string { return "*" + e(inner) + " = Inner{}" },
		func() string { return "*" + e(inner) + " = *" + e(inner) },
		func() string { return e(inner) + ".Deep.L++" },
		func() string { return e(inner) + ".Deep.Row[1]++" },
		func() string { return e(inner) + ".Deep.Node = " + e(node) },
		func() string { return e(inner) + ".Deep.Row = [2]int{1, 1}" },
		func() string { return e(node) + ".Inner = " + "*" + e(inner) },
		func() string { return e(numbers) + "[0]++" },
		func() string { return "clear(" + e(numbers) + ")" },
		func() string { return "copy(" + e(numbers) + ", " + e(numbers) + ")" },
		func() string { return "slices.Sort(" + e(numbers) + ")" },
		func() string { return "zero(" + pickOne(g, array, nodes, inner).in(e) + ")" },
		// A variable set again, on one way through the code and in a loop.
		func() string { return "if flip() { " + again(node) + " }" },
		func() string { return "if flip() { " + again(g.kind()) + " } else { " + again(g.kind()) + " }" },
		func() string {
			v := g.name()
			return "{ " + v + " := " + e(node) + "; for range 3 { enter(); " + v + ".N++; " + v + " = " + e(node) + " } }"
		},
		// A function or a method that puts what it has in a new object.
		func() string { return "{ n := new(Node); " + e(filler) + "(n); n.Next.N++ }" },
		func() string { return "{ n := new(Node); " + e(option) + ".Set(n); n.Next.N++ }" },
		func() string { return "{ n := &Node{Kids: make([]*Node, 2)}; " + e(filler) + "(n); n.Kids[0].N++ }" },
		func() string { return e(filler) + "(" + e(node) + ")" },
		func() string { return e(option) + ".Set(" + e(node) + ")" },
		func() string { return "opened(" + e(option) + ", " + e(option) + ").N++" },
		func() string { return "stateFill = " + e(filler) },
		func() string { return "stateFill(" + e(node) + ")" },
		// A function called more than once, which sees what the last call left.
		func() string {
			from := e(node)
			return "{ var last *Node; f := func(n *Node) { if last != nil { last.N++ }; last = n }; f(" + from + "); f(" + e(node) + "); f(nil) }"
		},
		func() string {
			to := e(node)
			return g.with(node, func(v string) string {
				return "{ f := func(" + v + " *Node) { enter(); " + pickOne(g, v+".N++", g.block(1, d)) + " }; apply(new(Node), f); apply(" + to + ", f) }"
			})
		},
		func() string {
			return "{ t := &NodeError{" + e(node) + "}; _ = errors.As(" + pickOne(g, "error(Aims{})", e(failure)) + ", &t) }"
		},
		func() string { return "copy(" + e(data) + `, "x")` },
		func() string { return "copy(" + e(data) + ", " + e(data) + ")" },
		func() string { return "(*Plank)(" + e(boxed) + ").V = " + e(node) },
		func() string { return "(*Plank)(" + e(boxed) + ").V.N++" },
		func() string { return "doEach(" + e(list) + ")" },
		func() string { return "doEachAny(" + e(list) + ")" },
		func() string { return "byAny(" + pickOne(g, node, holder).in(e) + ")" },
		func() string { return "{ to := make([]*Node, 2); copy(to, " + e(list) + "); to[0].N++ }" },
		// A pool made here, whose New does something.
		func() string {
			return "{ p := sync.Pool{New: func() any { enter(); " + g.block(1, d) + "; return " + e(node) + " }}; p.Get().(*Node).K++ }"
		},
		func() string {
			return "{ var p sync.Pool; p.Put(" + e(node) + "); if n, ok := p.Get().(*Node); ok { n.N++ } }"
		},
		// Goroutines that go on after the function returns.
		func() string {
			return "lateDone.Go(func() { defer func() { _ = recover() }(); <-late; " + g.block(1, d) + " })"
		},
		func() string {
			return "lateDone.Add(1); go func() { defer lateDone.Done(); defer func() { _ = recover() }(); <-late; " + g.block(1, d) + " }()"
		},
		func() string {
			return "lateDone.Add(1); time.AfterFunc(0, func() { defer lateDone.Done(); defer func() { _ = recover() }(); <-late; " + g.block(1, d) + " })"
		},
		func() string {
			return "lateDone.Add(1); context.AfterFunc(canceled(), func() { defer lateDone.Done(); defer func() { _ = recover() }(); <-late; " + g.block(1, d) + " })"
		},
		func() string {
			return "{ var w sync.WaitGroup; w.Go(func() { defer func() { _ = recover() }(); " + g.block(1, d) + " }); w.Wait() }"
		},
		func() string { return "select { case " + e(channel) + " <- " + e(node) + ": default: }" },
		func() string { return "state = " + e(node) },
		func() string { return "stateH = " + e(holder) },
		func() string { return "stateRun = " + e(running) },
		func() string { return "stateGet = " + e(getting) },
		func() string { return "stateDo = " + e(doing) },
		func() string { return "stateErr = " + e(failure) },
		func() string { return "stateRun()" },
		func() string { return "stateDo.Do()" },
		func() string { return "pool.Put(" + e(node) + ")" },
		func() string { return "set(&" + e(holder) + ".Node, " + e(node) + ")" },
		func() string { return "zero(" + pickOne(g, number, slot).in(e) + ")" },
		func() string { return "fill(" + e(byKey) + `, "f", ` + e(node) + ")" },
		func() string { return "sync.OnceFunc(" + e(running) + ")()" },
		func() string { return "_ = fmt.Sprint(" + e(doing) + ")" },
		func() string { return "_, _ = fmt.Fprintf(Sink{" + e(node) + `}, "%v", 1)` },
		func() string { return "_ = errors.Is(" + e(failure) + ", " + e(failure) + ")" },
		func() string {
			return "if " + e(node) + " != nil { " + g.block(1+g.IntN(2), d) + " }"
		},
		func() string {
			from := e(list)
			return g.with(node, func(v string) string {
				return "for _, " + v + " := range " + from + " { _ = " + v + "; " + g.block(1, d) + " }"
			})
		},
		func() string {
			from := e(byKey)
			return g.with(node, func(v string) string {
				return "for _, " + v + " := range " + from + " { _ = " + v + "; " + g.block(1, d) + " }"
			})
		},
		func() string {
			from := e(list)
			return g.with(node, func(v string) string {
				return "for " + v + " := range slices.Values(" + from + ") { _ = " + v + "; " + g.block(1, d) + " }"
			})
		},
		func() string {
			from := e(node)
			return g.with(node, func(v string) string { return "apply(" + from + ", func(" + v + " *Node) { " + g.block(1, d) + " })" })
		},
		func() string {
			from := e(failure)
			return g.with(node, func(v string) string {
				return "{ var t *NodeError; if errors.As(" + from + ", &t) { " + v + " := t.Node; _ = " + v + "; " + g.block(1, d) + " } }"
			})
		},
		func() string {
			from := e(node)
			return "{ c := *" + from + "; " + pickOne(g, "c.N++", "c.Next.N++", "c.Kids[0] = nil", "c.Next = nil", `c.ByKey["n"] = nil`) + " }"
		},
		// The functions readers.go lists, and wrappers of the standard library.
		func() string { return "_, _ = bufio.NewReader(&Noisy{Node: " + e(node) + "}).ReadByte()" },
		func() string { return "{ w := bufio.NewWriter(Sink{" + e(node) + "}); w.WriteByte(1); w.Flush() }" },
		func() string {
			return "{ r := bufio.NewReader(nil); r.Reset(&Noisy{Node: " + e(node) + "}); keepReader(r) }"
		},
		func() string { return "readKept()" },
		func() string { return "_ = json.NewDecoder(&Noisy{Node: " + e(node) + "}).Decode(new(int))" },
		func() string { return "_ = json.NewDecoder(bytes.NewReader(" + e(data) + ")).Decode(new(int))" },
		func() string { return "bufio.NewScanner(&Noisy{Node: " + e(node) + "}).Scan()" },
		func() string {
			return "{ s := bufio.NewScanner(bytes.NewReader(" + e(data) + ")); s.Scan(); clear(s.Bytes()) }"
		},
		func() string {
			return "{ s := bufio.NewScanner(bytes.NewReader([]byte{1})); s.Buffer(" + e(data) + ", 9); s.Scan() }"
		},
		func() string {
			from := e(node)
			return "{ s := bufio.NewScanner(bytes.NewReader([]byte{1})); s.Split(func(p []byte, _ bool) (int, []byte, error) { " + from + ".N++; return len(p), p, nil }); s.Scan() }"
		},
		func() string { return "_, _ = jsontext.NewDecoder(&Noisy{Node: " + e(node) + "}).ReadToken()" },
		func() string {
			return "{ v, _ := jsontext.NewDecoder(bytes.NewBuffer(" + e(data) + ")).ReadValue(); clear(v) }"
		},
		func() string { return "_ = jsontext.NewEncoder(Sink{" + e(node) + "}).WriteToken(jsontext.Null)" },
		func() string {
			return "_ = jsontext.NewEncoder(bytes.NewBuffer(" + e(data) + "[:0])).WriteToken(jsontext.Null)"
		},
		func() string { return "_ = json.NewEncoder(Sink{" + e(node) + "}).Encode(1)" },
		func() string {
			return "_ = json.Unmarshal([]byte(`{\"N\": 7, \"Next\": {\"K\": 7}}`), " + e(node) + ")"
		},
		func() string { return "_, _ = json.Marshal(Says{" + e(node) + "})" },
		// What an encoder, a decoder or a printer fails with, and what is done with
		// that. Most fixtures fail, and only some of their errors change a node.
		func() string { return `_ = fmt.Errorf("x: %w", ` + g.coded(depth) + ")" },
		func() string { return `_ = fmt.Errorf("y: %w", fmt.Errorf("x: %w", ` + g.coded(depth) + "))" },
		func() string { return "_ = textOf(" + g.coded(depth) + ")" },
		func() string { return "if err := " + g.coded(depth) + "; err != nil { _ = err.Error() }" },
		func() string { return "_ = textOf(errors.Join(" + g.coded(depth) + ", " + e(failure) + "))" },
		func() string { return pickOne(g, "bumpError(", "numberIn(") + g.coded(depth) + ")" },
		func() string { return local(failure, g.coded(depth)) },
		func() string {
			return "{ w, _ := flate.NewWriter(Sink{" + e(node) + "}, 1); w.Write([]byte{1}); w.Close() }"
		},
		func() string { return "{ w := gzip.NewWriter(Sink{" + e(node) + "}); w.Write([]byte{1}); w.Close() }" },
		func() string { return "_, _ = csv.NewReader(&Noisy{Node: " + e(node) + "}).Read()" },
		func() string { return "_ = csv.NewWriter(Sink{" + e(node) + `}).WriteAll([][]string{{"a"}})` },
		func() string {
			return "_, _ = io.Copy(Sink{" + e(node) + "}, io.LimitReader(&Noisy{Node: " + e(node) + "}, 3))"
		},
		func() string {
			return "_, _ = io.ReadAll(io.TeeReader(bytes.NewReader(" + e(data) + "), Sink{" + e(node) + "}))"
		},
		func() string { return "{ b := bytes.NewBuffer(" + e(data) + "[:0]); b.WriteByte(9) }" },
		func() string { return "{ b := bytes.NewBuffer(" + e(data) + "); b.Bytes()[0]++ }" },
		func() string { return "_, _ = bytes.NewReader(" + e(data) + ").WriteTo(Sink{" + e(node) + "})" },
		func() string { return "log.New(Sink{" + e(node) + `}, "", 0).Print("x")` },
		func() string {
			return "slog.New(slog.NewTextHandler(Sink{" + e(node) + `}, nil)).Info("x", "n", ` + e(doing) + ")"
		},
		func() string { return "reflect.ValueOf(" + e(node) + ").Elem().Field(0).SetInt(5)" },
		func() string { return "reflect.ValueOf(" + e(node) + `).MethodByName("Do").Call(nil)` },
		func() string { return "{ var p atomic.Pointer[Node]; p.Store(" + e(node) + "); p.Load().N++ }" },
		func() string {
			return "{ var m sync.Map; m.Store(1, " + e(node) + "); if v, ok := m.Load(1); ok { v.(*Node).K++ } }"
		},
		func() string {
			return "{ var m sync.Map; m.Store(1, " + e(node) + "); m.Range(func(_, v any) bool { v.(*Node).N++; return true }) }"
		},
		func() string { return "{ var o sync.Once; o.Do(" + e(running) + ") }" },
		func() string { return "slices.SortFunc(" + e(list) + ", func(x, y *Node) int { x.K++; return 1 })" },
		func() string { return "sort.Slice(" + e(list) + ", func(i, j int) bool { return i > j })" },
		func() string { return "_ = slices.Insert(" + e(list) + "[:1], 0, " + e(node) + ")" },
		func() string { return "_ = slices.IndexFunc(" + e(list) + ", func(n *Node) bool { return n.N > 0 })" },
		func() string { return "maps.Copy(" + e(byKey) + ", " + e(byKey) + ")" },
		func() string { return "maps.DeleteFunc(" + e(byKey) + ", func(string, *Node) bool { return true })" },
		func() string { return "(*Plain)(unsafe.Pointer(" + e(node) + ")).N++" },
		func() string { return "_ = regexp.MustCompile(`.`).Find(" + e(data) + ")" },
		func() string { return "clear(regexp.MustCompile(`(?s).`).Find(" + e(data) + "))" },
		func() string { return "_ = sha256.Sum256(" + e(data) + ")" },
		func() string { return "_ = hex.AppendEncode(" + e(data) + "[:0], []byte{1})" },
		func() string { return "_ = strconv.AppendInt(" + e(data) + "[:0], 1, 10)" },
		func() string { return "_ = fmt.Append(" + e(data) + "[:0], 1)" },
		func() string { return "context.AfterFunc(canceled(), func() {})" },
		func() string { return local(node, "[2]*Node{"+e(node)+", "+e(node)+"}[1]") },
		func() string {
			return local(data, "func() []byte { p, _ := bufio.NewReader(bytes.NewReader("+e(data)+")).Peek(1); return p }()")
		},
		func() string {
			return local(failure, "func() error { c, stop := context.WithCancelCause(context.Background()); stop("+e(failure)+"); return context.Cause(c) }()")
		},
		func() string {
			return local(node, "context.WithValue(context.Background(), 1, "+e(node)+").Value(1).(*Node)")
		},
	)()
}

func (k kind) in(e func(kind) string) string { return e(k) }

// coded writes a call that gives the error of an encoder, a decoder or a printer.
func (g *generator) coded(depth int) string {
	e := func(k kind) string { return g.expr(k, depth-1) }
	record := func() string {
		return pickOne(g,
			"Flat{Nums: "+e(numbers)+", Data: "+e(data)+", Score: nan}", "Flat{Nums: "+e(numbers)+"}",
			"Record{Nums: "+e(numbers)+", Raw: "+e(data)+"}", "ring("+e(numbers)+")", "1")
	}
	shout := func() string {
		name := pickOne(g, "ShoutJSON", "ShoutJSONTo", "ShoutText", "ShoutAppend")
		return pickOne(g, "&"+name+"{"+e(node)+"}", "ShoutJSON{"+e(node)+"}", "ShoutIn{ShoutJSON{"+e(node)+"}}", "&ShoutField{In: &ShoutText{"+e(node)+"}}")
	}
	value := func() string {
		v := pickOne(g, record, record, shout, func() string { return e(node) })()
		return pickOne(g, v, v, v, "Open{"+v+"}", "[]any{"+v+"}", "map[string]any{\"k\": "+v+"}")
	}
	values := func() string {
		return pickOne(g, "[]*Flat{{Nums: "+e(numbers)+", Score: nan}}", "[]Record{*ring("+e(numbers)+")}", "map[string]Flat{\"k\": {Nums: "+e(numbers)+"}}",
			"[]*ShoutJSONTo{{"+e(node)+"}}", "map[string]ShoutText{\"k\": {"+e(node)+"}}", "[1]ShoutField{{In: &ShoutText{"+e(node)+"}}}", "map[ShoutText]int{{"+e(node)+"}: 1}")
	}
	of := func() string { return pickOne(g, value, value, values)() }
	writer := func() string {
		return pickOne(g, "io.Discard", "new(bytes.Buffer)", "ShoutWrite{"+e(node)+"}", "FailWrite{"+e(node)+"}")
	}
	reader := func() string {
		return pickOne(g, "strings.NewReader(`1`)", "bytes.NewReader("+e(data)+")", "ShoutRead{"+e(node)+"}", "bytes.NewBuffer("+e(data)+")")
	}
	into := func() string {
		return pickOne(g, "new(Flat)", "new(Record)", "&ShoutFrom{"+e(node)+"}", "&ShoutFromText{"+e(node)+"}", "&ShoutFromTo{"+e(node)+"}", "new(any)", "&[]*ShoutFrom{{"+e(node)+"}}")
	}
	option := func() string {
		return pickOne(g, "", "", ", jsonv2.Deterministic(true)", `, jsontext.WithIndent(" ")`,
			", jsonv2.WithMarshalers(jsonv2.MarshalFunc(func(Flat) ([]byte, error) { return nil, &Shout{"+e(node)+"} }))")
	}
	return pickOne(g,
		func() string { return "second(json.Marshal(" + of() + "))" },
		func() string { return "func() error { _, err := json.Marshal(" + of() + "); return err }()" },
		func() string { return "second(json.MarshalIndent(" + of() + `, "", " "))` },
		func() string { return "second(jsonv2.Marshal(" + of() + option() + "))" },
		func() string { return "json.NewEncoder(" + writer() + ").Encode(" + of() + ")" },
		func() string { return "jsonv2.MarshalWrite(" + writer() + ", " + of() + option() + ")" },
		func() string {
			return "jsonv2.MarshalEncode(jsontext.NewEncoder(" + writer() + "), " + of() + option() + ")"
		},
		func() string { return "json.Unmarshal([]byte(`1`), " + into() + ")" },
		func() string { return "jsonv2.Unmarshal([]byte(`\"1\"`), " + into() + ")" },
		func() string {
			// See KnownDecoderAsks for a reader whose error changes a node.
			from := pickOne(g, "strings.NewReader(`1`)", "bytes.NewReader("+e(data)+")", "FailRead{"+e(node)+"}")
			return "json.NewDecoder(" + from + ").Decode(" + into() + ")"
		},
		func() string { return "jsonv2.UnmarshalRead(" + reader() + ", " + into() + ")" },
		func() string { return "jsonv2.UnmarshalDecode(jsontext.NewDecoder(" + reader() + "), " + into() + ")" },
		func() string { return "second(fmt.Fprintln(" + writer() + ", " + e(doing) + "))" },
	)()
}

// expr writes an expression of a kind.
func (g *generator) expr(k kind, depth int) string {
	e := func(k kind) string { return g.expr(k, depth-1) }
	if vs := g.vars[k]; len(vs) > 0 && (depth <= 0 || g.IntN(5) < 3) {
		return pickOne(g, vs...)
	}
	if depth > 0 && g.IntN(6) == 0 {
		var fits []helper
		for _, h := range g.helpers {
			if len(h.out) == 1 && h.out[0] == k {
				fits = append(fits, h)
			}
		}
		if len(fits) > 0 {
			return g.call(pickOne(g, fits...), depth)
		}
	}
	base := map[kind]string{
		node: "new(Node)", list: "make([]*Node, 1, 2)", byKey: "map[string]*Node{}", holder: "(&Holder{})", doing: "(&Quiet{new(Node)})",
		getting: "func() *Node { return nil }", running: "func() {}", data: "make([]byte, 2)", failure: `errors.New("x")`, twin: "new(Twin)",
		slot: "new(*Node)", sender: "make(chan<- *Node, 2)", source: "make(<-chan *Node, 2)", array: "new([2]int)", nodes: "new([2]*Node)", inner: "new(Inner)", numbers: "make([]int, 2)", filler: "func(*Node) {}", option: "Link{new(Node)}", boxed: "new(Box[*Node])", channel: "make(chan *Node, 2)", number: "new(int)",
	}[k]
	if depth <= 0 {
		return base
	}
	made := map[kind][]func() string{
		node: {
			func() string { return e(node) + ".Next" },
			func() string { return e(node) + ".Next" },
			func() string { return e(node) + ".Kids[1]" },
			func() string { return e(node) + `.ByKey["k"]` },
			func() string { return e(node) + ".Any.(*Node)" },
			func() string { return e(node) + ".Pair[1]" },
			func() string { return e(nodes) + "[0]" },
			func() string { return e(inner) + ".Deep.Node" },
			func() string {
				return "func() *Node { select { case n := <-" + e(source) + ": return n; default: return nil } }()"
			},
			func() string { return "(&Node{Next: " + e(node) + ", Data: []byte{1}, Kids: " + e(list) + "})" },
			func() string { return "func() *Node { n := new(Node); " + e(filler) + "(n); return n }()" },
			func() string { return "opened(" + e(option) + ")" },
			func() string { return "(&Node{Any: " + e(holder) + ", ByKey: " + e(byKey) + "})" },
			func() string { return e(list) + "[0]" },
			func() string { return e(byKey) + `["k"]` },
			func() string { return e(holder) + ".Node" },
			func() string { return e(holder) + ".Pick()" },
			func() string { return e(getting) + "()" },
			func() string { return "(*Node)(" + e(twin) + ")" },
			func() string { return "(*" + e(slot) + ")" },
			func() string { return e(boxed) + ".Take()" },
			func() string { return "id(" + e(node) + ")" },
			func() string { return e(node) + ".Child()" },
			func() string { return "state" },
			func() string { return "stateGet()" },
			func() string { return "func() *Node { c := *" + e(node) + "; return &c }()" },
			func() string {
				return "func() *Node { select { case n := <-" + e(channel) + ": return n; default: return nil } }()"
			},
			func() string { return "(any)(" + e(doing) + ").(*Node)" },
			func() string { return "pool.Get().(*Node)" },
		},
		list: {
			func() string { return "[]*Node{" + e(node) + ", " + e(node) + "}" },
			func() string { return e(node) + ".Kids" },
			func() string { return "append(" + e(list) + ", " + e(node) + ")" },
			func() string { return e(list) + "[:1]" },
			func() string { return "slices.Clone(" + e(list) + ")" },
			func() string { return "slices.Collect(maps.Values(" + e(byKey) + "))" },
		},
		byKey: {
			func() string { return `map[string]*Node{"k": ` + e(node) + "}" },
			func() string { return e(node) + ".ByKey" },
			func() string { return "maps.Clone(" + e(byKey) + ")" },
		},
		holder: {
			func() string { return "(&Holder{Node: " + e(node) + "})" },
			func() string {
				return "(&Holder{Node: " + e(node) + ", In: " + e(holder) + ", Get: " + e(getting) + ", Doer: " + e(doing) + "})"
			},
			func() string { return e(holder) + ".In" },
			func() string { return "stateH" },
			func() string { return "func() *Holder { c := *" + e(holder) + "; return &c }()" },
		},
		filler: {
			func() string { return e(node) + ".Link" },
			func() string { return "stateFill" },
			func() string {
				return g.with(node, func(v string) string { return "func(" + v + " *Node) { enter(); " + g.block(1, depth-1) + " }" })
			},
			func() string {
				from := e(node)
				return g.with(node, func(v string) string { return "func(" + v + " *Node) { " + v + ".Next = " + from + " }" })
			},
			func() string {
				from := e(node)
				return g.with(node, func(v string) string { return "func(" + v + " *Node) { " + v + ".Kids[0] = " + from + " }" })
			},
			func() string { return e(option) + ".Set" },
		},
		option: {
			func() string { return "Link{" + e(node) + "}" },
			func() string { return "Link{" + e(node) + "}" },
			func() string { return "Both{" + e(option) + ", " + e(option) + "}" },
		},
		doing: {
			func() string { return e(node) },
			func() string { return e(holder) },
			func() string { return "(&Quiet{" + e(node) + "})" },
			func() string { return "(&Noisy{Node: " + e(node) + "})" },
			func() string { return "(Embeds{" + e(node) + "})" },
			func() string { return "(Tap{" + e(running) + "})" },
			func() string { return e(holder) + ".Doer" },
			func() string { return "stateDo" },
		},
		getting: {
			func() string { return "func() *Node { enter(); return " + e(node) + " }" },
			func() string { return e(node) + ".Self" },
			func() string { return e(holder) + ".Get" },
			func() string { return e(holder) + ".Pick" },
			func() string { return "stateGet" },
			func() string { return "sync.OnceValue(" + e(getting) + ")" },
		},
		running: {
			func() string { return g.closure(depth) },
			func() string { return g.closure(depth) },
			func() string { return e(node) + ".Do" },
			func() string { return e(doing) + ".Do" },
			func() string { return "stateRun" },
		},
		data: {func() string { return e(node) + ".Data" }, func() string { return "append(" + e(data) + "[:0], 1)" }, func() string { return "bytes.TrimSpace(" + e(data) + ")" }},
		failure: {
			func() string { return "Gives{" + e(node) + "}" },
			func() string { return "(&NodeError{" + e(node) + "})" },
			func() string { return "(&Wrap{" + e(failure) + ", " + e(node) + "})" },
			func() string { return `fmt.Errorf("x: %w", ` + e(failure) + ")" },
			func() string { return "errors.Join(" + e(failure) + ", " + e(failure) + ")" },
			func() string { return "stateErr" },
			func() string { return "(Aims{})" },
			func() string { return g.coded(depth - 1) },
		},
		twin:    {func() string { return "(*Twin)(" + e(node) + ")" }},
		slot:    {func() string { return "(&" + e(node) + ".Next" + ")" }, func() string { return "(&" + e(holder) + ".Node" + ")" }, func() string { return "(&" + e(list) + "[0]" + ")" }, func() string { return "(&" + e(boxed) + ".V" + ")" }},
		boxed:   {func() string { return "(&Box[*Node]{" + e(node) + "})" }},
		sender:  {func() string { return e(channel) }, func() string { return "(chan<- *Node)(" + e(channel) + ")" }, func() string { return e(node) + ".Queue" }},
		source:  {func() string { return e(channel) }, func() string { return "(<-chan *Node)(" + e(channel) + ")" }, func() string { return e(node) + ".Queue" }},
		array:   {func() string { return "(*[2]int)(" + e(numbers) + "[:2])" }, func() string { return "(&" + e(inner) + ".Deep.Row)" }},
		nodes:   {func() string { return "(&" + e(node) + ".Pair)" }, func() string { return "(*[2]*Node)(" + e(list) + "[:2])" }},
		inner:   {func() string { return "(&" + e(node) + ".Inner)" }},
		numbers: {func() string { return e(node) + ".Nums" }, func() string { return e(array) + "[:]" }, func() string { return "append(" + e(numbers) + "[:1], 5)" }},
		channel: {func() string { return e(node) + ".Queue" }, func() string {
			return "func() chan *Node { c := make(chan *Node, 2); c <- " + e(node) + "; return c }()"
		}},
		number: {func() string { return "(&" + e(node) + ".K" + ")" }, func() string { return "(&" + e(twin) + ".N" + ")" }},
	}[k]
	return pickOne(g, made...)()
}
