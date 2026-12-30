package effects_test

import (
	"fmt"
	"go/token"
	"go/types"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"

	"go.kenn.io/go2tla/internal/effects"
	"golang.org/x/tools/go/gcexportdata"
	"golang.org/x/tools/go/packages"
)

// Each function says what it does to its first parameter. "write" is a write
// of memory it leads to, "lost" one the analysis cannot rule out, "passed" one
// that depends on another parameter, and "kept" a reference that outlives the
// call. A function that is missing a word must not have it.
func TestSummaries(t *testing.T) {
	a, pkg := load(t)
	for name, want := range map[string]string{
		"Read": "", "Copied": "", "CallRead": "", "Copy": "", "CallHook": "", "ReadInner": "",
		"Set": "write", "SetNext": "write", "Local": "write", "Even": "write", "Odd": "write", "Shared": "write",
		"Defer": "write", "Closure": "write", "CallSet": "write", "CallHookOn": "write", "SetInner": "write", "Asserted": "write", "Unsafe": "write", "UseGeneric": "write",
		"UseSetVia": "write", "UseSetFieldVia": "write", "SetTakenEither": "write", "SetTaken": "write", "UseReadVia": "",
		"Keep": "kept", "Give": "kept", "Wrap": "kept", "Start": "write kept",
		// The entries of readers.go, each with a neighbor that writes. The error of
		// an encoder may be one of the value it was given.
		"Print": "", "Encode": "kept", "Decode": "", "Matches": "", "Digest": "", "Compare": "", "ReflectRead": "", "ReflectNew": "",
		"EncodeTimed": "", "EncodeError": "", "EncodeText": "", "EncodeTree": "", "EncodeTreeError": "kept", "EncodeAnyError": "lost", "EncodeAs": "lost", "ParseCert": "", "ParseKey": "", "ParseEC": "", "CheckCert": "", "VerifyKey": "", "VerifyEC": "",
		"AtomicRead": "", "Compress": "", "AsRead": "", "CloneMap": "",
		"Lines": "", "LinesInto": "write", "LinesFrom": "write", "Tokens": "", "TokensFrom": "write", "EncodeTo": "kept", "EncodeCounts": "write kept",
		"DecodeInto": "write kept", "Reflect": "write", "Atomic": "write", "AfterSet": "write kept", "AsWrite": "write", "CloneMapDeep": "write",
		"Call": "passed", "Dynamic": "passed", "Assembly": "lost", "CallInstalled": "lost",
	} {
		s := a.Of(pkg.Scope().Lookup(name).(*types.Func))
		got := ""
		add := func(word string, ok bool) {
			if ok && got != "" {
				got += " "
			}
			if ok {
				got += word
			}
		}
		add("write", len(s.Writes(0)) > 0)
		_, lost := s.Unknown(0)
		_, passed := s.Passed(0)
		_, _, global := s.Global(0)
		add("lost", lost)
		add("passed", passed)
		returned := false
		for _, r := range s.Results {
			returned = returned || r.Gives(0)
		}
		add("kept", !lost && !passed && (global || returned))
		if got != want {
			t.Errorf("%s: got %q, want %q\n%v %v %v", name, got, want, fmt.Sprintf("%+v", s.Writes(0)), effectsOf(s.Unknown(0)), effectsOf(s.Passed(0)))
		}
	}
	// The analysis does not tell an object's own buffer from what it wraps once
	// both have crossed a call. It takes these to write, and they do not.
	for _, name := range []string{"Buffered", "BufferedReset"} {
		s := a.Of(pkg.Scope().Lookup(name).(*types.Func))
		if _, lost := s.Unknown(0); !lost && len(s.Writes(0)) == 0 {
			t.Errorf("%s: read now, so say so", name)
		}
	}
	// A link that crosses a call may be one the analysis only knows it lost.
	for _, name := range []string{
		"EncodeRSA", "EncodeRSAAny", "ScanInto", "Query", "Send", "CallSetter", "SetGot", "SetGetter", "DoMade", "DoPromoted", "SetNested", "SetPicked", "DoHidden", "AsUnwraps",
		"LinesSplit", "EncodeWith", "SetThrough", "SetFilled", "SetLent", "SetNextOf", "Poke",
	} {
		s := a.Of(pkg.Scope().Lookup(name).(*types.Func))
		_, lost := s.Unknown(0)
		_, passed := s.Passed(0)
		if len(s.Writes(0)) == 0 && !lost && !passed {
			t.Errorf("%s: the analysis says it only reads", name)
		}
	}
	// A write names the memory it is to, and no other.
	node := pkg.Scope().Lookup("Node").Type()
	field := func(name string) effects.Cell {
		for f := range node.Underlying().(*types.Struct).Fields() {
			if f.Name() == name {
				return effects.FieldOf(node, f)
			}
		}
		t.Fatalf("Node has no field %s", name)
		return effects.Cell{}
	}
	for name, want := range map[string]effects.Cell{
		"Set": field("N"), "SetNext": field("N"), "Local": field("N"), "Odd": field("N"), "CallSet": field("N"), "SetInner": field("N"), "AsWrite": field("N"),
		"Store": field("Next"), "Shared": effects.Location(types.Typ[types.Byte]), "Atomic": effects.Location(types.Typ[types.Int64]),
		"UseGeneric": effects.Location(types.NewMap(types.Typ[types.String], types.Typ[types.Int])),
	} {
		s := a.Of(pkg.Scope().Lookup(name).(*types.Func))
		if got := slices.Collect(maps.Keys(s.Writes(0))); len(got) != 1 || got[0] != want {
			t.Errorf("%s: writes %v, want %v alone", name, got, want)
		}
		if _, w, ok := effects.Touches(s.Writes(0), map[effects.Cell]bool{want: true}); !ok {
			t.Errorf("%s: a caller that looks at %v is not told of the write", name, want)
		} else if w.String() == "" {
			t.Errorf("%s: no reason for the write", name)
		}
		if _, _, ok := effects.Touches(s.Writes(0), map[effects.Cell]bool{field("Any"): true}); ok {
			t.Errorf("%s: a caller that looks only at Node.Any is told of a write", name)
		}
	}
	spelled := a.Of(pkg.Scope().Lookup("Spelled").(*types.Func))
	for o, elem := range []types.Type{types.NewPointer(node), types.Universe.Lookup("any").Type()} {
		if _, _, ok := effects.Touches(spelled.Writes(o), map[effects.Cell]bool{effects.Location(elem): true}); !ok {
			t.Errorf("Spelled: the write to a %v goes by another name: %v", elem, spelled.Writes(o))
		}
	}
	for name, want := range map[string]bool{"RunHook": true, "DoHook": true, "ReadHook": false, "Read": false, "LogLine": true, "PutTally": true, "PutTallyBy": true, "SetRooted": true, "PutSaved": true, "PutSavedGlobal": true, "PutTwice": true, "PutBoxed": true, "AskAlone": false} {
		if got := len(a.Of(pkg.Scope().Lookup(name).(*types.Func)).GlobalWrites) > 0; got != want {
			t.Errorf("%s: may write what package variables lead to: got %t, want %t", name, got, want)
		}
	}
	crate := pkg.Scope().Lookup("SetCrate").(*types.Func).Signature().Params().At(0).Type().Underlying().(*types.Pointer).Elem()
	// A write of a whole value is one to each location inside it, however deep,
	// and a channel is the same one whichever end of it the type names.
	for name, cells := range map[string][]effects.Cell{
		"SetWhole":    {field("N"), effects.Location(node)},
		"SetOuter":    {field("N"), effects.FieldOf(pkg.Scope().Lookup("Outer").Type(), pkg.Scope().Lookup("Outer").Type().Underlying().(*types.Struct).Field(0))},
		"SetAll":      {field("N")},
		"SetNodeTo":   {field("N")},
		"SetCrate":    {effects.FieldOf(crate, crate.Underlying().(*types.Struct).Field(0))},
		"SendEnd":     {effects.Location(types.NewChan(types.SendRecv, types.Typ[types.Int]))},
		"TakeEnd":     {effects.Location(types.NewChan(types.SendRecv, types.Typ[types.Int]))},
		"CloseEnd":    {effects.Location(types.NewChan(types.SendRecv, types.Typ[types.Int]))},
		"UseCloseVia": {effects.Location(types.NewChan(types.SendRecv, types.Typ[types.Int]))},
		"UseSetVia":   {field("N")}, "UseSetFieldVia": {field("N")}, "SetTaken": {field("N")}, "SetTakenEither": {field("N")},
	} {
		s := a.Of(pkg.Scope().Lookup(name).(*types.Func))
		for _, c := range cells {
			if _, _, ok := effects.Touches(s.Writes(0), map[effects.Cell]bool{c: true}); !ok {
				t.Errorf("%s: the write does not reach %v: %v", name, c, s.Writes(0))
			}
		}
	}
	// A method of another signature is not the one an interface has.
	itself, _ := a.Of(pkg.Scope().Lookup("CallAdd").(*types.Func)).Runs(0)
	for run := range itself {
		for name, want := range map[string]bool{"Fits": true, "Other": false} {
			if m, _ := a.MethodOf(types.NewPointer(pkg.Scope().Lookup(name).Type()), run); m != nil != want {
				t.Errorf("CallAdd: runs the method of %s: got %t, want %t", name, m != nil, want)
			}
		}
	}
	if len(itself) != 1 {
		t.Errorf("CallAdd: got the calls %v", itself)
	}
	// A caller has to look at the type of an element for a call by its type.
	for name, want := range map[string]bool{"AddEach": true, "AddEachAny": true, "AddFits": true, "AddHeld": true, "AddList": false} {
		_, inside := a.Of(pkg.Scope().Lookup(name).(*types.Func)).Runs(0)
		found := false
		for run := range inside {
			if run.Method == "Add" {
				found = true
				if run.Nested != want {
					t.Errorf("%s: the call of Add is marked as nested: got %t, want %t", name, run.Nested, want)
				}
			}
		}
		if !found {
			t.Errorf("%s: no call of Add on what it is given: %v", name, inside)
		}
	}
	// fmt only names the type of what %T prints.
	for name, want := range map[string]bool{"TypeName": false, "TypeAndNode": true} {
		s := a.Of(pkg.Scope().Lookup(name).(*types.Func))
		itself, inside := s.Runs(0)
		if got := len(itself)+len(inside) > 0 || s.Results[0].Gives(0); got != want {
			t.Errorf("%s: may call a method of the node, or keep it: got %t, want %t", name, got, want)
		}
	}
	// A method known to leave what it is called on as it was may still write
	// package state.
	roots, pkg := packagesIn(t, "testdata/lib", ".")
	known := effects.New(roots...)
	known.Reads = func(fn *types.Func) bool { return fn.Name() == "Tick" }
	tick, _, _ := types.LookupFieldOrMethod(types.NewPointer(node), true, pkg, "Tick")
	ticks := known.Of(tick.(*types.Func))
	if len(ticks.Writes(0)) > 0 || len(ticks.GlobalWrites) == 0 {
		t.Errorf("Tick: writes %v, and to package state %v", ticks.Writes(0), ticks.GlobalWrites)
	}
	if failed := a.Failures(); len(failed) > 0 {
		t.Errorf("the analysis failed: %v", failed)
	}
	into := a.Of(pkg.Scope().Lookup("Store").(*types.Func))
	if len(into.Keepers(1)) != 1 {
		t.Errorf("Store: its first parameter should keep the second, got %v", into.Keepers(1))
	}
}

