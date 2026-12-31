// Command go2tla helps write Model-based checks for existing Go code and
// inspects the Everystate checker installation. The checks themselves run in
// go test.
//
// Install and run it as a Go tool:
//
//	go get -tool go.kenn.io/go2tla/cmd/go2tla
//	go tool go2tla help
//
// # Commands
//
//	go2tla scan [-all] [DIR|FILE]
//
// Lists non-test functions under DIR (default ".") or in FILE that take a lock
// or use a sync type with built-in meaning and can be modeled, followed by
// sync values in shapes a Model cannot follow. In a Git repository it reads
// tracked and untracked files while skipping ignored ones, vendor, testdata,
// node_modules, and dot-directories. Pass -all to also list functions the
// generator cannot model, with the reason.
//
//	go2tla inspect [-follow CALL=FUNCTION] FILE [FUNCTION]
//
// Lists the calls, assignments, conditions, channel operations, go statements,
// and sync types that FUNCTION offers a Model to bind, along with functions
// each call can follow. Without FUNCTION, it summarizes every function in
// FILE. Repeat -follow CALL=FUNCTION (for example, r.reserve=Resolver.reserve)
// to also list each followed function with keys spelled as the caller spells
// them.
//
//	go2tla init [-contract NAME] [-actors A,B] [-follow CALL=FUNCTION] FILE FUNCTION...
//
// Writes a starter Model check beside FILE: NAME.tla, NAME.cfg, and
// name_go2tla_test.go. One function runs across all actors; several functions
// race each other, one caller each. It refuses to overwrite existing files or
// model unsupported functions. Pass -contract NAME for the contract module
// name (default: the function name, capitalized), -actors A,B for
// comma-separated caller names (default: First,Second for one function, or one
// name per function), and repeatable -follow CALL=FUNCTION to add Model.Follow
// entries.
//
//	go2tla doctor
//
// Prints which Everystate checker a check runs, its version, and where it came
// from, fetching go2tla's own copy if none is available. It fails if no
// working checker is available, and warns if EVERYSTATE_BIN points to a
// different version than go2tla.Version.
//
// FUNCTION is a function name, or Type.method when several types share the
// name. Run "go2tla COMMAND -h" to see a command's flags.
package main

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"go.kenn.io/go2tla/internal/engine"
	"go.kenn.io/go2tla/internal/everystate"
)

const usage = `go2tla helps write a check for Go code that already exists.

  go2tla scan [DIR|FILE]         list functions that take a lock or use a sync type and can be modeled
  go2tla inspect FILE [FUNCTION] list the calls, assignments, conditions, channel operations,
                                 go statements and sync types a function offers to bind
  go2tla init FILE FUNCTION...   write a starter test, contract and config beside FILE;
                                 several functions race each other, one caller each
  go2tla doctor                  say which Everystate checker a check runs, and fetch it if there is none

FUNCTION is a function name, or Type.method when several types share the name.
inspect and init take -follow CALL=FUNCTION, any number of times, to step through
the function a call runs: -follow r.reserve=Resolver.reserve.
Run "go2tla COMMAND -h" for a command's flags.
`

