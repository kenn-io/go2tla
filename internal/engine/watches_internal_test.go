package engine

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"go/ast"
	"go/format"
	"math/rand/v2"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"testing"

	"go.kenn.io/go2tla/internal/everystate"
	"go.kenn.io/go2tla/internal/extract"
	"go.kenn.io/go2tla/internal/oneway"
)

// guardedWorld is what the generated rules read. Much of it may be nil, and
// the callers make some of it come and go.
const guardedWorld = `package guarded

import (
	"context"
	"sync"
	"sync/atomic"

	"go.kenn.io/go2tla"
)

type node struct {
	n     int
	ok    bool
	next  *node
	level *atomic.Int64
}

type world struct {
	mu    sync.Mutex
	a, b  *node
	n, m  int
	ok    bool
	byN   map[int]int
	at    atomic.Int64
	level *atomic.Int64
	list  []int
	some  any
	name  string
}

func made(w *world) bool { return w.m == 3 && w.b != nil }

func empty() *world { return &world{name: "<<\"GoOneWay\", {}>>"} }

func full() *world {
	return &world{
		a: &node{n: 1, next: &node{n: 2, ok: true}, level: &atomic.Int64{}}, b: &node{ok: true},
		m: 2, byN: map[int]int{0: 1, 1: 0}, name: "GoReached", level: &atomic.Int64{}, list: []int{1, 2}, some: 1,
	}
}

func swaps(w *world) {
	w.mu.Lock()
	w.n++
	w.a, w.b = w.b, w.a
	w.n--
	w.mu.Unlock()
}

func makes(w *world) {
	w.mu.Lock()
	w.m++
	w.mu.Unlock()
	w.mu.Lock()
	w.b = &node{n: w.m}
	w.at.Add(1)
	w.mu.Unlock()
}
`

// ruleWriter writes rules in Go that read through what may be nil, mostly
// after they asked, and sometimes not.
type ruleWriter struct {
	*rand.Rand
	vars int
}

func (r *ruleWriter) pick(of ...string) string { return of[r.IntN(len(of))] }

func (r *ruleWriter) number(from string) string {
	if from != "" && r.IntN(4) > 0 {
		return from + ".n"
	}
	return r.pick("w.n", "w.m", "0", "1", "2", "w.at.Load()", "w.byN[0]", "w.byN[w.m]")
}

// about writes a condition that may read through the pointer from.
func (r *ruleWriter) about(from string, depth int) string {
	if depth > 0 {
		switch r.IntN(6) {
		case 0:
			return "(" + r.about(from, depth-1) + " && " + r.about(from, depth-1) + ")"
		case 1:
			return "(" + r.about(from, depth-1) + " || " + r.about(from, depth-1) + ")"
		case 2:
			return "!" + r.about(from, depth-1)
		case 3, 4:
			return r.guarded(from, depth-1)
		}
	}
	a := r.number(from)
	if strings.Contains(a, "Load") {
		return "(" + a + " " + r.pick("<", "<=", "==", ">=") + " " + r.pick("0", "1", "2") + ")"
	}
	if from != "" && r.IntN(5) == 0 {
		return from + ".ok"
	}
	if r.IntN(12) == 0 {
		return "go2tla.Done(\"" + r.pick("a", "b") + "\")"
	}
	if r.IntN(12) == 0 {
		return "(w.name " + r.pick("==", "!=", "<") + " \"GoReached\")"
	}
	return "(" + a + " " + r.pick("<", "<=", "==", "!=", ">", ">=") + " " + r.pick("0", "1", "2", "w.n", "w.m") + ")"
}

// guarded writes a condition on something that may be nil.
func (r *ruleWriter) guarded(from string, depth int) string {
	of := "w"
	if from != "" {
		of = from
	}
	p, about := r.pick("w.a", "w.b"), ""
	switch r.IntN(5) {
	case 0:
		p = of + ".level"
		about = "(" + p + ".Load() " + r.pick("<=", ">=", "==") + " 0)"
	case 1:
		about = "(w.byN[" + p + ".n] " + r.pick("<=", "==") + " 1)"
	case 2:
		if from != "" {
			p = from + ".next"
		}
		about = r.about(p, depth)
	default:
		about = r.about(p, depth)
	}
	switch r.IntN(12) {
	case 0, 11:
		return about // the guard is missing
	case 1, 2, 3, 4, 5:
		return "(" + p + " != nil && " + about + ")"
	}
	return "(" + p + " == nil || " + about + ")"
}

