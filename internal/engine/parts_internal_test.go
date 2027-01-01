package engine

import (
	"errors"
	"flag"
	"fmt"
	"go/ast"
	"go/token"
	"math/rand/v2"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"go.kenn.io/go2tla/internal/everystate"
	"go.kenn.io/go2tla/internal/extract"
	"go.kenn.io/go2tla/internal/oneway"
)

// partsWorld is what the programs of the test below change. An item is read
// through a pointer and in loops, and there is never a ghost.
const partsWorld = `package parts

import (
	"sync"

	"go.kenn.io/go2tla"
)

type item struct {
	n  int
	on bool
}

type ghost struct {
	n  int
	on bool
}

type world struct {
	mu       sync.Mutex
	a, b     int
	cap      int
	f, g     bool
	name     string
	p, q     *item
	ghosts   *ghost
	s        struct {
		c int
		f bool
		p *item
	}
	u *struct{ c int }
}

func start() *world {
	w := &world{cap: 2, a: 0, b: 1, name: "GoOneWayValue", p: &item{}, q: &item{on: true}, u: &struct{ c int }{}}
	w.s.p = w.p
	return w
}

// add writes the type of its parameter out again.
func add(u *struct{ c int }, by int) { u.c += by }
`

// partsState holds the fields of the world by the names the source has, and
// those of the two items by their object, which w.p and w.q name.
type partsState map[string]int

func partsStart() partsState {
	return partsState{"w.a": 0, "w.b": 1, "w.cap": 2, "w.f": 0, "w.g": 0, "w.p": 0, "w.q": 1, "item0.n": 0, "item0.on": 0, "item1.n": 0, "item1.on": 1, "w.ghosts": 0, "ghost.n": 1, "ghost.on": 0, "w.s.c": 0, "w.s.f": 0, "w.s.p": 0, "w.u.c": 0}
}

// at gives the key of a field, where x is the object of a loop, and y that of
// a loop in it.
func (s partsState) at(field, object string) string {
	dot := strings.LastIndex(field, ".")
	owner, name := field[:dot], field[dot+1:]
	switch owner {
	case "w.p", "w.q", "w.s.p":
		return fmt.Sprintf("item%d.%s", s[owner], name)
	case "x", "y":
		// A loop in a loop has two objects, "item0 item1".
		x, y, pair := strings.Cut(object, " ")
		if owner == "y" && pair {
			x = y
		}
		if strings.HasPrefix(x, "ghost") {
			x = "ghost" // all ghosts are alike
		}
		return x + "." + name
	}
	return field
}

// ofLoop reports a field of the object of a loop.
func ofLoop(f string) bool { return strings.HasPrefix(f, "x.") || strings.HasPrefix(f, "y.") }

// alike reports two names that may be the same field of one item.
func alike(a, b string) bool {
	last := func(f string) string { return f[strings.LastIndex(f, ".")+1:] }
	return a == b || last(a) == last(b) && (last(a) == "n" || last(a) == "on")
}

// change is one statement: it adds to a number, sets or clears a flag, makes an
// object, or lets w.q trade its item with w.p or w.s.p. A guarded one adds only
// while the number is below the cap, and sets the flag only once w.a is past 5,
// which no state may see.
type change struct {
	field   string
	by      int // 0 sets a flag
	guarded bool
	clears  bool
}

func (c change) String() string {
	text := c.field + " = " + strconv.FormatBool(!c.clears)
	if c.field == "w.ghosts" {
		text = "w.ghosts = &ghost{n: 1}"
	}
	if c.field == "w.p" || c.field == "w.s.p" {
		return c.field + ", w.q = w.q, " + c.field
	}
	if c.field == "w.u.c" && c.by != 0 && !c.guarded {
		return fmt.Sprintf("add(w.u, %d)", c.by)
	}
	switch c.by {
	case 1:
		text = c.field + "++"
	case -1:
		text = c.field + "--"
	case 2:
		text = c.field + " += 2"
	case -2:
		text = c.field + " -= 2"
	}
	if c.guarded && c.by == 0 {
		return "if w.a > 5 {\n" + text + "\n}"
	}
	if c.guarded {
		text = "if " + c.field + " < w.cap {\n" + text + "\n}"
	}
	return text
}

