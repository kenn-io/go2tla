//go:build (linux && !android && (amd64 || arm64)) || (darwin && !ios && arm64) || (windows && (amd64 || arm64))

package modelcheck

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/tools/go/cfg"
	"golang.org/x/tools/go/packages"
	"hegel.dev/go/hegel"

	"go.kenn.io/go2tla/internal/instrument"
)

// Repeatedly discard sinks and the steps that lead to them. A finite
// graph has an unmarked cycle iff some step survives this process.
func TestEveryCyclePassesAMarkedStep(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		n := hegel.Draw(ht, hegel.Integers(1, 12))
		pc := hegel.Integers(0, n-1)
		p := routineBody{probes: &probes{}, edges: make([]edge, hegel.Draw(ht, hegel.Integers(1, 32)))}
		for i := range p.edges {
			p.edges[i] = edge{from: hegel.Draw(ht, pc), to: hegel.Draw(ht, pc), pos: token.Position{Line: i + 1}}
		}
		blocked := make([]bool, len(p.edges))
		steps := hegel.Lists(hegel.Integers(0, len(p.edges)-1)).MaxSize(4)
		for _, group := range hegel.Draw(ht, hegel.Lists(steps).MaxSize(12)) {
			optional := hegel.Draw(ht, hegel.Booleans())
			p.probes.marks = append(p.probes.marks, mark{steps: group, optional: optional})
			for _, i := range group {
				blocked[i] = blocked[i] || !optional
			}
		}
		// A path of length n must repeat a node.
		for range n {
			var from [12]bool
			for i, e := range p.edges {
				if !blocked[i] {
					from[e.from] = true
				}
			}
			for i, e := range p.edges {
				blocked[i] = blocked[i] || !from[e.to]
			}
		}
		at, cycle := p.unmarkedCycle()
		if cycle != slices.Contains(blocked, false) || cycle && (!at.IsValid() || blocked[at.Line-1]) {
			ht.Fatalf("unmarked cycle = %t at %v, eliminated steps = %v", cycle, at, blocked)
		}
	}, hegel.WithDatabase(t.TempDir()))
}

func TestCounterKeyBoundaries(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		id := "W" + hegel.Draw(ht, hegel.Text().Alphabet("aW_2").MaxSize(24))
		name := hegel.Draw(ht, hegel.Text().Alphabet(`aAB09"\ @,:[]|->()`).MinSize(1).MaxSize(32))
		checkCounters(ht, id, name, hegel.Draw(ht, hegel.Integers(0, 9999)), hegel.Draw(ht, hegel.Integers(0, 9999)))
	}, hegel.WithDatabase(t.TempDir()))
}

// Probe placement follows the number of calls and exits in the Go source.
func TestMarksFollowControlFlow(t *testing.T) {
	// Keep the imports fixed across draws. The generator re-parses
	// the source every time but can reuse the same Go export data.
	file := filepath.Join(t.TempDir(), "m.go")
	hegel.Test(t, func(ht *hegel.T) {
		receiver := "b" + hegel.Draw(ht, hegel.Text().Alphabet("αb_01").MaxSize(24))
		calls := hegel.Draw(ht, hegel.Integers(1, 9))
		var conditions []string
		for _, n := range hegel.Draw(ht, hegel.Lists(hegel.Integers(0, 99)).MaxSize(9)) {
			conditions = append(conditions, "x.n == "+strconv.Itoa(n))
		}
		checkControlFlow(ht, file, receiver, calls, hegel.Draw(ht, hegel.Integers(0, 8)), conditions)
	}, hegel.WithDatabase(t.TempDir()), hegel.WithTestCases(8))
}

