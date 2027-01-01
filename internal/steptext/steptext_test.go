package steptext

import (
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"maps"
	"slices"
	"strings"
	"testing"

	"hegel.dev/go/hegel"

	"go.kenn.io/go2tla/internal/extract"
)

// desk has a field of each kind of value the model holds.
const source = `package p

import (
	"sync"
	"sync/atomic"
	"time"
)

type job struct {
	id   int
	next *job
}

type phase int

const (
	idle phase = iota
	ready
	closed
	last = closed
)

type id [16]byte

type desk struct {
	phase phase
	key   id
	mu    sync.Mutex
	rw    sync.RWMutex
	once  sync.Once
	wg    sync.WaitGroup
	hits  atomic.Int64
	last  atomic.Pointer[job]
	n     int
	done  bool
	name  string
	rate  float64
	first *job
	ids   []int
	old   []int
	jobs  []*job
	count map[string]int
	calls chan int
	pair  [2]int
	in    struct{ a, b int }
	any   any
	err   error
	run   func()
	at    time.Time
	wait  time.Duration
}
`

// program stands in for an *extract.Program whose one caller, A, is in a call
// of work(d *desk) with the variables n, ids and shared.
type program struct {
	pkg     *types.Package
	objects map[string]extract.Object
	slots   []extract.Slot
	// waits is set where the caller is at the second step of a Lock.
	waits bool
}

func (p *program) StopAt(string, int) (extract.Stop, bool) {
	if p.waits {
		return extract.Stop{Part: 2}, true
	}
	return extract.Stop{}, true
}

func (p *program) Slots(_ string, pc int) []extract.Slot {
	if pc < 2 {
		return nil
	}
	return p.slots
}

func (p *program) RanAt(string, int) token.Position      { return token.Position{} }
func (p *program) Uses(string, int, string) (bool, bool) { return false, false }
func (p *program) MayRun(string, int, int) []int         { return nil }
func (p *program) Variable(name string) string           { return name }
func (p *program) WaitsFor(string, int) (extract.LockPlace, bool) {
	return extract.LockPlace{Object: deskID, Fields: []string{"rw", "r"}}, p.waits
}

func (p *program) Object(id string) (extract.Object, bool) {
	o, ok := p.objects[id]
	return o, ok
}

func (p *program) TypeName(tag string) string { return tag }

func (p *program) BoxedType(name string) types.Type {
	return map[string]types.Type{"int": types.Typ[types.Int], "string": types.Typ[types.String], "*p.job": types.NewPointer(p.named("job"))}[name]
}

func (p *program) Caller(string) bool          { return true }
func (p *program) FuncName(name string) string { return name }
func (p *program) named(name string) types.Type {
	return p.pkg.Scope().Lookup(name).Type()
}

// given draws which variables are parameters, and which of those still hold
// what the call passed.
func (p *program) given(ht *hegel.T) {
	for i := range p.slots {
		slot := &p.slots[i]
		slot.Given = slot.Var != "" && hegel.Draw(ht, hegel.Booleans())
		slot.Passed = slot.Given && !slot.Shared && hegel.Draw(ht, hegel.Booleans())
	}
}

const (
	deskID   = "desk@p.go:1#1"
	firstJob = "job@p.go:2#A.1"
	otherJob = "job@p.go:3#A.1"
	idsID    = "[]array@p.go:4#1"
	moreID   = "[]array@p.go:5#A.1"
	jobsID   = "[]array@p.go:6#1"
	countID  = "map@p.go:7#1"
	callsID  = "chan@p.go:8#1"
	sharedID = "var@p.go:9#A.1"
)

