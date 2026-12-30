package extract

import (
	"context"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"sync"
	"testing"
)

// source holds what each fact reads: a variable a goroutine captures, a
// loop variable with no post statement, a package variable no function
// assigns, a call of another package whose result is dropped, and a function
// value set and called.
const source = `package p

import (
	"net/url"
	"sync"
)

type desk struct {
	mu   sync.Mutex
	n    int
	pick func() int
}

var limit = 3

func seven() int { return 7 }

func (d *desk) bump() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.n++
	return d.n
}

func setup() *desk { return &desk{pick: seven} }

func (d *desk) run() {
	var wg sync.WaitGroup
	got := 0
	wg.Add(1)
	go func() {
		defer wg.Done()
		got = d.pick()
	}()
	wg.Wait()
	d.bump()
	r, _ := url.Parse("x")
	_ = r
	for i := 0; i < 2; {
		i++
	}
	if d.n < limit {
		d.n += got
	}
}

func (d *desk) twice() {
	d.bump()
	d.bump()
}
`

func typeCheck(t testing.TB, src string, config types.Config) (Package, error) {
	t.Helper()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "p.go", src, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	info := &types.Info{
		Types: map[ast.Expr]types.TypeAndValue{}, Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{},
		Implicits: map[ast.Node]types.Object{}, Selections: map[*ast.SelectorExpr]*types.Selection{}, Scopes: map[ast.Node]*types.Scope{},
		Instances: map[*ast.Ident]types.Instance{},
	}
	files := []*ast.File{file}
	config.Importer = importer.Default()
	pkg, err := config.Check("p", fset, files, info)
	return Package{Fset: fset, Files: files, Info: info, Pkg: pkg}, err
}

func typed(t testing.TB, src string) Package {
	t.Helper()
	pkg, err := typeCheck(t, src, types.Config{})
	if err != nil {
		t.Fatal(err)
	}
	return pkg
}

func incompletePackage(t testing.TB, src string) Package {
	t.Helper()
	pkg, err := typeCheck(t, src, types.Config{Error: func(error) {}})
	if err == nil {
		t.Fatal("the package type-checks, so the test reads no missing type")
	}
	return pkg
}

func declaration(t testing.TB, pkg Package, name string) *ast.FuncDecl {
	t.Helper()
	for _, d := range pkg.Files[0].Decls {
		if fn, ok := d.(*ast.FuncDecl); ok && fn.Name.Name == name {
			return fn
		}
	}
	t.Fatalf("no function %s", name)
	return nil
}

func scenarioOf(t testing.TB, pkg Package, actor string) Scenario {
	t.Helper()
	run := declaration(t, pkg, actor)
	return Scenario{Setup: declaration(t, pkg, "setup"), Actors: []Actor{{Name: "a", Func: run}, {Name: "b", Func: run}}}
}

func model(t *testing.T, pkg Package, s Scenario) string {
	t.Helper()
	p, err := Compile(context.Background(), pkg, s)
	if err != nil {
		t.Fatal(err)
	}
	return p.Data() + p.Flow("", "")
}

// Scenarios of one package that share its facts, one after another or at
// once, get the model each gets with facts of its own, and the facts are
// found once.
func TestScenariosThatShareFactsGetTheSameModel(t *testing.T) {
	pkg := typed(t, source)
	alone := map[string]string{}
	for _, actor := range []string{"run", "twice"} {
		alone[actor] = model(t, pkg, scenarioOf(t, pkg, actor))
	}
	pkg.Facts = &Facts{}
	for _, actor := range []string{"run", "twice", "run"} {
		if got := model(t, pkg, scenarioOf(t, pkg, actor)); got != alone[actor] {
			t.Fatalf("the %s scenario with shared facts gives another model:\n%s\nwant:\n%s", actor, got, alone[actor])
		}
	}
	found := *pkg.Facts.escapes
	// Keep the objects returned by the first scans alive across the concurrent calls.
	callbacks := pkg.sets()
	if len(pkg.assigned()) == 0 || len(pkg.dropped()) == 0 || len(callbacks.sets) == 0 {
		t.Fatal("the scenarios found no facts to share")
	}
	together := func(actors ...string) {
		t.Helper()
		var wg sync.WaitGroup
		start := make(chan struct{})
		for _, actor := range actors {
			scenario := scenarioOf(t, pkg, actor)
			wg.Go(func() {
				<-start
				p, err := Compile(t.Context(), pkg, scenario)
				if err != nil {
					t.Error(err)
				} else if p.Data()+p.Flow("", "") != alone[actor] {
					t.Errorf("concurrent lowering changed the model for %s", actor)
				}
			})
		}
		close(start)
		wg.Wait()
	}
	together("run", "run", "run", "run")
	if pkg.sets() != callbacks || &pkg.Facts.escapes.always[0] != &found.always[0] {
		t.Fatal("a later scenario repeated the package analysis")
	}
	// Scenarios that start at once on facts none has found yet find them
	// together; go test -race reports it if they do so without the lock.
	pkg.Facts = &Facts{}
	together("run", "twice", "run", "twice", "run", "twice")
}

// Facts of one package given with another are not read: that package
// gets facts of its own.
func TestFactsOfAnotherPackageAreNotRead(t *testing.T) {
	first, second := typed(t, source), typed(t, source)
	first.Facts = &Facts{}
	want := model(t, second, scenarioOf(t, second, "run"))
	model(t, first, scenarioOf(t, first, "run"))
	second.Facts = first.Facts
	if got := model(t, second, scenarioOf(t, second, "run")); got != want {
		t.Fatalf("the second package read the first's facts:\n%s\nwant:\n%s", got, want)
	}
	if first.Facts.baseInfo != first.Info {
		t.Fatal("the facts now name the second package")
	}
}
