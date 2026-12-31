package pathmix

import (
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"go.kenn.io/go2tla"
)

var (
	placed   = regexp.MustCompile(`^(.*?)(?:  \((?:programs\.go:([\d, .]+)|(line not known))\))?$`)
	variable = regexp.MustCompile(`^(?:([AB]'s (?:v\d+|by))(?: in [\w.]+)?|(?:new )?(variable (?:v\d+|by))(?:#[\w.]+)?)(: | = | is )(.*)$`)
	place    = regexp.MustCompile(`^(desk(?:\.\w+)+(?:\[[^\]]*\]){0,2})(?: \(\[\]int[^)]*\))?(: | = | deleted, was )(.*)$`)
	fresh    = regexp.MustCompile(`^new \[\]int\S* (\[.*\])$`)
	inSlice  = regexp.MustCompile(`^(desk\.list|desk\.rows\["a"\])\[(\d+)\]$`)
	// part is a slice whose elements the text does not show, as the step wrote to
	// some of them later, and hasArray says which array one had before.
	part     = regexp.MustCompile(`^(\[\]int\S*?)\[(\d+):(\d+)\]$`)
	hasArray = regexp.MustCompile(` of (\[\]int\S*)(?: from element \d+)?$`)
	movedTo  = regexp.MustCompile(` \(\[\]int[^()]* -> \[\]int[^()]*\)$`)
	element  = regexp.MustCompile(`^(\[\]int\S*?)(\[\d+\])(?:: (\S+) -> | = )(\S+)$`)
	enters   = regexp.MustCompile(`^[AB] enters desk\.((?:help|work)\w+)\(`)
	object   = regexp.MustCompile(`^new (?:variable (v\d+|by)|(?:int|bool)(?:@[^\s#]+)?)(?:#\S+)? = (\S+)$`)
	alike    = regexp.MustCompile(`^new (?:int|bool)\S*\.(\d+) to (\d+) = (\S+)$`)
	numbered = regexp.MustCompile(`\]?(?:int|bool)(?:@[^\s#]+)?#[\w.]+`)
	inName   = regexp.MustCompile(`[@ ]programs\.go:(\d+)`)
	// array is what the text says of the array a slice has.
	array = regexp.MustCompile(` (?:of|\()\[\]int\S*(?: from element \d+)?(?: -> \[\]int\S*(?: from element \d+)?)?\)?$`)
)

// objects gives the variables that live in objects of their own the name they
// have in the code: where a program has several, the text numbers them.
func objects(text string) map[string]string {
	names := map[string]string{}
	for _, m := range regexp.MustCompile(`([AB]'s (?:v\d+|by))(?: in [\w.]+)? is ((?:int|bool)(?:@[^\s#]+)?#[\w.]+)`).FindAllStringSubmatch(text, -1) {
		names[m[2]] = m[1]
	}
	return names
}

// problem is something a line says that Go did not do. value is set where a
// value is wrong and not a line: then the run may be another one than the text is
// about.
type problem struct {
	text  string
	value bool
}

// judgement is what a step's text says, held against a run of Go.
type judgement struct {
	names map[string]string
	// arrays has the arrays of the run that an array of the text may be.
	arrays   map[string][]string
	problems []problem
	// named counts the lines with a place. unknown has the lines of Go that
	// changed each place of which the text says that nobody can tell.
	named   int
	unknown map[string]string
	// doubt is set where the run did what may be in the state and not in the
	// text: it read the clock, or gave a value to a variable whose block ended in
	// the same step. This may be another run than the one the text is about.
	doubt int
}

func (j *judgement) bad(value bool, line, format string, args ...any) {
	j.problems = append(j.problems, problem{fmt.Sprintf("%q: ", line) + fmt.Sprintf(format, args...), value})
}