func (c change) run(s partsState) {
	at := s.at(c.field, "")
	switch {
	case c.field == "w.p" || c.field == "w.s.p":
		s[at], s["w.q"] = s["w.q"], s[at]
	case c.guarded && c.by == 0 && s["w.a"] <= 5:
	case c.guarded && c.by != 0 && s[at] >= s["w.cap"]:
	case c.field == "w.ghosts":
		s[at]++
	case c.clears:
		s[at] = 0
	case c.by == 0:
		s[at] = 1
	default:
		s[at] += c.by
	}
}

// callers holds the steps of two callers. A step is what one holds the lock
// for.
type callers [2][][]change

func (p callers) source(i int) string {
	var b strings.Builder
	for c, steps := range p {
		fmt.Fprintf(&b, "\nfunc caller%d%c(w *world) {\n", i, 'A'+c)
		for _, step := range steps {
			b.WriteString("w.mu.Lock()\n")
			for _, s := range step {
				b.WriteString(s.String() + "\n")
			}
			b.WriteString("w.mu.Unlock()\n")
		}
		b.WriteString("}\n")
	}
	return b.String()
}

// states gives every state between two steps, in every order of the callers.
func (p callers) states() []partsState {
	var all []partsState
	seen := map[string]bool{}
	var walk func(s partsState, a, b int)
	walk = func(s partsState, a, b int) {
		if key := fmt.Sprint(s, a, b); seen[key] {
			return
		} else {
			seen[key] = true
		}
		all = append(all, s)
		for c, at := range []int{a, b} {
			if at == len(p[c]) {
				continue
			}
			next := partsState{}
			for k, v := range s {
				next[k] = v
			}
			for _, x := range p[c][at] {
				x.run(next)
			}
			walk(next, a+1-c, b+c)
		}
	}
	walk(partsStart(), 0, 0)
	return all
}

// variants gives the program with one statement left out or run twice.
func (p callers) variants() []callers {
	var all []callers
	for c := range p {
		for i := range p[c] {
			for j := range p[c][i] {
				for _, times := range []int{0, 2} {
					v := callers{slices.Clone(p[0]), slices.Clone(p[1])}
					v[c][i] = slices.Concat(p[c][i][:j], slices.Repeat(p[c][i][j:j+1], times), p[c][i][j+1:])
					all = append(all, v)
				}
			}
		}
	}
	return all
}

// ask is a condition of a rule: two sides and an operator, && and || of two,
// or a negation.
type ask struct {
	op   string
	x, y *ask
	text string
	// from is what a variable of the rule was given, for a condition that is
	// this variable.
	from string
}

// declared gives the variables in the condition.
func (a *ask) declared() string {
	if a == nil {
		return ""
	}
	if a.from != "" {
		return a.text + " := " + a.from + "\n"
	}
	return a.x.declared() + a.y.declared()
}

// watching notes what a rule reads at each place in the states it is run in,
// which places it comes to, and those that made it fail.
type watching struct {
	reads map[*ask]map[string]map[int]bool
	came  map[*ask]bool
	fails map[*ask]bool
	last  *ask
	// objects holds the most objects each loop had, for a loop it came to.
	objects map[*clause]int
}

func (w *watching) value(at *ask, s partsState, side, object string) int {
	if n, ok := map[string]int{"0": 0, "1": 1, "2": 2}[side]; ok {
		return n
	}
	field := s.at(side, object)
	v, ok := s[field]
	if !ok {
		panic("no field " + field)
	}
	if w.reads[at] == nil {
		w.reads[at] = map[string]map[int]bool{}
	}
	if w.reads[at][side] == nil {
		w.reads[at][side] = map[int]bool{}
	}
	w.reads[at][side][v] = true
	return v
}

func (a *ask) is(s partsState, w *watching, object string) bool {
	switch a.op {
	case "&&":
		return a.x.is(s, w, object) && a.y.is(s, w, object)
	case "||":
		return a.x.is(s, w, object) || a.y.is(s, w, object)
	case "!":
		return !a.x.is(s, w, object)
	}
	w.came[a], w.last = true, a
	switch a.op {
	case "name":
		return true
	case "pick":
		x, _, _ := strings.Cut(object, " ")
		return x == fmt.Sprintf("item%d", s[a.x.text])
	case "other":
		x, y, _ := strings.Cut(object, " ")
		return x != y
	}
	x := w.value(a, s, a.x.text, object)
	if a.op == "flag" {
		return x == 1
	}
	y := w.value(a, s, a.y.text, object)
	return map[string]bool{"<": x < y, "<=": x <= y, ">": x > y, ">=": x >= y, "==": x == y, "!=": x != y}[a.op]
}

