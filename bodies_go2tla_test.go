package go2tla

import (
	"context"
	"go/ast"
	"go/token"
	"strconv"
	"testing"
)

// loading is a cache that the callers load their packages through, and what
// came of it. Ann and Bob check two files of directory x. Cyd checks a file
// of y, so the cache lets go of a build that the other two may still use.
type loading struct {
	cache    *buildCache
	ann, bob *checked
	// wrong is set once a caller got a view it did not ask for.
	wrong bool
}

func newLoading() *loading { return &loading{cache: &buildCache{}} }

// load does what a scenario does: it reads the package of a file, and then
// asks for the bodies of a library.
func (l *loading) load(path, dir, library string) *checked {
	src, err := l.cache.parseIn(context.Background(), path)
	if err != nil {
		l.wrong = true
		return nil
	}
	return l.asked(src, src.withBodies(context.Background(), library), path, dir, library)
}

func (l *loading) asked(src, full *checked, path, dir, library string) *checked {
	if src.file.GoVersion != path || src.build.dir != dir || full.build != src.build || full.file != src.file || full.peers[library] == nil {
		l.wrong = true
	}
	return full
}

// getsWhatItAsked: a view is of the caller's file, in one build of the
// caller's directory, with the bodies it asked for.
func getsWhatItAsked(l *loading) bool { return !l.wrong }

// slotIsItsOwn: the cache keeps no build under another directory's name.
func slotIsItsOwn(l *loading) bool {
	slot := l.cache.current
	return slot == nil || slot.build == nil || slot.build.dir == l.cache.dir
}

// The check loads its own source through the cache it is about. The tests
// in bodies_internal_test.go run the cache without the checker.
func TestGo2tlaBuildCache(t *testing.T) {
	check := Scenario[*loading]{
		Setup: newLoading,
		Actors: map[string]func(*loading){
			"Ann": func(l *loading) { l.ann = l.load("x/a.go", "x", "p") },
			"Bob": func(l *loading) { l.bob = l.load("x/b.go", "x", "q") },
			"Cyd": func(l *loading) { l.load("y/a.go", "y", "p") },
		},
		Rules: map[string]func(*loading) bool{"GetsWhatItAsked": getsWhatItAsked, "SlotIsItsOwn": slotIsItsOwn},
		Stubs: loadStubs,
	}
	check.Verify(t, "")

	// Reached: Ann and Bob use one build, and one of them has it checked
	// again while the other holds a view of it.
	check.Rules = map[string]func(*loading) bool{
		"NoBuildIsShared": func(l *loading) bool { return l.ann == nil || l.bob == nil || l.ann.build != l.bob.build },
	}
	t.Log(check.ExpectViolation(t, "", "NoBuildIsShared"))
	check.Rules = map[string]func(*loading) bool{
		"NoBuildIsCheckedForBoth": func(l *loading) bool { return l.ann == nil || l.ann.peers["q"] == nil },
	}
	t.Log(check.ExpectViolation(t, "", "NoBuildIsCheckedForBoth"))
}

// Two callers ask for the bodies of one library, so the second finds the
// first at work on them.
func TestGo2tlaBuildCacheOneLibrary(t *testing.T) {
	check := Scenario[*loading]{
		Setup: newLoading,
		Actors: map[string]func(*loading){
			"Ann": func(l *loading) { l.ann = l.load("x/a.go", "x", "p") },
			"Bob": func(l *loading) { l.bob = l.load("x/a.go", "x", "p") },
		},
		Rules: map[string]func(*loading) bool{"GetsWhatItAsked": getsWhatItAsked},
		Stubs: loadStubs,
	}
	check.Verify(t, "")

	// Reached: one check gives both their view.
	check.Rules = map[string]func(*loading) bool{
		"NoViewIsShared": func(l *loading) bool { return l.ann == nil || l.ann != l.bob },
	}
	t.Log(check.ExpectViolation(t, "", "NoViewIsShared"))

	// Control.
	check.Actors = map[string]func(*loading){
		"Ann": func(l *loading) { l.loadUnfinished("x/a.go", "x", "p") },
		"Bob": func(l *loading) { l.loadUnfinished("x/a.go", "x", "p") },
	}
	check.Rules = map[string]func(*loading) bool{"GetsWhatItAsked": getsWhatItAsked}
	t.Log(check.ExpectViolation(t, "", "GetsWhatItAsked"))
}

