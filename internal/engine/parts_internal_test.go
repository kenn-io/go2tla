package engine

import (
	"flag"
	"fmt"
	"math/rand/v2"
	"os"
	"regexp"
	"slices"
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
}

func start() *world { return &world{cap: 2, a: 0, b: 1, name: "GoOneWayValue", p: &item{}, q: &item{n: 1}} }
`

// partsState holds the fields of the world by the names the source has.
type partsState map[string]int

func partsStart() partsState {
	return partsState{"w.a": 0, "w.b": 1, "w.cap": 2, "w.f": 0, "w.g": 0, "w.p.n": 0, "w.p.on": 0, "w.q.n": 1, "w.q.on": 0}
}

// change is one statement: it adds to a number or sets a flag. A guarded one
// adds only while the number is below the cap, and sets the flag only once
// w.a is past 5, which no state may see.
type change struct {
	field   string
	by      int // 0 sets a flag
	guarded bool
}

func (c change) String() string {
	text := c.field + " = true"
	switch c.by {
	case 1:
		text = c.field + "++"
	case -1:
		text = c.field + "--"
	case 2:
		text = c.field + " += 2"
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
	switch {
	case c.guarded && c.by == 0 && s["w.a"] <= 5:
	case c.guarded && c.by != 0 && s[c.field] >= s["w.cap"]:
	case c.by == 0:
		s[c.field] = 1
	default:
		s[c.field] += c.by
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

// watching notes what a rule reads and comes to in the states it is run in,
// and the condition that made it fail.
type watching struct {
	reads map[string]map[int]bool
	came  map[string]bool
	last  string
	fails map[string]bool
}

func (w *watching) value(s partsState, side, object string) int {
	if n, ok := map[string]int{"0": 0, "1": 1, "2": 2}[side]; ok {
		return n
	}
	field := side
	if object != "" {
		field = strings.Replace(side, "x.", object+".", 1)
	}
	v, ok := s[field]
	if !ok {
		panic("no field " + field)
	}
	if w.reads[side] == nil {
		w.reads[side] = map[int]bool{}
	}
	w.reads[side][v] = true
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
	w.came[a.text], w.last = true, a.text
	if a.op == "name" {
		return true
	}
	x := w.value(s, a.x.text, object)
	if a.op == "flag" {
		if a.from != "" {
			// The log may call the flag by the variable. It may not for a
			// comparison, which is no value of the program.
			if w.reads[a.text] == nil {
				w.reads[a.text] = map[int]bool{}
			}
			w.reads[a.text][x] = true
		}
		return x == 1
	}
	y := w.value(s, a.y.text, object)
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
// it, or in a loop over the objects of a type, or with an else that returns
// too.
type clause struct {
	around, cond, other *ask
	gives, otherGives   bool
	over                string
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
		if c.over != "" {
			text = fmt.Sprintf("for _, x := range go2tla.All[*%s]() {\n%s}\n", c.over, text)
		}
		b.WriteString(text)
	}
	fmt.Fprintf(&b, "%sreturn %s\n}\n", r.end.declared(), r.end)
	return b.String()
}

func (r partsRule) holds(s partsState, w *watching) bool {
	for _, c := range r.clauses {
		objects := []string{""}
		switch c.over {
		case "item":
			objects = []string{"w.p", "w.q"}
		case "ghost":
			objects = nil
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
	w := &watching{reads: map[string]map[int]bool{}, came: map[string]bool{}, fails: map[string]bool{}}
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
	// asked keeps a rule from having one condition twice, since a line of the
	// log names one by its text.
	asked map[string]bool
}

func (r *partsWriter) pick(of ...string) string { return of[r.IntN(len(of))] }

func (r *partsWriter) program() callers {
	var p callers
	for c := range p {
		for range 1 + r.IntN(2) {
			var step []change
			for range 1 + r.IntN(2) {
				field := r.pick("w.a", "w.a", "w.b", "w.p.n", "w.q.n")
				switch r.IntN(7) {
				case 0, 1, 2:
					step = append(step, change{field: field, by: 1}, change{field: field, by: -1})
				case 3:
					step = append(step, change{field: field, by: 1, guarded: true})
				case 4:
					step = append(step, change{field: field, by: 1 + r.IntN(2)})
				case 5:
					step = append(step, change{field: r.pick("w.f", "w.p.on"), guarded: r.IntN(2) == 0})
				}
			}
			p[c] = append(p[c], step)
		}
	}
	return p
}

func (r *partsWriter) ask(depth int, over string) *ask {
	if depth > 0 && r.IntN(2) == 0 {
		op := r.pick("&&", "||", "!")
		a := &ask{op: op, x: r.ask(depth-1, over)}
		if op != "!" {
			a.y = r.ask(depth-1, over)
		}
		return a
	}
	for {
		numbers, flags := []string{"w.a", "w.b", "w.p.n"}, []string{"w.f", "w.g", "w.p.on"}
		if over != "" {
			numbers, flags = []string{"x.n"}, []string{"x.on"}
		}
		a := &ask{op: "flag", x: &ask{text: r.pick(flags...)}}
		a.text = a.x.text
		switch kind := r.IntN(10); {
		case kind < 3:
		case kind == 3 && over == "":
			a = &ask{op: "name", text: `w.name != ""`}
		default:
			a = &ask{op: r.pick("<", "<=", "<=", ">", ">=", "==", "!="), x: &ask{text: r.pick(numbers...)}, y: &ask{text: r.pick("0", "1", "2", "w.cap", "w.cap", "w.b")}}
			a.text = a.x.text + " " + a.op + " " + a.y.text
		}
		if !r.asked[a.text] {
			r.asked[a.text] = true
			if over == "" && r.IntN(5) == 0 {
				a.from, a.text = a.text, fmt.Sprintf("v%d", len(r.asked))
			}
			return a
		}
	}
}

func (r *partsWriter) rule() partsRule {
	r.asked = map[string]bool{}
	var rule partsRule
	for range r.IntN(3) {
		c := clause{gives: r.IntN(2) == 0, over: r.pick("", "", "item", "ghost")}
		if r.IntN(3) == 0 {
			c.around = r.ask(0, c.over)
		}
		c.cond = r.ask(1, c.over)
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
	partsNever = regexp.MustCompile(`([\w.]+)  is never (true|false)`)
	partsPlace = regexp.MustCompile(`\S+\.go:\d+:\d+`)
)

// Each line on a rule has to be true, and a condition it names has to be one
// that could not have failed. The test runs each program itself, in every
// order of the callers, and holds each line to what the rule read there. Then
// it leaves out or repeats one statement at a time. While the values in the
// line are at most one step from what they were, no condition it names may
// make the rule fail: such a rule was at its edge, and tested.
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
			if holds != (err == nil) {
				t.Errorf("the rule holds: %v, and the check says %v\n%s", holds, err, text)
				return
			}
			if !holds {
				note("broken")
				return
			}
			if len(seen.Rules) == 0 {
				note("silent")
			}
			for _, line := range seen.Rules {
				if why := partsJudge(line, programs[i], rules[i], ran, note); why != "" {
					t.Errorf("%s\n%s\n%s", why, line, text)
				}
			}
		})
	}
	group.Wait()
	t.Log(found)
	for _, kind := range []string{"broken", "silent", "counts", "nobody", "flag", "empty", "read", "never came to"} {
		if found[kind] == 0 {
			t.Errorf("no rule was %q, so the test says nothing of those: %v", kind, found)
		}
	}
}

// partsJudge gives what is wrong with a line, or "".
func partsJudge(line string, p callers, r partsRule, ran *watching, note func(string)) string {
	cause, named, ok := strings.Cut(line, ":  R")
	if !ok {
		return "no rule in the line"
	}
	values := map[string]int{}
	for _, m := range partsValue.FindAllStringSubmatch(cause, -1) {
		v, ok := map[string]int{"true": 1, "false": 0}[m[2]]
		if !ok {
			fmt.Sscan(m[2], &v)
		}
		values[m[1]] = v
		if read := ran.reads[m[1]]; len(read) != 1 || !read[v] {
			return fmt.Sprintf("the rule read %v for %s", read, m[1])
		}
		writes, adds := false, false
		for _, steps := range p {
			for _, c := range slices.Concat(steps...) {
				same := c.field == m[1] || strings.HasPrefix(m[1], "x.") && c.field[3:] == m[1][1:]
				writes, adds = writes || same, adds || same && c.by != 0
			}
		}
		if strings.Contains(cause, "no caller sets") && writes {
			return "a caller sets " + m[1]
		}
		if strings.Contains(cause, "though the code writes") && (!adds || !partsPlace.MatchString(cause)) {
			return "no caller writes " + m[1]
		}
	}
	if m := partsNever.FindStringSubmatch(cause); m != nil {
		note("flag")
		if read := ran.reads[m[1]]; len(read) != 1 || read[1] == (m[2] == "true") {
			return fmt.Sprintf("the rule read %v for %s", read, m[1])
		}
	}
	switch {
	case strings.Contains(cause, "always empty"):
		note("empty")
	case strings.Contains(cause, "no caller sets"):
		note("nobody")
	case strings.Contains(cause, "though the code writes"):
		note("counts")
	}
	came, never, _ := strings.Cut(named, " never came to  ")
	var parts []string
	if came = strings.TrimSpace(came); came != "" {
		note("read")
		parts = strings.Split(strings.Trim(came, "()"), ", ")
		for _, part := range parts {
			if !ran.came[part] {
				return "the rule never came to " + part
			}
		}
	}
	if never != "" {
		note("never came to")
		for _, part := range strings.Split(never, ", ") {
			if ran.came[part] {
				return "the rule came to " + part
			}
		}
	}
	for _, v := range p.variants() {
		broken, holds := r.run(v.states())
		if holds {
			continue
		}
		near := true
		for field, was := range values {
			for now := range broken.reads[field] {
				near = near && was-1 <= now && now <= was+1
			}
		}
		for _, part := range parts {
			if near && broken.fails[part] {
				return fmt.Sprintf("one statement more or less makes the rule fail at %s:\n%s", part, v.source(0))
			}
		}
	}
	return ""
}