// A call can enter a recorded frame only if Go resolves it to the
// followed declaration. Neither an import alias nor the context in
// which an unresolved call returns its results can establish identity.
func TestFollowRequiresTheRecordedDeclaration(t *testing.T) {
	file := filepath.Join(t.TempDir(), "m.go")
	hegel.Test(t, func(ht *hegel.T) {
		alias := "pkg" + hegel.Draw(ht, hegel.Text().Alphabet("ab_09").MaxSize(10))
		n := hegel.Draw(ht, hegel.Integers(1, 8))
		lhs := strings.Repeat("_, ", n-1) + "_"
		WriteTestFile(ht, file, `package m
import `+alias+` "runtime"
func Gosched() {}
func run() {
	Gosched()
	`+alias+`.Gosched()
	missing()
	`+lhs+` = missing()
	var `+lhs+` = missing()
}`, 0o600)
		p := projectMarked(ht, Model{
			File: file, Function: "run", Sync: map[string]Primitive{},
			Follow: map[string]string{"Gosched": "Gosched", alias + ".Gosched": "Gosched", "missing": "Gosched"},
		})
		calls := marksOf(p, instrument.Call)
		if len(calls) != 5 || calls[0].refuse != "" || !strings.Contains(calls[1].refuse, "runtime.Gosched") {
			ht.Fatalf("local and imported declarations confused: %+v", calls)
		}
		for i, call := range calls[2:] {
			if !strings.Contains(call.refuse, "types do not resolve") || call.multi != (i > 0 && n > 1) {
				ht.Fatalf("unresolved call %d with %d destinations: %+v", i, n, call)
			}
		}
	}, hegel.WithDatabase(t.TempDir()), hegel.WithTestCases(8))
}

// Binding one comparison must preserve the order and identity of every
// step into a shared case body.
func TestCaseWithSeveralValuesHasAStepForEach(t *testing.T) {
	file := filepath.Join(t.TempDir(), "m.go")
	hegel.Test(t, func(ht *hegel.T) {
		values := make([]string, hegel.Draw(ht, hegel.Integers(2, 12)))
		for i := range values {
			values[i] = strconv.Quote(strconv.Itoa(i))
		}
		checkCaseBodies(ht, file, values, hegel.Draw(ht, hegel.Integers(-1, len(values)-1)), hegel.Draw(ht, hegel.Booleans()))
	}, hegel.WithDatabase(t.TempDir()), hegel.WithTestCases(16))
}

// Translation must not copy a continuation into both branches. Each
// comparison in the source should occur exactly once in the predicate.
func TestGuardedRuleSize(t *testing.T) {
	r := guardedRule{file: filepath.Join(t.TempDir(), "rules.go")}
	hegel.Test(t, func(ht *hegel.T) {
		n := hegel.Draw(ht, hegel.Integers(1, 64))
		writeGuardedRule(ht, r.file, n)
		s, err := r.read(ht.Context())
		if err != nil {
			ht.Fatal(err)
		}
		rules, err := s.goRuleExprs(nil)
		if err != nil {
			ht.Fatal(err)
		}
		expr := rules[0].Expr
		if strings.Count(expr, " >= 0)") != n || strings.Count(expr, " > 2)") != n {
			ht.Fatalf("expected %d guarded checks, got %s", n, expr)
		}
	}, hegel.WithDatabase(t.TempDir()), hegel.WithTestCases(16))
}

// Compare the whole group's flags with every pair of uses. The same
// owners listed in a different order must still denote the same binding.
func TestOutlineConflicts(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		type binding struct {
			group int
			call  bool
			key   string
		}
		type site struct {
			binding
			fn   string
			mask int
		}
		sites := make([]site, hegel.Draw(ht, hegel.Integers(1, 24)))
		outlines := make([]Outline, len(sites))
		name := hegel.SampledFrom([]string{"x", "y"})
		for i := range sites {
			s := site{
				binding: binding{hegel.Draw(ht, hegel.Integers(0, 1)), hegel.Draw(ht, hegel.Booleans()), hegel.Draw(ht, name)},
				fn:      hegel.Draw(ht, name),
				mask:    hegel.Draw(ht, hegel.Integers(1, 3)),
			}
			sites[i] = s
			owners := [][]string{nil, {"a"}, {"b"}, {"a", "b"}}[s.mask]
			if hegel.Draw(ht, hegel.Booleans()) {
				slices.Reverse(owners)
			}
			o := Outline{group: s.group, Function: s.fn}
			if s.call {
				o.Calls = []CallSite{{Key: s.key, owners: owners}}
			} else {
				o.Assigns = []AssignSite{{Key: s.key, owners: owners}}
			}
			outlines[i] = o
		}
		markConflicts(outlines)
		for i, s := range sites {
			var ambiguous, conflict bool
			for j, a := range sites {
				if a.binding != s.binding {
					continue
				}
				for _, b := range sites[:j] {
					if b.binding != s.binding || a.mask == b.mask {
						continue
					}
					ambiguous = ambiguous || a.fn != b.fn
					conflict = conflict || a.fn == b.fn && a.fn == s.fn
				}
			}
			o := outlines[i]
			if s.call {
				if c := o.Calls[0]; c.Ambiguous == ambiguous && c.Conflict == conflict {
					continue
				}
			} else if a := o.Assigns[0]; a.Ambiguous == ambiguous && a.Conflict == conflict {
				continue
			}
			ht.Fatalf("site %d in %+v: want ambiguous=%v, conflict=%v, got %+v", i, sites, ambiguous, conflict, o)
		}
	}, hegel.WithDatabase(t.TempDir()))
}