func (r *ruleWriter) rule(name string) string {
	var out strings.Builder
	fmt.Fprintf(&out, "\nfunc %s(w *world) bool {\n", name)
	from := ""
	for range r.IntN(4) {
		switch r.IntN(10) {
		case 8, 9:
			// A variable of one branch, for what the rest of the rule reads by
			// another name.
			r.vars++
			v, p := fmt.Sprintf("v%d", r.vars), r.pick("w.a", "w.b")
			fmt.Fprintf(&out, "\tif %s {\n\t\t%s := %s\n\t\treturn %[2]s == nil || %[4]s\n\t} else if %[3]s != nil && !(%[3]s.n >= 0 && %[3]s.n <= 9) {\n\t\treturn false\n\t}\n", r.about("", 0), v, p, r.about(v, 1))
		case 6, 7:
			// Loops in loops, whose conditions the checker may read in
			// another order than Go. The log must not change which.
			r.vars += 2
			a, b := fmt.Sprintf("o%d", r.vars-1), fmt.Sprintf("o%d", r.vars)
			all := []string{a + " != " + b, a + ".ok", b + ".ok", a + ".n > 0", b + ".n < 2", b + ".next.n > 0", a + ".next != nil", a + ".n == " + b + ".n", "w.n > 0"}
			r.Shuffle(len(all), func(i, j int) { all[i], all[j] = all[j], all[i] })
			fmt.Fprintf(&out, "\tfor _, %s := range go2tla.All[*node]() {\n\t\tfor _, %s := range go2tla.All[*node]() {\n\t\t\tif %s {\n\t\t\t\treturn false\n\t\t\t}\n\t\t}\n\t}\n", a, b, strings.Join(all[:2+r.IntN(3)], " && "))
		case 0, 1:
			r.vars++
			v := fmt.Sprintf("v%d", r.vars)
			fmt.Fprintf(&out, "\t%s := %s\n\tif %[1]s == nil {\n\t\treturn true\n\t}\n", v, r.pick("w.a", "w.b"))
			from = v
		case 2:
			if from != "" {
				r.vars++
				fmt.Fprintf(&out, "\tn%d := %s.n\n\tif n%[1]d < 0 {\n\t\treturn false\n\t}\n", r.vars, from)
			}
		case 3:
			fmt.Fprintf(&out, "\tif %s {\n\t\treturn true\n\t}\n", r.about(from, 1))
		case 4:
			r.vars++
			v := fmt.Sprintf("o%d", r.vars)
			fmt.Fprintf(&out, "\tfor _, %s := range go2tla.All[*node]() {\n\t\tif %s {\n\t\t\treturn false\n\t\t}\n\t}\n", v, r.guarded(v, 1))
		case 5:
			if r.IntN(6) == 0 {
				// A rule reads neither of these, with a log or without.
				fmt.Fprintf(&out, "\tif %s {\n\t\treturn true\n\t}\n", r.pick("w.list[0] == 1", "w.some.(int) == 1"))
			}
		}
	}
	fmt.Fprintf(&out, "\treturn %s\n}\n", r.about(from, 2))
	return out.String()
}

var (
	guardedRules = flag.Int("guarded.rules", 150, "how many rules to write")
	guardedSeed  = flag.Uint64("guarded.seed", 1, "the seed to write them from")
)

type oneRule struct{ scenario }

func (o oneRule) read(context.Context) (*scenario, error) { s := o.scenario; return &s, nil }

// written stores a generated package and reads it as a check does. It is in
// this module, so that go2tla.All means what it does for a user, and formatted,
// since a search of this directory finds the file while the test runs.
func written(t *testing.T, source string) (*checked, func(name string) ast.Node) {
	t.Helper()
	dir, err := os.MkdirTemp("testdata", "written")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	tidy, err := format.Source([]byte(source))
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "written.go")
	WriteTestFile(t, file, string(tidy), 0o600)
	src, err := parseFresh(t.Context(), file, nil)
	if err != nil {
		t.Fatal(err)
	}
	return src, func(name string) ast.Node {
		fn, err := find(src.file, file, name)
		if err != nil {
			t.Fatal(err)
		}
		return fn
	}
}