func main() {
	// Asking a command for its flags with -h is not a failure.
	if err := run(context.Background(), os.Args[1:], os.Stdout); err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, "go2tla:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, out io.Writer) error {
	if len(args) == 0 {
		return errors.New("missing command\n\n" + usage)
	}
	flags := flag.NewFlagSet("go2tla "+args[0], flag.ContinueOnError)
	flags.SetOutput(out)
	switch args[0] {
	case "scan":
		all := flags.Bool("all", false, "also list functions the generator cannot model yet, with the reason")
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}
		dir := "."
		if flags.NArg() > 0 {
			dir = flags.Arg(0)
		}
		return scan(ctx, out, dir, *all)
	case "inspect":
		follow := follows{}
		flags.Var(follow, "follow", "CALL=FUNCTION: also list the function a call runs, with its keys spelled as the caller spells them (repeatable)")
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}
		if flags.NArg() < 1 || flags.NArg() > 2 || len(follow) > 0 && flags.NArg() != 2 {
			return errors.New("usage: go2tla inspect [-follow CALL=FUNCTION] FILE [FUNCTION]")
		}
		return inspect(out, flags.Arg(0), flags.Arg(1), follow)
	case "init":
		contract := flags.String("contract", "", "contract module name (default: the function name, capitalized)")
		actors := flags.String("actors", "", "comma-separated names of the concurrent callers (default: First,Second for one function, or one name per function)")
		follow := follows{}
		flags.Var(follow, "follow", "CALL=FUNCTION: step through the function a call runs (repeatable)")
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}
		if flags.NArg() < 2 {
			return errors.New("usage: go2tla init [-contract NAME] [-actors A,B] [-follow CALL=FUNCTION] FILE FUNCTION [FUNCTION...]")
		}
		var names []string
		for name := range strings.SplitSeq(*actors, ",") {
			if name = strings.TrimSpace(name); name != "" {
				names = append(names, name)
			}
		}
		return initCheck(out, flags.Arg(0), flags.Args()[1:], *contract, names, follow)
	case "doctor":
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}
		if flags.NArg() != 0 {
			return errors.New("usage: go2tla doctor")
		}
		return doctor(ctx, out)
	case "help", "-h", "-help", "--help":
		fmt.Fprint(out, usage)
		return nil
	}
	return fmt.Errorf("unknown command %q\n\n%s", args[0], usage)
}

// follows collects -follow CALL=FUNCTION flags as a Model.Follow map.
type follows map[string]string

func (f follows) String() string { return fmt.Sprint(map[string]string(f)) }

func (f follows) Set(value string) error {
	call, function, ok := strings.Cut(value, "=")
	if !ok || call == "" || function == "" {
		return errors.New("want CALL=FUNCTION, such as r.reserve=Resolver.reserve")
	}
	f[call] = function
	return nil
}

// goFiles lists the non-test Go files under dir. It asks git, so ignored
// build output and dependency trees are left out. Outside a repository it
// walks the directory.
func goFiles(ctx context.Context, dir string) ([]string, error) {
	if info, err := os.Stat(dir); err != nil {
		return nil, err
	} else if !info.IsDir() {
		return []string{dir}, nil
	}
	var files []string
	// Leave out what the go tool leaves out of a build, tracked or not.
	skipped := func(name string) bool {
		return strings.HasPrefix(name, ".") || name == "vendor" || name == "node_modules" || name == "testdata"
	}
	keep := func(path string) {
		parts := strings.Split(filepath.ToSlash(path), "/")
		if strings.HasSuffix(path, ".go") && !strings.HasSuffix(path, "_test.go") && !slices.ContainsFunc(parts[:len(parts)-1], skipped) {
			files = append(files, filepath.Join(dir, path))
		}
	}
	if listed, err := exec.CommandContext(ctx, "git", "-C", dir, "ls-files", "-z", "--cached", "--others", "--exclude-standard", "--", "*.go").Output(); err == nil {
		for path := range strings.SplitSeq(string(listed), "\x00") {
			keep(path)
		}
		return files, nil
	}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := d.Name()
		if d.IsDir() && path != dir && skipped(name) {
			return filepath.SkipDir
		}
		if !d.IsDir() {
			rel, _ := filepath.Rel(dir, path)
			keep(rel)
		}
		return nil
	})
	return files, err
}

// locks returns the receivers a function locks, such as "s.mu" for
// s.mu.Lock(). Functions that take a lock are where callers that run at the
// same time meet, so they are the first candidates for a check.
func locks(o engine.Outline) []string {
	var held []string
	for _, c := range o.Calls {
		for _, method := range []string{".Lock", ".RLock", ".TryLock"} {
			if receiver, ok := strings.CutSuffix(c.Key, method); ok && !slices.Contains(held, receiver) {
				held = append(held, receiver)
			}
		}
	}
	return held
}

