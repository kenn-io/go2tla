package extract

import (
	"go/ast"
	"go/types"
	"strings"
	"testing"

	"golang.org/x/tools/go/packages"
)

func TestAdmission(t *testing.T) {
	pkg := typed(t, `package p
import "math/rand"
type box struct{ n int }
func setup()*box{return &box{}}
func run(b *box){b.n=outer();b.n=outer()}
func outer()int{return leaf()}
func leaf()int{return 2}
func replacement()int{return 3}
func cycle()int{return cycle()}
func recurse(b *box){b.n=cycle()}
func mixed(b *box){b.n=outer()+rand.Int()}
func unknown()int{return []int{2}[0]}
func unlisted(b *box){b.n=unknown()}
`)
	fn := func(name string) *types.Func { return pkg.Pkg.Scope().Lookup(name).(*types.Func) }
	plan := &admission{follow: map[*types.Func]bool{fn("outer"): true}, depth: 2, instructions: 1000}
	plan.allow = func(b *body) bool { return b.fn == fn("outer") || b.fn == fn("cycle") }
	s := scenarioOf(t, pkg, "run")
	s.plan = plan
	check := func(want string) {
		t.Helper()
		_, err := Compile(t.Context(), pkg, s)
		if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Fatalf("want %q, got %v", want, err)
		}
	}
	check("no decision")
	s.Stubs = []Stub{{Name: "leaf", Func: declaration(t, pkg, "replacement")}}
	check("")
	s.Stubs = nil
	plan.follow[fn("leaf")] = true
	check("")
	plan.depth = 1
	check("p.run -> p.outer -> p.leaf: expansion exceeds call depth 1")
	plan.depth = 2
	// Two actors each make two calls. Both selected frames emit an
	// entry, a return and a result transfer for each call.
	plan.instructions = 2 * 2 * 2 * 3
	check("")
	plan.instructions--
	check("expansion exceeds")
	plan.instructions = 1000
	plan.follow[fn("cycle")] = true
	plan.follow[fn("unknown")] = true
	for actor, want := range map[string]string{"mixed": "cannot combine", "recurse": "already running", "unlisted": "outside the admission list"} {
		s = scenarioOf(t, pkg, actor)
		s.plan = plan
		check(want)
	}
}

func TestDependencyBodies(t *testing.T) {
	const base = "go.kenn.io/go2tla/internal/scenarios/boundary/testdata/"
	roots, err := packages.Load(&packages.Config{Mode: packages.LoadSyntax}, base+"left", base+"right")
	if err != nil || len(roots) != 2 {
		t.Fatalf("load: %v, got %d packages", err, len(roots))
	}
	pkg := Package{Fset: roots[0].Fset, Source: map[*types.Package]*packages.Package{}}
	l := newLowerer(pkg, &Program{})
	l.sites = map[siteKey]*site{}
	var sites []*site
	for _, p := range roots {
		pkg.Source[p.Types] = p
		read, why := l.bodyOf(p.Types.Scope().Lookup("Read").(*types.Func))
		if read == nil || !l.admit(read) {
			t.Fatalf("literal constructor: %s", why)
		}
		makeInt, why := l.bodyOf(p.Types.Scope().Lookup("New").(*types.Func))
		if makeInt == nil || l.admit(makeInt) {
			t.Fatalf("allocation must stay outside admission: %s", why)
		}
		call := makeInt.decl.Body.List[0].(*ast.ReturnStmt).Results[0].(*ast.CallExpr)
		if builtinName(makeInt.info.base, call.Fun) != "new" {
			t.Fatal("wrong callee view")
		}
		sites = append(sites, l.site(call.Pos(), "item"))
	}
	if err := l.refusal(); err != nil {
		t.Fatal(err)
	}
	id := func(s *site, actor string) string {
		return (&sitePool{site: s, r: &routine{actor: actor}, capacity: new(1)}).objects()[0]
	}
	for i, s := range sites {
		if !strings.Contains(id(s, "a"), roots[i].PkgPath+"/errors.go:") || id(s, "a") == id(s, "b") {
			t.Fatal(id(s, "a"))
		}
	}
	if got := id(l.site(roots[0].Syntax[0].Pos(), "other"), "a"); got != `"other@errors.go:1#a.1"` {
		t.Fatal(got)
	}
}

