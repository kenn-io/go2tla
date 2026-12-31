package pathmix

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"

	"go.kenn.io/go2tla"
)

var (
	placed   = regexp.MustCompile(`^(.*?)(?:  \(([^()"]+):(\d+)\))?$`)
	variable = regexp.MustCompile(`^(?:A's (v\d+)(?: in [\w.]+)?|(?:new )?variable (v\d+)(?:#\S+)?)( is (?:0|false|"")$|: | = | is )`)
	numbered = regexp.MustCompile(`(?:int|bool)(?:@[^\s#]+)?#[\w.]+`)
	pointer  = regexp.MustCompile(`(?:nil -> |is )variable v\d+`)
	inName   = regexp.MustCompile(`[@ ]programs\.go:(\d+)`)
	place    = regexp.MustCompile(`^(desk(?:\.\w+)+(?:\[[^\]]*\])?)(?:: | = | deleted)`)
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

// compare holds each line of a step's text against what the twin noted.
func compare(text string, names map[string]string, step noted) (wrong []string, named int) {
	lines := strings.Split(strings.ReplaceAll(text, "\n              ", " "), "\n")[1:]
	covered := map[string]bool{}
	for _, line := range lines {
		m := placed.FindStringSubmatch(strings.TrimSpace(line))
		said, at := m[1], 0
		if m[2] == "programs.go" {
			at, _ = strconv.Atoi(m[3])
			named++
		} else if in := inName.FindAllStringSubmatch(said, -1); in != nil {
			// The name of an array may have the place that made it.
			at, _ = strconv.Atoi(in[len(in)-1][1])
		}
		for _, object := range numbered.FindAllString(said, -1) {
			if name, ok := names[object]; ok {
				said = strings.ReplaceAll(said, object, name)
			}
		}
		bad := func(why string) { wrong = append(wrong, fmt.Sprintf("%q: %s", strings.TrimSpace(line), why)) }
		if v := variable.FindStringSubmatch(said); v != nil {
			// The object a variable lives in is no value, nor a function.
			if name := v[1] + v[2]; !strings.Contains(said, "is variable ") && !strings.Contains(said, "func literal") && !pointer.MatchString(said) {
				if why := assigned(step.vars, name, at, strings.HasSuffix(said, v[3]) && v[3] != " is "); why != "" {
					bad(why)
				}
			}
			continue
		}
		p := place.FindStringSubmatch(said)
		if p == nil || p[1] == "desk.mu" {
			continue
		}
		var last change
		lines := map[int]bool{}
		for _, c := range step.places {
			if part(c.name, p[1]) {
				last, lines[c.line] = c, true
				covered[c.name] = true
			}
		}
		// The line of a slice is that of the slice, and its elements may have
		// changed after it. Readings of the clock that the code never compares
		// are one value to the check, so a second one changes nothing.
		first := p[1] == "desk.list" || strings.HasSuffix(said, "-> <a clock reading>")
		if at == 0 || !lines[at] || at != last.line && !first {
			bad(fmt.Sprintf("Go changed it at %v, last at %d", lines, last.line))
		}
	}
	// Each place that is not as it was has a line.
	now := map[string]string{}
	for _, c := range step.places {
		now[c.name] = c.value
	}
	for name, value := range now {
		if old := step.before[name]; old != value && !covered[name] && name != "desk.list" && name != "desk.seen" {
			wrong = append(wrong, fmt.Sprintf("%s: %s -> %s has no line", name, old, value))
		}
	}
	return wrong, named
}

func part(name, of string) bool {
	rest, ok := strings.CutPrefix(name, of)
	return ok && (rest == "" || rest[0] == '.' || rest[0] == '[')
}

// assigned says what is wrong with a line that names where a variable got its
// value, or zero as its value.
func assigned(vars []change, name string, at int, zero bool) string {
	var last change
	found := false
	for _, c := range vars {
		if c.name != name {
			continue
		}
		// The same value again is no change.
		if c.value != last.value || c.line == at {
			last = c
		}
		found = found || c.line == at && (!zero || c.value == "0" || c.value == "false" || c.value == `""`)
	}
	switch {
	case !found:
		return fmt.Sprintf("Go gave %s no such value there: %v", name, vars)
	case !zero && last.line != at:
		return fmt.Sprintf("Go gave %s its value at %d", name, last.line)
	}
	return ""
}

// Every line of the text names the line of Go that made the change, and every
// change has its line. The control is the text of the same steps against notes
// that are one line off.
func TestTheTextNamesTheLinesThatRan(t *testing.T) {
	var mu sync.Mutex
	named, caught, refused := 0, 0, map[string]int{}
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
					wrong, lines := compare(v.Steps[n+1], names, step)
					for _, line := range wrong {
						t.Errorf("step %d: %s", n+1, line)
					}
					off := noted{before: step.before}
					for _, c := range step.places {
						off.places = append(off.places, change{c.name, c.value, c.line + 1})
					}
					for _, c := range step.vars {
						off.vars = append(off.vars, change{c.name, c.value, c.line + 1})
					}
					control, _ := compare(v.Steps[n+1], names, off)
					mu.Lock()
					named += lines
					caught += len(control)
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
	t.Logf("%d programs, %d lines with a place, %d caught by the control", len(programs), named, caught)
	if stopped > len(programs)/10 || named == 0 || caught < named/2 {
		t.Error("too little was compared")
	}
}