// The control of SlotIsItsOwn.
func TestGo2tlaBuildCacheControl(t *testing.T) {
	check := Scenario[*loading]{
		Setup: newLoading,
		Actors: map[string]func(*loading){
			"Ann": func(l *loading) { l.loadRelocked("x/a.go", "x") },
			"Cyd": func(l *loading) { l.loadRelocked("y/a.go", "y") },
		},
		Rules: map[string]func(*loading) bool{"SlotIsItsOwn": slotIsItsOwn},
		Stubs: loadStubs,
	}
	t.Log(check.ExpectViolation(t, "", "SlotIsItsOwn"))
}

// loadRelocked is parseIn over an in that gives up the cache's lock between
// setting the directory and taking its slot.
func (l *loading) loadRelocked(path, dir string) {
	c := l.cache
	c.Lock()
	if c.dir != dir {
		c.dir, c.current = dir, &checkedDirectory{}
	}
	c.Unlock()
	c.Lock()
	slot := c.current
	c.Unlock()
	if _, err := slot.parseIn(context.Background(), dir, path); err != nil {
		l.wrong = true
	}
}

// loadUnfinished is load over a withBodies that gives up the build's lock
// between noting the library and checking the build again.
func (l *loading) loadUnfinished(path, dir, library string) {
	src, err := l.cache.parseIn(context.Background(), path)
	if err != nil {
		l.wrong = true
		return
	}
	b := src.build
	b.Lock()
	noted := b.bodies[library]
	b.bodies[library] = true
	b.Unlock()
	b.Lock()
	if !noted {
		b.check(context.Background())
	}
	full := b.scenarioView(src.file)
	b.Unlock()
	l.asked(src, full, path, dir, library)
}

// loadStubs stand in for the go command, the type check and the file
// system. The locks, the slots and the views are the package's own code.
var loadStubs = map[string]any{
	"filepath.Abs": func(path string) (string, error) { return path, nil },
	"filepath.Dir": func(path string) string {
		if path == "y/a.go" {
			return "y"
		}
		return "x"
	},
	"tellKept": func(context.Context) {},
	"building": func() built { return built{key: "key"} },
	// A file may have changed since the listing. The check takes both
	// answers of ParseBool.
	"scenarioBuild.current": func(*scenarioBuild) bool {
		current, _ := strconv.ParseBool("")
		return current
	},
	"scenarioBuild.resolved": func(*scenarioBuild) bool { return true },
	"listScenario": func(_ context.Context, dir, _ string) (*scenarioBuild, error) {
		return &scenarioBuild{dir: dir, bodies: map[string]bool{}}, nil
	},
	"scenarioBuild.check": checkStub,
	// checkStub numbers the files, and keeps the path of each in GoVersion.
	"ast.File.Pos": func(f *ast.File) token.Pos { return f.Package },
	"token.FileSet.PositionFor": func(_ *token.FileSet, at token.Pos, _ bool) token.Position {
		switch at {
		case 1:
			return token.Position{Filename: "x/a.go"}
		case 2:
			return token.Position{Filename: "x/b.go"}
		}
		return token.Position{Filename: "y/a.go"}
	},
	"checked.enteredBy": func(src *checked, entry *ast.File) *checked {
		return &checked{file: entry, build: src.build, peers: src.peers}
	},
}

// checkStub gives a build its files, the same ones at each check, and lists
// in peers the libraries whose bodies it read. It takes a lock on the
// way, as the real one does, so other callers run before it is done.
func checkStub(b *scenarioBuild, _ context.Context) {
	var files []*ast.File
	switch {
	case b.src != nil:
		files = b.src.files
	case b.dir == "x":
		files = []*ast.File{
			{Package: 1, GoVersion: "x/a.go"},
			{Package: 2, GoVersion: "x/b.go"},
		}
	default:
		files = []*ast.File{{Package: 3, GoVersion: "y/a.go"}}
	}
	peers := map[string]*ast.File{}
	for library := range b.bodies {
		peers[library] = files[0]
	}
	b.syntaxLock.Lock()
	b.syntax = nil
	b.syntaxLock.Unlock()
	b.src = &checked{files: files, build: b, peers: peers}
	b.views = map[*ast.File]*checked{}
}