// Promotion selects the same field as the corresponding explicit path.
// A missing field anywhere on the path must leave the place unknown.
func TestPromotedFieldPaths(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		src, field := "package p\ntype Leaf struct{ N int }\n", "Leaf"
		want := ".N"
		for i, second := range hegel.Draw(ht, hegel.Lists(hegel.Booleans()).MinSize(1).MaxSize(8)) {
			name, padding := "Box"+strconv.Itoa(i), ""
			if second {
				padding = "Pad int; "
			}
			src += "type " + name + " struct { " + padding + field + " }\n"
			want, field = "."+field+want, name
		}
		fs := token.NewFileSet()
		file, err := parser.ParseFile(fs, "p.go", src+"func read(x *"+field+") int { return x.N }", 0)
		if err != nil {
			ht.Fatal(err)
		}
		info := &types.Info{Selections: map[*ast.SelectorExpr]*types.Selection{}, Uses: map[*ast.Ident]types.Object{}}
		if _, err := new(types.Config).Check("p", fs, []*ast.File{file}, info); err != nil {
			ht.Fatal(err)
		}
		if len(info.Selections) != 1 {
			ht.Fatalf("expected a single selection in %s", src)
		}
		tf := typedFile{pkg: &packages.Package{TypesInfo: info}}
		for expr, sel := range info.Selections {
			// Another declaration can have the same spelling.
			if got := tf.where(ast.NewIdent("x"), sel.Index()); got != (place{}) {
				ht.Fatalf("unresolved x was bound to %+v", got)
			}
			if got := tf.where(expr, nil); got.object != field+want || got != tf.where(expr.X, sel.Index()) {
				ht.Fatalf("x.N gave %+v, want %s%s", got, field, want)
			}
			if got := tf.where(expr, []int{0}); got != (place{}) {
				ht.Fatalf("unexpected field beyond x.N: %+v", got)
			}
		}
	}, hegel.WithDatabase(t.TempDir()))
}

// The graph places a default after the communication cases wherever
// the source puts it. Every alternative must still reach its own body.
func TestSelectTargets(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		n := hegel.Draw(ht, hegel.Integers(1, 16))
		fallback := hegel.Draw(ht, hegel.Integers(-1, n))
		clauses := make([]string, n)
		uses := map[string]int{}
		for i := range clauses {
			comm := hegel.Draw(ht, hegel.SampledFrom([]string{"<-ch", "out <- <-in"}))
			if comm == "<-ch" {
				uses["ch"]++
			} else {
				uses["out"]++
				uses["in"]++
			}
			clauses[i] = "case " + comm + ": visit(" + strconv.Itoa(i) + ")"
		}
		if fallback >= 0 {
			clauses = slices.Insert(clauses, fallback, "default: visit(-1)")
		}
		fset := token.NewFileSet()
		src := "package p; func run(){ select { " + strings.Join(clauses, "; ") + " } }"
		file, err := parser.ParseFile(fset, "p.go", src, parser.SkipObjectResolution)
		if err != nil {
			ht.Fatal(err)
		}
		fn := file.Decls[0].(*ast.FuncDecl)
		body := fn.Body
		graph := cfg.New(body, func(*ast.CallExpr) bool { return true })
		// A receive that supplies a send happens before the choice.
		o := outline(fn, names(&checked{fset: fset, file: file}, fn), graph)
		for _, ch := range o.Channels {
			if ch.Uses != uses[ch.Key] || ch.Select != (ch.Key != "in") || ch.Nested != (ch.Key == "in") {
				ht.Fatalf("select %s: unexpected channel %+v", src, ch)
			}
			delete(uses, ch.Key)
		}
		if len(uses) > 0 {
			ht.Fatalf("select %s: missing channels %v", src, uses)
		}
		var flow controlFlow
		flow.index(body)
		head := graph.Blocks[0]
		arms, err := (Model{}).arms(flow.head(head), head, 0, fset, Model{}.usage(forGeneration))
		if err != nil || len(arms) != len(clauses) {
			ht.Fatalf("select %s: got %d alternatives, %v", src, len(arms), err)
		}
		for _, arm := range arms {
			target := graph.Blocks[arm.body]
			if flow.link(target) || len(target.Nodes) != 1 || target.Nodes[0] != arm.clause.Body[0] {
				ht.Fatalf("select %s: %s went to block %d", src, arm.label, arm.body)
			}
		}
	}, hegel.WithDatabase(t.TempDir()))
}

