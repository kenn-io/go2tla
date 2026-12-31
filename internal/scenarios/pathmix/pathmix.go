// Package pathmix compares the text of a counterexample with Go. A twin of each
// program runs in Go and notes which line changed which place, and the text may
// name no other line. gen writes the programs and their twins.
package pathmix

import (
	"cmp"
	"fmt"
	"iter"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

type inner struct{ x, y int }

type desk struct {
	mu           sync.Mutex
	own          sync.RWMutex
	base, n, sum int
	ok, open     bool
	name         string
	in           inner
	named, other map[string]int
	ids          map[int]int
	list         []int
	rows         map[string][]int
	starts, ends time.Time
	seen         time.Time
	left, right  chan int
	// last is the caller that had mu last, and before the one before it.
	last, before int
}

func newDesk() *desk {
	d := &desk{left: make(chan int), right: make(chan int), base: 1, named: map[string]int{}, other: map[string]int{"a": 0}, ids: map[int]int{}, list: []int{0, 3}, rows: map[string][]int{"a": {1, 2, 3}}, starts: time.Unix(100, 0), ends: time.Unix(200, 0)}
	close(d.left)
	close(d.right)
	return d
}

// pair is a program: what its two callers run, and their twins.
type pair struct {
	run, with      func(*desk)
	seen, seenWith func(*desk, *watch)
}

// watch notes, for each step of a run, what the desk held after each line, the
// values the lines gave to variables, and the calls the step ended in.
type watch struct {
	d     *desk
	steps []noted
	// caller is the one that runs now.
	*caller
	callers map[string]*caller
	made    int
	// held has the values of the variables that the calls have now, each under
	// its caller and its name, and past has what those of ended blocks had last.
	held, past map[string]given
	// orders counts the loops that could take a map in more than one order.
	orders int
	// choices says which way the run takes where Go may take any, and ways how
	// many there were at each choice so far.
	choices, ways []int
	// arrays has each array a slice of the desk had, as far as one reached.
	arrays [][]int
}

// caller is one of the two that run.
type caller struct {
	name  string
	calls []call
	next  func() (struct{}, bool)
	yield func(struct{}) bool
	stop  func()
	// done is set where the caller has returned, and stopped where the test ends
	// it before that.
	done, stopped bool
}

type noted struct {
	// held has what the variables had where the step began, and kept where it
	// ended.
	held, kept map[string]given
	// past has the last values of variables whose block had ended by then.
	past map[string]given
	// calls has the numbers of the calls the caller is in after it.
	calls []int
	// before and after are the desk's places where the step began and after each
	// line, and vars what a line gave a variable.
	before map[string]string
	after  []look
	vars   []given
	// entered has the calls the step made and did not leave.
	entered []string
}

type look struct {
	line   int
	places map[string]string
}

type given struct {
	name, value string
	line, call  int
	// made says that the line made the variable, in an object of its own.
	made bool
}

// call is one run of a function. step is the one that entered it.
type call struct {
	name         string
	number, step int
}

func watching(d *desk, choices []int) *watch {
	w := &watch{d: d, choices: choices, callers: map[string]*caller{}, held: map[string]given{}, past: map[string]given{}}
	w.begins()
	return w
}

// begins opens the notes of the next step.
func (w *watch) begins() {
	w.steps = append(w.steps, noted{before: w.d.places(w), held: maps.Clone(w.held), past: maps.Clone(w.past)})
}

// starts runs a caller up to the first operation it may wait at. All do that in
// the first step.
func (w *watch) starts(name string, run func(*desk, *watch)) {
	c := &caller{name: name, calls: []call{{name: "run", number: -len(w.callers)}}}
	c.next, c.stop = iter.Pull(func(yield func(struct{}) bool) {
		defer func() {
			if why := recover(); why != nil && why != any(halted{}) && !c.stopped {
				panic(why)
			}
		}()
		c.yield = yield
		run(w.d, w)
		c.done = true
	})
	w.callers[name] = c
	w.runs(c)
}

// takes has a caller take the next step, and says whether it could.
func (w *watch) takes(name string) bool {
	c := w.callers[name]
	if c == nil || c.done {
		return false
	}
	w.begins()
	return w.runs(c)
}

func (w *watch) runs(c *caller) bool {
	w.caller = c
	if _, waits := c.next(); !waits && !c.done {
		return false
	}
	step := w.last()
	step.kept = maps.Clone(w.held)
	for _, c := range w.calls {
		step.calls = append(step.calls, c.number)
	}
	for _, c := range w.calls[1:] {
		if c.step == len(w.steps) {
			step.entered = append(step.entered, c.name)
		}
	}
	return true
}

func (w *watch) last() *noted { return &w.steps[len(w.steps)-1] }

// halted ends a run that is not the one the check took.
type halted struct{}

// step stops the caller before the operation its next step starts at.
func (w *watch) step() {
	if !w.yield(struct{}{}) {
		panic(halted{})
	}
}

// has says that the caller got a lock.
func (w *watch) has(lock bool) {
	if !lock {
		panic(halted{})
	}
}

// stop ends the callers that have not returned.
func (w *watch) stop() {
	for _, c := range w.callers {
		w.caller, c.stopped = c, true
		c.stop()
	}
}

// choose takes one of n ways.
func (w *watch) choose(n int) int {
	at := len(w.ways)
	w.ways = append(w.ways, n)
	if at < len(w.choices) {
		return w.choices[at]
	}
	return 0
}

// following gives the choices of the run after this one, or nil after the last.
func (w *watch) following() []int {
	next := append(slices.Clone(w.choices), make([]int, max(0, len(w.ways)-len(w.choices)))...)
	for i := len(w.ways) - 1; i >= 0; i-- {
		if next[i]++; next[i] < w.ways[i] {
			return next[:i+1]
		}
	}
	return nil
}

// order gives the keys of a map in some order.
func order[K cmp.Ordered](w *watch, m map[K]int) (keys []K) {
	left := slices.Sorted(maps.Keys(m))
	if len(left) > 1 {
		w.orders++
	}
	for len(left) > 0 {
		i := w.choose(len(left))
		keys, left = append(keys, left[i]), slices.Delete(left, i, i+1)
	}
	return keys
}

func (w *watch) enter(name string) {
	w.made++
	w.calls = append(w.calls, call{name, w.made, len(w.steps)})
}

func (w *watch) leave() {
	for _, of := range []map[string]given{w.held, w.past} {
		maps.DeleteFunc(of, func(_ string, g given) bool { return g.call == w.calls[len(w.calls)-1].number })
	}
	w.calls = w.calls[:len(w.calls)-1]
}

// at notes what the desk holds after a line.
func (w *watch) at(line int) {
	w.last().after = append(w.last().after, look{line, w.d.places(w)})
}

// set notes that a line gave a variable a value.
func (w *watch) set(line int, name string, value any) {
	name = w.name + " " + name
	g := given{name, show(value), line, w.calls[len(w.calls)-1].number, false}
	w.last().vars = append(w.last().vars, g)
	w.held[name] = g
}

// makes is set for a line that makes a variable which code shares by its place.
func (w *watch) makes(line int, name string, value any) {
	w.set(line, name, value)
	vars := w.last().vars
	vars[len(vars)-1].made = true
}

// gone notes the end of a block that declares variables.
func (w *watch) gone(names ...string) {
	for _, name := range names {
		name = w.name + " " + name
		if had, ok := w.held[name]; ok {
			w.past[name] = had
		}
		delete(w.held, name)
	}
}

func show(value any) string {
	if text, ok := value.(string); ok {
		return strconv.Quote(text)
	}
	return fmt.Sprint(value)
}

// array gives the number of the array a slice has, and "" for none.
func (w *watch) array(list []int) string {
	if cap(list) == 0 {
		return ""
	}
	i := slices.IndexFunc(w.arrays, func(a []int) bool { return &a[:1][0] == &list[:1][0] })
	switch {
	case i < 0:
		i = len(w.arrays)
		w.arrays = append(w.arrays, list)
	case len(list) > len(w.arrays[i]):
		w.arrays[i] = list
	}
	return strconv.Itoa(i)
}

// places lists what a desk holds, each part under the name and in the form it
// has in the text. A name with a # says which array a slice has, and one that
// starts with it is an element of an array.
func (d *desk) places(w *watch) map[string]string {
	fields := func(x, y int) string {
		var parts []string
		if x != 0 {
			parts = append(parts, "x: "+strconv.Itoa(x))
		}
		if y != 0 {
			parts = append(parts, "y: "+strconv.Itoa(y))
		}
		return "{" + strings.Join(parts, ", ") + "}"
	}
	all := map[string]string{
		"desk.n": show(d.n), "desk.sum": show(d.sum), "desk.ok": show(d.ok), "desk.open": show(d.open), "desk.name": show(d.name),
		"desk.in": fields(d.in.x, d.in.y), "desk.in.x": show(d.in.x), "desk.in.y": show(d.in.y), "desk.seen": show(d.seen.UnixNano()),
		"desk.last": show(d.last), "desk.before": show(d.before),
	}
	for name, m := range map[string]map[string]int{"desk.named": d.named, "desk.other": d.other} {
		for key, n := range m {
			all[fmt.Sprintf("%s[%q]", name, key)] = show(n)
		}
	}
	for key, n := range d.ids {
		all[fmt.Sprintf("desk.ids[%d]", key)] = show(n)
	}
	for name, list := range map[string][]int{"desk.list": d.list, `desk.rows["a"]`: d.rows["a"]} {
		all[name], all[name+"#"] = elements(list), fmt.Sprintf("%s %d", w.array(list), len(list))
		for i, n := range list {
			all[fmt.Sprintf("%s[%d]", name, i)] = show(n)
		}
	}
	for a, list := range w.arrays {
		for i, n := range list {
			all[fmt.Sprintf("#%d[%d]", a, i)] = show(n)
		}
	}
	return all
}

// elements writes a slice as the text does, with a run of zeros as a count.
func elements(list []int) string {
	if list == nil {
		return "nil"
	}
	var parts []string
	for i := 0; i < len(list); {
		run := i
		for run < len(list) && list[run] == 0 {
			run++
		}
		if run-i > 3 {
			parts, i = append(parts, strconv.Itoa(run-i)+" zeros"), run
			continue
		}
		parts, i = append(parts, strconv.Itoa(list[i])), i+1
	}
	return "[" + strings.Join(parts, ", ") + "]"
}