// Analyses of one process share the summaries of packages no edit changes. One
// must not see a summary another is still working on, which -race reports.
func TestSharedSummariesAreFinished(t *testing.T) {
	roots, pkg := packagesIn(t, "testdata/lib", ".")
	var names []string
	for _, name := range pkg.Scope().Names() {
		if _, ok := pkg.Scope().Lookup(name).(*types.Func); ok {
			names = append(names, name)
		}
	}
	said := make([]map[string]string, 16)
	var group sync.WaitGroup
	start := make(chan bool)
	for i := range said {
		said[i] = map[string]string{}
		a := effects.New(roots...)
		a.Fixed = func(*packages.Package) bool { return true }
		// Reading the source first lets them all ask at once.
		a.Of(pkg.Scope().Lookup("Read").(*types.Func))
		group.Go(func() {
			<-start
			for j := range names {
				name := names[(j+i%2)%len(names)]
				s := a.Of(pkg.Scope().Lookup(name).(*types.Func))
				w, lost := s.Unknown(0)
				said[i][name] = fmt.Sprint(s.Writes(0), w, lost)
			}
		})
	}
	close(start)
	group.Wait()
	for i := range said {
		for _, name := range names {
			if said[i][name] != said[0][name] {
				t.Errorf("%s: one analysis says %s, and another %s", name, said[0][name], said[i][name])
			}
		}
	}
}