type panicsOnce struct {
	reader
	did  *bool
	with string
}

func (p panicsOnce) read(ctx context.Context) (*scenario, error) {
	if !*p.did {
		*p.did = true
		panic(p.with)
	}
	return p.reader.read(ctx)
}

// A defect in the log costs the log. The check has the result it has without.
func TestADefectInTheLogCostsTheLogOnly(t *testing.T) {
	found, err := everystate.Find(t.Context(), os.Stderr)
	Report(t, err)
	counts := func(rule func(*tally) bool) Scenario[*tally] {
		return Scenario[*tally]{
			Setup:  func() *tally { return &tally{limit: 2} },
			Actors: map[string]func(*tally){"Ann": (*tally).run},
			Rules:  map[string]func(*tally) bool{"Rule": rule},
		}
	}
	defect := func(r reader, passes bool, want string) {
		t.Helper()
		var seen oneway.Report
		err := checkScenario(t.Context(), r, "", []Option{OneWay(&seen)})
		v, violated := errors.AsType[*Violation](err)
		if passes && err != nil || !passes && (!violated || v.Name != "Rule" || v.Status != "invariant") {
			t.Errorf("want a pass: %v, or the rule broken, got %v", passes, err)
		}
		if !strings.Contains(seen.Defect, want) || !strings.Contains(seen.Text(""), "ran again without it. Please report how it stopped: "+seen.Defect) {
			t.Errorf("want the defect %q, got %+v", want, seen)
		}
	}
	defect(panicsOnce{counts(inLimit), new(bool), "out of marks"}, true, "out of marks")
	defect(panicsOnce{counts(inLimit), new(bool), ""}, true, "panic: ")
	defect(panicsOnce{counts(func(c *tally) bool { return c.total == 0 }), new(bool), ""}, false, "panic: ")

	if runtime.GOOS == "windows" {
		t.Skip("the wrapper around the checker is a shell script")
	}
	// This one adds a name that is not there to the module, where it has marks.
	broken := filepath.Join(t.TempDir(), "everystate")
	WriteTestFile(t, broken, `#!/bin/sh
for last; do :; done
sed -i.bak 's/^GoOneWay == /&noSuchName \/\\ /' "$last"
exec '`+found.Path+`' "$@"
`, 0o700)
	t.Setenv("EVERYSTATE_BIN", broken)
	defect(counts(inLimit), true, "noSuchName")

	// Where the rule stops the checker too, the result is its error, and the
	// other one is not lost.
	stops := Scenario[*kept]{
		Setup:  func() *kept { return &kept{last: &guardedNode{}} },
		Actors: map[string]func(*kept){"Ann": (*kept).drop},
		Rules:  map[string]func(*kept) bool{"Reads": func(k *kept) bool { return k.last.n == 0 }},
	}
	var seen oneway.Report
	err = checkScenario(t.Context(), stops, "", []Option{OneWay(&seen)})
	if f, ok := errors.AsType[*checkerFailure](err); !ok || f.status != "error" || !strings.Contains(seen.Defect, "noSuchName") {
		t.Errorf("want the error of the rule and the defect of the log, got %v and %+v", err, seen)
	}
}

type countsReads struct {
	reader
	reads *int
}

func (c countsReads) read(ctx context.Context) (*scenario, error) {
	*c.reads++
	return c.reader.read(ctx)
}

type kept struct {
	mu   sync.Mutex
	last *guardedNode
}

type guardedNode struct{ n int }

func (k *kept) drop() {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.last = nil
}