// meets says where a function meets its concurrent callers: the locks it
// takes, by method name, and the sync types it uses, by the Go types. With
// types, each lock is shown as the sync type it is, or as not one: a lock of
// the code's own is still a lock. It is empty for a function with neither.
func meets(o engine.Outline) string {
	recognized, unmodeled := map[string]string{}, map[string]string{}
	for _, site := range o.Sync {
		if site.Kind != "" {
			recognized[site.Key] = site.Type
		} else {
			unmodeled[site.Key] = site.Type
		}
	}
	var locked, used []string
	for _, receiver := range locks(o) {
		switch goType, ok := recognized[receiver]; {
		case ok:
			locked = append(locked, receiver+" ("+goType+")")
			delete(recognized, receiver)
		case unmodeled[receiver] != "":
			locked = append(locked, receiver+" ("+unmodeled[receiver]+", no built-in meaning)")
		case o.Untyped == "":
			locked = append(locked, receiver+" (not a sync type)")
		default:
			locked = append(locked, receiver)
		}
	}
	for _, site := range o.Sync {
		if goType, ok := recognized[site.Key]; ok {
			used = append(used, site.Key+" ("+goType+")")
		}
	}
	var parts []string
	if len(locked) > 0 {
		parts = append(parts, "locks "+strings.Join(locked, ", "))
	}
	if len(used) > 0 {
		parts = append(parts, "uses "+strings.Join(used, ", "))
	}
	return strings.Join(parts, "; ")
}

func scan(ctx context.Context, out io.Writer, dir string, all bool) error {
	files, err := goFiles(ctx, dir)
	if err != nil {
		return err
	}
	// One run of the go command loads the types of every package below.
	// Without them, candidates are found by method name alone.
	// For one file, load the one package that holds it.
	root, patterns := dir, []string{"./..."}
	if info, err := os.Stat(dir); err == nil && !info.IsDir() {
		root, patterns = filepath.Dir(dir), []string{"."}
	}
	// SyncHazards loads the types InspectFile reads below, in the one run.
	found, typesErr := engine.SyncHazards(root, patterns...)
	ready, blocked, untyped, read := 0, 0, 0, 0
	missing := ""
	reasons := map[string]int{}
	for _, file := range files {
		outlines, err := engine.InspectFile(file)
		if err != nil || len(outlines) == 0 {
			continue // not this tool's job to report a file that does not parse
		}
		// Without types a file's locks are found by name, and what it does
		// with a Once, a flag or a singleflight group is not found at all.
		read++
		if outlines[0].Untyped != "" {
			untyped++
			missing = cmp.Or(missing, outlines[0].Untyped)
		}
		for _, o := range outlines {
			what := meets(o)
			if what == "" {
				continue
			}
			if len(o.Unsupported) == 0 {
				ready++
				fmt.Fprintf(out, "%s:%d  %s  %s\n", file, o.Pos.Line, o.Function, what)
				continue
			}
			blocked++
			var kinds []string
			for _, p := range o.Unsupported {
				if !slices.Contains(kinds, p.Kind) {
					kinds = append(kinds, p.Kind)
					reasons[p.Kind]++
				}
			}
			if all {
				fmt.Fprintf(out, "%s:%d  %s  not yet: %s\n", file, o.Pos.Line, o.Function, strings.Join(kinds, ", "))
			}
		}
	}
	fmt.Fprintf(out, "\n%d functions take a lock or use a sync type. %d can be modeled now", ready+blocked, ready)
	if blocked > 0 {
		kinds := slices.SortedFunc(maps.Keys(reasons), func(a, b string) int {
			return cmp.Or(reasons[b]-reasons[a], strings.Compare(a, b))
		})
		var parts []string
		for _, k := range kinds {
			parts = append(parts, fmt.Sprintf("%s in %d", k, reasons[k]))
		}
		fmt.Fprintf(out, "; %d use syntax the generator does not support (%s)", blocked, strings.Join(parts, ", "))
	}
	fmt.Fprintln(out, ".")
	if untyped > 0 {
		if typesErr != nil {
			missing = typesErr.Error()
		}
		fmt.Fprintf(out, "%d of %d files were read without their Go types, so their locks are found by method name alone, and a function there that only uses a Once is not listed: %s\n", untyped, read, missing)
	}
	if typesErr == nil {
		hazards(out, found)
	}
	fmt.Fprintln(out, "Next: go2tla inspect FILE FUNCTION")
	return nil
}