func (a *ask) String() string {
	switch a.op {
	case "&&", "||":
		return "(" + a.x.String() + " " + a.op + " " + a.y.String() + ")"
	case "!":
		return "!(" + a.x.String() + ")"
	}
	return a.text
}

// clause is a statement of a rule: if cond { return gives }, with an if around
// it, or in a loop over the objects of a type, or in two over every pair of
// them, or with an else that returns too.
type clause struct {
	around, cond, other *ask
	gives, otherGives   bool
	over                string
	pairs               bool
}

type partsRule struct {
	clauses []clause
	end     *ask
}

func (r partsRule) source(i int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "\nfunc rule%d(w *world) bool {\n", i)
	for _, c := range r.clauses {
		b.WriteString(c.around.declared() + c.cond.declared() + c.other.declared())
		text := fmt.Sprintf("if %s {\nreturn %v\n}", c.cond, c.gives)
		if c.other != nil {
			text += fmt.Sprintf(" else if %s {\nreturn %v\n}", c.other, c.otherGives)
		}
		text += "\n"
		if c.around != nil {
			text = fmt.Sprintf("if %s {\n%s}\n", c.around, text)
		}
		if c.pairs {
			text = fmt.Sprintf("for _, y := range go2tla.All[*%s]() {\n%s}\n", c.over, text)
		}
		if c.over != "" {
			text = fmt.Sprintf("for _, x := range go2tla.All[*%s]() {\n%s}\n", c.over, text)
		}
		b.WriteString(text)
	}
	fmt.Fprintf(&b, "%sreturn %s\n}\n", r.end.declared(), r.end)
	return b.String()
}

func (r partsRule) holds(s partsState, w *watching) bool {
	for i := range r.clauses {
		c := &r.clauses[i]
		objects := []string{""}
		switch c.over {
		case "item":
			objects = []string{"item0", "item1"}
		case "ghost":
			objects = nil
			for i := range s["w.ghosts"] {
				objects = append(objects, fmt.Sprintf("ghost%d", i))
			}
		}
		if c.pairs {
			var pairs []string
			for _, x := range objects {
				for _, y := range objects {
					pairs = append(pairs, x+" "+y)
				}
			}
			objects = pairs
		}
		if c.over != "" {
			w.objects[c] = max(w.objects[c], len(objects))
		}
		for _, o := range objects {
			if c.around != nil && !c.around.is(s, w, o) {
				continue
			}
			if c.cond.is(s, w, o) {
				return c.gives
			}
			if c.other != nil && c.other.is(s, w, o) {
				return c.otherGives
			}
		}
	}
	return r.end.is(s, w, "")
}

// run evaluates the rule in every state and notes each condition it fails at.
func (r partsRule) run(states []partsState) (*watching, bool) {
	w := &watching{reads: map[*ask]map[string]map[int]bool{}, came: map[*ask]bool{}, fails: map[*ask]bool{}, objects: map[*clause]int{}}
	holds := true
	for _, s := range states {
		if !r.holds(s, w) {
			holds = false
			w.fails[w.last] = true
		}
	}
	return w, holds
}

type partsWriter struct {
	*rand.Rand
	vars int
}

func (r *partsWriter) pick(of ...string) string { return of[r.IntN(len(of))] }