// A failure of the analysis in one body leaves that body unknown, and the rest
// as it is.
func TestABodyTheAnalysisFailsOn(t *testing.T) {
	a, pkg := load(t)
	a.Reads = func(fn *types.Func) bool {
		if fn.Name() == "Set" || fn.Name() == "Odd" {
			panic("a bug")
		}
		return false
	}
	of := func(name string) *effects.Summary { return a.Of(pkg.Scope().Lookup(name).(*types.Func)) }
	for _, name := range []string{"Set", "Even", "Odd"} {
		s := of(name)
		if w, lost := s.Unknown(0); !lost || !strings.Contains(w.String(), "the analysis failed on example.com/lib.") || len(s.GlobalWrites) == 0 {
			t.Errorf("%s: want nothing known of it, got %v %v", name, w, s.GlobalWrites)
		}
	}
	if _, lost := of("Read").Unknown(0); lost {
		t.Error("Read: lost with the others")
	}
	if s := of("SetNext"); len(s.Writes(0)) == 0 {
		t.Error("SetNext: its write is gone")
	}
	if len(a.Failures()) == 0 {
		t.Error("the failures are not kept")
	}
}

func load(t *testing.T) (*effects.Analysis, *types.Package) {
	t.Helper()
	return loadIn(t, "testdata/lib", ".")
}