// hazards prints the sync values in a shape the check cannot follow, with a
// count by kind. They are likely bugs of their own, so scan lists them for
// the whole tree, not only for the functions that take a lock.
func hazards(out io.Writer, found []engine.SyncHazard) {
	if len(found) == 0 {
		return
	}
	wd, _ := os.Getwd()
	fmt.Fprintf(out, "\nSync values the checker cannot follow:\n")
	counts := map[string]int{}
	for _, h := range found {
		name := h.Pos.Filename
		if rel, err := filepath.Rel(wd, name); err == nil && !strings.HasPrefix(rel, "..") {
			name = rel
		}
		fmt.Fprintf(out, "%s:%d  %s; %s\n", name, h.Pos.Line, h.Reason, h.Advice)
		counts[h.Kind]++
	}
	kinds := slices.SortedFunc(maps.Keys(counts), func(a, b string) int {
		return cmp.Or(counts[b]-counts[a], strings.Compare(a, b))
	})
	var parts []string
	for _, k := range kinds {
		parts = append(parts, fmt.Sprintf("%s: %d", k, counts[k]))
	}
	fmt.Fprintf(out, "%d sync values the checker cannot follow (%s).\n", len(found), strings.Join(parts, ", "))
}

func inspect(out io.Writer, file, function string, follow map[string]string) error {
	if function == "" {
		outlines, err := engine.InspectFile(file)
		if err != nil {
			return err
		}
		for _, o := range outlines {
			state := "ok"
			if n := len(o.Unsupported); n > 0 {
				state = fmt.Sprintf("%d unsupported", n)
			}
			extra := ""
			if len(o.Channels) > 0 {
				extra += fmt.Sprintf("%d channel operations, ", len(o.Channels))
			}
			if len(o.Goroutines) > 0 {
				extra += fmt.Sprintf("%d go statements, ", len(o.Goroutines))
			}
			fmt.Fprintf(out, "%s:%d  %s  %d calls, %d assignments, %d conditions, %s%s\n", file, o.Pos.Line, o.Function, len(o.Calls), len(o.Assigns), len(o.Conditions), extra, state)
		}
		return nil
	}
	var outlines []engine.Outline
	if len(follow) == 0 {
		o, err := engine.Inspect(file, function)
		if err != nil {
			return err
		}
		outlines = []engine.Outline{o}
	} else {
		var err error
		outlines, err = engine.InspectModel(engine.Model{File: file, Function: function, Actors: []string{"Caller"}, Follow: follow})
		if err != nil {
			return err
		}
	}
	for i, o := range outlines {
		if i > 0 {
			fmt.Fprintln(out)
		}
		describe(out, file, o, follow)
	}
	return nil
}

