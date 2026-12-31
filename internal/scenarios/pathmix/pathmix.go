// Package pathmix compares the text of a counterexample with Go. A twin of each
// program runs in Go and notes which line changed which place, and the text may
// name no other line. gen writes the programs and their twins.
package pathmix

import (
	"fmt"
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
}

func newDesk() *desk {
	return &desk{base: 1, named: map[string]int{}, other: map[string]int{"a": 0}, ids: map[int]int{}, list: []int{0, 3}, rows: map[string][]int{"a": {1, 2, 3}}, starts: time.Unix(100, 0), ends: time.Unix(200, 0)}
}

// watch notes, for each step of a run, what the desk held after each line, the
// values the lines gave to variables, and the calls the step ended in.
type watch struct {
	calls []call
	made  int
	steps []noted
}

type noted struct {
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
}

// call is one run of a function. step is the one that entered it.
type call struct {
	name         string
	number, step int
}

func watching(d *desk) *watch {
	return &watch{calls: []call{{name: "run"}}, steps: []noted{{before: d.places()}}}
}

func (w *watch) last() *noted { return &w.steps[len(w.steps)-1] }

// step begins the next step, before the operation it starts at.
func (w *watch) step() {
	step := w.last()
	for _, c := range w.calls[1:] {
		if c.step == len(w.steps) {
			step.entered = append(step.entered, c.name)
		}
	}
	now := step.before
	if len(step.after) > 0 {
		now = step.after[len(step.after)-1].places
	}
	w.steps = append(w.steps, noted{before: now})
}

func (w *watch) enter(name string) {
	w.made++
	w.calls = append(w.calls, call{name, w.made, len(w.steps)})
}

func (w *watch) leave() { w.calls = w.calls[:len(w.calls)-1] }

// at notes what the desk holds after a line.
func (w *watch) at(line int, d *desk) {
	w.last().after = append(w.last().after, look{line, d.places()})
}

// set notes that a line gave a variable a value.
func (w *watch) set(line int, name string, value any) {
	w.last().vars = append(w.last().vars, given{name, show(value), line, w.calls[len(w.calls)-1].number})
}

func show(value any) string {
	if text, ok := value.(string); ok {
		return strconv.Quote(text)
	}
	return fmt.Sprint(value)
}

// places lists what a desk holds, each part under the name and in the form it
// has in the text. A name with a # says which array a slice has.
func (d *desk) places() map[string]string {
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
		all[name], all[name+"#"] = elements(list), fmt.Sprintf("%p %d", list, len(list))
		for i, n := range list {
			all[fmt.Sprintf("%s[%d]", name, i)] = show(n)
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