// judge reads the lines of a step. A line says what a place or a variable was and
// is, and which lines of Go made that. All of it has to be so: the value before
// the step, the value after it, and that the last line named is the last one that
// changed any part of it. Each change needs a line.
func (j *judgement) judge(text []string, step noted) {
	after := step.before
	if n := len(step.after); n > 0 {
		after = step.after[n-1].places
	}
	covered, entered := map[string]bool{}, []string{}
	objects, shown := step.objects(), map[int]bool{}
	for _, line := range text {
		m := placed.FindStringSubmatch(line)
		said, at, unknown := m[1], lines(m[2]), m[3] != ""
		if len(at) > 0 || unknown {
			j.named++
		} else if in := inName.FindAllStringSubmatch(said, -1); in != nil {
			// A name or a reading of the clock may have the place in it.
			at = lines(in[len(in)-1][1])
		}
		if m := alike.FindStringSubmatch(said); m != nil {
			// Several objects that one line made share a line.
			first, _ := strconv.Atoi(m[1])
			last, _ := strconv.Atoi(m[2])
			for i, one := range objects {
				if g := one[len(one)-1]; first <= last && !shown[i] && g.value == m[3] && (unknown || len(at) > 0 && one[0].line == at[len(at)-1]) {
					shown[i], first = true, first+1
					if unknown {
						// The line that gave it this value, and no later one that gave
						// it the same again.
						from := 0
						for k := range one {
							if k == 0 || one[k].value != one[k-1].value {
								from = one[k].line
							}
						}
						j.unknown[said] += fmt.Sprint(" ", from)
					}
				}
			}
			if first <= last {
				j.bad(true, line, "Go made fewer")
			}
			continue
		}
		said = numbered.ReplaceAllStringFunc(said, func(name string) string {
			// An array of integers has a name of the same kind.
			if of, ok := j.names[strings.TrimPrefix(name, "]")]; ok && name[0] != ']' {
				return of
			}
			return name
		})
		// made holds the lines named against those that made a change.
		made := func(name string, changed []int, noNews bool) {
			if unknown {
				// What came before the last change says nothing of a value that
				// is not made of parts.
				value := said[max(strings.Index(said, ": "), strings.Index(said, " = "), strings.Index(said, " deleted, was "), 0):]
				// All readings of the clock are one value where the code compares none,
				// so there the first of a step may count and not the last.
				if n := len(changed); n > 0 && !strings.ContainsAny(value, "[{") && name != "desk.seen" {
					changed = changed[n-1:]
				}
				j.unknown[name] = fmt.Sprint(changed)
				return
			}
			for _, n := range at {
				if !slices.Contains(changed, n) {
					// A reading of the clock is another one on another line.
					j.bad(j.mine(name, step, after), line, "line %d did not change it, but %v", n, changed)
				}
			}
			if len(changed) == 0 || len(at) == 0 || at[len(at)-1] != changed[len(changed)-1] && !noNews {
				j.bad(j.mine(name, step, after), line, "lines %v changed it, the last one last", changed)
			}
		}
		if m := enters.FindStringSubmatch(said); m != nil {
			entered = append(entered, m[1])
			continue
		}
		if m := object.FindStringSubmatch(said); m != nil {
			// The caller may have left the variable, and then no name says which
			// it is.
			before, fit := len(j.problems), -1
			for i, one := range objects {
				if !shown[i] && one[len(one)-1].value == m[2] && (m[1] == "" || strings.HasSuffix(one[0].name, " "+m[1])) && (fit < 0 || len(j.problems) > before) {
					j.problems, fit = j.problems[:before], i
					j.variable(line, one[0].name, m[2], noted{vars: one}, at, made)
				}
			}
			if i := slices.IndexFunc(step.vars, func(g given) bool { return m[1] != "" && strings.HasSuffix(g.name, " "+m[1]) }); fit < 0 && i >= 0 {
				// A function literal reads it and does not write it, so the twin
				// does not know that it has an object.
				name := step.vars[i].name
				j.variable(line, name, m[2], step, at, made)
				covered[name] = true
				continue
			}
			if fit < 0 && m[1] == "by" {
				// The twin notes a parameter only where the function assigns it.
				continue
			}
			if fit < 0 {
				j.bad(true, line, "Go made no variable with this value")
				continue
			}
			covered[objects[fit][0].name] = true
			shown[fit] = true
			continue
		}
		if m := variable.FindStringSubmatch(strings.TrimPrefix(said, "new ")); m != nil {
			value := m[4]
			if strings.Contains(value, "'s v") || strings.Contains(value, "'s by") || strings.HasPrefix(value, "variable ") || strings.Contains(value, "func literal") {
				// It lives in an object, or is no value the twin notes.
				continue
			}
			name := strings.Replace(m[1], "'s ", " ", 1)
			if of, ok := strings.CutPrefix(m[2], "variable "); ok {
				// Its object is named after the variable, whosever it is.
				for _, g := range step.vars {
					if strings.HasSuffix(g.name, " "+of) {
						name = g.name
					}
				}
			}
			j.variable(line, name, value, step, at, made)
			covered[name] = true
			for i, one := range objects {
				// The name is that of the object the caller has now.
				if one[0].name == name && !slices.ContainsFunc(objects[i+1:], func(later []given) bool { return later[0].name == name }) {
					shown[i] = true
				}
			}
			continue
		}
		if m := element.FindStringSubmatch(said); m != nil {
			// The text and Go have names of their own for an array. One of Go's
			// has to have had these values all along. Go may have taken another
			// one since, where the check kept it.
			may, known := j.arrays[m[1]]
			var fit, other []string
			for name := range after {
				of, i, _ := strings.Cut(name, "[")
				if of[0] != '#' || "["+i != m[2] || m[3] != "" && step.before[name] != m[3] || after[name] != m[4] {
					continue
				}
				if other = append(other, of); !known || slices.Contains(may, of) {
					fit = append(fit, of)
				}
			}
			if len(fit) == 0 && len(other) > 0 {
				fit = other
				j.doubt++
			}
			grew := false
			for name := range after {
				grew = grew || name[0] == '#' && step.before[name] == ""
			}
			if len(fit) == 0 && (grew || len(j.arrays["open"]) > 0) {
				// An append of this run of Go may have taken another array where
				// that of the check had room.
				j.doubt++
				continue
			}
			if len(fit) == 0 {
				j.bad(true, line, "no array of Go has this")
				continue
			}
			// And of those, one that changed where the text says.
			before, right := len(j.problems), []string{}
			for _, of := range fit {
				j.problems = j.problems[:before]
				if made(of+m[2], changes(step, of+m[2]), false); len(j.problems) == before {
					right = append(right, of)
				}
			}
			if len(right) > 0 {
				j.problems, fit = j.problems[:before], right
			}
			j.arrays[m[1]] = fit
			for _, of := range fit {
				covered[of+m[2]] = true
			}
			continue
		}
		if m := fresh.FindStringSubmatch(said); m != nil {
			j.made(line, m[1], step, after, covered, made)
			continue
		}
		m = place.FindStringSubmatch(said)
		if m == nil || m[1] == "desk.mu" || m[1] == "desk.own" {
			continue
		}
		name, value := m[1], array.ReplaceAllString(m[3], "")
		if after[name+"#"] != "" && step.before[name+"#"] != "" {
			j.slice(line, name, m[3], at, step, after, covered, made)
			continue
		}
		covered[name] = true
		was, is, both := strings.Cut(value, " -> ")
		switch {
		case m[2] == " deleted, was ":
			was, is = value, ""
		case !both:
			was, is = "", value
		}
		if name == "desk.seen" {
			if len(changes(step, name)) == 0 {
				j.bad(true, line, "Go did not read the clock")
				continue
			}
		} else {
			if was != step.before[name] {
				j.bad(true, line, "it was %s", step.before[name])
			}
			if is != after[name] {
				j.bad(true, line, "it is %s", after[name])
			}
		}
		// Readings of the clock that the code never compares are one value to
		// the check, so a second one changes nothing.
		made(name, changes(step, name), strings.HasSuffix(is, "<a clock reading>"))
	}
	// What shows as an element of an array is one of the slice that has it.
	for _, slice := range []string{"desk.list", `desk.rows["a"]`} {
		id, _, _ := strings.Cut(after[slice+"#"], " ")
		for name := range maps.Clone(covered) {
			if at, ok := strings.CutPrefix(name, "#"+id+"["); ok {
				covered[slice+"["+at] = true
			}
		}
	}
	// Readings of the clock that no code compares are one value to the check, and
	// it does not show each of them.
	seen := changes(step, "desk.seen")
	if len(seen) > 0 && !covered["desk.seen"] && step.before["desk.seen"] == show(time.Time{}.UnixNano()) {
		j.bad(true, "", "desk.seen, which was zero, has no line")
	}
	if len(seen) > 1 || len(seen) == 1 && !covered["desk.seen"] {
		j.doubt++
	}
	for name, value := range after {
		if step.before[name] == value || name == "desk.seen" {
			continue
		}
		if name[0] == '#' {
			// An element shows in the line of the slice that has its array. One of
			// an array that no slice has any more has a line of its own, unless the
			// check kept that array where this run of Go took another.
			if !had(after, name) && step.before[name] != "" && !covered[name] {
				j.doubt++
			}
			continue
		}
		of, header := strings.CutSuffix(name, "#")
		if step.before[name+"#"] != "" && value != "" {
			// A slice shows by itself where it got another array or length, and
			// otherwise by its elements.
			continue
		}
		if inSlice.MatchString(of) || header {
			if !covered[of] {
				j.bad(true, "", "%s: %s -> %s has no line", name, step.before[name], value)
			}
			continue
		}
		if !covers(covered, of) {
			j.bad(true, "", "%s: %s -> %s has no line", name, step.before[name], value)
		}
	}
	for name, value := range step.before {
		if m := inSlice.FindStringSubmatch(name); m != nil && covered[m[1]] {
			continue
		}
		if _, there := after[name]; !there && !covers(covered, name) {
			j.bad(true, "", "%s, which was %s, is gone and has no line", name, value)
		}
	}
	for i, one := range objects {
		if !shown[i] {
			j.bad(true, "", "%s, which has an object of its own, has no line", one[0].name)
		}
	}
	for _, g := range step.vars {
		if _, kept := step.kept[g.name]; !kept && !covered[g.name] && slices.Contains(step.calls, g.call) && step.was(g.name, g) != g.value {
			j.doubt++
		}
	}
	for name, g := range step.kept {
		if was := step.was(name, g); was != g.value && !covered[name] {
			j.bad(true, "", "%s: %s -> %s has no line", name, was, g.value)
		}
	}
	if fmt.Sprint(entered) != fmt.Sprint(append([]string{}, step.entered...)) {
		j.bad(true, "", "the text enters %v, and Go %v", entered, step.entered)
	}
}

