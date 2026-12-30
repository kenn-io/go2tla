package instrument

import (
	"bytes"
	"encoding/json"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const (
	shapes = "testdata/shapes/shapes.go"
	order  = "testdata/order/main.go"
)

// find gives the site of the nth place text appears in a file, counted
// from one.
func find(t *testing.T, file string, kind Kind, id int, text string, nth int) Site {
	t.Helper()
	source, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	abs, err := filepath.Abs(file)
	if err != nil {
		t.Fatal(err)
	}
	start := -1
	for range nth {
		next := bytes.Index(source[start+1:], []byte(text))
		if next < 0 {
			t.Fatalf("%s has no occurrence %d of %q", file, nth, text)
		}
		start += 1 + next
	}
	return Site{ID: id, Kind: kind, File: abs, Start: start, End: start + len(text)}
}

// body gives the site of the block that follows the nth place head appears.
func body(t *testing.T, file string, kind Kind, id int, head string) Site {
	t.Helper()
	source, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	at := find(t, file, kind, id, head, 1)
	start := at.Start + strings.Index(string(source[at.Start:]), "{")
	depth := 0
	for i := start; i < len(source); i++ {
		switch source[i] {
		case '{':
			depth++
		case '}':
			depth--
		}
		if depth == 0 {
			return Site{ID: id, Kind: kind, File: at.File, Start: start, End: i + 1}
		}
	}
	t.Fatalf("%s: the block after %q does not end", file, head)
	return Site{}
}

// rewritten gives the new text of the one file the sites are in, by line.
func rewritten(t testing.TB, sites ...Site) []string {
	t.Helper()
	files, err := Rewrite(sites, "probe", "go.kenn.io/go2tla/probe")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 {
		t.Fatalf("want one file rewritten, got %d", len(files))
	}
	return strings.Split(string(files[sites[0].File]), "\n")
}

// line is the first rewritten line that holds text.
func line(t testing.TB, lines []string, text string) string {
	t.Helper()
	for _, l := range lines {
		if strings.Contains(l, text) {
			return strings.TrimSpace(l)
		}
	}
	t.Fatalf("no rewritten line holds %q", text)
	return ""
}

func TestRewriteShapes(t *testing.T) {
	source, err := os.ReadFile(shapes)
	if err != nil {
		t.Fatal(err)
	}
	several := find(t, shapes, Call, 1, "b.two()", 1)
	several.Several = true
	syncSeveral := several
	syncSeveral.Kind = Sync
	for name, test := range map[string]struct {
		site Site
		want string
	}{
		"a function body":             {body(t, shapes, Func, 1, "func (b *box) statement()"), "func (b *box) statement() { probe.Enter(1); defer probe.Leave(1);"},
		"a sync statement":            {find(t, shapes, Sync, 1, "b.mu.Lock()", 1), "probe.Before(1); b.mu.Lock(); probe.After(1)"},
		"a deferred sync call":        {find(t, shapes, Sync, 1, "b.mu.Unlock()", 2), "defer probe.After(1); defer b.mu.Unlock(); defer probe.Before(1)"},
		"a deferred call":             {find(t, shapes, Run, 1, "b.done()", 1), "defer b.done(); defer probe.Before(1)"},
		"a deferred literal":          {find(t, shapes, Run, 1, "func() {\n\t\tb.n++\n\t}()", 1), "}(); defer probe.Before(1)"},
		"a sync call in an if":        {find(t, shapes, Sync, 1, "b.mu.TryLock()", 1), "if probe.Value(probe.Before(1), b.mu.TryLock()) {"},
		"a sync call assigned":        {find(t, shapes, Sync, 1, "b.rw.TryRLock()", 1), "ok := probe.Value(probe.Before(1), b.rw.TryRLock())"},
		"an operand":                  {find(t, shapes, Cond, 1, "b.ok", 1), "if probe.Cond(1, b.ok) && b.n > 0 {"},
		"a whole condition":           {find(t, shapes, Cond, 1, "b.ok && b.n > 0", 1), "if probe.Cond(1, b.ok && b.n > 0) {"},
		"a for condition":             {find(t, shapes, Cond, 1, "b.n < 3", 1), "for probe.Cond(1, b.n < 3) {"},
		"a range loop":                {body(t, shapes, Turn, 1, "for range xs"), "for range xs { probe.Turn(1);"},
		"a for with no condition":     {body(t, shapes, Turn, 1, "\tfor {"), "for { probe.Turn(1);"},
		"a followed statement":        {find(t, shapes, Call, 1, "b.helper()", 1), "probe.Call(1); b.helper()"},
		"a followed value":            {find(t, shapes, Call, 1, "b.one()", 1), "xs[b.index()] = probe.Pass(probe.Call(1), b.one())"},
		"a followed condition":        {find(t, shapes, Call, 1, "b.check()", 1), "if probe.Pass(probe.Call(1), b.check()) {"},
		"a call with two results":     {several, "probe.Call(1); n, err := b.two()"},
		"a case of a switch":          {find(t, shapes, Turn, 1, "case \"stop\":\n\t\ts.n = 0", 1), `case "stop": probe.Turn(1);`},
		"a case of a select":          {find(t, shapes, Turn, 1, "case <-done:", 1), "case <-done: probe.Turn(1);"},
		"the default of a select":     {find(t, shapes, Turn, 1, "default:\n\t\ts.n--", 1), "default: probe.Turn(1);"},
		"the function given to a Do":  {find(t, shapes, Ran, 1, "s.setup", 1), "s.once.Do(probe.Ran(1, s.setup))"},
		"a sync call with two":        {syncSeveral, "probe.Before(1); n, err := b.two(); probe.After(1)"},
		"a condition of its own type": {find(t, shapes, Cond, 1, "enabled", 2), "if probe.Cond(1, enabled) {"},
		"a followed deferred call":    {find(t, shapes, Call, 1, "b.helper()", 2), "defer b.helper(); defer probe.Call(1)"},
		"a statement in a case":       {find(t, shapes, Call, 1, "b.helper()", 3), "probe.Call(1); b.helper()"},
	} {
		// A deferred call registers its probe at the end of the call,
		// which can be several lines below the defer keyword.
		offset := test.site.Start
		if test.site.Kind == Run {
			offset = test.site.End
		}
		row := bytes.Count(source[:offset], []byte("\n"))
		lines := rewritten(t, test.site)
		if got := strings.TrimSpace(lines[row]); got != test.want {
			t.Errorf("%s:\n got %q\nwant %q", name, got, test.want)
		}
	}
}

// A case with several values gets a probe that says which matched. It reads
// the value the switch is on from a variable the switch keeps it in.
func TestCaseWithSeveralValuesReadsTheSwitchsValue(t *testing.T) {
	kept := find(t, shapes, Kept, 7, "kind", 2)
	body := find(t, shapes, Turn, 1, "case \"start\", \"restart\":\n\t\ts.n++", 1)
	body.Switch = kept.ID
	lines := rewritten(t, kept, body)
	if got, want := line(t, lines, "switch probe"), "switch probeKept7 := kind; probeKept7 {"; got != want {
		t.Errorf("got %q\nwant %q", got, want)
	}
	if got, want := line(t, lines, `"restart":`), `case "start", "restart": probe.Case(1, func() bool { return probeKept7 == ("start") }, func() bool { return probeKept7 == ("restart") });`; got != want {
		t.Errorf("got %q\nwant %q", got, want)
	}
}

// Source need not be formatted. A probe written right after a keyword must
// not run into it.
func TestProbeAfterAKeywordKeepsItsDistance(t *testing.T) {
	tight := filepath.Join(t.TempDir(), "tight.go")
	const source = "package tight\n\nfunc f(ok bool, n int) {\n\tif!ok {\n\t}\n\tswitch(n) {\n\tcase 1, 2:\n\t}\n}\n"
	if err := os.WriteFile(tight, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	sites := []Site{find(t, tight, Cond, 1, "!ok", 1), find(t, tight, Kept, 2, "(n)", 1)}
	lines := rewritten(t, sites...)
	if got, want := line(t, lines, "!ok"), "if probe.Cond(1, !ok) {"; got != want {
		t.Errorf("got %q\nwant %q", got, want)
	}
	if got, want := line(t, lines, "(n)"), "switch probeKept2 := (n); probeKept2 {"; got != want {
		t.Errorf("got %q\nwant %q", got, want)
	}
	if _, err := parser.ParseFile(token.NewFileSet(), tight, strings.Join(lines, "\n"), 0); err != nil {
		t.Errorf("the rewritten file does not parse: %v", err)
	}
}

// A condition that is a sync call gets both probes. The condition's wrap is
// the outer one, so it reports the value the call's wrap passed through.
func TestCondOutsideSyncOnOneExpression(t *testing.T) {
	lines := rewritten(t, find(t, shapes, Sync, 1, "b.mu.TryLock()", 1), find(t, shapes, Cond, 2, "b.mu.TryLock()", 1))
	if got, want := line(t, lines, "TryLock()"), "if probe.Cond(2, probe.Value(probe.Before(1), b.mu.TryLock())) {"; got != want {
		t.Errorf("got %q\nwant %q", got, want)
	}
	// And a whole condition goes around its operands.
	lines = rewritten(t, find(t, shapes, Cond, 1, "b.ok", 1), find(t, shapes, Cond, 2, "b.ok && b.n > 0", 1), find(t, shapes, Cond, 3, "b.n > 0", 1))
	if got, want := line(t, lines, "b.n > 0"), "if probe.Cond(2, probe.Cond(1, b.ok) && probe.Cond(3, b.n > 0)) {"; got != want {
		t.Errorf("got %q\nwant %q", got, want)
	}
}

// One deferred call can be followed in one caller's model and bound in
// another's, and then has both probes. Deferred calls run newest first, so
// Call must be registered before Before to run after it: nothing may come
// between Call and the entry it announces.
func TestDeferredCallProbeRunsNextToItsCall(t *testing.T) {
	for _, sites := range [][]Site{
		{find(t, shapes, Run, 1, "b.done()", 1), find(t, shapes, Call, 2, "b.done()", 1)},
		{find(t, shapes, Call, 2, "b.done()", 1), find(t, shapes, Run, 1, "b.done()", 1)},
	} {
		if got, want := line(t, rewritten(t, sites...), "b.done()"), "defer b.done(); defer probe.Call(2); defer probe.Before(1)"; got != want {
			t.Errorf("got %q\nwant %q", got, want)
		}
	}
}

// severalValues gives the two sites of a case with several values: the
// body, and the value of its switch, which is the nth place tag appears.
func severalValues(t *testing.T, file string, id, keptID int, clause, tag string, nth int) []Site {
	t.Helper()
	body := find(t, file, Turn, id, clause, 1)
	body.Switch = keptID
	return []Site{body, find(t, file, Kept, keptID, tag, nth)}
}

// every is a site of each kind in shapes.go that can be rewritten.
func every(t *testing.T) []Site {
	several := find(t, shapes, Call, 14, "b.two()", 1)
	several.Several = true
	sites := []Site{
		body(t, shapes, Func, 1, "func (b *box) statement()"), find(t, shapes, Sync, 2, "b.mu.Lock()", 1), find(t, shapes, Sync, 3, "b.mu.Unlock()", 1),
		body(t, shapes, Func, 4, "func (b *box) deferred()"), find(t, shapes, Sync, 5, "b.mu.Unlock()", 2), find(t, shapes, Run, 6, "b.done()", 1),
		find(t, shapes, Run, 7, "func() {\n\t\tb.n++\n\t}()", 1),
		find(t, shapes, Sync, 8, "b.mu.TryLock()", 1), find(t, shapes, Cond, 9, "b.mu.TryLock()", 1), find(t, shapes, Sync, 10, "b.rw.TryRLock()", 1),
		find(t, shapes, Cond, 11, "b.ok", 1), find(t, shapes, Cond, 12, "b.n > 0", 1), find(t, shapes, Cond, 13, "b.n < 3", 1),
		several, body(t, shapes, Turn, 15, "for range xs"), body(t, shapes, Turn, 16, "\tfor {"),
		find(t, shapes, Call, 17, "b.helper()", 1), find(t, shapes, Call, 18, "b.one()", 1), find(t, shapes, Call, 19, "b.check()", 1),
		find(t, shapes, Call, 20, "b.helper()", 2), find(t, shapes, Call, 21, "b.helper()", 3),
		find(t, shapes, Cond, 22, "enabled", 2),
		find(t, shapes, Cond, 23, "enabled", 3), find(t, shapes, Cond, 24, "b.n > 1", 1),
		find(t, shapes, Turn, 25, "case \"stop\":\n\t\ts.n = 0", 1),
		find(t, shapes, Turn, 27, "case <-done:", 1), find(t, shapes, Turn, 28, "default:\n\t\ts.n--", 1),
		find(t, shapes, Ran, 29, "s.setup", 1), find(t, shapes, Sync, 30, "s.once.Do(s.setup)", 1),
	}
	// Values of other kinds than the switch's, which Go still compares.
	sites = append(sites, severalValues(t, shapes, 26, 31, "case \"start\", \"restart\":\n\t\ts.n++", "kind", 2)...)
	sites = append(sites, severalValues(t, shapes, 32, 33, "case low, high:\n\t\tb.n++", "held", 2)...)
	sites = append(sites, severalValues(t, shapes, 34, 35, "case nil, nil:\n\t\tb.n++", "list", 2)...)
	sites = append(sites, severalValues(t, shapes, 36, 37, "case first, second:\n\t\tb.n++", "failed", 2)...)
	// A multiline list and an expression that needs parentheses.
	sites = append(sites, severalValues(t, shapes, 38, 39, "case 1,\n\t\t2:\n\t\tb.n++", "count", 2)...)
	sites = append(sites, severalValues(t, shapes, 40, 41, "case 1 < 2, false:\n\t\tb.n++", "sure", 2)...)
	return sites
}

// The rewrite adds text to lines and never a line, so a position in the
// rewritten file is the same position in the original.
func checkLines(t testing.TB, source []byte, sites []Site) []string {
	t.Helper()
	original, lines := strings.Split(string(source), "\n"), rewritten(t, sites...)
	if len(lines) != len(original) {
		t.Fatalf("want %d lines, got %d", len(original), len(lines))
	}
	for i, l := range original {
		// A site is on a line with a brace, a call or a case.
		if i != 2 && !strings.ContainsAny(l, "{(:") && lines[i] != l {
			t.Errorf("line %d has no site and changed: %q", i+1, lines[i])
		}
	}
	if !strings.HasPrefix(lines[2], `package shapes; import probe "go.kenn.io/go2tla/probe"`) {
		t.Errorf("want the import on the package line, got %q", lines[2])
	}
	if _, err := parser.ParseFile(token.NewFileSet(), shapes, strings.Join(lines, "\n"), 0); err != nil {
		t.Fatal(err)
	}
	return lines
}

func TestSiteThatCannotBeRewrittenIsRefused(t *testing.T) {
	two := find(t, shapes, Call, 1, "b.two()", 2)
	two.Several = true
	grouped := find(t, shapes, Call, 1, "b.two()", 4)
	grouped.Several = true
	returned := find(t, shapes, Sync, 1, "b.two()", 5)
	returned.Several = true
	spread := find(t, shapes, Turn, 1, "case 3 +\n\t\t4, 9:\n\t\tb.n++", 1)
	spread.Switch = 9
	for name, test := range map[string]struct {
		site Site
		want string
	}{
		// No statement can go beside the post statement of a for.
		"a post statement":     {find(t, shapes, Sync, 1, "b.mu.Unlock()", 3), "shapes.go:71:17: cannot put a probe on this call: it is a statement, and its statement is not directly in a block"},
		"two results in an if": {two, "shapes.go:74:15: cannot put a probe on this call: it has several results"},
		"a go statement":       {find(t, shapes, Call, 1, "b.helper()", 4), "shapes.go:77:5: cannot put a probe on the call of a go statement"},
		// A probe before the group would run before the first call too.
		"two results in a group":         {grouped, "cannot put a probe on this call: it has several results, so nothing can wrap it, and it is one of several declarations in a group"},
		"a sync call's results returned": {returned, "and they are returned, so no statement can run after it"},
		"a call that is not there":       {find(t, shapes, Sync, 1, "b.mu.Lo", 1), "shapes.go:15:2: no Go node has exactly the bytes"},
		"a deferral that is not one":     {find(t, shapes, Run, 1, "b.mu.Lock()", 1), "shapes.go:15:2: want a deferred call here"},
		"a condition that is a body":     {find(t, shapes, Func, 1, "b.ok", 1), "want the body of a function here"},
		"a switch with a statement":      {find(t, shapes, Kept, 1, "n * scale", 1), "cannot keep the value of this switch: it has a statement before its value already"},
		"a value over two lines":         {spread, "cannot repeat the value 3 + 4 in a probe: it is written over several lines, and the copy must keep every line where it is"},
		"a statement that is a case":     {find(t, shapes, Turn, 1, "b.mu.Lock()", 1), "want the body of a loop or a case here"},
	} {
		_, err := Rewrite([]Site{test.site}, "probe", "go.kenn.io/go2tla/probe")
		if err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("%s: want an error with %q, got %v", name, test.want, err)
		}
	}
}

// A deferred call of a function may recover a panic, and the function then
// returns as if nothing had happened. After each defer statement written in
// it, the copy defers a probe, which runs before the call the statement
// deferred and reports a panic on its way there.
func TestEveryDeferStatementGetsAProbeForAPanic(t *testing.T) {
	lines := rewritten(t, body(t, order, Func, 1, "func run(b *box, xs []int) (n int, s string)"), find(t, order, Sync, 4, "b.mu.Unlock()", 1), body(t, order, Func, 28, "func (b *box) risky(xs []int)"))
	for text, want := range map[string]string{
		`arg("first")`: `defer pick(b).note(arg("first")); defer probe.Unwind(1)`,
		// It is registered after the probe of the deferred call itself, so
		// it runs before that one too.
		"b.mu.Unlock()":       "defer probe.After(4); defer b.mu.Unlock(); defer probe.Before(4); defer probe.Unwind(1)",
		"\t}()":               "}(); defer probe.Unwind(1)",
		"b.catch()":           "defer b.catch(); defer probe.Unwind(28)",
		"deferred in a block": `defer say("deferred in a block"); defer probe.Unwind(28)`,
		// A literal called where it stands is read with its function. One
		// handed to another function is that function's affair, and a
		// panic it recovers by itself skips no step of the model.
		"deferred in place":      `func() { defer say("deferred in place"); defer probe.Unwind(28) }()`,
		"deferred by a callback": `apply(func() { defer say("deferred by a callback") })`,
	} {
		if got := line(t, lines, text); got != want {
			t.Errorf("got %q\nwant %q", got, want)
		}
	}
}

// A file that got shorter since the model was read is refused like any
// other site that is no longer there.
func TestSiteBeyondTheFileIsRefused(t *testing.T) {
	site := find(t, shapes, Sync, 1, "b.mu.Lock()", 1)
	site.Start, site.End = site.Start+1_000_000, site.End+1_000_000
	_, err := Rewrite([]Site{site}, "probe", "go.kenn.io/go2tla/probe")
	if err == nil || !strings.Contains(err.Error(), "are not in the file") || !strings.Contains(err.Error(), "shapes.go") {
		t.Errorf("want an error that names the file, got %v", err)
	}
}

// The overlay names the file on disk, wherever it is.
func TestRewriteUsesTheFileOnDisk(t *testing.T) {
	source, err := os.ReadFile(shapes)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "a directory")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	copied := filepath.Join(dir, "shapes.go")
	if err := os.WriteFile(copied, source, 0o600); err != nil {
		t.Fatal(err)
	}
	files, err := Rewrite([]Site{find(t, copied, Sync, 1, "b.mu.Lock()", 1)}, "probe", "example.com/probe")
	if err != nil {
		t.Fatal(err)
	}
	overlay, err := Overlay(t.TempDir(), files)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(overlay)
	if err != nil {
		t.Fatal(err)
	}
	var read struct{ Replace map[string]string }
	if err := json.Unmarshal(data, &read); err != nil {
		t.Fatal(err)
	}
	text, err := os.ReadFile(read.Replace[copied])
	if err != nil {
		t.Fatalf("want the overlay to replace %s, got %v: %v", copied, read.Replace, err)
	}
	if !bytes.Contains(text, []byte("probe.Before(1); b.mu.Lock(); probe.After(1)")) {
		t.Error("the file the overlay names is not the rewritten one")
	}
}