// Repeatedly propagate starts until every possible chain has run. The
// first actor still idle must be the one the model reports, in actor order.
func TestActorReachability(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		n := hegel.Draw(ht, hegel.Integers(1, 14))
		m := Model{Actors: make([]string, n), Go: map[string][]string{}}
		actors := map[string]*program{}
		running := make([]bool, n)
		for i := range m.Actors {
			m.Actors[i] = strconv.Itoa(i)
			running[i] = hegel.Draw(ht, hegel.Booleans())
			actors[m.Actors[i]] = &program{routineBody: &routineBody{}}
			if !running[i] {
				m.Go["func"] = append(m.Go["func"], m.Actors[i])
			}
		}
		children := make([][]int, n)
		for i := range children {
			for _, child := range hegel.Draw(ht, hegel.Lists(hegel.Integers(0, n-1)).MaxSize(5)) {
				if !running[child] {
					children[i] = append(children[i], child)
					p := actors[m.Actors[i]]
					p.edges = append(p.edges, edge{starts: []string{m.Actors[child]}})
				}
			}
		}
		for range n {
			for from, targets := range children {
				for _, to := range targets {
					running[to] = running[to] || running[from]
				}
			}
		}
		want := ""
		if i := slices.Index(running, false); i >= 0 {
			want = m.Actors[i]
		}
		if err := m.goroutines(actors, map[string]routine{}); err != nil {
			ht.Fatal(err)
		}
		if got := m.unreached(actors); got != want {
			ht.Fatalf("idle %v, children %v: got %q, want %q", m.Go, children, got, want)
		}
	}, hegel.WithDatabase(t.TempDir()))
}

// For a conjunction every operand must be free to make the entire guard
// true, while a disjunction needs only one. Negating the entire expression
// swaps the outcomes. Neither operation changes the order of the reads.
func TestPartialLoopBindings(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		bound := hegel.Draw(ht, hegel.Lists(hegel.Booleans()).MinSize(1).MaxSize(12))
		bindings := map[string]string{}
		var terms, reads []string
		for i, bind := range bound {
			name := "x" + strconv.Itoa(i)
			if bind {
				bindings[name] = "value" + strconv.Itoa(i)
				reads = append(reads, name+": "+bindings[name])
			}
			if hegel.Draw(ht, hegel.Booleans()) {
				name = "!" + name
			}
			terms = append(terms, name)
		}
		and := hegel.Draw(ht, hegel.Booleans())
		op := " || "
		if and {
			op = " && "
		}
		guard, err := parser.ParseExpr("!(" + strings.Join(terms, op) + ")")
		if err != nil {
			ht.Fatal(err)
		}
		if free(guard, bindings, !and) != (len(reads) == 0) || free(guard, bindings, and) != (len(reads) < len(terms)) {
			ht.Fatalf("wrong free outcomes for %s with %v", spelling(guard), bindings)
		}
		var got strings.Builder
		boundReads(&got, guard, bindings)
		if got.String() != strings.Join(reads, ", then ") {
			ht.Fatalf("reads for %s with %v: %q", spelling(guard), bindings, got.String())
		}
	}, hegel.WithDatabase(t.TempDir()))
}

