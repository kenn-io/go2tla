package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"go.kenn.io/go2tla/internal/scenariotest"
)

const writeSkill, resultSkill = "go2tla-write-check", "go2tla-check-result"

func skill(t *testing.T, name string) string {
	t.Helper()
	return read(t, filepath.Join("../../skills", name, "SKILL.md"))
}

// blocks returns the fenced blocks of one language in a skill.
func blocks(t *testing.T, name, language string) []string {
	t.Helper()
	var found []string
	for _, m := range regexp.MustCompile("(?ms)^```"+language+"\n(.*?)^```$").FindAllStringSubmatch(skill(t, name), -1) {
		found = append(found, m[1])
	}
	if len(found) == 0 {
		t.Fatalf("%s has no %s block", name, language)
	}
	return found
}

// skillModule is a module that has only this checkout to get the tool from.
// It returns the module's directory and a function that runs a shell command
// in it with the extra environment.
func skillModule(t *testing.T) (dir string, sh func(command string, env ...string) (string, error)) {
	t.Helper()
	if testing.Short() {
		t.Skip("builds a module")
	}
	scenariotest.Checker(t)
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	dir = t.TempDir()
	write(t, dir, "go.mod", "module example.test/shop\n\ngo 1.27.5\n\nreplace go.kenn.io/go2tla => "+root+"\n")
	write(t, dir, "go.sum", read(t, filepath.Join(root, "go.sum")))
	path := filepath.Dir(goTool(t)) + string(os.PathListSeparator) + os.Getenv("PATH")
	return dir, func(command string, env ...string) (string, error) {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), "bash", "-o", "pipefail", "-c", command)
		cmd.Dir = dir
		cmd.Env = append(append(withoutGit(os.Environ()), "PATH="+path, "GOFLAGS=", "GOPROXY=off"), env...)
		output, err := cmd.CombinedOutput()
		return string(output), err
	}
}

// writeFiles writes files whose first line is a comment with their path.
func writeFiles(t *testing.T, dir string, files ...string) {
	t.Helper()
	for _, file := range files {
		first, _, _ := strings.Cut(file, "\n")
		path, ok := strings.CutPrefix(first, "// ")
		if !ok || !filepath.IsLocal(path) || filepath.Ext(path) != ".go" {
			t.Fatalf("a Go block starts with a comment that is its path, got %q", first)
		}
		if err := os.MkdirAll(filepath.Join(dir, filepath.Dir(path)), 0o700); err != nil {
			t.Fatal(err)
		}
		write(t, dir, path, file)
	}
}

// Every command in the skills runs, in the order an agent reads them, on the
// Go files the skills show. The example check then has to find a bug in the
// function it checks, so an example that stopped checking fails here.
func TestSkillExamplesRun(t *testing.T) {
	t.Parallel()
	dir, sh := skillModule(t)
	writeFiles(t, dir, blocks(t, writeSkill, "go")...)

	var output strings.Builder
	for _, name := range []string{writeSkill, resultSkill} {
		for _, command := range blocks(t, name, "sh") {
			out, err := sh(command)
			if err != nil {
				t.Fatalf("%s: %v\n%s%s", name, err, command, out)
			}
			output.WriteString(out)
		}
	}
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	wantOutput(t, output.String(),
		root+"\n",
		"shelf.reserve  locks s.mu (sync.Mutex)",
		"--- PASS: TestGo2tlaReserve ",
		"--- PASS: TestGo2tlaBulk ",
		"invariant SoldOnce violated",
		"shelf.left: 1 -> 0\n",
		"Bob's left: 0 -> 1\n",
	)
	for _, dumped := range []string{"goHeap", "goLocals", "|->"} {
		if strings.Contains(output.String(), dumped) {
			t.Errorf("a trace of the skills' example shows the checker's %q", dumped)
		}
	}

	quotesTheOneWayLog(t, dir, sh)

	shelf := filepath.Join("shop", "shelf.go")
	const look = "\tif s.left == 0 {\n\t\treturn false\n\t}\n"
	fixed := read(t, filepath.Join(dir, shelf))
	broken := strings.Replace(fixed, look, look+"\ts.mu.Unlock()\n\ts.mu.Lock()\n", 1)
	if broken == fixed {
		t.Fatalf("shelf.go has no place to break:\n%s", fixed)
	}
	write(t, dir, shelf, broken)
	out, err := sh("go test -count=1 ./shop")
	if err == nil {
		t.Fatal("the example check passes on code that lets go of the lock")
	}
	wantOutput(t, out, "go2tla: invariant SoldOnce violated")

	// A caller with nobody to compete with is never refused, and the rule holds.
	write(t, dir, shelf, fixed)
	check := filepath.Join("shop", "shelf_go2tla_test.go")
	const ann = "\t\t\t\"Ann\": func(s *sale) { s.ann = s.shelf.reserve() },\n"
	competing := read(t, filepath.Join(dir, check))
	alone := strings.Replace(competing, ann, "", 1)
	if alone == competing {
		t.Fatalf("shelf_go2tla_test.go has no caller to take out:\n%s", competing)
	}
	write(t, dir, check, alone)
	if out, err = sh("go test -count=1 ./shop"); err == nil {
		t.Fatal("the example check passes with a caller that never competes")
	}
	wantOutput(t, out, "no order of the callers reaches BobRefused")
}

