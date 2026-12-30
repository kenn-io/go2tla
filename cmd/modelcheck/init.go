package main

import (
	"errors"
	"fmt"
	"go/format"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/tla"
)

// starter is a check that compiles and runs but does not pass: its rule is a
// placeholder that fails in the first state. A starter that passed would look
// like a result while checking nothing.
type starter struct {
	// untyped says why the Go types could not be loaded, if they could not.
	untyped string
	// model is what the written test declares, with File as given on the
	// command line. The test names the file relative to its own directory.
	model    modelcheck.Model
	contract string
	// files maps a base name to its content.
	files map[string]string
	test  string
}

const placeholder = "RuleNotWrittenYet"

// declared is the Model.Sync entries the starter writes, in the order the
// functions first use them, and what it tells the author about the rest.
type declared struct {
	keys    []string
	entries map[string]modelcheck.Primitive
	// types gives the Go type of each key, for a comment.
	types map[string]string
	// unmodeled gives, for a call, why its sync type has no built-in meaning.
	unmodeled map[string]string
	// untyped says why the Go types could not be relied on, if they could not.
	untyped string
	// choices lists the keys whose sharing the author must state, and
	// actors names the callers for a ByActor choice.
	choices map[string]bool
	actors  []string
	// guesses are receivers that look like a mutex by their method names.
	// Without types that is not enough to declare them.
	guesses []string
	// dropped gives, for a key left out of Sync, why: the code writes a
	// value of its type, which the check refuses. Its calls are listed in
	// Calls to bind by hand.
	dropped map[string]string
}

// recognize turns what Inspect recognized into Sync entries.
//
// Each spelling is one entry, and different spellings are different values:
// the starter never joins them. One spelling that the types place in two
// values, such as s.mu on two types, is one entry too, and the check asks
// whether it is one value. Joining and splitting are the author's to do,
// with Name and ByActor.
func recognize(outlines []modelcheck.Outline) (declared, error) {
	d := declared{entries: map[string]modelcheck.Primitive{}, types: map[string]string{}, unmodeled: map[string]string{}}
	first := map[string]int{}
	for i, o := range outlines {
		if o.Untyped != "" {
			d.untyped = o.Untyped
		}
		for _, site := range o.Sync {
			if site.Kind == "" {
				for _, call := range site.Calls {
					d.unmodeled[call] = site.Type + " has no built-in meaning: " + site.Unmodeled
				}
				continue
			}
			entry := modelcheck.Primitive{Kind: site.Kind}
			if known, ok := d.entries[site.Key]; ok {
				if known.Kind != entry.Kind {
					return d, fmt.Errorf("%s is a %s in %s and a %s in %s; a Sync entry has one Kind, so one check cannot hold both",
						site.Key, d.types[site.Key], outlines[first[site.Key]].Function, site.Type, o.Function)
				}
				continue
			}
			d.keys = append(d.keys, site.Key)
			d.entries[site.Key] = entry
			d.types[site.Key] = site.Type
			first[site.Key] = i
		}
	}
	// Without types for a receiver, its method names are a guess.
	if d.untyped != "" {
		bindable := map[string]bool{}
		for _, o := range outlines {
			for _, c := range o.Calls {
				bindable[c.Key] = true
			}
		}
		for _, o := range outlines {
			for _, c := range o.Calls {
				receiver, ok := strings.CutSuffix(c.Key, ".Lock")
				if _, known := d.entries[receiver]; ok && !known && bindable[receiver+".Unlock"] && !slices.Contains(d.guesses, receiver) {
					d.guesses = append(d.guesses, receiver)
				}
			}
		}
	}
	return d, nil
}

// drop leaves refused keys for the author to bind by hand. Keep the
// probe and the starter in sync, including the order of surviving keys.
func (d *declared) drop(probe map[string]modelcheck.Primitive, why string, refused func(string) bool) bool {
	before := len(d.keys)
	d.keys = slices.DeleteFunc(d.keys, func(key string) bool {
		if !refused(key) {
			return false
		}
		d.dropped[key] = why
		delete(d.entries, key)
		delete(probe, key)
		return true
	})
	return len(d.keys) < before
}

// declaredKey reports whether the starter declares key in Sync.
func declaredKey(d declared, key string) bool {
	_, ok := d.entries[key]
	return ok
}