func newProgram(t *testing.T) *program {
	t.Helper()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "p.go", source, 0)
	if err != nil {
		t.Fatal(err)
	}
	config := types.Config{Importer: importer.ForCompiler(fset, "source", nil)}
	pkg, err := config.Check("p", fset, []*ast.File{file}, nil)
	if err != nil {
		t.Fatal(err)
	}
	p := &program{pkg: pkg}
	whole, job := types.Typ[types.Int], p.named("job")
	p.objects = map[string]extract.Object{
		deskID:   {Kind: extract.StructObject, Name: "desk", Number: "1", Type: p.named("desk")},
		firstJob: {Kind: extract.StructObject, Name: "job", Number: "A.1", Type: job},
		otherJob: {Kind: extract.StructObject, Name: "job", Number: "A.1", Type: job},
		idsID:    {Kind: extract.ArrayObject, Name: "[]int", Number: "1", Type: whole},
		moreID:   {Kind: extract.ArrayObject, Name: "[]int", Number: "A.1", Type: whole},
		jobsID:   {Kind: extract.ArrayObject, Name: "[]*job", Number: "1", Type: types.NewPointer(job)},
		countID:  {Kind: extract.MapObject, Name: "map[string]int", Number: "1", Type: types.NewMap(types.Typ[types.String], whole)},
		callsID:  {Kind: extract.ChanObject, Name: "chan int", Number: "1", Type: types.NewChan(types.SendRecv, whole)},
		sharedID: {Kind: extract.CellObject, Name: "variable shared", Number: "A.1", Type: whole},
	}
	slot := func(name string, t types.Type, zero string) extract.Slot {
		return extract.Slot{Var: name, Name: name, Key: "1." + name, Frame: 1, Func: "work", Type: t, Zero: zero, Live: true}
	}
	shared := slot("shared", whole, `""`)
	shared.Shared = true
	// The model's own: a result the code has not used, one it is about to
	// return, and a value that serves a loop.
	model := func(name string, t types.Type, zero string) extract.Slot {
		s := slot(name, t, zero)
		s.Var, s.Name = "", ""
		return s
	}
	unused, returned, turn := model("got", whole, "0"), model("result", types.NewPointer(job), `""`), model("turn", nil, "0")
	unused.From, returned.Returns = "load(...)", true
	p.slots = []extract.Slot{
		slot("d", types.NewPointer(p.named("desk")), `""`), slot("n", whole, "0"),
		slot("ids", types.NewSlice(whole), `[a |-> "", o |-> 0, n |-> 0]`), shared, unused, returned, turn,
	}
	return p
}

// draw makes values of Go types as the checker prints them.
type draw struct{ ht *hegel.T }

func (d draw) from(values ...string) string { return hegel.Draw(d.ht, hegel.SampledFrom(values)) }
func (d draw) number() string               { return fmt.Sprint(hegel.Draw(d.ht, hegel.Integers(-3, 40))) }
func (d draw) list(most int, item func() string) []string {
	items := make([]string, hegel.Draw(d.ht, hegel.Integers(0, most)))
	for i := range items {
		items[i] = item()
	}
	return items
}

func (d draw) slice(arrays ...string) string {
	if a := d.from(append(arrays, "")...); a != "" {
		from := hegel.Draw(d.ht, hegel.Integers(0, 3))
		return fmt.Sprintf("[a |-> %q, o |-> %d, n |-> %d]", a, from, hegel.Draw(d.ht, hegel.Integers(0, 3-from)))
	}
	return `[a |-> "", o |-> 0, n |-> 0]`
}

func (d draw) job() string { return fmt.Sprintf("%q", d.from("", firstJob, otherJob)) }

func (d draw) array(item func() string) string {
	return "[e |-> <<" + item() + ", " + item() + ", " + item() + ">>, c |-> " + d.from("-1", "3", "4") + "]"
}

func (d draw) callers(sends bool) string {
	return "<<" + strings.Join(d.list(2, func() string {
		v := ""
		if sends {
			v = ", v |-> " + d.number()
		}
		return "[g |-> " + d.from(`"A"`, `"B"`) + ", c |-> " + d.from("1", "2") + v + "]"
	}), ", ") + ">>"
}