// slice holds a line about a slice against Go. It names the place that gave the
// slice its array and its length. The elements it shows are those from then to the
// end of the step, and those that another line wrote need a line of their own.
func (j *judgement) slice(line, name, value string, at []int, step noted, after map[string]string, covered map[string]bool, made func(string, []int, bool)) {
	text := movedTo.ReplaceAllString(value, "")
	moved := text != value
	was, is, _ := strings.Cut(text, " -> ")
	if m := part.FindStringSubmatch(is); m != nil {
		from, _ := strconv.Atoi(m[2])
		to, _ := strconv.Atoi(m[3])
		if _, size, _ := strings.Cut(after[name+"#"], " "); from != 0 || strconv.Itoa(to) != size {
			j.bad(true, line, "it has %s elements from the first", size)
		}
		before := hasArray.FindStringSubmatch(was)
		moved = before == nil || before[1] != m[1]
	} else if is = hasArray.ReplaceAllString(is, ""); is != after[name] {
		j.bad(true, line, "it is %s", after[name])
	}
	if was = hasArray.ReplaceAllString(was, ""); was != step.before[name] {
		j.bad(true, line, "it was %s", step.before[name])
	}
	had, _, _ := strings.Cut(step.before[name+"#"], " ")
	has, _, _ := strings.Cut(after[name+"#"], " ")
	if (had != has) != moved {
		j.arrays["open"] = []string{name}
		// Go does not say how much room an append or a clone leaves, so the check
		// may keep an array where this run of Go does not.
		j.doubt++
	}
	// It has one part, so what gave it another array or length before the last
	// time says nothing.
	set := changes(step, name+"#")
	made(name, set[max(0, len(set)-1):], false)
	covered[name] = true
	if part.MatchString(is) {
		return
	}
	header, _ := step.lastChange(name + "#")
	for i := range after {
		if m := inSlice.FindStringSubmatch(i); m != nil && m[1] == name {
			// What a line wrote to the array that the slice had before shows with
			// that array.
			if gave, line := step.lastChange(i); gave == header || had != has && gave < header || len(at) > 0 && line == at[len(at)-1] {
				covered[i] = true
			}
		}
	}
}