func (r *partsWriter) program() callers {
	var p callers
	if r.IntN(6) == 0 {
		// An item leaves its place while its count moves, and little else happens
		// that could show it.
		swap, by := change{field: r.pick("w.p", "w.s.p")}, 1+r.IntN(2)
		p[0] = [][]change{{swap, {field: "w.q.n", by: by}}, {{field: "w.q.n", by: -by}, swap}}
		p[1] = [][]change{{{field: r.pick("w.a", "w.s.c", "w.u.c"), by: 1}}}
		return p
	}
	for c := range p {
		for range 1 + r.IntN(2) {
			var step []change
			for range 1 + r.IntN(2) {
				field := r.pick("w.a", "w.a", "w.b", "w.p.n", "w.q.n", "w.s.c", "w.u.c")
				switch r.IntN(8) {
				case 7:
					// w.q has the item of w.p or w.s.p after they trade.
					swap := change{field: r.pick("w.p", "w.s.p")}
					if step = append(step, swap); r.IntN(2) == 0 {
						// The count of an item moves while another one is in its place.
						p[c] = append(p[c], append(step, change{field: "w.q.n", by: 2}))
						step = []change{{field: "w.q.n", by: -2}, swap}
					}
				case 0, 1, 2:
					step = append(step, change{field: field, by: 1}, change{field: field, by: -1})
				case 3:
					step = append(step, change{field: field, by: 1, guarded: true})
				case 4:
					step = append(step, change{field: field, by: 1 + r.IntN(2)})
				case 5:
					step = append(step, change{field: r.pick("w.f", "w.p.on", "w.s.f"), guarded: r.IntN(2) == 0})
				case 6:
					switch r.IntN(4) {
					case 0:
						step = append(step, change{field: "w.ghosts"})
					case 1, 2:
						step = append(step, change{field: r.pick("w.f", "w.p.on", "w.s.f"), clears: true})
					}
				}
			}
			p[c] = append(p[c], step)
		}
	}
	return p
}

func (r *partsWriter) ask(depth int, over string) *ask {
	if depth > 0 && over == "item" && r.IntN(3) == 0 {
		// What a rule asks of the one item that a pointer names.
		to, n := r.pick("w.p", "w.s.p"), &ask{op: r.pick(">", ">=", "=="), x: &ask{text: "x.n"}, y: &ask{text: r.pick("1", "2", "w.cap")}}
		n.text = n.x.text + " " + n.op + " " + n.y.text
		return &ask{op: "&&", x: &ask{op: "pick", x: &ask{text: to}, text: "x == " + to}, y: n}
	}
	if depth > 0 && r.IntN(2) == 0 {
		op := r.pick("&&", "||", "!")
		a := &ask{op: op, x: r.ask(depth-1, over)}
		if op != "!" {
			a.y = r.ask(depth-1, over)
		}
		return a
	}
	numbers, flags := []string{"w.a", "w.b", "w.p.n", "w.s.c", "w.u.c", "w.s.p.n"}, []string{"w.f", "w.g", "w.p.on", "w.s.f"}
	if over != "" {
		numbers, flags = []string{"x.n"}, []string{"x.on"}
	}
	a := &ask{op: "flag", x: &ask{text: r.pick(flags...)}}
	a.text = a.x.text
	switch kind := r.IntN(10); {
	case kind < 3:
	case kind == 3 && over == "":
		a = &ask{op: "name", text: `w.name != ""`}
	case kind == 3 && over == "item":
		to := r.pick("w.p", "w.s.p")
		a = &ask{op: "pick", x: &ask{text: to}, text: "x == " + to}
	default:
		a = &ask{op: r.pick("<", "<=", "<=", ">", ">=", "==", "!="), x: &ask{text: r.pick(numbers...)}, y: &ask{text: r.pick("0", "1", "2", "w.cap", "w.cap", "w.b")}}
		a.text = a.x.text + " " + a.op + " " + a.y.text
	}
	if over == "" && r.IntN(5) == 0 {
		r.vars++
		a.from, a.text = a.text, fmt.Sprintf("v%d", r.vars)
	}
	return a
}

// pair writes the conditions that a loop in a loop asks of two objects, mostly
// after it asked that they are not one.
func (r *partsWriter) pair(over string) *ask {
	all := []*ask{{op: "other", text: "x != y"}}
	if r.IntN(5) == 0 {
		all = nil
	}
	// What they ask is mostly of one of the two, where the first answer hides an
	// object from the second.
	inner := r.IntN(4) > 0
	for range 2 + r.IntN(2) {
		a := r.ask(r.IntN(6)/5, over)
		if inner != (r.IntN(6) == 0) {
			a.turn()
		}
		all = append(all, a)
	}
	cond := all[0]
	for _, a := range all[1:] {
		cond = &ask{op: "&&", x: cond, y: a}
	}
	return cond
}