// describe prints what a function offers a model, then the same for the body
// of each function literal a go statement in it starts. A function a
// followed call runs says which call runs it.
func describe(out io.Writer, file string, o engine.Outline, follow map[string]string) {
	if o.Call != "" {
		fmt.Fprintf(out, "%s  %s:%d  run by %s at %s:%d\n", o.Function, o.Pos.Filename, o.Pos.Line, o.Call, filepath.Base(o.From.Filename), o.From.Line)
		fmt.Fprintf(out, "Its keys are spelled as the caller spells what it passes. Write %q to bind a key in this function only.\n", o.Function+": KEY")
	} else {
		fmt.Fprintf(out, "%s  %s:%d\n", o.Function, file, o.Pos.Line)
	}
	if len(o.Unsupported) > 0 {
		fmt.Fprintln(out, "\nThe generator cannot model this function yet:")
		for _, p := range o.Unsupported {
			fmt.Fprintf(out, "  %s:%d:%d  %s\n", file, p.Pos.Line, p.Pos.Column, p.Message)
		}
	}
	fmt.Fprintln(out, "\nCalls (Model.Calls keys):")
	for _, c := range o.Calls {
		note := callNote(c)
		if _, ok := follow[c.Key]; ok {
			note = "  (followed below)"
		} else if _, ok := follow[o.Function+": "+c.Key]; ok {
			note = "  (followed below)"
		}
		fmt.Fprintf(out, "  %-40q line %d%s\n", c.Key, c.Pos.Line, note)
		switch {
		case c.Conflict:
			fmt.Fprintf(out, "      two calls run %s and pass different things under this spelling, so no key binds it; rename what one passes\n", o.Function)
		case c.Ambiguous:
			fmt.Fprintf(out, "      another function here uses this key for something else; bind %q\n", o.Function+": "+c.Key)
		}
	}
	if len(o.Sync) > 0 || o.Untyped != "" {
		fmt.Fprintln(out, "\nSync types (Model.Sync entries):")
		for _, site := range o.Sync {
			if site.Kind == "" {
				fmt.Fprintf(out, "  %-40q line %d  %s has no built-in meaning: %s\n", site.Key, site.Pos.Line, site.Type, site.Unmodeled)
				continue
			}
			entry := "{Kind: go2tla." + string(site.Kind)
			fmt.Fprintf(out, "  %-40s line %d  %s, declared as %s\n", fmt.Sprintf("%q: %s}", site.Key, entry), site.Pos.Line, site.Type, site.Object)
		}
		if o.Untyped != "" {
			fmt.Fprintf(out, "  The Go types could not be relied on, so sync types may be missing here:\n  %s\n", o.Untyped)
		}
	}
	if len(o.Assigns) > 0 {
		fmt.Fprintln(out, "\nAssignments (Model.Assigns keys):")
		for _, a := range o.Assigns {
			note := ""
			if a.Uses > 1 {
				note = fmt.Sprintf("  (%d assignments)", a.Uses)
			}
			fmt.Fprintf(out, "  %-40q line %d%s\n", a.Key, a.Pos.Line, note)
			if a.Variables > 1 {
				fmt.Fprintf(out, "      names %d variables, so it cannot be bound; bind a whole statement:\n", a.Variables)
				for _, statement := range a.Statements {
					fmt.Fprintf(out, "      %q\n", statement)
				}
			} else if a.Conflict {
				fmt.Fprintf(out, "      two calls run %s and pass different things under this spelling, so no key binds it; rename what one passes\n", o.Function)
			} else if a.Ambiguous {
				fmt.Fprintf(out, "      another function here assigns another variable of this name; bind %q\n", o.Function+": "+a.Key)
			}
		}
	}
	if len(o.Conditions) > 0 || o.Call == "" {
		fmt.Fprintln(out, "\nConditions (Model.Conditions keys):")
	}
	for _, c := range o.Conditions {
		if c.Sync != "" {
			fmt.Fprintf(out, "  %-40q line %d  (follows the result of the call when the Sync entry %q is declared)\n", c.Key, c.Pos.Line, c.Sync)
			continue
		}
		fmt.Fprintf(out, "  %-40q line %d\n", c.Key, c.Pos.Line)
		for _, term := range c.Terms {
			fmt.Fprintf(out, "      or bind its part %q\n", term)
		}
	}
	for _, op := range []struct{ name, field string }{{"send", "Sends"}, {"receive", "Receives"}, {"close", "Closes"}} {
		header := false
		for _, c := range o.Channels {
			if c.Op != op.name {
				continue
			}
			if !header {
				fmt.Fprintf(out, "\nChannel %ss (Model.%s keys):\n", op.name, op.field)
				header = true
			}
			fmt.Fprintf(out, "  %-40q line %d%s\n", c.Key, c.Pos.Line, channelNote(c))
		}
	}
	if len(o.Goroutines) > 0 {
		fmt.Fprintln(out, "\nGo statements (Model.Go keys):")
		for _, g := range o.Goroutines {
			var notes []string
			if g.Uses > 1 {
				notes = append(notes, fmt.Sprintf("%d uses", g.Uses))
			}
			if g.Literal {
				notes = append(notes, "function literal; the started actor runs its body")
			}
			if g.Bind {
				notes = append(notes, "it may run code of this package, so a model must bind it, or give it {} to start nothing modeled")
			}
			if g.Variables > 1 {
				notes = append(notes, fmt.Sprintf("names %d variables, so it cannot be bound", g.Variables))
			}
			fmt.Fprintf(out, "  %-40q line %d%s\n", g.Key, g.Pos.Line, parenthesized(notes))
			if g.Qualified != "" {
				fmt.Fprintf(out, "      or %q, when another selected function has a go statement with this key\n", g.Qualified)
			}
		}
	}
	for _, g := range o.Goroutines {
		if g.Body != nil {
			fmt.Fprintf(out, "\nThe actors Model.Go[%q] starts run the function literal, which offers:\n\n", g.Key)
			describe(out, file, *g.Body, follow)
		}
	}
}