// lastChange gives the look at which a place changed last in the step, and its line.
func (step noted) lastChange(name string) (look, line int) {
	was, look := step.before, -1
	for i, now := range step.after {
		if was[name] != now.places[name] {
			look, line = i, now.line
		}
		was = now.places
	}
	return look, line
}

// made holds a line about an array the step made against those Go made.
func (j *judgement) made(line, value string, step noted, after map[string]string, covered map[string]bool, made func(string, []int, bool)) {
	arrays := map[string][]string{}
	for name := range after {
		if of, _, ok := strings.Cut(name, "["); ok && of[0] == '#' && step.before[name] == "" {
			arrays[of] = append(arrays[of], name)
		}
	}
	before, found := len(j.problems), false
	for _, of := range slices.Sorted(maps.Keys(arrays)) {
		var shown []int
		var names []string
		for i := range arrays[of] {
			name := fmt.Sprintf("%s[%d]", of, i)
			n, _ := strconv.Atoi(after[name])
			shown, names = append(shown, n), append(names, name)
			// The array may have room for more than the text shows.
			if elements(shown) != value {
				continue
			}
			if found && len(j.problems) == before {
				return
			}
			j.problems, found = j.problems[:before], true
			// The line that made it, and the last one for each element.
			gave := map[int]int{}
			for i, look := range step.after {
				if _, there := look.places[name]; there {
					gave[i] = look.line
					break
				}
			}
			for _, name := range names {
				i, line := step.lastChange(name)
				gave[i] = line
			}
			var all []int
			for _, i := range slices.Sorted(maps.Keys(gave)) {
				all = append(slices.DeleteFunc(all, func(n int) bool { return n == gave[i] }), gave[i])
			}
			made(of, all, false)
			for _, name := range names {
				covered[name] = true
			}
		}
	}
	if !found || len(j.problems) > before && len(arrays) > 1 {
		// This run of Go may have kept an array where the check took another, or
		// the other way around.
		j.problems = j.problems[:before]
		j.doubt++
	}
}