func (d draw) desk() map[string]string {
	fields := map[string]string{
		"phase": d.from("0", "1", "2", "7"),
		"key":   "<<" + strings.Repeat("0, ", 14) + d.from("0", "3") + ", " + d.from("0", "9") + ">>",
		"mu":    d.from(`""`, `"A"`, `"B"`),
		"rw":    "[w |-> " + d.from(`""`, `"A"`) + ", r |-> " + d.from("0", "1", "2") + "]",
		"once":  d.from("0", "1", "2"),
		"wg":    d.from("0", "1", "2"),
		"hits":  d.number(),
		"last":  d.job(),
		"n":     d.from(d.number(), "[unknown |-> <<0, 5, 0>>]", `[unknown |-> "lib.N at p.go:3"]`),
		"done":  d.from("TRUE", "FALSE"),
		"name":  d.from(`""`, `"nil"`, `"a\nb"`, `"say \"no\""`, `"`+strings.Repeat("long ", 40)+`"`, `"`+strings.Repeat("long ", 40)+`!"`, `[unknown |-> "lib.Name at p.go:3"]`),
		"rate":  d.from(`"0"`, `"1.5"`, `"{made up}"`),
		"first": d.job(),
		"ids":   d.slice(idsID, moreID),
		"old":   d.slice(idsID, moreID),
		"jobs":  d.slice(jobsID),
		"count": d.from(`""`, fmt.Sprintf("%q", countID)),
		"calls": d.from(`""`, fmt.Sprintf("%q", callsID)),
		"pair":  "<<" + d.number() + ", " + d.number() + ">>",
		"in":    "[a |-> " + d.number() + ", b |-> " + d.number() + "]",
		"any":   d.from(`<<"", "">>`, `<<"int", 3>>`, `<<"string", "3">>`, `<<"*p.job", "`+firstJob+`">>`, `<<"lib.T", [x |-> 1]>>`, `<<"value of another package", "">>`),
		"err":   d.from(`<<"", "">>`, `<<"*errors.errorString", "var errClosed">>`, `<<"*errors.errorString", "var errOther">>`),
		"run":   d.from(`<<"">>`, `<<"stop">>`, `<<"func literal at p.go:4:2", "`+sharedID+`">>`),
		"at":    d.from(`[at |-> <<0, 0, 0>>, by |-> <<"", 0, "wall">>]`, "[at |-> <<730736, "+d.from("1", "2")+`, 0>>, by |-> <<"", 0, "wall">>]`),
		"wait":  d.from("<<0, 0, 0>>", "<<0, 90, 0>>", "<<-1, 86399, 999999999>>", "<<200000, 0, 0>>", `<<0, 0, 0, <<"A", 1, "mono">>, <<"A", 2, "mono">>>>`),
	}
	return fields
}

// fields writes a record with its fields in a drawn order.
func (d draw) fields(of map[string]string) string {
	names := slices.Sorted(maps.Keys(of))
	turn := hegel.Draw(d.ht, hegel.Integers(0, len(names)-1))
	var parts []string
	for i := range names {
		name := names[(i+turn)%len(names)]
		parts = append(parts, name+" |-> "+of[name])
	}
	return "[" + strings.Join(parts, ", ") + "]"
}

// world is a state before it is written: the objects by identity, with the
// fields of the desk apart, and the slots of the caller.
type world struct{ desk, heap, locals map[string]string }