// A checkout can restore a timestamp used by an older revision. Each
// observed change must invalidate the previous version of the package.
func TestPackageRevision(t *testing.T) {
	dir := t.TempDir()
	file, sibling := filepath.Join(dir, "p.go"), filepath.Join(dir, "q.go")
	WriteTestFile(t, sibling, "package p\n", 0o600)
	hegel.Test(t, func(ht *hegel.T) {
		period := hegel.Draw(ht, hegel.Integers(2, 8))
		// Read the intermediate edits through either file, returning to
		// the original entry point when its timestamp recurs.
		for i := range 2 * period {
			name := string(rune('A' + i))
			WriteTestFile(ht, file, "package p\nvar "+name+" int\n", 0o600)
			stamp := time.Unix(1_700_000_000+int64(i%period)*2, 0)
			if err := os.Chtimes(file, stamp, stamp); err != nil {
				ht.Fatal(err)
			}
			entry := file
			if i%period != 0 && hegel.Draw(ht, hegel.Booleans()) {
				entry = sibling
			}
			if mustParseIn(ht, entry).pkg.Scope().Lookup(name) == nil {
				ht.Fatalf("revision %d read stale declarations at %s", i, stamp)
			}
		}
	}, hegel.WithDatabase(t.TempDir()))
}

// Reading *p as x for change(&x) must leave the dereference intact
// for change(ptr), even when it appears inside an inline literal.
func TestFollowedCallBindings(t *testing.T) {
	file := filepath.Join(t.TempDir(), "p.go")
	hegel.Test(t, func(ht *hegel.T) {
		params := make([]string, hegel.Draw(ht, hegel.Integers(1, 6)))
		var body string
		for i := range params {
			params[i] = "p" + strconv.Itoa(i)
			body += "*(" + params[i] + ") = 1\n"
		}
		switch hegel.Draw(ht, hegel.Integers(0, 2)) {
		case 1:
			body = "func() { " + body + " }()"
		case 2:
			body = "func(_ *int) { " + body + " }(nil)"
		}
		source := "package p\nfunc change(" + strings.Join(params, ",") + " *int) { " + body + " }\n//tla:process\nfunc run(ptr *int) { var x, other int\n"
		starts := hegel.Draw(ht, hegel.Lists(hegel.Integers(0, 2)).MaxSize(10))
		var want []string
		// Rotate the arguments so that every parameter sees all three
		// bindings, including adjacent arguments with different indirection.
		args := make([]string, len(params))
		for _, start := range append(starts, 0, 1, 2) {
			for i := range args {
				k := (start + i) % 3
				args[i] = []string{"&x", "ptr", "&other"}[k]
				want = append(want, []string{"X", "Ptr", "Other"}[k])
			}
			source += "change(" + strings.Join(args, ",") + ")\n"
		}
		WriteTestFile(ht, file, source+"}", 0o600)
		model := Model{File: file, Function: "run", Actors: []string{"A"},
			Follow:  map[string]string{"change": "change"},
			Assigns: map[string][]string{"x": {"X"}, "*(ptr)": {"Ptr"}, "other": {"Other"}},
		}
		// Selecting the entry point by marker or process must give
		// its arguments the same types as an explicit function name.
		switch hegel.Draw(ht, hegel.Integers(0, 2)) {
		case 1:
			model.Function = ""
		case 2:
			model.Processes = map[string]Process{"A": {File: file, Function: "run"}}
			model.Function = "change"
		}
		programs := markedPrograms(ht, model)
		var got []string
		for _, edge := range programs[0].edges {
			if edge.effect != "" {
				got = append(got, edge.effect)
			}
		}
		if !slices.Equal(got, want) {
			ht.Fatalf("effects %v, want %v for %s", got, want, source)
		}
	}, hegel.WithDatabase(t.TempDir()))
}