// Both packages have an errors.go with an allocation on one line. The
// scenario's keeps its name, whichever is met first.
func TestLibrarySiteNames(t *testing.T) {
	const base = "go.kenn.io/go2tla/internal/scenarios/boundary/testdata/"
	roots, err := packages.Load(&packages.Config{Mode: packages.LoadSyntax}, base+"left", base+"right")
	if err != nil || len(roots) != 2 {
		t.Fatalf("load: %v, got %d packages", err, len(roots))
	}
	home, library := roots[0], roots[1]
	for _, first := range []string{"home", "library"} {
		l := newLowerer(Package{Fset: home.Fset, Files: home.Syntax, Info: home.TypesInfo, Pkg: home.Types, Source: map[*types.Package]*packages.Package{library.Types: library}}, &Program{})
		l.sites = map[siteKey]*site{}
		made := func(p *packages.Package) *site { return l.site(p.Syntax[0].Pos(), "map") }
		inLibrary := func() *site {
			pkg, ok := l.packageOf(library.Types)
			if !ok {
				t.Fatal("the library's source is not loaded")
			}
			defer l.useTypes(typeView{base: pkg.Info})()
			return made(library)
		}
		var own, other *site
		if first == "home" {
			own, other = made(home), inLibrary()
		} else {
			other = inLibrary()
			own = made(home)
		}
		if err := l.refusal(); err != nil {
			t.Fatal(err)
		}
		id := func(s *site) string {
			return (&sitePool{site: s, r: &routine{actor: "a"}, capacity: new(1)}).objects()[0]
		}
		if got := id(own); got != `"map@errors.go:1#a.1"` {
			t.Errorf("%s first: the scenario's object is %s", first, got)
		}
		if got := id(other); got != `"map@`+base+`right/errors.go:1#a.1"` {
			t.Errorf("%s first: the library's object is %s", first, got)
		}
	}
}