// literal writes a Sync entry as Go source.
func literal(p modelcheck.Primitive) string {
	fields := []string{"Kind: modelcheck." + string(p.Kind)}
	if p.Name != "" {
		fields = append(fields, fmt.Sprintf("Name: %q", p.Name))
	}
	if len(p.ByActor) > 0 {
		var actors []string
		for _, actor := range slices.Sorted(maps.Keys(p.ByActor)) {
			actors = append(actors, fmt.Sprintf("%q: %q", actor, p.ByActor[actor]))
		}
		fields = append(fields, "ByActor: map[string]string{"+strings.Join(actors, ", ")+"}")
	}
	return "{" + strings.Join(fields, ", ") + "}"
}

// capitalized turns "cache.get" into "Get", for a default name.
func capitalized(function string) string {
	name := []rune(function[strings.LastIndexByte(function, '.')+1:])
	return string(unicode.ToUpper(name[0])) + string(name[1:])
}

// build starts a check of the functions in file. One function is run by every
// actor. Several functions race each other, one actor each.
func build(file string, functions []string, contract string, actors []string, follow map[string]string) (starter, error) {
	var outlines []modelcheck.Outline
	for _, function := range functions {
		o, err := modelcheck.Inspect(file, function)
		if err != nil {
			return starter{}, err
		}
		if len(o.Unsupported) > 0 {
			var b strings.Builder
			fmt.Fprintf(&b, "%s: cannot model %s", file, o.Function)
			for _, p := range o.Unsupported {
				fmt.Fprintf(&b, "\n  %s:%d:%d: %s", file, p.Pos.Line, p.Pos.Column, p.Message)
			}
			return starter{}, errors.New(b.String())
		}
		outlines = append(outlines, o)
	}
	if contract == "" {
		contract = capitalized(outlines[0].Function)
	}
	if !tla.Name(contract) || contract == "GoFlow" || contract == "GoProbe" {
		return starter{}, fmt.Errorf("contract name %q must be letters, digits and underscores, start with a letter, and not be GoFlow or GoProbe", contract)
	}
	switch {
	case len(actors) == 0 && len(outlines) == 1:
		actors = []string{"First", "Second"}
	case len(actors) == 0:
		for _, o := range outlines {
			actors = append(actors, capitalized(o.Function))
		}
		// Methods of two types can share a name. Name those callers by the
		// type as well.
		plain := slices.Clone(actors)
		for i, o := range outlines {
			receiver, _, isMethod := strings.Cut(o.Function, ".")
			shared := slices.Index(plain, plain[i]) != i || slices.Contains(plain[i+1:], plain[i])
			if isMethod && shared {
				actors[i] = capitalized(receiver) + plain[i]
			}
		}
	case len(outlines) > 1 && len(actors) != len(outlines):
		return starter{}, fmt.Errorf("%d functions need %d actor names, got %d", len(outlines), len(outlines), len(actors))
	}

	base := filepath.Base(file)
	s := starter{
		contract: contract,
		model:    modelcheck.Model{Actors: actors, Calls: map[string][]string{}},
		test:     snake(contract) + "_modelcheck_test.go",
	}
	var selection, running string
	if len(outlines) == 1 {
		s.model.File, s.model.Function = file, outlines[0].Function
		selection = fmt.Sprintf("File: %q, Function: %q,", base, outlines[0].Function)
		running = strings.Join(actors, " and ") + " each run " + outlines[0].Function + "."
	} else {
		s.model.Processes = map[string]modelcheck.Process{}
		selection = "Processes: map[string]modelcheck.Process{\n"
		var runs []string
		for i, o := range outlines {
			s.model.Processes[actors[i]] = modelcheck.Process{File: file, Function: o.Function}
			selection += fmt.Sprintf("%q: {File: %q, Function: %q},\n", actors[i], base, o.Function)
			runs = append(runs, actors[i]+" runs "+o.Function+".")
		}
		selection += "},"
		running = strings.Join(runs, "\n// ")
	}

	// Followed functions offer their keys too, after the function that calls
	// them. A lock is often taken there and nowhere else.
	names := make([]string, len(outlines))
	for i, o := range outlines {
		names[i] = o.Function
	}
	if len(follow) > 0 {
		s.model.Follow = follow
		var err error
		if outlines, err = modelcheck.InspectModel(s.model); err != nil {
			return starter{}, err
		}
	}
	followed := func(o modelcheck.Outline, key string) bool {
		_, own := follow[o.Function+": "+key]
		_, plain := follow[key]
		return own || plain
	}
	// A function a call follows lists its sync types spelled as the caller
	// spells them, as its other keys are.
	sync, err := recognize(outlines)
	if err != nil {
		return starter{}, err
	}
	s.model.Sync = sync.entries
	s.untyped = sync.untyped
	// A value the types place in two values, or in each caller's copy,
	// needs the author to say whether the callers share it. The starter
	// writes both choices, and its first run asks.
	sync.choices, sync.dropped = map[string]bool{}, map[string]string{}
	probe := s.model
	for {
		_, err := modelcheck.Generate(probe, contract)
		if err == nil || errors.Is(err, modelcheck.ErrUnboundGo) {
			break // the starter's first run reports it
		}
		// A value not at a place the check can follow is left for the
		// author to bind by hand.
		if place, ok := errors.AsType[*modelcheck.SyncPlaceError](err); ok {
			if !sync.drop(probe.Sync, err.Error(), func(key string) bool { return key == place.Key }) {
				return starter{}, err
			}
			continue
		}
		// A value the code may replace has no built-in meaning here. Its
		// calls are left for the author to bind.
		if write, ok := errors.AsType[*modelcheck.SyncWriteError](err); ok {
			// An unknown write may replace any value. OnceFunc holders
			// have the Kind of the sync.Once they contain.
			if !sync.drop(probe.Sync, write.Error(), func(key string) bool {
				return write.Type == "" || sync.types[key] == write.Type || "sync."+string(sync.entries[key].Kind) == write.Type
			}) {
				return starter{}, err
			}
			continue
		}
		choice, ok := errors.AsType[*modelcheck.SyncChoiceError](err)
		if !ok {
			return starter{}, err
		}
		if sync.choices[choice.Key] {
			break
		}
		if len(sync.choices) == 0 {
			probe.Sync = maps.Clone(s.model.Sync)
		}
		sync.choices[choice.Key] = true
		entry := probe.Sync[choice.Key]
		entry.Name = choice.Key
		probe.Sync[choice.Key] = entry
	}
	sync.actors = actors
	// The contract starts with a placeholder variable. The mutexes and flags
	// in Sync have state of their own, which the contract does not declare.
	variables := "state"
	supplied := ""
	if len(sync.keys) > 0 {
		var listed []string
		for _, key := range sync.keys {
			listed = append(listed, fmt.Sprintf("%s (%s)", key, sync.types[key]))
		}
		// A value is known by its key until the author names it.
		name := strconv.Quote(sync.keys[0])
		supplied = "\\* Model.Sync in the test gives these their Go meaning, with state of their\n\\* own. Do not model them here: " + strings.Join(listed, ", ") + ".\n" +
			"\\* To read one in a rule or an action, add EXTENDS GoSync above and write\n\\* GoSyncState(" + name + ").\n\n"
	}

	tla := fmt.Sprintf(`---- MODULE %[1]s ----
\* Contract for %[2]s in %[3]s. modelcheck reads the order of calls,
\* assignments and branches from the Go source. This module says what the bound
\* ones do to the state the callers share, and which states must never be reached.

\* Add a variable for each fact the rule needs.
VARIABLES %[4]s
vars == <<%[4]s>>
Init == %[4]s = "start"

%[5]s\* A bound call or assignment names an action. It takes self, the caller's
\* name, and must say what happens to every variable, for example:
\*   Load(self) == loads' = loads + 1 /\ UNCHANGED <<%[4]s>>

\* The rule. Replace FALSE with what must hold in every state the callers can
\* reach, for example loads <= 1. Then rename it here and in %[1]s.cfg.
%[6]s == FALSE
====
`, contract, strings.Join(names, " and "), base, variables, supplied, placeholder)

	// Each key is listed once, at its first use, across the functions.
	var calls, assigns, conditions, follows strings.Builder
	var seenCalls, seenAssigns, seenConditions []string
	for _, key := range slices.Sorted(maps.Keys(follow)) {
		fmt.Fprintf(&follows, "\t\t\t%q: %q,\n", key, follow[key])
	}
	first := func(seen *[]string, key string) bool {
		if slices.Contains(*seen, key) {
			return false
		}
		*seen = append(*seen, key)
		return true
	}
	// The keys of a function literal that a go statement starts are listed
	// with those of the function around it.
	listed := withLiterals(outlines)
	for _, o := range listed {
		for _, c := range o.Calls {
			key := limited(o, c.Key, c.Ambiguous)
			switch {
			case c.Conflict || followed(o, c.Key) || !first(&seenCalls, key):
			case c.Sync != "" && declaredKey(sync, c.Sync) && sync.entries[c.Sync].Kind != modelcheck.Once:
				// Sync gives the call its meaning.
			case c.Sync != "" && declaredKey(sync, c.Sync):
				// Sync decides which caller runs the function. An action
				// here says what the function does.
				fmt.Fprintf(&calls, "\t\t\t// %q: {\"Action\"}, // %s, line %d; what the function it runs does\n", key, o.Function, c.Pos.Line)
			case !c.Nested:
				note := ""
				if reason := sync.unmodeled[c.Key]; reason != "" {
					note = "; " + reason
				}
				if _, gone := sync.dropped[c.Sync]; gone && c.Sync != "" {
					note = "; " + c.Sync + " is left out of Sync, see above"
				}
				fmt.Fprintf(&calls, "\t\t\t// %q: {\"Action\"}, // %s, line %d%s\n", key, o.Function, c.Pos.Line, note)
				if len(c.Follow) > 0 {
					fmt.Fprintf(&follows, "\t\t\t// %q: %q, // %s, line %d\n", key, c.Follow[0], o.Function, c.Pos.Line)
				}
			}
		}
		for _, a := range o.Assigns {
			// A name that is two variables is bound one statement at a time.
			keys := []string{limited(o, a.Key, a.Ambiguous)}
			if a.Variables > 1 {
				keys = a.Statements
			}
			for _, key := range keys {
				if !a.Conflict && first(&seenAssigns, key) {
					fmt.Fprintf(&assigns, "\t\t\t// %q: {\"Action\"}, // %s, line %d\n", key, o.Function, a.Pos.Line)
				}
			}
		}
		for _, c := range o.Conditions {
			// A branch on the result of a declared call follows that result.
			if _, declared := sync.entries[c.Sync]; declared {
				continue
			}
			for _, key := range append([]string{c.Key}, c.Terms...) {
				if first(&seenConditions, key) {
					fmt.Fprintf(&conditions, "\t\t\t// %q: \"TRUE\", // %s, line %d\n", key, o.Function, c.Pos.Line)
				}
			}
		}
	}
	// Channel operations and go statements get a section each, written only
	// when a function has one, so other starters stay as they were.
	var extra strings.Builder
	for _, kind := range []struct{ op, field, comment string }{
		{"send", "Sends", "Bind a channel to the action that says when a send on it can happen and\n// what it does, as Acquire does for a lock. One left out never waits."},
		{"receive", "Receives", "Bind a channel to the action that says when a receive from it can happen\n// and what it does. One left out never waits. In a select, a case left out\n// can always be taken."},
		{"close", "Closes", "Bind a channel to the action that closes it."},
	} {
		var lines strings.Builder
		var seen []string
		// Bindings are shared, so a key that cannot be bound in one of the
		// functions cannot be bound in the others.
		refused := map[string]bool{}
		for _, o := range listed {
			for _, c := range o.Channels {
				if c.Op == kind.op && (c.Nested || c.Variables > 1) {
					refused[c.Key] = true
				}
			}
		}
		for _, o := range listed {
			for _, c := range o.Channels {
				if c.Op != kind.op || refused[c.Key] || !first(&seen, c.Key) {
					continue
				}
				note := ""
				if c.Range {
					note = "; only when the loop ranges over a channel"
				}
				fmt.Fprintf(&lines, "// %q: {\"Action\"}, // %s, line %d%s\n", c.Key, o.Function, c.Pos.Line, note)
			}
		}
		if lines.Len() > 0 {
			fmt.Fprintf(&extra, "// %s\n%s: map[string][]string{\n%s},\n", kind.comment, kind.field, lines.String())
		}
	}
	// A key that two of the keyOwners have is one list of actors for both,
	// which the generator refuses. Such a key is written with its function.
	keyOwners := map[string][]string{}
	for _, o := range listed {
		for _, g := range o.Goroutines {
			if !slices.Contains(keyOwners[g.Key], g.Qualified) {
				keyOwners[g.Key] = append(keyOwners[g.Key], g.Qualified)
			}
		}
	}
	goKey := func(g modelcheck.GoSite) string {
		if len(keyOwners[g.Key]) > 1 {
			return g.Qualified
		}
		return g.Key
	}
	started := strings.Builder{}
	var seenStarts []string
	for _, o := range listed {
		for _, g := range o.Goroutines {
			key := goKey(g)
			switch {
			case !first(&seenStarts, key) || g.Variables > 1:
			case g.Bind:
				fmt.Fprintf(&started, "// %q: {\"Started\"}, // %s, line %d; it may run code of this package, so bind it or write {} to start nothing modeled\n", key, o.Function, g.Pos.Line)
			default:
				fmt.Fprintf(&started, "// %q: {\"Started\"}, // %s, line %d\n", key, o.Function, g.Pos.Line)
			}
		}
	}
	if started.Len() > 0 {
		fmt.Fprintf(&extra, "// Name the actors a go statement starts, and list them in Actors. Give each\n// its function in Processes, except for \"func\", whose actors run the\n// function literal. A go statement whose callee may run code of this package\n// must be listed, with actors or with {} to start nothing modeled; any other\n// left out starts nothing.\nGo: map[string][]string{\n%s},\n", started.String())
	}
	// The block is left out when the functions call nothing declared beside them.
	stepping := ""
	if follows.Len() > 0 {
		stepping = `
		// Name the function a call runs to step through it where the call is,
		// instead of binding the call. Its keys are then spelled as the caller
		// spells what it passes, and "Function: key" binds a key in one function only.
		Follow: map[string]string{
` + follows.String() + "\t\t},"
	}
	var quoted []string
	for _, a := range actors {
		quoted = append(quoted, fmt.Sprintf("%q", a))
	}
	test, err := format.Source(fmt.Appendf(nil, `package %[1]s_test

import (
	"testing"

	"go.kenn.io/go2tla"
)

// Can the callers break the rule in %[3]s.tla when they run at the same time?
// %[2]s
func TestModelcheck%[3]s(t *testing.T) {
	model := modelcheck.Model{
		Actors: []string{%[5]s},
		%[4]s
		// Bind each call that reads or changes the state in %[3]s.tla to the
		// action that describes it. A call left out is assumed to change nothing.
		Calls: map[string][]string{
%[6]s		},%[9]s
		// Bind each assignment that reads or changes that state in the same way.
		// A local that holds what was read counts: bind it to an action that
		// remembers the value, so a later branch can test what the caller saw.
		Assigns: map[string][]string{
%[8]s		},
		// Give a branch its meaning in the model. A branch left out is explored
		// both ways.
		Conditions: map[string]string{
%[7]s		},
		%[10]s
%[11]s	}
	modelcheck.Verify(t, model, "%[3]s.tla")
}
`, strings.TrimSuffix(outlines[0].Package, "_test"), running, contract, selection, strings.Join(quoted, ", "), calls.String(), conditions.String(), assigns.String(), stepping, extra.String(), sync.source()))
	if err != nil {
		return starter{}, fmt.Errorf("format the starter test: %w", err)
	}
	s.files = map[string]string{
		contract + ".tla": tla,
		contract + ".cfg": "INIT GoInit\nNEXT GoNext\nINVARIANT " + placeholder + "\n",
		s.test:            string(test),
	}
	// The first probe checks the actual starter. Only dropping a key
	// after a provisional sharing choice can leave it unchecked.
	if len(sync.choices) > 0 && len(sync.dropped) > 0 {
		var choice *modelcheck.SyncChoiceError
		if _, err := modelcheck.Generate(s.model, contract); err != nil && !errors.Is(err, modelcheck.ErrUnboundGo) && !errors.As(err, &choice) {
			return starter{}, err
		}
	}
	return s, nil
}