// Go evaluates the arguments when it registers the defer. A bound receive
// inside the argument cannot be omitted, even if another receive matched.
func TestDeferredReceive(t *testing.T) {
	file := filepath.Join(t.TempDir(), "m.go")
	hegel.Test(t, func(ht *hegel.T) {
		before := strings.Repeat("defer log(1)\n", hegel.Draw(ht, hegel.Integers(0, 6)))
		nested := hegel.Draw(ht, hegel.Booleans())
		last := "v := <-ch; defer log(v)"
		if nested {
			// An earlier misplaced receive must not mask a later sibling.
			prior := strings.Repeat("<-other + ", hegel.Draw(ht, hegel.Integers(0, 3)))
			last = "defer log(" + prior + "<-ch)"
		}
		WriteTestFile(ht, file, "package m\nfunc log(int){}\nfunc run(ch, other chan int){\n<-ch\n"+before+last+"\n}", 0o600)
		m := Model{File: file, Function: "run", Actors: []string{"A"},
			Calls: map[string][]string{"log": {"Log"}}, Receives: map[string][]string{"ch": {"Take"}}}
		if nested {
			m.Receives["other"] = []string{"Other"}
		}
		module, err := Generate(m, "Contract")
		if nested {
			if err == nil || !strings.Contains(err.Error(), "bound receive from ch must be a whole statement") {
				ht.Fatalf("expected a misplaced receive, got %v", err)
			}
		} else if err != nil || strings.Count(module, "Take(self)") != 2 {
			ht.Fatalf("expected two receives, got %v\n%s", err, module)
		}
	}, hegel.WithDatabase(t.TempDir()), hegel.WithTestCases(14))
}

// The placement of a helper in the package must not affect which
// goroutine the model starts, or whether its work can be left unbound.
func TestFollowedGoroutines(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "run.go")
	helper := filepath.Join(dir, "helper.go")
	hegel.Test(t, func(ht *hegel.T) {
		pad := strings.Repeat("\n", hegel.Draw(ht, hegel.Integers(0, 64)))
		WriteTestFile(ht, root, "package p\n"+pad+"func run(){helper()}\nfunc work(){}\n", 0o600)
		n := hegel.Draw(ht, hegel.Integers(0, 4))
		code := "package p\nfunc helper(){" + strings.Repeat("go func(){}();", n) + "go func(){work()}()}\n"
		WriteTestFile(ht, helper, code, 0o600)
		m := Model{File: root, Function: "run", Actors: []string{"Parent"}, Follow: map[string]string{"helper": "helper"}, Calls: map[string][]string{"work": {"Work"}}}
		if _, err := Generate(m, "Contract"); !errors.Is(err, ErrUnboundGo) || !strings.Contains(err.Error(), "bound call work") {
			ht.Fatalf("expected unbound work, got %v", err)
		}
		key := "func"
		if n > 0 {
			key += "#" + strconv.Itoa(n+1)
		}
		m.Actors = append(m.Actors, "Child")
		m.Go = map[string][]string{key: {"Child"}}
		module, err := Generate(m, "Contract")
		if err != nil || strings.Count(module, "Work(self)") != 1 {
			ht.Fatalf("expected work in %s, got %v\n%s", key, err, module)
		}
		// Selecting the helper directly or following it must count each
		// literal once. Neither path can bind the next ordinal.
		missing := "func#" + strconv.Itoa(n+2)
		m.Go[missing] = nil
		// Another unused key must not change which error comes first.
		m.Go["func#"+strconv.Itoa(hegel.Draw(ht, hegel.Integers(n+3, 9)))] = nil
		direct := m
		direct.File, direct.Function, direct.Follow = helper, "helper", nil
		for _, model := range []Model{m, direct} {
			if _, err := Generate(model, "Contract"); err == nil || !strings.Contains(err.Error(), `"`+missing+`" (Model.Go) not found`) {
				ht.Fatalf("%s with extra binding %s: %v", model.Function, missing, err)
			}
		}
	}, hegel.WithDatabase(t.TempDir()), hegel.WithTestCases(12))
}