// The scenario cannot read the text of an error next to a followed value, so
// look for the one the model gives it.
func TestExactErrorText(t *testing.T) {
	const base = "go.kenn.io/go2tla/internal/scenarios/follow/testdata/"
	Open(t, []string{base + "ring", base + "ring/link"}, []string{base + "ring.New", base + "ring.Ring.Put", base + "ring.Ring.Full", base + "ring.Sets"})
	roots, err := packages.Load(&packages.Config{Mode: packages.LoadAllSyntax}, base+"rings")
	if err != nil || len(roots) != 1 {
		t.Fatalf("load: %v, got %d packages", err, len(roots))
	}
	p := roots[0]
	pkg := Package{Fset: p.Fset, Files: p.Syntax, Pkg: p.Types, Info: p.TypesInfo, Source: map[*types.Package]*packages.Package{}}
	packages.Visit(roots, func(p *packages.Package) bool { pkg.Source[p.Types] = p; return true }, nil)
	model, err := Compile(t.Context(), pkg, Scenario{
		Setup: declaration(t, pkg, "Fresh"), Actors: []Actor{{Name: "a", Func: declaration(t, pkg, "Errors")}, {Name: "b", Func: declaration(t, pkg, "Hookless")}},
		Rules: []GoRule{{Name: "Observed", Func: declaration(t, pkg, "Observed")}}, FollowLibrarySource: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(model.Flow("X", ""), `[s |-> "the ring is full", k |-> TRUE]`) {
		t.Fatal("the model lost the text of the error")
	}
	// An opened ring has no callback, and the model halts if one appears.
	if !strings.Contains(model.Flow("X", ""), "left out a branch") {
		t.Fatal("the model does not check the branch it leaves out")
	}
}

func TestFollowedOrigins(t *testing.T) {
	const base = "go.kenn.io/go2tla/internal/scenarios/boundary/testdata/"
	roots, err := packages.Load(&packages.Config{Mode: packages.LoadAllSyntax}, base+"caller")
	if err != nil || len(roots) != 1 || len(roots[0].Errors) > 0 {
		t.Fatalf("load: %v, %v", err, roots)
	}
	p := roots[0]
	lib := p.Imports[base+"library"]
	pkg := Package{Fset: p.Fset, Files: p.Syntax, Pkg: p.Types, Info: p.TypesInfo, Source: map[*types.Package]*packages.Package{lib.Types: lib}}
	// A leaf that matches but exceeds the budget must never be sampled.
	limited := scenarioOf(t, pkg, "first")
	limited.plan = &admission{depth: 1, instructions: 1}
	if _, err := Compile(t.Context(), pkg, limited); err == nil || !strings.Contains(err.Error(), "expansion exceeds") {
		t.Fatalf("lost leaf refusal: %v", err)
	}
	plan := &admission{depth: 10, instructions: 1000, follow: map[*types.Func]bool{}}
	plan.allow = func(b *body) bool {
		return b.fn.Name() == "Large" || b.fn.Name() == "Forward" || b.fn.Name() == "Outer"
	}
	for _, name := range []string{"One", "Two", "Large", "Forward", "Outer"} {
		plan.follow[lib.Types.Scope().Lookup(name).(*types.Func)] = true
	}
	for _, name := range []string{"importedReader", "importedError", "sentinel", "switched", "wrapped", "conditionLoop", "unequal", "greater", "disjunction", "overwrite", "independent", "alias", "argument", "threshold", "timeout", "after",
		"choose", "waiting", "exitElse", "exitSwitch", "skip", "stored", "choice", "packed", "spawned",
		"methodPair", "boxedWorker", "byteCopy", "labeled", "boundLaunch", "early", "converted", "independentLaunch",
		"namedWrite", "tupleWrite", "globalWrite", "launched", "forwarded", "repeat", "separateBreak", "expression", "bound", "detached",
		"returned", "removed", "copied", "selected", "loops", "logging", "global", "outer"} {
		t.Run(name, func(t *testing.T) {
			s := scenarioOf(t, pkg, name)
			s.plan = plan
			want := "cannot combine"
			switch name {
			case "sentinel", "global", "outer":
				if name == "outer" {
					s.Stubs = []Stub{{Name: "library.Two", Func: declaration(t, pkg, "replacement")}}
				}
				s.Rules = []GoRule{{Name: "A", Func: declaration(t, pkg, "readA")}}
				if _, err := Compile(t.Context(), pkg, s); err != nil {
					t.Fatal(err)
				}
				return
			case "independent":
				s.Rules = []GoRule{{Name: "Different", Func: declaration(t, pkg, "rule")}}
			}
			if _, err := Compile(t.Context(), pkg, s); err == nil || !strings.Contains(err.Error(), want) {
				t.Fatalf("want %s, got %v", want, err)
			}
		})
	}

	for _, name := range []string{"actors", "initial", "stub", "split", "done", "boundStub", "all", "localHolder", "allocateCandidate", "fieldCell", "escapedRange", "escapedParam", "beforeCond", "stubInput"} {
		t.Run(name, func(t *testing.T) {
			decl := func(name string) ast.Node { return declaration(t, pkg, name) }
			s := scenarioOf(t, pkg, "independent")
			s.plan = plan
			switch name {

			case "all":
				s.Rules = []GoRule{{Name: "All", Func: decl("allBoxes")}}
			case "localHolder", "allocateCandidate", "fieldCell", "escapedRange", "escapedParam", "beforeCond":
				s = scenarioOf(t, pkg, name)
				s.plan = plan
				s.Rules = []GoRule{{Name: "All", Func: decl("allCandidates")}}
			case "stubInput":
				s.Actors[0].Func = decl("threshold")
				s.Stubs = []Stub{{Name: "library.Other", Func: decl("stub")}}
			case "boundStub":
				s.Actors[0].Func = decl("bound")
				s.Stubs = []Stub{{Name: "dict.set", Func: decl("setStub")}}
			case "actors":
				s.Actors[0].Func = decl("first")
				s.Actors[1].Func = decl("second")
				s.Rules = []GoRule{{Name: "ReadA", Func: decl("readA")}}
			case "initial":
				s.Setup = decl("setupFollowed")
				s.Actors[0].Func = decl("second")
			case "stub":
				s.Actors[0].Func = decl("unequal")
				s.Stubs = []Stub{{Name: "library.Other", Func: decl("stub")}}
			case "split":
				s.Rules = []GoRule{{Name: "Split", Func: decl("split")}}
			case "done":
				s.Actors[0].Func = decl("complete")
				s.Actors[1].Func = decl("first")
				s.Rules = []GoRule{{Name: "Completed", Func: decl("completed")}}
			}
			if _, err := Compile(t.Context(), pkg, s); err == nil || !strings.Contains(err.Error(), "cannot combine") {
				t.Fatalf("want mixing refusal, got %v", err)
			}
		})
	}
}

func TestOnceOrigins(t *testing.T) {
	pkg := typed(t, `package p
import ("sync";"math/rand")
type box struct{n int; mu sync.Mutex; rw sync.RWMutex; once sync.Once}
func setup()*box{return &box{}}
func leaf()int{return 2}
func (b *box) add(){b.mu.Lock();defer b.mu.Unlock();b.rw.Lock();b.n+=leaf();b.rw.Unlock()}
func twice(b *box){f:=sync.OnceFunc(b.add);f();f();b.once.Do(b.add)}
func discard(*box){rand.Int()}
func mixed(b *box){f:=sync.OnceFunc(func(){b.n=rand.Int()});f();b.n+=leaf()}
func fail(){panic("boom")}
func panicking(b *box){b.n=leaf();f:=sync.OnceFunc(fail);f()}
`)
	leaf := pkg.Pkg.Scope().Lookup("leaf").(*types.Func)
	for actor, want := range map[string]string{"twice": "", "mixed": "cannot combine", "panicking": "may panic", "discard": "cannot combine"} {
		s := scenarioOf(t, pkg, actor)
		s.plan = &admission{follow: map[*types.Func]bool{leaf: true}, depth: 10, instructions: 1000}
		// The origins of every actor count, even one that shares nothing.
		if actor == "discard" {
			s.Actors[1].Func = declaration(t, pkg, "twice")
		}
		if _, err := Compile(t.Context(), pkg, s); want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Fatalf("%s: want %q, got %v", actor, want, err)
		}
	}
}

func TestAdmissionBeforeIntercepts(t *testing.T) {
	pkg := typed(t, `package p
import ("sync"; "sync/atomic"; "time")
type box struct{ok bool}
func setup()*box{return &box{}}
var m sync.RWMutex
var n atomic.Bool
func read()bool{m.RLock();return true}
func try()bool{return m.TryLock()}
func load()bool{return n.Load()}
func seconds()bool{var d time.Duration;return int64(d.Seconds())==0}
func run(b *box){b.ok=read()||try()||load()||seconds()}
`)
	s := scenarioOf(t, pkg, "run")
	s.plan = &admission{depth: 10, instructions: 1000, follow: map[*types.Func]bool{}}
	s.plan.allow = func(*body) bool { return true }
	for _, name := range []string{"read", "try", "load", "seconds"} {
		s.plan.follow[pkg.Pkg.Scope().Lookup(name).(*types.Func)] = true
	}
	_, err := Compile(t.Context(), pkg, s)
	for _, name := range []string{"m.RLock", "m.TryLock", "n.Load", "d.Seconds"} {
		if err == nil || !strings.Contains(err.Error(), "no decision for "+name) {
			t.Fatalf("%s: %v", name, err)
		}
	}
}

func TestAdmissionInDispatch(t *testing.T) {
	pkg := typed(t, `package p
import "os"
type box struct{ n int }
func setup()*box{return &box{}}
func rejected()int { os.Exit(1); return 0 }
func leaf()int{return 2}
func wrapper()int { _=leaf();return rejected() }
func run(b *box){ f:=wrapper; b.n=f() }
`)
	s := scenarioOf(t, pkg, "run")
	p, err := Compile(t.Context(), pkg, s)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(p.Flow("X", ""), "os.Exit") {
		t.Fatal("lost branch-local stop")
	}
	fn := pkg.Pkg.Scope().Lookup("rejected").(*types.Func)
	s.plan = &admission{depth: 10, instructions: 1000, follow: map[*types.Func]bool{fn: true}}
	if _, err := Compile(t.Context(), pkg, s); err == nil || !strings.Contains(err.Error(), "outside the admission list") {
		t.Fatalf("lost admission failure: %v", err)
	}

	s.plan.follow = map[*types.Func]bool{pkg.Pkg.Scope().Lookup("leaf").(*types.Func): true}
	s.plan.instructions = 1
	if _, err := Compile(t.Context(), pkg, s); err == nil || !strings.Contains(err.Error(), "expansion exceeds 1 instructions") {
		t.Fatalf("lost budget refusal: %v", err)
	}
}

func TestFollowedRoot(t *testing.T) {
	pkg := typed(t, `package p
import "math/rand"
func setup()map[int]int{return make(map[int]int)}
func leaf()int{return 2}
func first(m map[int]int){m[1]=leaf()}
func second(m map[int]int){m[2]=rand.Int()}
func rule(m map[int]int)bool{return m[1]!=m[2]}
`)
	s := scenarioOf(t, pkg, "first")
	s.Actors[1].Func = declaration(t, pkg, "second")
	s.Rules = []GoRule{{Name: "Different", Func: declaration(t, pkg, "rule")}}
	s.plan = &admission{depth: 1, instructions: 10, follow: map[*types.Func]bool{pkg.Pkg.Scope().Lookup("leaf").(*types.Func): true}}
	if _, err := Compile(t.Context(), pkg, s); err == nil || !strings.Contains(err.Error(), "cannot combine") {
		t.Fatalf("want root mixing refusal: %v", err)
	}
}

func TestTentativeBudget(t *testing.T) {
	pkg := typed(t, `package p
type action interface{ do() }
type job struct{}
func (*job)do(){go worker()}
func leaf()int{return 2}
func worker(){_=leaf()}
type box struct{a action}
func setup()*box{return &box{a:&job{}}}
func run(b *box){b.a.do()}
`)
	s := scenarioOf(t, pkg, "run")
	s.plan = &admission{depth: 1, instructions: 1, follow: map[*types.Func]bool{pkg.Pkg.Scope().Lookup("leaf").(*types.Func): true}}
	if _, err := Compile(t.Context(), pkg, s); err == nil || !strings.Contains(err.Error(), "expansion exceeds") {
		t.Fatalf("lost tentative budget refusal: %v", err)
	}
}

func TestClosedLeaves(t *testing.T) {
	pkg := typed(t, `package p
import ("unsafe";"time";"sync")
func word()string{return "hello"}
func number()uint8{return 255}
func flags()[3]bool{return [3]bool{}}
func record()struct{A string; B int}{return struct{A string; B int}{}}
func floating()float64{return 1}
func array()[1]float32{return [1]float32{}}
func pointers()[1]unsafe.Pointer{return [1]unsafe.Pointer{}}
func complexValue()[1]complex64{return [1]complex64{}}
func address()uintptr{return 1}
func empty()[]int{return []int{}}
func table()map[int]int{return map[int]int{}}
func clock()time.Time{return time.Time{}}
func lock()sync.Mutex{return sync.Mutex{}}
func nested()string{return word()}
func private()struct{n int}{return struct{n int}{}}
func box()any{return 1}
func generic[T any]()int{return 1}
func now()time.Time{return time.Now()}
`)
	l := newLowerer(pkg.indexed(), &Program{})
	for _, name := range pkg.Pkg.Scope().Names() {
		b, why := l.bodyOf(pkg.Pkg.Scope().Lookup(name).(*types.Func))
		want := name == "word" || name == "number" || name == "flags" || name == "record"
		if b == nil || l.admit(b) != want {
			t.Errorf("%s: want admission %t: %s", name, want, why)
		}
	}
}