// A log that has nothing to add to the model cannot have stopped the check, so
// the check runs once.
func TestAFailureWithoutMarksIsFoundOnce(t *testing.T) {
	_, err := everystate.Find(t.Context(), os.Stderr)
	Report(t, err)
	check := Scenario[*kept]{
		Setup:   func() *kept { return &kept{last: &guardedNode{}} },
		Actors:  map[string]func(*kept){"Ann": (*kept).drop},
		Rules:   map[string]func(*kept) bool{"Any": func(*kept) bool { return true }},
		Reached: map[string]func(*kept) bool{"One": func(k *kept) bool { return k.last.n == 1 }},
	}
	for want, rule := range map[int]func(*kept) bool{
		1: func(*kept) bool { return true },
		2: func(k *kept) bool { return k.last == nil || k.last.n == 0 },
	} {
		check.Rules["Any"] = rule
		var reads int
		var seen oneway.Report
		err := checkScenario(t.Context(), countsReads{check, &reads}, "", []Option{OneWay(&seen)})
		if _, ok := errors.AsType[*checkerFailure](err); !ok || seen.Defect != "" {
			t.Errorf("want a failure of the checker and no defect in the log, got %v and %+v", err, seen)
		}
		if reads != want {
			t.Errorf("want %d runs, got %d", want, reads)
		}
	}
}

type endsAfterOne struct {
	reader
	reads *int
	end   context.CancelFunc
}

func (e endsAfterOne) read(ctx context.Context) (*scenario, error) {
	if *e.reads++; *e.reads == 2 {
		e.end()
	}
	return e.reader.read(ctx)
}

// Where the time runs out in the second run, the first result stands.
func TestTheSecondRunHidesNoFailure(t *testing.T) {
	_, err := everystate.Find(t.Context(), os.Stderr)
	Report(t, err)
	ctx, end := context.WithCancel(t.Context())
	defer end()
	check := Scenario[*kept]{
		Setup:  func() *kept { return &kept{last: &guardedNode{}} },
		Actors: map[string]func(*kept){"Ann": (*kept).drop},
		Rules:  map[string]func(*kept) bool{"Reads": func(k *kept) bool { return k.last.n == 0 }},
	}
	var reads int
	var seen oneway.Report
	err = checkScenario(ctx, endsAfterOne{check, &reads, end}, "", []Option{OneWay(&seen)})
	if _, ok := errors.AsType[*checkerFailure](err); !ok || reads != 2 || seen.Defect != "" {
		t.Errorf("want the failure of the first of two runs, got %v after %d, and %+v", err, reads, seen)
	}
}

// The numbers of the marks must not run into those of the values, in a check
// with far more conditions than any we know.
func TestAsManyMarksAsAnyCheckHas(t *testing.T) {
	var source strings.Builder
	source.WriteString("package many\n\nimport \"sync\"\n\ntype world struct {\n\tmu sync.Mutex\n\tn, m int\n\tok bool\n}\n\nfunc start() *world { return &world{} }\n\nfunc asks(w *world) {\n\tw.mu.Lock()\n\tdefer w.mu.Unlock()\n\tif w.n == 1")
	for i := range 249 {
		fmt.Fprintf(&source, " ||\nw.n == %d", i+2)
	}
	source.WriteString(" {\n\t\tw.ok = true\n\t}\n}\n\nfunc caller(w *world) {\n\tw.mu.Lock()\n\tw.m++\n\tw.m--\n\tw.mu.Unlock()\n" + strings.Repeat("\tasks(w)\n", 70) + "}\n\nfunc rule(w *world) bool { return w.m <= 1 && !w.ok }\n")
	src, at := written(t, source.String())
	_, err := everystate.Find(t.Context(), os.Stderr)
	Report(t, err)
	s := oneRule{scenario{
		src: src, setup: at("start"), rules: []extract.GoRule{{Name: "Rule", Func: at("rule")}},
		actors: []extract.Actor{{Name: "a", Func: at("caller")}},
	}}
	var seen oneway.Report
	if err := checkScenario(t.Context(), s, "", []Option{OneWay(&seen)}); err != nil {
		t.Fatal(err)
	}
	if len(seen.Conditions) != 250 || len(seen.Rules) != 1 || seen.Unread {
		t.Errorf("want 250 conditions and one rule, got %d and %v", len(seen.Conditions), seen.Rules)
	}
}