// Repeating a routine adds callers to a choice, never more locations.
// Naming the default lock explicitly must leave the partition unchanged.
func TestSyncCallerGroups(t *testing.T) {
	cache := typeCache{}
	hegel.Test(t, func(ht *hegel.T) {
		m := Model{Processes: map[string]Process{}, Sync: map[string]Primitive{"s.mu": {Kind: Mutex}}}
		project := func() (projection, error) {
			seen := m.usage(forGeneration)
			seen.types = cache
			return m.projectUsing(seen)
		}
		var callers, places []string
		locks := map[string]string{}
		roles := hegel.Draw(ht, hegel.Lists(hegel.Integers(0, 2)).MaxSize(12))
		for i, role := range append(roles, 0, 1) {
			a := "actor" + strconv.Itoa(i)
			m.Actors = append(m.Actors, a)
			m.Processes[a] = Process{File: "testdata/guarded/guarded.go", Function: []string{"Server.open", "Session.close", "session.use"}[role]}
			if role != 2 {
				callers = append(callers, a)
				where := []string{"Server.mu", "Session.mu"}[role]
				if !slices.Contains(places, where) {
					places = append(places, where)
				}
			}
			if k := hegel.Draw(ht, hegel.Integers(0, 3)); k != 0 {
				locks[a] = "lock" + strconv.Itoa(k)
			}
		}
		var choice *SyncChoiceError
		if _, err := project(); !errors.As(err, &choice) || choice.Key != "s.mu" || choice.Kind != Mutex || !slices.Equal(choice.Actors, callers) || !slices.Equal(choice.Places, places) {
			ht.Fatalf("want choice between %v for %v, got %+v (%v)", places, callers, choice, err)
		}
		m.Sync["s.mu"] = Primitive{Kind: Mutex, Name: "shared", ByActor: locks}
		definitions := func() string {
			ps, err := project()
			if err != nil {
				ht.Fatal(err)
			}
			return ps.sync.definitions()
		}
		want := definitions()
		for _, a := range m.Actors {
			if locks[a] == "" {
				locks[a] = "shared"
			}
		}
		if got := definitions(); got != want {
			ht.Fatalf("explicit defaults for %v changed the lock actions:\n%s\nwant:\n%s", locks, got, want)
		}
	}, hegel.WithDatabase(t.TempDir()), hegel.WithTestCases(16))
}

// Every temporal property must reach the checker's probe under the name
// used by GoFlow. Telemetry and diagnostics use the original names.
func TestScenarioPropertyNames(t *testing.T) {
	path := ContractForTest(t, "Mixed", "")
	hegel.Test(t, func(ht *hegel.T) {
		var names, properties []string
		var cfg strings.Builder
		cfg.WriteString("INIT GoInit\nNEXT GoNext\n")
		for i, temporal := range hegel.Draw(ht, hegel.Lists(hegel.Booleans()).MinSize(1).MaxSize(24)) {
			name := "Rule" + strconv.Itoa(i%3)
			names = append(names, name)
			kind := "INVARIANT"
			if temporal {
				kind = "PROPERTY"
				properties = append(properties, "GoRule"+strconv.Itoa(i+1))
			}
			cfg.WriteString(kind + "\t" + name + " \\* PROPERTY ignored\r\n")
		}
		WriteTestFile(ht, strings.TrimSuffix(path, ".tla")+".cfg", cfg.String(), 0600)
		_, got, original, err := scenarioRules(path, nil)
		if err != nil || !slices.Equal(got.names, names) || !slices.Equal(got.properties, properties) {
			ht.Fatalf("rules %v, properties %v, error %v for %s", got.names, got.properties, err, cfg.String())
		}
		for i, name := range names {
			if original["GoRule"+strconv.Itoa(i+1)] != name {
				ht.Fatalf("rule %d (%s) lost in %v", i+1, name, original)
			}
		}
	}, hegel.WithDatabase(t.TempDir()))
}

// A successful search must have explored a nonempty state space and
// exited cleanly. Without a queue count only an unlimited search can pass.
func TestSearchCompletion(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		s := search{contract: "Rules"}
		limited := hegel.Draw(ht, hegel.Booleans())
		if limited {
			s.maxStates, s.limited = DefaultMaxStates, "GoLimitOK"
		}
		queue := hegel.Draw(ht, hegel.Integers(-1, 3)) // -1 means absent
		r := verdict{
			Status:   "ok",
			clean:    hegel.Draw(ht, hegel.Booleans()),
			Distinct: hegel.Draw(ht, hegel.Integers(0, 20)),
		}
		if queue >= 0 {
			r.Queue = &queue
		}
		complete := r.clean && r.Distinct > 0 && (queue == 0 || queue < 0 && !limited)
		if err := s.result(&r); (err == nil) != complete {
			ht.Fatalf("limit %d, queue %d, verdict %+v: %v", s.maxStates, queue, r, err)
		}
		r.Status = hegel.Draw(ht, hegel.SampledFrom([]string{"error", "setup-error", ""}))
		if _, ok := s.result(&r).(*checkerFailure); !ok {
			ht.Fatalf("lost failed check: %+v", r)
		}
	}, hegel.WithDatabase(t.TempDir()))
}