func (d draw) world() world {
	w := world{desk: d.desk(), heap: map[string]string{}, locals: map[string]string{}}
	for _, id := range []string{firstJob, otherJob} {
		w.heap[id] = "[id |-> " + d.number() + ", next |-> " + d.job() + "]"
	}
	w.heap[idsID], w.heap[moreID], w.heap[jobsID] = d.array(d.number), d.array(d.number), d.array(d.job)
	w.heap[countID] = d.from("<<>>", "[a |-> "+d.number()+"]", "[a |-> "+d.number()+", b |-> "+d.number()+"]", `("x y" :> `+d.number()+` @@ "a" :> `+d.number()+")")
	w.heap[callsID] = "[buf |-> <<" + strings.Join(d.list(2, d.number), ", ") + ">>, cap |-> 2, closed |-> " + d.from("TRUE", "FALSE") + ", rq |-> " + d.callers(false) + ", sq |-> " + d.callers(true) + "]"
	w.heap[sharedID] = "[v |-> " + d.number() + "]"
	w.locals["1.d"], w.locals["1.n"], w.locals["1.ids"] = fmt.Sprintf("%q", deskID), d.number(), d.slice(idsID, moreID)
	w.locals["1.shared"], w.locals["1.got"] = fmt.Sprintf("%q", sharedID), d.number()
	w.locals["1.result"], w.locals["1.turn"] = d.job(), d.number()
	return w
}

// step changes some parts of a world.
func (d draw) step(w world) world {
	next, other := world{maps.Clone(w.desk), maps.Clone(w.heap), maps.Clone(w.locals)}, d.world()
	change := func(to, from map[string]string) {
		for _, name := range slices.Sorted(maps.Keys(to)) {
			if hegel.Draw(d.ht, hegel.Integers(0, 5)) == 0 {
				to[name] = from[name]
			}
		}
	}
	change(next.desk, other.desk)
	change(next.heap, other.heap)
	change(next.locals, other.locals)
	return next
}

// unmade takes the two arrays of integers out of a world, so that a step from
// it makes them.
func (w world) unmade() {
	delete(w.heap, idsID)
	delete(w.heap, moreID)
	none := `[a |-> "", o |-> 0, n |-> 0]`
	w.desk["ids"], w.desk["old"], w.locals["1.ids"] = none, none, none
}

func (d draw) text(w world) map[string]string {
	heap := []string{fmt.Sprintf("%q :> %s", deskID, d.fields(w.desk))}
	for _, id := range slices.Sorted(maps.Keys(w.heap)) {
		heap = append(heap, fmt.Sprintf("%q :> %s", id, w.heap[id]))
	}
	var locals []string
	for _, key := range slices.Sorted(maps.Keys(w.locals)) {
		locals = append(locals, fmt.Sprintf("%q :> %s", key, w.locals[key]))
	}
	return map[string]string{
		"goHeap": "(" + strings.Join(heap, " @@ ") + ")", "goLocals": "[A |-> (" + strings.Join(locals, " @@ ") + ")]",
		"goPC": "[A |-> 2]", "goWake": "[A |-> " + d.from("<<>>", "<<1, 5, TRUE, FALSE>>") + "]",
	}
}

// times is the one form of a value the reader takes from outside.
func times(text string) string {
	return strings.NewReplacer(`[at |-> <<0, 0, 0>>, by |-> <<"", 0, "wall">>]`, "0001-01-01T00:00:00Z", "[at |-> <<730736, 1, 0>>, by |-> <<\"\", 0, \"wall\">>]", "2001-09-09T00:00:01Z",
		"[at |-> <<730736, 2, 0>>, by |-> <<\"\", 0, \"wall\">>]", "2001-09-09T00:00:02Z", "[unknown |-> <<0, 5, 0>>]", "5000000000").Replace(text)
}

func joined(lines []string) string { return strings.Join(lines, "\n") }