// turn asks the same of the object of the inner loop.
func (a *ask) turn() {
	if a != nil && a.op != "pick" {
		a.text = strings.ReplaceAll(a.text, "x.", "y.")
		a.x.turn()
		a.y.turn()
	}
}

func (r *partsWriter) rule() partsRule {
	r.vars = 0
	var rule partsRule
	for range r.IntN(3) {
		c := clause{gives: r.IntN(2) == 0, over: r.pick("", "", "item", "item", "ghost")}
		if r.IntN(3) == 0 {
			c.around = r.ask(0, c.over)
		}
		c.cond = r.ask(1, c.over)
		if c.over != "" && r.IntN(3) > 0 {
			// Most rules on pairs forbid something, and ask nothing around it.
			c.pairs, c.cond, c.gives = true, r.pair(c.over), r.IntN(4) == 0
			if r.IntN(4) > 0 {
				c.around = nil
			}
		}
		if c.over == "" && r.IntN(3) == 0 {
			c.other, c.otherGives = r.ask(0, ""), r.IntN(2) == 0
		}
		rule.clauses = append(rule.clauses, c)
	}
	rule.end = r.ask(2, "")
	return rule
}

var (
	partsCount = flag.Int("parts.count", 400, "how many programs with a rule to write")
	partsSeed  = flag.Uint64("parts.seed", 1, "the seed to write them from")

	partsValue = regexp.MustCompile(`([\w.]+)  is (-?\d+|true|false)`)
	partsAt    = regexp.MustCompile(`^R  \S+?\.go:(\d+:\d+)  (.*)$`)
	partsNever = regexp.MustCompile(`\((\d+:\d+)\)`)
	partsPlace = regexp.MustCompile(`\S+\.go:\d+:\d+`)
)

// Each line on a rule has to be true, and a condition it names has to be one
// that could not have failed. The test runs each program itself, in every
// order of the callers, and holds each line to what the rule read there. Then
// it leaves out or repeats one statement at a time. While the values in the
// line are at most one step from what they or their like in another object
// were, no condition it names may make the rule fail: such a rule was at its
// edge, and tested.
func TestANamedPartWasNotPutToTheTest(t *testing.T) {
	count := *partsCount
	if testing.Short() {
		count = min(count, 100)
	}
	r := &partsWriter{Rand: rand.New(rand.NewPCG(*partsSeed, 3))}
	var source strings.Builder
	source.WriteString(partsWorld)
	programs, rules := make([]callers, count), make([]partsRule, count)
	for i := range count {
		// The log speaks after a pass only, so most of the rules have to hold.
		for range 1 + 40*min(r.IntN(8), 1) {
			programs[i], rules[i] = r.program(), r.rule()
			if _, holds := rules[i].run(programs[i].states()); holds {
				break
			}
		}
		source.WriteString(programs[i].source(i) + rules[i].source(i))
	}
	src, at := written(t, source.String())
	_, err := everystate.Find(t.Context(), os.Stderr)
	Report(t, err)
	t.Setenv("TMPDIR", t.TempDir())

	var mu sync.Mutex
	found := map[string]int{}
	note := func(kind string) {
		mu.Lock()
		defer mu.Unlock()
		found[kind]++
	}
	var group sync.WaitGroup
	slots := make(chan bool, 4)
	for i := range count {
		group.Go(func() {
			slots <- true
			defer func() { <-slots }()
			s := oneRule{scenario{
				src: src, setup: at("start"), rules: []extract.GoRule{{Name: "R", Func: at(fmt.Sprintf("rule%d", i))}},
				actors: []extract.Actor{{Name: "a", Func: at(fmt.Sprintf("caller%dA", i))}, {Name: "b", Func: at(fmt.Sprintf("caller%dB", i))}},
			}}
			var seen oneway.Report
			err := checkScenario(t.Context(), s, "", []Option{OneWay(&seen)})
			text := programs[i].source(i) + rules[i].source(i)
			ran, holds := rules[i].run(programs[i].states())
			v, violated := errors.AsType[*Violation](err)
			broken := violated && v.Name == "R" && (v.Status == "invariant" || v.Status == "invariant-init")
			if holds && err != nil || !holds && !broken {
				t.Errorf("the rule holds: %v, and the check says %v\n%s", holds, err, text)
				return
			}
			if seen.Defect != "" || seen.Unread {
				t.Errorf("the log failed: %+v\n%s", seen, text)
				return
			}
			if !holds {
				note("broken")
				return
			}
			if len(seen.Rules) == 0 {
				note("silent")
			}
			judge := partsJudge{callers: programs[i], rule: rules[i], ran: ran, states: programs[i].states(), note: note}
			judge.locate(src.fset, at(fmt.Sprintf("rule%d", i)))
			for _, u := range seen.Rules {
				for _, place := range u.Places {
					if why := judge.wrong(u.Cause, place); why != "" {
						t.Errorf("%s\n%s\n%s\n%s", why, u.Cause, place, text)
					}
				}
			}
		})
	}
	group.Wait()
	t.Log(found)
	for _, kind := range []string{"broken", "silent", "counts", "nobody", "empty", "read", "never came to"} {
		if found[kind] == 0 {
			t.Errorf("no rule was %q, so the test says nothing of those: %v", kind, found)
		}
	}
}