// withLiterals adds, after each outline, the outline of every function
// literal its go statements start.
func withLiterals(outlines []modelcheck.Outline) []modelcheck.Outline {
	var all []modelcheck.Outline
	var visit func(modelcheck.Outline)
	visit = func(o modelcheck.Outline) {
		all = append(all, o)
		for _, g := range o.Goroutines {
			if g.Body != nil {
				visit(*g.Body)
			}
		}
	}
	for _, o := range outlines {
		visit(o)
	}
	return all
}

// limited spells a key that two of the functions use for different things
// so that it binds in o alone.
func limited(o modelcheck.Outline, key string, ambiguous bool) string {
	if ambiguous {
		return o.Function + ": " + key
	}
	return key
}

// snake turns ParseHTTPHeader into parse_http_header for a file name.
func snake(name string) string {
	runes := []rune(name)
	var b strings.Builder
	for i, r := range runes {
		if i > 0 && unicode.IsUpper(r) && (!unicode.IsUpper(runes[i-1]) || i+1 < len(runes) && unicode.IsLower(runes[i+1])) && runes[i-1] != '_' {
			b.WriteByte('_')
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return b.String()
}

// source is the Sync field of the starter's model.
func (d declared) source() string {
	var b strings.Builder
	if len(d.keys) > 0 {
		b.WriteString("\t\t// Go sync types, as the package's types name them. Their calls get Go's\n\t\t// meaning from the generator, so the contract does not describe them.\n")
		b.WriteString("\t\tSync: map[string]modelcheck.Primitive{\n")
		for _, key := range d.keys {
			note := d.types[key]
			if !d.choices[key] {
				fmt.Fprintf(&b, "\t\t\t%q: %s, // %s\n", key, literal(d.entries[key]), note)
				continue
			}
			// Both choices, for the author to pick one.
			shared, apart := d.entries[key], d.entries[key]
			shared.Name = key
			apart.ByActor = map[string]string{}
			for _, actor := range d.actors {
				apart.ByActor[actor] = actor + "'s " + key
			}
			fmt.Fprintf(&b, "\t\t\t// The Go types cannot say whether the callers share %s (%s).\n", key, note)
			b.WriteString("\t\t\t// The check refuses to guess. Replace the next line with one of the two below it.\n")
			fmt.Fprintf(&b, "\t\t\t%q: %s,\n", key, literal(d.entries[key]))
			fmt.Fprintf(&b, "\t\t\t// %q: %s, // one value every caller shares\n", key, literal(shared))
			fmt.Fprintf(&b, "\t\t\t// %q: %s, // one value for each caller\n", key, literal(apart))
		}
		b.WriteString("\t\t},\n")
	}
	for _, key := range slices.Sorted(maps.Keys(d.dropped)) {
		fmt.Fprintf(&b, "\t\t// %s (%s) is left out of Sync, and its calls are listed in Calls to\n\t\t// bind by hand. The check refused it: %s\n", key, d.types[key], d.dropped[key])
	}
	if d.untyped != "" && len(d.guesses) > 0 {
		fmt.Fprintf(&b, "\t\t// %s look like sync.Mutex values, but the Go types could not be\n\t\t// loaded, and Sync needs them. Bind their Lock and Unlock calls to\n\t\t// actions in Calls instead.\n", strings.Join(d.guesses, ", "))
	}
	return b.String()
}

func initCheck(out io.Writer, file string, functions []string, contract string, actors []string, follow map[string]string) error {
	s, err := build(file, functions, contract, actors, follow)
	if err != nil {
		return err
	}
	dir := filepath.Dir(file)
	names := slices.Sorted(maps.Keys(s.files))
	for _, name := range names {
		if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
			return fmt.Errorf("%s already exists; pass -contract to choose another name", filepath.Join(dir, name))
		}
	}
	for _, name := range names {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(s.files[name]), 0o644); err != nil {
			return err
		}
		fmt.Fprintln(out, "wrote", path)
	}
	pkg := filepath.ToSlash(dir)
	if !filepath.IsAbs(dir) && !strings.HasPrefix(pkg, ".") {
		pkg = "./" + pkg
	}
	if s.untyped != "" {
		fmt.Fprintf(out, "\nThe Go types could not be relied on, so sync types may be missing from Sync: %s\n", s.untyped)
	}
	fmt.Fprintf(out, `
The check fails until you write its rule:
  1. In %[1]s.tla, add the state the rule needs and replace %[2]s.
  2. In %[3]s, bind the calls that read or change that state.
  3. go test -count=1 -run '^TestModelcheck%[1]s$' %[4]s
`, s.contract, placeholder, s.test, pkg)
	return nil
}
