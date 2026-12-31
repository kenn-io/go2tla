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

	"go.kenn.io/go2tla"
)

var (
	placed   = regexp.MustCompile(`^(.*?)(?:  \(programs\.go:([\d, .]+)\))?$`)
	variable = regexp.MustCompile(`^(?:A's (v\d+)(?: in [\w.]+)?|(?:new )?variable (v\d+))(: | = | is )(.*)$`)
	place    = regexp.MustCompile(`^(desk(?:\.\w+)+(?:\[[^\]]*\]){0,2})(: | = | deleted, was )(.*)$`)
	element  = regexp.MustCompile(`^\[\]int\S*?(\[\d+\]): (\S+) -> (\S+)$`)
	enters   = regexp.MustCompile(`^A enters desk\.((?:help|work)\w+)\(`)
	numbered = regexp.MustCompile(`\]?(?:int|bool)(?:@[^\s#]+)?#[\w.]+`)
	inName   = regexp.MustCompile(`[@ ]programs\.go:(\d+)`)
	// array is what the text says of the array a slice has.
	array = regexp.MustCompile(` (?:of|\()\[\]int\S*(?: from element \d+)?(?: -> \[\]int\S*(?: from element \d+)?)?\)?$`)
)

// objects gives the variables that live in objects of their own the name they
// have in the code: where a program has several, the text numbers them.
func objects(text string) map[string]string {
	names := map[string]string{}
	for _, m := range regexp.MustCompile(`A's (v\d+)(?: in [\w.]+)? is ((?:int|bool)(?:@[^\s#]+)?#[\w.]+)`).FindAllStringSubmatch(text, -1) {
		names[m[2]] = "variable " + m[1]
	}
	return names
}

// judge holds each line of a step's text against what Go did. A line says what a
// place or a variable was and is, and which lines of Go made that. All of it has
// to be so: the value before the step, the value after it, and that the last line
// named is the last one that changed any part of it. Each change needs a line.
func judge(text string, names map[string]string, step noted) (wrong []string, named int) {
	after := step.before
	if n := len(step.after); n > 0 {
		after = step.after[n-1].places
	}
	covered, entered := map[string]bool{}, []string{}
	for _, line := range strings.Split(strings.ReplaceAll(text, "\n              ", " "), "\n")[1:] {
		m := placed.FindStringSubmatch(strings.TrimSpace(line))
		said := m[1]
		at := lines(m[2])
		if len(at) > 0 {
			named++
		} else if in := inName.FindAllStringSubmatch(said, -1); in != nil {
			// A name or a reading of the clock may have the place in it.
			at = lines(in[len(in)-1][1])
		}
		said = numbered.ReplaceAllStringFunc(said, func(object string) string {
			// An array of integers has a name of the same kind.
			if name, ok := names[strings.TrimPrefix(object, "]")]; ok && object[0] != ']' {
				return name
			}
			return object
		})
		bad := func(format string, args ...any) {
			wrong = append(wrong, fmt.Sprintf("%q: ", strings.TrimSpace(line))+fmt.Sprintf(format, args...))
		}
		if m := enters.FindStringSubmatch(said); m != nil {
			entered = append(entered, m[1])
			continue
		}
		if m := variable.FindStringSubmatch(said); m != nil {
			if value := m[4]; !strings.Contains(value, "variable ") && !strings.Contains(value, "func literal") {
				if why := gives(step.vars, m[1]+m[2], value, at); why != "" {
					bad("%s", why)
				}
			}
			continue
		}
		if m := element.FindStringSubmatch(said); m != nil {
			// The array of a slice in a map has a name of its own. One of the two
			// slices has to have changed so.
			for _, of := range []string{"desk.list", `desk.rows["a"]`} {
				if n := of + m[1]; step.before[n] == m[2] && after[n] == m[3] && slices.Equal(changes(step, n)[max(0, len(changes(step, n))-1):], at) {
					covered[n] = true
				}
			}
			continue
		}
		m = place.FindStringSubmatch(said)
		if m == nil || m[1] == "desk.mu" || m[1] == "desk.own" {
			continue
		}
		name, value := m[1], array.ReplaceAllString(m[3], "")
		covered[name] = true
		was, is, both := strings.Cut(value, " -> ")
		switch {
		case m[2] == " deleted, was ":
			was, is = value, ""
		case !both:
			was, is = "", value
		}
		if name != "desk.seen" {
			if was != step.before[name] {
				bad("it was %s", step.before[name])
			}
			if is != after[name] {
				bad("it is %s", after[name])
			}
		}
		changed := changes(step, name)
		for _, n := range at {
			if !slices.Contains(changed, n) {
				bad("line %d did not change it, but %v", n, changed)
			}
		}
		// Readings of the clock that the code never compares are one value to
		// the check, so a second one changes nothing.
		if len(changed) == 0 || len(at) == 0 || at[len(at)-1] != changed[len(changed)-1] && !strings.HasSuffix(is, "<a clock reading>") {
			bad("lines %v changed it, the last one last", changed)
		}
	}
	for name, value := range after {
		if step.before[name] == value || strings.HasSuffix(name, "#") || name == "desk.seen" {
			continue
		}
		if !covers(covered, name) {
			wrong = append(wrong, fmt.Sprintf("%s: %s -> %s has no line", name, step.before[name], value))
		}
	}
	for name, value := range step.before {
		if _, there := after[name]; !there && !strings.HasSuffix(name, "#") && !covers(covered, name) {
			wrong = append(wrong, fmt.Sprintf("%s, which was %s, is gone and has no line", name, value))
		}
	}
	if fmt.Sprint(entered) != fmt.Sprint(append([]string{}, step.entered...)) {
		wrong = append(wrong, fmt.Sprintf("the text enters %v, and Go %v", entered, step.entered))
	}
	return wrong, named
}

