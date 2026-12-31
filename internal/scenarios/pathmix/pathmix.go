// Package pathmix compares the text of a counterexample with Go. A twin of each
// program runs in Go and notes which line changed which place, and the text may
// name no other line. gen writes the programs and their twins.
package pathmix

import (
	"fmt"
	"sync"
	"time"
)

type inner struct{ x, y int }

type desk struct {
	mu           sync.Mutex
	base, n, sum int
	ok, open     bool
	name         string
	in           inner
	named, other map[string]int
	ids          map[int]int
	list         []int
	starts, ends time.Time
	seen         time.Time
}

func newDesk() *desk {
	return &desk{base: 1, named: map[string]int{}, other: map[string]int{"a": 0}, ids: map[int]int{}, list: []int{0, 3}, starts: time.Unix(100, 0), ends: time.Unix(200, 0)}
}

// watch notes, for each step of a run, the lines that changed a place of the
// desk and those that gave a variable a value, in their order.
type watch struct {
	now   map[string]string
	steps []noted
}

type noted struct {
	before map[string]string
	places []change
	vars   []change
}

type change struct {
	name, value string
	line        int
}

func watching(d *desk) *watch { return &watch{now: d.places(), steps: []noted{{before: d.places()}}} }

// step begins the next step, before the operation it starts at.
func (w *watch) step() { w.steps = append(w.steps, noted{before: w.now}) }

// at notes what a line did to the desk.
func (w *watch) at(line int, d *desk) {
	step, now := &w.steps[len(w.steps)-1], d.places()
	for place, value := range now {
		if old, ok := w.now[place]; !ok || old != value {
			step.places = append(step.places, change{place, value, line})
		}
	}
	for place := range w.now {
		if _, ok := now[place]; !ok {
			step.places = append(step.places, change{place, "", line})
		}
	}
	w.now = now
}

// assigned notes a line that wrote a place, whatever it held.
func (w *watch) assigned(line int, place string) {
	step := &w.steps[len(w.steps)-1]
	step.places = append(step.places, change{place, "", line})
}

// set notes that a line gave a variable a value.
func (w *watch) set(line int, name string, value any) {
	step := &w.steps[len(w.steps)-1]
	step.vars = append(step.vars, change{name, fmt.Sprintf("%#v", value), line})
}

// places lists what a desk holds, each part under its name in the text.
func (d *desk) places() map[string]string {
	all := map[string]string{
		"desk.n": fmt.Sprint(d.n), "desk.sum": fmt.Sprint(d.sum), "desk.ok": fmt.Sprint(d.ok), "desk.open": fmt.Sprint(d.open),
		"desk.name": fmt.Sprintf("%q", d.name), "desk.in.x": fmt.Sprint(d.in.x), "desk.in.y": fmt.Sprint(d.in.y),
	}
	for key, n := range d.named {
		all[fmt.Sprintf("desk.named[%q]", key)] = fmt.Sprint(n)
	}
	for key, n := range d.other {
		all[fmt.Sprintf("desk.other[%q]", key)] = fmt.Sprint(n)
	}
	for key, n := range d.ids {
		all[fmt.Sprintf("desk.ids[%d]", key)] = fmt.Sprint(n)
	}
	for i, n := range d.list {
		all[fmt.Sprintf("desk.list[%d]", i)] = fmt.Sprint(n)
	}
	return all
}