// objects gives what the step did to each variable that it made in an object of
// its own.
func (step noted) objects() (all [][]given) {
	last := map[string]int{}
	for _, g := range step.vars {
		if g.made {
			last[g.name] = len(all)
			all = append(all, nil)
		}
		if i, ok := last[g.name]; ok {
			all[i] = append(all[i], g)
		}
	}
	return all
}

// had reports an element that is in the array of one of the slices.
func had(places map[string]string, name string) bool {
	of, _, _ := strings.Cut(name, "[")
	for _, slice := range []string{"desk.list", `desk.rows["a"]`} {
		if id, _, _ := strings.Cut(places[slice+"#"], " "); "#"+id == of {
			return true
		}
	}
	return false
}

// was gives what a variable held before the step, where g is what it got in it. A
// variable of a new call or a new block starts as zero.
func (step noted) was(name string, g given) string {
	if had, ok := step.held[name]; ok && had.call == g.call {
		return had.value
	}
	switch {
	case g.value == "true" || g.value == "false":
		return "false"
	case g.value[0] == '"':
		return `""`
	}
	return "0"
}

func (j *judgement) variable(line, name, value string, step noted, at []int, made func(string, []int, bool)) {
	was, is, both := strings.Cut(value, " -> ")
	if !both {
		is = value
	}
	var last given
	// again has the lines that gave it the value it had.
	var changed, again []int
	found := false
	for _, g := range step.vars {
		if g.name != name {
			continue
		}
		if g.call != last.call || g.made {
			changed, again, found = nil, nil, false
		}
		if !found || g.value != last.value || strings.HasSuffix(name, " by") && !strings.Contains(line, "variable by") {
			changed, again = append(slices.DeleteFunc(changed, func(n int) bool { return n == g.line }), g.line), nil
		} else {
			again = append(again, g.line)
		}
		last, found = g, true
	}
	switch {
	case !found:
		j.bad(true, line, "Go gave it no value in this step")
		return
	case last.value != is:
		j.bad(true, line, "Go gave it %s last, at %d", last.value, last.line)
		return
	case both && step.was(name, last) != was && (step.past[name].call != last.call || step.past[name].value != was):
		// The variable of a block that runs again has its last value in the text.
		j.bad(true, line, "it was %s", step.was(name, last))
		return
	}
	if !both && len(at) > 0 && slices.Contains(again, at[len(at)-1]) {
		changed = append(changed, at[len(at)-1])
	}
	made(name, changed, false)
}

// mine reports a place whose value has the line in it that gave it, in the state
// if not in the text: a reading of the clock, or another array of a slice. On
// another line it is another value.
func (j *judgement) mine(name string, step noted, after map[string]string) bool {
	had, _, _ := strings.Cut(step.before[name+"#"], " ")
	has, _, _ := strings.Cut(after[name+"#"], " ")
	return name == "desk.seen" || had != has
}

func lines(text string) (all []int) {
	for _, n := range regexp.MustCompile(`\d+`).FindAllString(text, -1) {
		line, _ := strconv.Atoi(n)
		all = append(all, line)
	}
	return all
}