func lines(text string) (all []int) {
	for _, n := range regexp.MustCompile(`\d+`).FindAllString(text, -1) {
		line, _ := strconv.Atoi(n)
		all = append(all, line)
	}
	return all
}

// covers reports a line for a place or for what it is a part of.
func covers(covered map[string]bool, name string) bool {
	for of := range maps.Keys(covered) {
		if rest, ok := strings.CutPrefix(name, of); ok && (rest == "" || rest[0] == '.' || rest[0] == '[') {
			return true
		}
	}
	// A struct or a slice is also shown by its parts.
	for of := range maps.Keys(covered) {
		if rest, ok := strings.CutPrefix(of, name); ok && (rest[0] == '.' || rest[0] == '[') {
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

// gives says what is wrong with a line about a variable.
func gives(vars []given, name, value string, at []int) string {
	was, is, both := strings.Cut(value, " -> ")
	if !both {
		was, is = "", value
	}
	var last given
	found := false
	for _, g := range vars {
		if g.name == name {
			// The same value again is no change.
			if !found || g.value != last.value || g.call != last.call || slices.Contains(at, g.line) {
				last = g
			}
			found = true
		}
	}
	switch {
	case !found:
		return "Go gave it no value in this step"
	case last.value != is:
		return fmt.Sprintf("Go gave it %s last, at %d", last.value, last.line)
	case len(at) == 0 || at[len(at)-1] != last.line:
		return fmt.Sprintf("Go gave it %s at %d", last.value, last.line)
	}
	_ = was
	return ""
}

// Every line of the text is what Go did, and every change has its line. The
// controls are the same texts against notes that are one line off, and against
// notes with other values.
func TestTheTextIsWhatGoDid(t *testing.T) {
	var mu sync.Mutex
	named, misplaced, misvalued, refused := 0, 0, 0, map[string]int{}
	t.Run("programs", func(t *testing.T) {
		for i, p := range programs {
			t.Run(strconv.Itoa(i), func(t *testing.T) {
				t.Parallel()
				err := go2tla.Scenario[*desk]{
					Setup: newDesk, Actors: map[string]func(*desk){"A": p.run},
					Rules: map[string]func(*desk) bool{"Never": func(*desk) bool { return !go2tla.Done("A") }},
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
				d := newDesk()
				w := watching(d)
				p.seen(d, w)
				if len(v.Steps) != len(w.steps)+1 {
					t.Fatalf("Go took %d steps and the check %d:\n%s", len(w.steps), len(v.Steps)-1, v)
				}
				names := objects(strings.Join(v.Steps[1:], "\n"))
				for n, step := range w.steps {
					wrong, lines := judge(v.Steps[n+1], names, step)
					for _, line := range wrong {
						t.Errorf("step %d: %s\n%s", n+1, line, v.Steps[n+1])
					}
					off, other := step, step
					off.after, off.vars = slices.Clone(step.after), slices.Clone(step.vars)
					other.after, other.vars = slices.Clone(step.after), slices.Clone(step.vars)
					for i := range off.after {
						off.after[i].line++
						other.after[i].places = maps.Clone(step.after[i].places)
						for name := range other.after[i].places {
							other.after[i].places[name] += "0"
						}
					}
					for i := range off.vars {
						off.vars[i].line++
						other.vars[i].value += "0"
					}
					place, _ := judge(v.Steps[n+1], names, off)
					value, _ := judge(v.Steps[n+1], names, other)
					mu.Lock()
					named += lines
					misplaced += len(place)
					misvalued += len(value)
					mu.Unlock()
				}
			})
		}
	})
	stopped := 0
	for why, n := range refused {
		stopped += n
		t.Logf("%d checks gave no steps: %.300s", n, why)
	}
	t.Logf("%d programs, %d lines with a place, the controls find %d wrong places and %d wrong values", len(programs), named, misplaced, misvalued)
	if stopped > len(programs)/10 || named == 0 || misplaced < named/2 || misvalued < named/2 {
		t.Error("too little was compared")
	}
}
