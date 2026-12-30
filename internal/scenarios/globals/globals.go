// Package globals holds the fixtures for package variables a scenario
// check reads.
package globals

import (
	"errors"
	"sort"
	"strings"

	"go.kenn.io/go2tla/internal/scenarios/globals/lib"
)

// Seams a test may replace, which the package never assigns.
var (
	shout  = strings.ToUpper
	double = func(n int) int { return n * 2 }
	add    = addOne
)

func addOne(n int) int { return n + 1 }

type box struct {
	n    int
	text string
	done bool
}

func fresh() *box { return &box{n: 2, text: "a"} }

// twice calls a function literal through a package variable.
func (b *box) twice() {
	b.n = double(b.n)
	b.done = true
}

// next calls a function of the package through a package variable.
func (b *box) next() {
	b.n = add(b.n)
	b.done = true
}

// loud calls a function of another package through a package variable.
func (b *box) loud() {
	b.text = shout(b.text)
	b.done = true
}

var (
	errA = errors.New("a")
	errB = errors.New("b")
)

// codes is a table the package ranges over and never changes.
var codes = []struct {
	err  error
	code string
}{{errA, "code a"}, {errB, "code b"}}

func codeOf(err error) string {
	for _, item := range codes {
		if errors.Is(err, item.err) {
			return item.code
		}
	}
	return ""
}

// lookupB looks up the code of errB in the table.
func (b *box) lookupB() {
	b.text = codeOf(errB)
	b.n = len(codes)
	b.done = true
}

// levels is a table the package passes to a function of its own that
// only reads it, which passes it on to another that only reads it.
var levels = []string{"debug", "info", "warn"}

// spoiled is a table passed to a function that writes into it.
var spoiled = []string{"a"}

func valid(level string, allowed []string) bool { return contains(allowed, level) }

func contains(list []string, s string) bool {
	for i := range len(list) {
		if list[i] == s {
			return true
		}
	}
	return false
}

func blank(list []string) { list[0] = "" }

// formats is a table the package passes to a generic reader, naming the
// type argument.
var formats = []string{"text", "json"}

func has[T comparable](list []T, v T) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// names is a table whose type has a method that writes into it, which the
// package calls as a method expression.
type names []string

func (n names) fill(from []string) { n[0] = from[0] }

var named = names{"a"}

// sink is an interface whose method may write into what it is given.
type sink interface{ take(list []string) }

type eraser struct{}

func (eraser) take(list []string) { list[0] = "" }

var erased = []string{"a"}

// checkFormat looks a format up in formats.
func (b *box) checkFormat() { b.done = has[string](formats, "json") }

// fillAll calls fill on named as a method expression, which passes named
// as the receiver, before the parameter that only reads. No scenario runs
// it, but it is the package's code, so named may change.
func fillAll() { names.fill(named, sources) }

var sources = []string{"b"}

// readNamed reads named.
func (b *box) readNamed() { b.text = named[0] }

// eraseThrough passes erased to an interface's method.
func (b *box) eraseThrough() {
	var s sink = eraser{}
	s.take(erased)
}

// checkLevel looks a level up in levels.
func (b *box) checkLevel() {
	b.done = valid("info", levels) && !valid("trace", levels)
}

// spoil passes spoiled to blank.
func (b *box) spoil() { blank(spoiled) }

// statuses and weights are maps the package looks values up in and ranges
// over, and never changes.
var statuses = map[string]struct{}{"ready": {}, "off": {}}

var weights = map[string]int{"a": 1, "b": 2}

// changed is a map the package writes into, and nestedMap one whose values
// are maps.
var changed = map[string]int{"a": 1}

var nestedMap = map[string]map[string]int{"a": {"b": 1}}

// lookupStatus looks statuses up, as a set of valid codes.
func (b *box) lookupStatus() {
	_, ok := statuses["ready"]
	_, bad := statuses["x"]
	b.done = ok && !bad && len(statuses) == 2
}

// sumWeights ranges over weights.
func (b *box) sumWeights() {
	total := 0
	for _, w := range weights {
		total += w
	}
	b.n = total + weights["b"]
}