func loadIn(t *testing.T, dir, pattern string) (*effects.Analysis, *types.Package) {
	t.Helper()
	roots, pkg := packagesIn(t, dir, pattern)
	return effects.New(roots...), pkg
}

func packagesIn(t *testing.T, dir, pattern string) ([]*packages.Package, *types.Package) {
	t.Helper()
	roots, err := packages.Load(&packages.Config{
		Dir: dir, Env: append(os.Environ(), "GOWORK=off"),
		Mode: packages.NeedName | packages.NeedFiles | packages.NeedCompiledGoFiles | packages.NeedImports | packages.NeedDeps | packages.NeedModule | packages.NeedTypesSizes | packages.NeedExportFile,
	}, pattern)
	if err != nil || len(roots) != 1 || len(roots[0].Errors) > 0 {
		t.Fatalf("could not load the library: %v %v", err, roots)
	}
	f, err := os.Open(roots[0].ExportFile)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	r, err := gcexportdata.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	pkg, err := gcexportdata.Read(r, token.NewFileSet(), map[string]*types.Package{}, roots[0].PkgPath)
	if err != nil {
		t.Fatal(err)
	}
	return roots, pkg
}

func effectsOf(w effects.Why, _ bool) effects.Why { return w }

// The way to an effect starts at what the caller's call runs, and ends at the
// function that has it.
func TestTheWayToAnEffect(t *testing.T) {
	for want, path := range map[string][]string{
		"it writes at a.go:1":                                     nil,
		"through a.A, it writes at a.go:1":                        {"a.A"},
		"through a.A and b.B, it writes at a.go:1":                {"a.A", "b.B", "b.B"},
		"through a.A, b.B, c.C and d.D, it writes at a.go:1":      {"a.A", "b.B", "c.C", "d.D"},
		"through a.A, b.B, ..., e.E and f.F, it writes at a.go:1": {"a.A", "b.B", "c.C", "d.D", "e.E", "f.F"},
	} {
		if got := (effects.Why{Path: path, What: "it writes", At: "a.go:1"}).String(); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

// A body whose links settle one at a time takes a pass for each. The analysis
// gives up on one that takes too many, and then says it knows nothing of it.
func TestABodyThatSettlesSlowly(t *testing.T) {
	const links = 380
	var b strings.Builder
	b.WriteString("package slow\n\ntype T struct{ Next *T }\n\nfunc Chain(a *T) *T {\n")
	for i := range links {
		fmt.Fprintf(&b, "\tv%d := &T{}\n", i)
	}
	for i := range links - 1 {
		fmt.Fprintf(&b, "\tv%d.Next = v%d.Next\n", i, i+1)
	}
	fmt.Fprintf(&b, "\tv%d.Next = a\n\treturn v0\n}\n", links-1)
	dir := t.TempDir()
	for name, text := range map[string]string{"go.mod": "module example.com/slow\n\ngo 1.27\n", "slow.go": b.String()} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	a, pkg := loadIn(t, dir, ".")
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	s := a.Of(pkg.Scope().Lookup("Chain").(*types.Func))
	runtime.ReadMemStats(&after)
	if _, lost := s.Unknown(0); !lost {
		t.Error("Chain: the analysis follows it to the end")
	}
	if used := (after.TotalAlloc - before.TotalAlloc) >> 20; used > 64 {
		t.Errorf("Chain: it took %d MB to give up", used)
	}
	t.Logf("it took %d MB", (after.TotalAlloc-before.TotalAlloc)>>20)
}