// The log follows what a rule reads, and may read nothing the rule does not: a
// rule asks for nil first, and a read outside of that would end the check. So
// the result and every word of its message are the same without the log.
func TestTheLogReadsNothingTheRuleDoesNot(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the wrapper around the checker is a shell script")
	}
	rules := *guardedRules
	if testing.Short() {
		rules = min(rules, 40)
	}
	r := &ruleWriter{Rand: rand.New(rand.NewPCG(*guardedSeed, 2))}
	var source strings.Builder
	source.WriteString(guardedWorld)
	texts := make([]string, rules)
	for i := range texts {
		texts[i] = r.rule(fmt.Sprintf("rule%d", i))
		source.WriteString(texts[i])
	}
	src, at := written(t, source.String())
	found, err := everystate.Find(t.Context(), os.Stderr)
	Report(t, err)
	t.Setenv("TMPDIR", t.TempDir())

	verdict := func(setup, rule string, opts ...Option) string {
		s := oneRule{scenario{
			src: src, setup: at(setup), rules: []extract.GoRule{{Name: "Rule", Func: at(rule)}},
			actors: []extract.Actor{{Name: "a", Func: at("swaps")}, {Name: "b", Func: at("makes")}},
		}}
		if rule != "asks" {
			// From empty no state is like this, which the check says after a pass.
			s.reached = []extract.GoRule{{Name: "Made", Func: at("made"), State: true}}
		}
		return said(checkScenario(t.Context(), s, "", opts))
	}
	var mu sync.Mutex
	results := map[string]int{}
	var group sync.WaitGroup
	slots := make(chan bool, 4)
	for i := range texts {
		for _, setup := range []string{"empty", "full"} {
			group.Go(func() {
				slots <- true
				defer func() { <-slots }()
				name := fmt.Sprintf("rule%d", i)
				var seen oneway.Report
				without, with := verdict(setup, name), verdict(setup, name, OneWay(&seen))
				if without != with {
					t.Errorf("from %s, the log changes the result of%s\nwithout: %s\nwith:    %s", setup, texts[i], without, with)
				}
				if seen.Defect != "" {
					t.Errorf("from %s, the log stopped the check of%s\n%s", setup, texts[i], seen.Defect)
				}
				kind, _, _ := strings.Cut(without, " ")
				mu.Lock()
				defer mu.Unlock()
				results[kind]++
			})
		}
	}
	group.Wait()
	t.Log(results)
	// Rules that all end one way, or are mostly refused, would say little.
	for _, kind := range []string{"pass", "stopped", "violated", "failed", "refused"} {
		if results[kind] == 0 || results["refused"] > rules/2 {
			t.Errorf("want some rules to end as %q, and few refused, got %v", kind, results)
		}
	}

	// Control: a log that reads w.a.n in front of the rule, outside any guard.
	careless := filepath.Join(t.TempDir(), "everystate")
	WriteTestFile(t, careless, `#!/bin/sh
for last; do :; done
sed -i.bak 's/^GoRule1 == GoSetUp => /&(goHeap[goHeap[goRoot]["a"]]["n"] = 0 \\\/ TRUE) \/\\ /' "$last"
exec '`+found.Path+`' "$@"
`, 0o700)
	rest := "\nfunc asks(w *world) bool { return w.a == nil || w.a.n >= 0 }\n"
	src, at = written(t, source.String()+rest)
	if got := verdict("empty", "asks", OneWay(&oneway.Report{})); got != "pass " {
		t.Fatalf("want the rule to pass, got %s", got)
	}
	t.Setenv("EVERYSTATE_BIN", careless)
	if got := verdict("empty", "asks", OneWay(&oneway.Report{})); !strings.HasPrefix(got, "failed ") {
		t.Errorf("a read outside the guard has to show, got %s", got)
	}
}

var (
	modelPlace = regexp.MustCompile(`line \d+, col \d+ to line \d+, col \d+ of module \w+|the generated model is kept in \S+`)
	limitName  = regexp.MustCompile(`GoLimit\w+`)
)

// said is a check's result with its message, without the places in the
// generated files.
func said(err error) string {
	kind := "stopped"
	switch {
	case err == nil:
		return "pass "
	case errors.As(err, new(*Violation)):
		kind = "violated"
	case errors.As(err, new(*checkerFailure)):
		kind = "failed"
	case errors.As(err, new(*extract.Refused)):
		kind = "refused"
	}
	return kind + " " + limitName.ReplaceAllString(modelPlace.ReplaceAllString(err.Error(), "PLACE"), "LIMIT")
}