// covers reports a line for a place, for what it is a part of, or for its parts.
func covers(covered map[string]bool, name string) bool {
	part := func(of, name string) bool {
		rest, ok := strings.CutPrefix(name, of)
		return ok && (rest == "" || rest[0] == '.' || rest[0] == '[')
	}
	for of := range covered {
		if part(of, name) || part(name, of) {
			return true
		}
	}
	return false
}

// changes lists the lines that changed a place in a step, the last one last. A
// slice also changes where it gets another array or length.
func changes(step noted, name string) (lines []int) {
	was := step.before
	for _, now := range step.after {
		if was[name] != now.places[name] || was[name+"#"] != now.places[name+"#"] {
			lines = append(slices.DeleteFunc(lines, func(n int) bool { return n == now.line }), now.line)
		}
		was = now.places
	}
	return lines
}

// told is the text of a step: who took it, and what it changed.
type told struct {
	by      []string
	changed []string
}

func read(step string) (one told) {
	text := strings.Split(strings.ReplaceAll(step, "\n              ", " "), "\n")
	for _, who := range strings.Split(text[0], "; ") {
		by, _, _ := strings.Cut(who, "  ")
		one.by = append(one.by, by)
	}
	for _, line := range text[1:] {
		one.changed = append(one.changed, strings.TrimSpace(line))
	}
	return one
}

// held gives what one run of Go says about the text, and how many of its steps
// had the values the text has. The callers go on in the order of the text.
func (p pair) held(steps []told, names map[string]string, choices []int) (w *watch, j *judgement, fit int) {
	w = watching(newDesk(), choices)
	defer w.stop()
	j = &judgement{names: names, arrays: map[string][]string{}, unknown: map[string]string{}}
	for n, step := range steps {
		if n == 0 {
			w.starts("A", p.seen)
			w.starts("B", p.seenWith)
		} else if !w.takes(step.by[0]) {
			return w, j, n
		}
		one := &judgement{names: names, arrays: j.arrays, unknown: map[string]string{}}
		one.judge(step.changed, *w.last())
		j.named += one.named
		j.doubt += one.doubt
		for _, p := range one.problems {
			p.text = fmt.Sprintf("step %d: %s", n+1, p.text)
			j.problems = append(j.problems, p)
		}
		for name, by := range one.unknown {
			j.unknown[fmt.Sprintf("step %d: %s", n+1, name)] = by
		}
		if slices.ContainsFunc(one.problems, func(p problem) bool { return p.value }) {
			return w, j, n
		}
	}
	if !w.callers["A"].done || !w.callers["B"].done {
		j.problems = append(j.problems, problem{"Go has more steps", true})
		return w, j, len(steps) - 1
	}
	return w, j, len(steps)
}