// partsJudge holds each line to a program and its rule.
type partsJudge struct {
	callers callers
	rule    partsRule
	ran     *watching
	states  []partsState
	note    func(string)
	// places holds the conditions at a place of the source. One of several
	// operands starts where its first does.
	places map[string][][]*ask
	loops  map[string]*clause
	// picks is set for a rule that picks an item that is always the same one, and
	// ghosts holds what it asks of a ghost.
	picks  bool
	ghosts map[*ask]bool
}

// locate finds the places of the conditions, which the source has in the order
// of the rule.
func (j *partsJudge) locate(fset *token.FileSet, rule ast.Node) {
	j.ghosts = map[*ask]bool{}
	var asks []*ask
	var leaves func(a *ask)
	leaves = func(a *ask) {
		switch {
		case a == nil:
		case a.op == "&&" || a.op == "||" || a.op == "!":
			leaves(a.x)
			leaves(a.y)
		default:
			asks = append(asks, a)
		}
	}
	var over []*clause
	for i := range j.rule.clauses {
		c := &j.rule.clauses[i]
		if c.over != "" {
			over = append(over, c)
		}
		if c.pairs {
			over = append(over, c)
		}
		from := len(asks)
		leaves(c.around)
		leaves(c.cond)
		leaves(c.other)
		for _, a := range asks[from:] {
			j.picks = j.picks || a.op == "pick" && !slices.ContainsFunc(j.states, func(s partsState) bool { return s[a.x.text] != j.states[0][a.x.text] })
			j.ghosts[a] = c.over == "ghost"
		}
	}
	leaves(j.rule.end)
	at := func(n ast.Node) string {
		p := fset.Position(n.Pos())
		return fmt.Sprintf("%d:%d", p.Line, p.Column)
	}
	j.places, j.loops = map[string][][]*ask{}, map[string]*clause{}
	var place func(e ast.Expr) []*ask
	place = func(e ast.Expr) []*ask {
		var under []*ask
		switch x := e.(type) {
		case *ast.ParenExpr:
			return place(x.X)
		case *ast.UnaryExpr:
			return place(x.X)
		case *ast.BinaryExpr:
			if x.Op == token.LAND || x.Op == token.LOR {
				under = slices.Concat(place(x.X), place(x.Y))
			}
		}
		if under == nil {
			under, asks = asks[:1:1], asks[1:]
		}
		j.places[at(e)] = append(j.places[at(e)], under)
		return under
	}
	ast.Inspect(rule, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.IfStmt:
			place(x.Cond)
		case *ast.ReturnStmt:
			if id, ok := x.Results[0].(*ast.Ident); !ok || id.Name != "true" && id.Name != "false" {
				place(x.Results[0])
			}
		case *ast.RangeStmt:
			j.loops[at(x.X)], over = over[0], over[1:]
		}
		return true
	})
	if len(asks) != 0 || len(over) != 0 {
		panic("the source of the rule has other conditions")
	}
}