// byName is a map the package passes to a helper that only looks it up,
// and spoiledMap one it passes to a helper that writes into it.
var byName = map[string]int{"a": 1, "b": 3}

var spoiledMap = map[string]int{"a": 1}

func lookupIn(m map[string]int, k string) int { return m[k] }

func setIn(m map[string]int) { m["a"] = 2 }

// viaHelper looks byName up through lookupIn.
func (b *box) viaHelper() { b.n = lookupIn(byName, "b") }

// viaSetterSum reads the entry before and after setIn changes it.
func (b *box) viaSetterSum() {
	before := spoiledMap["a"]
	setIn(spoiledMap)
	b.n = before*10 + spoiledMap["a"]
}

// change writes into changed.
func (b *box) change() { changed["a"] = 2 }

// readNestedMap reads nestedMap.
func (b *box) readNestedMap() { b.n = len(nestedMap["a"]) }

// running is a method value of an object another package makes from
// nothing, as a seam a test replaces; probeFor's object is made from a
// package variable, and viaRunner's method is an interface's.
var (
	running   = lib.NewProber().Running
	probeFor  = lib.NewProberFor(prober).Running
	viaRunner = lib.Runner(lib.NewProber()).Running
)

var prober = "p"

// read is a method value of an object another package makes from a
// constant, which writes into what it is given.
var read = strings.NewReader("x").Read

// factory holds the Prober it makes, so viaFactory's object is not one
// another package made from constants alone.
var (
	factory    = &lib.Factory{P: lib.NewProber()}
	viaFactory = factory.Make().Running
)

// readInto reads into a buffer of its own.
func (b *box) readInto() {
	buf := make([]byte, 1)
	_, _ = read(buf)
	b.n = int(buf[0])
	b.done = true
}

// probeFactory calls viaFactory.
func (b *box) probeFactory() { b.text = viaFactory("x") }

// held is a Prober the scenario holds.
type held struct {
	p    *lib.Prober
	text string
	own  bool
}

func freshHeld() *held { return &held{p: lib.NewProber()} }

// either calls Running through one value, set from an object another
// package made from constants or from the one the scenario holds.
func (h *held) either() {
	run := lib.NewProber().Running
	if h.own {
		run = h.p.Running
	}
	h.text = run("x")
}

// eitherFirst sets the value the other way round.
func (h *held) eitherFirst() {
	run := h.p.Running
	if !h.own {
		run = lib.NewProber().Running
	}
	h.text = run("x")
}

// probe calls running.
func (b *box) probe() {
	b.text = running("x")
	b.done = true
}

// probeLocal calls a method value it keeps in a local.
func (b *box) probeLocal() {
	run := lib.NewProber().Running
	b.text = run("x")
	b.done = true
}

// probeOther calls probeFor.
func (b *box) probeOther() { b.text = probeFor("x") }

// probeRunner calls viaRunner.
func (b *box) probeRunner() { b.text = viaRunner("x") }

// sorted is a table the package sorts, which changes it.
var sorted = []int{2, 1}

func (b *box) sortIt() {
	sort.Ints(sorted)
	b.n = sorted[0]
}

// stored is a table the package stores into.
var stored = []int{1}

func (b *box) storeIt() {
	stored[0] = 2
	b.n = stored[0]
}

// limits is a table of constant expressions.
var limits = []int{-1, 1 << 4}

func (b *box) firstLimit() {
	b.n = limits[0] + limits[1]
	b.done = true
}

// nested is a table of slices, which are objects of their own.
var nested = [][]int{{1}}

func (b *box) readNested() { b.n = len(nested) }

type item struct{ n int }

func (i *item) bump() { i.n++ }

// pointers is a table of pointers.
var pointers = []*item{{n: 1}}

func (b *box) readPointers() { b.n = len(pointers) }

// items is a table whose element init changes through a method.
var items = []item{{n: 1}}

func init() { items[0].bump() }

func (b *box) readItems() { b.n = items[0].n }