// Every line of the text is what Go did, and every change has its line. Where Go
// may take any of several ways, the text has to be right for each one that has
// its values, and may say that a line is not known only where two of them
// disagree. The controls are the same texts against notes that are one line off
// and against notes with other values, and texts that lack a line.
func TestTheTextIsWhatGoDid(t *testing.T) {
	var mu sync.Mutex
	named, unknown, others, orders, misplaced, misvalued, missing, lacking, skipped, refused := 0, 0, 0, 0, 0, 0, 0, 0, 0, map[string]int{}
	t.Run("programs", func(t *testing.T) {
		for i, p := range programs {
			t.Run(strconv.Itoa(i), func(t *testing.T) {
				t.Parallel()
				err := go2tla.Scenario[*desk]{
					Setup: newDesk, Actors: map[string]func(*desk){"A": p.run, "B": p.with},
					Rules: map[string]func(*desk) bool{"Never": func(d *desk) bool {
						return !go2tla.Done("A") || !go2tla.Done("B") || d.last == d.before
					}},
				}.Check(t.Context())
				v, ok := errors.AsType[*go2tla.Violation](err)
				if errors.Is(err, go2tla.ErrNoChecker) {
					t.Skip(err)
				}
				if !ok {
					mu.Lock()
					defer mu.Unlock()
					refused[fmt.Sprint(err)]++
					return
				}
				var steps []told
				for _, step := range v.Steps[1:] {
					steps = append(steps, read(step))
				}
				names := objects(strings.Join(v.Steps[1:], "\n"))
				var best *judgement
				var ran *watch
				far, tried := -1, 0
				ways := map[string]map[string]bool{}
				for choices := []int{}; choices != nil; tried++ {
					if tried == 20000 {
						if far == len(steps) && best.doubt == 0 && len(best.problems) > 0 {
							t.Errorf("%s\n%s", best.problems[0].text, v)
						}
						mu.Lock()
						defer mu.Unlock()
						skipped++
						return
					}
					w, j, fit := p.held(steps, names, choices)
					choices = w.following()
					// Without doubt is better, and then the worst that Go may do.
					switch better := best == nil || best.doubt > j.doubt; {
					case fit > far, fit == len(steps) && better, fit == len(steps) && best.doubt == j.doubt && len(j.problems) > len(best.problems):
						best, ran, far = j, w, fit
					}
					if fit == len(steps) {
						for name, by := range j.unknown {
							if ways[name] == nil {
								ways[name] = map[string]bool{}
							}
							ways[name][by] = true
						}
					}
				}
				for _, wrong := range best.problems {
					t.Errorf("%s\n%s", wrong.text, v)
				}
				for name, by := range ways {
					if len(by) < 2 {
						t.Errorf("%s: the line is known: %v\n%s", name, slices.Collect(maps.Keys(by)), v)
					}
				}
				if far < len(steps) {
					t.Errorf("no way of Go has more than %d of the %d steps\n%s", far, len(steps), v)
					return
				}
				var place, value, drop, all int
				for n, step := range ran.steps {
					against := func(text []string, step noted) int {
						j := &judgement{names: names, arrays: map[string][]string{}, unknown: map[string]string{}}
						j.judge(text, step)
						if j.doubt > 0 && len(j.problems) == 0 {
							return 1
						}
						return len(j.problems)
					}
					place += against(steps[n].changed, step.but(1, ""))
					value += against(steps[n].changed, step.but(0, "0"))
					for i, line := range steps[n].changed {
						if !asked(line, step) {
							continue
						}
						all++
						if against(slices.Delete(slices.Clone(steps[n].changed), i, i+1), step) > 0 {
							drop++
						} else {
							t.Errorf("step %d: the notes do not ask for %q", n+1, line)
						}
					}
				}
				mu.Lock()
				defer mu.Unlock()
				named += best.named
				unknown += len(ways)
				others += tried - 1
				orders += ran.orders
				misplaced += place
				misvalued += value
				missing += drop
				lacking += all
			})
		}
	})
	if skipped > 0 {
		t.Logf("%d programs have too many ways to go through", skipped)
	}
	stopped := skipped * 99 / len(programs)
	for why, n := range refused {
		stopped += n
		t.Logf("%d checks gave no steps: %.300s", n, why)
	}
	t.Logf("%d programs, %d lines with a place, %d of them not known, %d other ways, %d maps in any order; the controls find %d wrong places, %d wrong values and %d missing lines",
		len(programs), named, unknown, others, orders, misplaced, misvalued, missing)
	if stopped > 0 || named == 0 || unknown == 0 || orders == 0 || misplaced < named/2 || misvalued < named/2 || lacking == 0 {
		t.Error("too little was compared")
	}
}

// asked reports a line that a step has to have. Some say more than the twin
// notes: a lock, a pointer, a function, a reading of the clock, an array that no
// slice has now, and what is left of a variable after its block.
func asked(line string, step noted) bool {
	if !strings.Contains(line, " -> ") || strings.HasPrefix(line, "[]int") || strings.Contains(line, " nil -> ") {
		return false
	}
	for _, name := range []string{"desk.mu", "desk.own", "desk.seen"} {
		if strings.HasPrefix(line, name+":") {
			return false
		}
	}
	if m := variable.FindStringSubmatch(line); m != nil && m[1] != "" {
		name := strings.Replace(m[1], "'s ", " ", 1)
		g, kept := step.kept[name]
		return kept && step.was(name, g) != g.value
	}
	return true
}

// but gives the notes with other lines or values.
func (step noted) but(lines int, value string) noted {
	step.after, step.vars, step.kept = slices.Clone(step.after), slices.Clone(step.vars), maps.Clone(step.kept)
	for i := range step.after {
		step.after[i].line += lines
		step.after[i].places = maps.Clone(step.after[i].places)
		for name := range step.after[i].places {
			step.after[i].places[name] += value
		}
	}
	for i := range step.vars {
		step.vars[i].line += lines
		step.vars[i].value += value
	}
	return step
}