func channelNote(c engine.ChannelSite) string {
	var notes []string
	if c.Uses > 1 {
		notes = append(notes, fmt.Sprintf("%d uses", c.Uses))
	}
	if c.Select {
		notes = append(notes, "select case")
	}
	if c.Range {
		notes = append(notes, "range loop; a receive on each turn when it ranges over a channel")
	}
	if c.Variables > 1 {
		notes = append(notes, fmt.Sprintf("names %d variables, so it cannot be bound", c.Variables))
	}
	if c.Deferred {
		notes = append(notes, "deferred")
	}
	if c.Nested {
		notes = append(notes, "nested in another expression, so it cannot be bound")
	}
	return parenthesized(notes)
}

func parenthesized(notes []string) string {
	if len(notes) == 0 {
		return ""
	}
	return "  (" + strings.Join(notes, "; ") + ")"
}

func callNote(c engine.CallSite) string {
	var notes []string
	if c.Uses > 1 {
		notes = append(notes, fmt.Sprintf("%d uses", c.Uses))
	}
	if c.Deferred {
		notes = append(notes, "deferred")
	}
	if c.Nested {
		notes = append(notes, "nested in another expression, so it cannot be bound")
	} else if len(c.Follow) > 0 {
		notes = append(notes, "-follow "+c.Key+"="+strings.Join(c.Follow, " or ")+" steps through it")
	}
	if c.Sync != "" {
		notes = append(notes, fmt.Sprintf("meaning from the Sync entry %q", c.Sync))
	}
	return parenthesized(notes)
}

// doctor says which checker a check runs. It fetches one as a check does.
func doctor(ctx context.Context, out io.Writer) error {
	checker, err := everystate.Find(ctx, out)
	if err != nil {
		return err
	}
	version, err := everystate.VersionOf(ctx, checker.Path)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "everystate %s at %s (%s)\n", version, checker.Path, checker.From)
	if checker.Passed != "" {
		fmt.Fprintf(out, "not used, from PATH: %s\n", checker.Passed)
	}
	if version != everystate.Version {
		fmt.Fprintf(out, "warning: this go2tla is tested with everystate %s, and another version may miss a violation: unset EVERYSTATE_BIN to run %[1]s\n", everystate.Version)
	}
	return nil
}