// wrong gives what is wrong with a line, or "".
func (j *partsJudge) wrong(cause, line string) string {
	m := partsAt.FindStringSubmatch(line)
	if m == nil {
		return "no place in the line"
	}
	var missing []*ask
	if after, ok := strings.CutPrefix(m[2], "never came to  "); ok {
		j.note("never came to")
		for _, p := range partsNever.FindAllStringSubmatch(after, -1) {
			at := j.places[p[1]]
			if len(at) == 0 {
				return "no condition at " + p[1]
			}
			missing = append(missing, at[0][0])
		}
		if len(missing) == 0 {
			return "no condition that the rule never came to"
		}
	}
	for _, a := range missing {
		if j.ran.came[a] {
			return "the rule came to " + a.text
		}
	}
	if strings.Contains(cause, "is empty") {
		j.note("empty")
		loop := j.loops[m[1]]
		if most, came := j.ran.objects[loop]; loop == nil || !came || most > 0 {
			return "the loop is not empty"
		}
		for _, s := range j.states {
			if loop.over != "ghost" || s["w.ghosts"] > 0 {
				return "there is an object in some state"
			}
		}
		return ""
	}
	values := map[string]int{}
	for _, v := range partsValue.FindAllStringSubmatch(cause, -1) {
		n, ok := map[string]int{"true": 1, "false": 0}[v[2]]
		if !ok {
			fmt.Sscan(v[2], &n)
		}
		values[v[1]] = n
	}
	var why string
	for _, asks := range j.places[m[1]] {
		if why = j.atPlace(cause, values, asks, missing); why == "" {
			break
		}
	}
	if len(j.places[m[1]]) == 0 {
		return "no condition at " + m[1]
	}
	if why == "" && len(missing) == 0 {
		j.note("read")
	}
	return why
}

// had gives the values a field has in the states, in any object that the rule
// may have in its place after one mistake.
func (j *partsJudge) had(field string) []int {
	var all []int
	for _, s := range j.states {
		for _, o := range []string{"item0", "item1", "ghost"} {
			f := field
			if alike(field, "x.n") || alike(field, "x.on") {
				f = "x" + field[strings.LastIndex(field, "."):]
			}
			all = append(all, s[s.at(f, o)])
		}
	}
	slices.Sort(all)
	return slices.Compact(all)
}

// atPlace judges a line for the operands at its place.
func (j *partsJudge) atPlace(cause string, values map[string]int, asks, missing []*ask) string {
	counts := strings.Contains(cause, "though the code writes")
	for field, is := range values {
		read := map[int]bool{}
		for _, a := range asks {
			for v := range j.ran.reads[a][field] {
				read[v] = true
			}
		}
		if len(read) != 1 || !read[is] {
			return fmt.Sprintf("the rule read %v for %s", read, field)
		}
		writes, adds := false, false
		for _, steps := range j.callers {
			for _, c := range slices.Concat(steps...) {
				same := alike(c.field, field)
				writes, adds = writes || same, adds || same && c.by != 0
			}
		}
		if !counts && writes {
			return "a caller sets " + field
		}
		if counts && (!adds || !partsPlace.MatchString(cause)) {
			return "no caller writes " + field
		}
		// No condition in front hides a state with another value.
		objects := []string{""}
		if ofLoop(field) {
			if objects = []string{"item0", "item1"}; j.picks || j.ghosts[asks[0]] {
				continue // it asks for one of them, or for a ghost
			}
		}
		for _, s := range j.states {
			for _, o := range objects {
				if v := s[s.at(field, o)]; v != is {
					return fmt.Sprintf("%s is %d in some state", field, v)
				}
			}
		}
	}
	if !counts {
		j.note("nobody")
		return ""
	}
	j.note("counts")
	// A count that is not 0 brings the rule past n == 0, which the line says. By
	// an order it has to take more than one step.
	ordered := !slices.ContainsFunc(asks, func(a *ask) bool { return a.op == "==" || a.op == "!=" })
	for _, v := range j.callers.variants() {
		broken, _ := j.rule.run(v.states())
		near := true
		for field := range values {
			for _, a := range asks {
				for now := range broken.reads[a][field] {
					near = near && slices.ContainsFunc(j.had(field), func(was int) bool { return was-1 <= now && now <= was+1 })
				}
			}
		}
		if near && len(missing) == 0 && broken.fails[asks[0]] {
			return fmt.Sprintf("one statement more or less makes the rule fail at %s:\n%s", asks[0].text, v.source(0))
		}
		if near && ordered && slices.ContainsFunc(missing, func(a *ask) bool { return broken.came[a] }) {
			return "one statement more or less brings the rule to what it never came to:\n" + v.source(0)
		}
	}
	return ""
}