// Every part a step changed shows in its text: with that part alone as it was,
// or with another value there, the text is another. A renderer that leaves out
// one change is caught, and so is one that shows two values alike.
func TestAStepHidesNoChange(t *testing.T) {
	p := newProgram(t)
	caught := 0
	hegel.Test(t, func(ht *hegel.T) {
		d := draw{ht}
		w := d.world()
		next := d.step(w)
		if hegel.Draw(ht, hegel.Booleans()) {
			w.unmade()
		}
		p.given(ht)
		p.waits = hegel.Draw(ht, hegel.Booleans())
		enters := hegel.Draw(ht, hegel.Booleans())
		if enters {
			// The step enters the call, whose variables were zero before.
			w.locals = map[string]string{}
			for _, slot := range p.slots {
				w.locals[slot.Key] = slot.Zero
			}
		}
		before, after := d.text(w), d.text(next)
		if enters {
			before["goPC"] = "[A |-> 1]"
		}
		r := New(p, []map[string]string{before, after}, times)
		if hidden, _ := r.hidden(before, after, func(a, b map[string]string) string { return joined(r.Changes(a, b)) }); len(hidden) > 0 {
			ht.Fatalf("the text does not depend on %q:\n%s", hidden[0], joined(r.Changes(before, after)))
		}
		// Control: a renderer that does not see what one object or one
		// variable changed.
		changed := r.changed(before, after)
		if len(changed) == 0 {
			return
		}
		part := hegel.Draw(ht, hegel.SampledFrom(changed))
		blind := func(a, b map[string]string) string { return joined(r.Changes(a, r.without(part, a, b))) }
		if hidden, _ := r.hidden(before, after, blind); len(hidden) == 0 {
			ht.Fatalf("a renderer that does not see %s hides nothing:\n%s", part, joined(r.Changes(before, after)))
		}
		caught++
	}, hegel.WithDatabase(t.TempDir()))
	if caught == 0 {
		t.Error("no control ran")
	}
}

// The line of a call says nothing that depends on the state after the step
// alone: what the heap holds, or a parameter that may no longer hold what the
// call passed.
func TestACallsLineStatesNoLaterValue(t *testing.T) {
	p := newProgram(t)
	differs := 0
	hegel.Test(t, func(ht *hegel.T) {
		d := draw{ht}
		p.given(ht)
		first, second := d.world(), d.world()
		// The second state differs in all but the values the call passed.
		for _, slot := range p.slots {
			if slot.Passed {
				second.locals[slot.Key] = first.locals[slot.Key]
			}
		}
		call := func(w world) string {
			before, after := d.text(w), d.text(w)
			before["goPC"] = "[A |-> 1]"
			lines := New(p, []map[string]string{before, after}, times).Changes(before, after)
			i := slices.IndexFunc(lines, func(line string) bool { return strings.HasPrefix(line, "A enters work(") })
			if i < 0 {
				ht.Fatalf("no line for the call:\n%s", joined(lines))
			}
			return lines[i]
		}
		one, two := call(first), call(second)
		if one != two {
			ht.Fatalf("the line of one call depends on the state after it:\n%s\n%s", one, two)
		}
		for _, slot := range p.slots {
			if stated := strings.Contains(one, slot.Name+": "); slot.Given && stated && !slot.Passed {
				ht.Fatalf("the line has a value for %s, which the function may have changed: %s", slot.Name, one)
			}
		}
		// Control: the values the lines leave out do differ.
		if first.locals["1.n"] != second.locals["1.n"] || first.heap[idsID] != second.heap[idsID] {
			differs++
		}
	}, hegel.WithDatabase(t.TempDir()))
	if differs == 0 {
		t.Error("the two states never differed, so the test compared nothing")
	}
}

// The checker may print the fields of one value in two orders.
func TestAnotherOrderIsNoChange(t *testing.T) {
	p := newProgram(t)
	hegel.Test(t, func(ht *hegel.T) {
		d := draw{ht}
		w := d.world()
		before, after := d.text(w), d.text(w)
		after["goWake"] = before["goWake"]
		if lines := New(p, []map[string]string{before, after}, times).Changes(before, after); len(lines) > 0 {
			ht.Fatalf("a state differs from itself:\n%s", joined(lines))
		}
	}, hegel.WithDatabase(t.TempDir()))
}