// overlaid rewrites one file with the sites and returns the overlay.
func overlaid(t *testing.T, sites []Site) string {
	t.Helper()
	files, err := Rewrite(sites, "modelcheckprobe", "go.kenn.io/go2tla/probe")
	if err != nil {
		t.Fatal(err)
	}
	overlay, err := Overlay(t.TempDir(), files)
	if err != nil {
		t.Fatal(err)
	}
	return overlay
}

func TestRewrittenPackageBuilds(t *testing.T) {
	source, err := os.ReadFile(shapes)
	if err != nil {
		t.Fatal(err)
	}
	sites := every(t)
	checkLines(t, source, sites)
	out, err := exec.CommandContext(t.Context(), "go", "build", "-overlay", overlaid(t, sites), "-o", os.DevNull, "./testdata/shapes").CombinedOutput()
	if err != nil {
		t.Fatalf("the rewritten package does not build: %v\n%s", err, out)
	}
}

// A probe must not change what the program does: the order its operands
// run in, the values it computes, or when a deferred call's receiver and
// arguments are read.
func TestRewrittenProgramBehavesTheSame(t *testing.T) {
	pair := find(t, order, Call, 20, "b.pair()", 1)
	pair.Several = true
	sites := []Site{
		body(t, order, Func, 1, "func run(b *box, xs []int) (n int, s string)"),
		body(t, order, Func, 2, "func (b *box) value(v int) int"),
		find(t, order, Run, 3, `pick(b).note(arg("first"))`, 1),
		find(t, order, Sync, 4, "b.mu.Unlock()", 1),
		find(t, order, Run, 5, "func() {\n\t\tsay(\"literal\")\n\t}()", 1),
		find(t, order, Sync, 6, "b.mu.Lock()", 1),
		find(t, order, Call, 7, "b.value(index(2))", 1),
		find(t, order, Call, 8, "b.try()", 1), find(t, order, Cond, 9, "b.try()", 1),
		find(t, order, Call, 10, "b.try()", 2), find(t, order, Cond, 11, "b.try()", 2),
		find(t, order, Cond, 12, "b.value(3) == 3", 1), find(t, order, Call, 13, "b.value(3)", 1),
		body(t, order, Turn, 14, "for i := range xs"), find(t, order, Cond, 15, "i == 1", 1),
		body(t, order, Turn, 16, "\tfor {"), find(t, order, Cond, 17, "b.value(4) > 0", 1),
		find(t, order, Call, 18, "b.value(n)", 1), find(t, order, Sync, 19, "b.mu.TryLock()", 1), pair,
		find(t, order, Sync, 21, "b.once.Do(pick(b).setup)", 1), find(t, order, Ran, 22, "pick(b).setup", 1),
		find(t, order, Turn, 23, "case \"stop\":\n\t\t\tsay(\"stopping\")\n\t\t\tfallthrough", 1),
		find(t, order, Turn, 25, "case ok := <-ready:\n\t\t\tsay(fmt.Sprint(\"ready \", ok))", 1),
		find(t, order, Turn, 26, "default:\n\t\t\tsay(\"not ready\")", 1),
		body(t, order, Func, 28, "func (b *box) risky(xs []int)"),
	}
	sites = append(sites, severalValues(t, order, 24, 27, "case \"start\", \"restart\":\n\t\t\tsay(\"starting\")\n\t\t\tready <- true", "kind(i)", 1)...)
	run := func(args ...string) string {
		out, err := exec.CommandContext(t.Context(), "go", append(append([]string{"run"}, args...), "./testdata/order")...).CombinedOutput()
		if err != nil {
			t.Fatalf("go run %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	plain, probed := run(), run("-overlay", overlaid(t, sites))
	if plain != probed {
		t.Errorf("the rewritten program printed something else.\nas written:\n%s\nwith probes:\n%s", plain, probed)
	}
	// A panic that a deferred call recovers is still recovered, with its
	// value, after the deferred calls registered later have run.
	if !strings.Contains(plain, "pick b\narg first\nindex 1\nindex 2\n") || !strings.Contains(plain, "literal\nb noted first\nresult 7 seven\n") || !strings.HasSuffix(plain, "index 9\ndeferred in a block\nr caught runtime error: index out of range [9] with length 3\n") {
		t.Errorf("the program no longer prints what the test is about:\n%s", plain)
	}
}