// The log that step 6 of the write skill quotes is one the example gives once
// its Setup forgets the item, so that nobody is served.
func quotesTheOneWayLog(t *testing.T, dir string, sh func(command string, env ...string) (string, error)) {
	t.Helper()
	const stocked = "shelf: &shelf{left: 1}"
	example := filepath.Join("shop", "shelf_go2tla_test.go")
	competing := read(t, filepath.Join(dir, example))
	empty := strings.Replace(competing, stocked, "shelf: &shelf{}", 1)
	if empty == competing {
		t.Fatalf("the example's Setup has changed:\n%s", competing)
	}
	write(t, dir, example, empty)
	logged, err := sh("go test -count=1 -v -run Reserve ./shop")
	if err == nil {
		t.Fatal("the control of the example passes where there is nothing to sell twice")
	}
	quoted := blocks(t, writeSkill, "text")
	for line := range strings.Lines(quoted[len(quoted)-1]) {
		wantOutput(t, logged, strings.TrimSpace(line))
	}
	write(t, dir, example, competing)
	if out, err := sh("go test -count=1 -v -run Reserve ./shop"); err != nil || strings.Contains(out, "only ever went one way") {
		t.Errorf("want no condition to go one way with one item: %v\n%s", err, out)
	}
}

// Every message the result skill tells an agent to look for is one the tool
// writes.
func TestSkillQuotesRealMessages(t *testing.T) {
	t.Parallel()
	dir, sh := skillModule(t)
	if out, err := sh("go get -tool go.kenn.io/go2tla/cmd/go2tla"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	writeFiles(t, dir, resultsSource, resultsTest)
	failed, err := sh("go test -count=1 -v ./results")
	if err == nil {
		t.Fatalf("want every result but a pass:\n%s", failed)
	}
	skipped, err := sh("go test -count=1 -v -run Violated ./results", "CI=", "GO2TLA_REQUIRE_EVERYSTATE=", "EVERYSTATE_BIN="+filepath.Join(dir, "missing"))
	if err != nil {
		t.Fatalf("want a missing checker to skip: %v\n%s", err, skipped)
	}
	output := failed + skipped

	text := skill(t, resultSkill)
	quoted := []string{
		"every interleaving satisfies",
		"add a stub for it",
		"call it from a function of the package with fixed parameters",
		"goes one way for every value the check tries there",
	}
	for _, row := range regexp.MustCompile(`(?m)^\| (`+"`"+`.*?) \|`).FindAllStringSubmatch(text, -1) {
		for _, span := range regexp.MustCompile("`([^`]+)`").FindAllStringSubmatch(row[1], -1) {
			quoted = append(quoted, span[1])
		}
	}
	if len(quoted) < 10 {
		t.Fatalf("read too few messages from the skill's table: %q", quoted)
	}
	for _, message := range quoted {
		if !strings.Contains(text, message) {
			t.Errorf("the skill no longer quotes %q", message)
		}
		pattern := regexp.QuoteMeta(message)
		pattern = regexp.MustCompile(`\bX\b`).ReplaceAllString(pattern, `\w+`)
		pattern = regexp.MustCompile(`\bN\b`).ReplaceAllString(pattern, `\d+`)
		if !regexp.MustCompile(pattern).MatchString(output) {
			t.Errorf("no result says %q:\n%s", message, output)
		}
	}
	wantOutput(t, output,
		"expected Zero to fail, but every interleaving satisfies the scenario's rules",
		"expected Zero to fail, got: go2tla: the rules hold, but no order of the callers reaches One",
		"the search of the scenario was stopped after 100001 distinct states",
		"the search of the scenario was stopped: caller A",
		"ran 1,000 instructions in one step",
		"B waits at results.go",
		"ok  \texample.test/shop/results",
	)
}

const resultsSource = `// results/results.go
package results

import (
	"slices"
	"strconv"
	"sync"
)

type box struct {
	mu, other sync.Mutex
	n         int
	list      []int
}

func (b *box) add() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.n++
}

func (b *box) forward()  { b.mu.Lock(); b.other.Lock(); b.other.Unlock(); b.mu.Unlock() }
func (b *box) backward() { b.other.Lock(); b.mu.Lock(); b.mu.Unlock(); b.other.Unlock() }
func (b *box) twice()    { b.mu.Lock(); b.mu.Unlock(); b.mu.Unlock() }

func (b *box) forever() {
	for {
		b.add()
	}
}

func (b *box) long() {
	for i := 0; i < 5000; i++ {
		b.n = i
	}
}

func (b *box) parsed() {
	n, _ := strconv.Atoi("3")
	if n*10 > 25 {
		b.n = n
	}
}

func (b *box) reversed() { slices.Reverse(b.list) }
func (b *box) replaced() { b.list = slices.Replace(b.list, 0, 1, 9) }
`

const resultsTest = `// results/results_test.go
package results

import (
	"testing"

	"go.kenn.io/go2tla"
)

func scenario(actors map[string]func(*box)) go2tla.Scenario[*box] {
	return go2tla.Scenario[*box]{
		Setup:  func() *box { return &box{list: []int{1, 2}} },
		Actors: actors,
		Rules:  map[string]func(*box) bool{"Zero": func(b *box) bool { return b.n == 0 }},
	}
}

func TestViolated(t *testing.T) {
	scenario(map[string]func(*box){"A": (*box).add}).Verify(t)
}

func TestDeadlock(t *testing.T) {
	scenario(map[string]func(*box){"A": (*box).forward, "B": (*box).backward}).Verify(t)
}

func TestStopped(t *testing.T) {
	scenario(map[string]func(*box){"A": (*box).twice}).Verify(t)
}

func TestUnreached(t *testing.T) {
	check := scenario(map[string]func(*box){"A": (*box).forward})
	check.Reached = map[string]func(*box) bool{"One": func(b *box) bool { return b.n == 1 }}
	check.Verify(t)
}

func TestControlUnreached(t *testing.T) {
	check := scenario(map[string]func(*box){"A": (*box).forward})
	check.Reached = map[string]func(*box) bool{"One": func(b *box) bool { return b.n == 1 }}
	check.ExpectViolation(t, "Zero")
}

func TestControlPasses(t *testing.T) {
	scenario(map[string]func(*box){"A": (*box).forward}).ExpectViolation(t, "Zero")
}

func TestRefused(t *testing.T) {
	scenario(map[string]func(*box){"A": (*box).reversed}).Verify(t)
}

func TestRefusedVariadic(t *testing.T) {
	scenario(map[string]func(*box){"A": (*box).replaced}).Verify(t)
}

func TestStates(t *testing.T) {
	check := scenario(map[string]func(*box){"A": (*box).forever})
	check.Rules = map[string]func(*box) bool{"Any": func(b *box) bool { return b.n >= 0 }}
	check.Verify(t)
}

func TestUnsettled(t *testing.T) {
	scenario(map[string]func(*box){"A": (*box).parsed}).Verify(t)
}

func TestInstructions(t *testing.T) {
	scenario(map[string]func(*box){"A": (*box).long}).Verify(t)
}
`