// The checker can stop while building Init or while draining the queue.
// Both must preserve the search progress. A similarly named user rule
// must still produce a counterexample.
func TestSearchProgress(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		n := hegel.Draw(ht, hegel.Integers(2, 100000))
		s := search{contract: "Rules", maxStates: hegel.Draw(ht, hegel.Integers(1, n-1)), limited: "GoLimitOK"}
		left := hegel.Draw(ht, hegel.Integers(1, n))
		for _, r := range []verdict{
			{Status: "ok", clean: true, Queue: &left, Depth: hegel.Draw(ht, hegel.Integers(1, n)), Distinct: n},
			{Status: "invariant-init", Name: s.limited, Depth: 1, Distinct: n},
		} {
			err := s.result(&r)
			if u, ok := err.(*Unfinished); !ok || u.Contract != s.contract || u.States != n || u.Depth != r.Depth-1 || u.Limit != s.maxStates {
				ht.Fatalf("lost progress for %+v: %v", r, err)
			}
		}
		r := verdict{Status: "invariant-init", Name: s.limited + strconv.Itoa(n), Depth: 1, Distinct: n}
		if v, ok := s.result(&r).(*Violation); !ok || v.Name != r.Name || v.Status != r.Status {
			ht.Fatalf("misclassified a user invariant: %+v", r)
		}
	}, hegel.WithDatabase(t.TempDir()))
}

// Stage only sibling modules. A generated name is reserved exactly when
// the model needs it, and cleanup must leave the originals intact.
func TestModelFiles(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		dir := ht.TempDir()
		name := hegel.Draw(ht, hegel.SampledFrom([]string{"", "GoSync.tla", "GoData.tla"}))
		companion := companionModule{name: name, source: func() string { return "generated" }}
		sibling := hegel.Draw(ht, hegel.SampledFrom([]string{"GoFlow.tla", "GoProbe.tla", "GoSync.tla", "GoData.tla", "Other.tla", "Other.cfg"}))
		body := strings.Repeat("λ", hegel.Draw(ht, hegel.Integers(1, 50)))
		path := filepath.Join(dir, "Rules.tla")
		WriteTestFile(ht, path, "contract", 0600)
		WriteTestFile(ht, filepath.Join(dir, sibling), body, 0600)
		var files modelFiles
		defer files.remove()
		err := files.create("modelcheck-", path, companion)
		if sibling == name || sibling == "GoFlow.tla" || sibling == "GoProbe.tla" {
			if err == nil || !strings.Contains(err.Error(), sibling+" is reserved") {
				ht.Fatalf("expected conflict for %s: %v", sibling, err)
			}
		} else {
			if err != nil {
				ht.Fatal(err)
			}
			if _, _, err := files.writeFlow("flow", []byte("config")); err != nil {
				ht.Fatal(err)
			}
			want := map[string]string{"Rules.tla": "contract", "GoFlow.tla": "flow", "GoFlow.cfg": "config"}
			if name != "" {
				want[name] = "generated"
			}
			if filepath.Ext(sibling) == ".tla" {
				want[sibling] = body
			}
			entries, err := os.ReadDir(files.dir)
			if err != nil || len(entries) != len(want) {
				ht.Fatalf("staged %v, want %v: %v", entries, want, err)
			}
			size := 0
			for file, text := range want {
				if got, err := os.ReadFile(filepath.Join(files.dir, file)); err != nil || string(got) != text {
					ht.Fatalf("%s: got %q, want %q: %v", file, got, text, err)
				}
				if filepath.Ext(file) == ".tla" {
					size += len(text)
				}
			}
			if files.size != size {
				ht.Fatalf("reported %d bytes, wrote %d", files.size, size)
			}
		}
		files.remove()
		if _, err := os.Stat(files.dir); !os.IsNotExist(err) {
			ht.Fatalf("staging directory survived cleanup: %v", err)
		}
		if got, err := os.ReadFile(filepath.Join(dir, sibling)); err != nil || string(got) != body {
			ht.Fatalf("original sibling changed: %q %v", got, err)
		}
	}, hegel.WithDatabase(t.TempDir()), hegel.WithTestCases(24))
}
