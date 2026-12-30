package modelcheck_test

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"go.kenn.io/go2tla"
)

const (
	shapeHelpers = "testdata/shapes/helpers.go"
	shapes       = "testdata/shapes/shapes.go"
	holders      = "testdata/holders/holders.go"
)

// A mutex at a fixed place keeps two callers' read and write apart, and
// without Sync they lose an update: a package variable, a field of one, a
// field of a field held by value, an embedded mutex, and a field of a pointer
// parameter.
func TestMutexAtAFixedPlaceKeepsCallersApart(t *testing.T) {
	path := contract(t, "StaleWrite", staleWrite, "NoLostUpdate")
	for function, key := range map[string]string{
		"global":           "mu",
		"globalField":      "registry.mu",
		"server.nested":    "s.state.mu",
		"guarded.embedded": "g",
		"param":            "s.mu",
	} {
		t.Run(function, func(t *testing.T) {
			model := modelcheck.Model{
				File: shapes, Function: function, Actors: []string{"First", "Second"},
				Calls:   map[string][]string{"write": {"Write"}},
				Assigns: map[string][]string{"n": {"Read"}},
				Sync:    map[string]modelcheck.Primitive{key: {Kind: modelcheck.Mutex}},
			}
			modelcheck.Verify(t, model, path)
			modelcheck.ExpectViolation(t, without(model, key), path, "NoLostUpdate")
		})
	}
}

// A value not at a fixed place is refused with the reason, which says to bind
// its calls by hand.
func TestValueNotAtAFixedPlaceIsRefused(t *testing.T) {
	for _, test := range []struct{ function, key, want string }{
		{"server.throughPointer", "s.inner.mu", "s.inner is a pointer, so what it points to can change"},
		{"server.element", "s.locks[key]", "s.locks is a map of *sync.Mutex, so which value a call reaches depends on the index"},
		{"local", "l", "l is a local variable, which a call can make anew"},
		{"server.result", "s.get().mu", "s.get() is the result of a call"},
		{"server.copied", "s.state.mu", "s is passed by value, so each call works on a copy of its own"},
		{"server.pointer", "s.ptr", "s.ptr is a pointer to a sync.Mutex, so the sync.Mutex it reaches can change"},
		{"bare", "m", "m is a pointer to a sync.Mutex, so the sync.Mutex it reaches can change"},
		{"outer.embeddedPointer", "o.mu", "the embedded field state is a pointer, so what it points to can change"},
	} {
		model := modelcheck.Model{
			File: shapes, Function: test.function, Actors: []string{"Only"},
			Sync: map[string]modelcheck.Primitive{test.key: {Kind: modelcheck.Mutex, Name: "the lock"}},
		}
		var place *modelcheck.SyncPlaceError
		_, err := modelcheck.Generate(model, "Shapes")
		if !errors.As(err, &place) || !strings.Contains(err.Error(), test.want) || !strings.Contains(err.Error(), "Bind its calls to actions in Calls instead") {
			t.Errorf("%s: want %q, got %v", test.function, test.want, err)
		}
	}
}

// A write that can give a followed mutex a new one is refused: an assignment
// to the root, and one to a field that holds the mutex by value.
func TestWriteOfAFollowedMutexIsRefused(t *testing.T) {
	for _, test := range []struct{ function, want string }{
		{"server.reassign", "s is assigned while the function runs, and it points to a value that holds a sync.Mutex"},
		{"server.overwrite", "s.state is assigned while the function runs, and it holds a sync.Mutex"},
	} {
		model := modelcheck.Model{
			File: shapes, Function: test.function, Actors: []string{"Only"},
			Sync: map[string]modelcheck.Primitive{"s.state.mu": {Kind: modelcheck.Mutex, Name: "the lock"}},
		}
		var write *modelcheck.SyncWriteError
		if _, err := modelcheck.Generate(model, "Shapes"); !errors.As(err, &write) || !strings.Contains(err.Error(), test.want) {
			t.Errorf("%s: want %q, got %v", test.function, test.want, err)
		}
	}
}

type onceCase struct {
	function, key string
	follow        map[string]string
	want          string
}

func (tc onceCase) checkRefusal(t *testing.T, file string) {
	t.Helper()
	model := modelcheck.Model{
		File: file, Function: tc.function, Actors: []string{"Only"},
		Follow: tc.follow,
		Sync:   map[string]modelcheck.Primitive{tc.key: {Kind: modelcheck.Once}},
	}
	var place *modelcheck.SyncPlaceError
	if _, err := modelcheck.Generate(model, "Count"); !errors.As(err, &place) || !strings.Contains(err.Error(), tc.want) {
		t.Errorf("%s: want %q, got %v", tc.function, tc.want, err)
	}
}

// The four shapes an earlier review found a Once could be replaced through:
// an embedded pointer, a local that points into an enclosing value, a generic
// helper, and a helper in another file. Each is refused, with a Name too, and
// without Sync each runs the work twice. The first two are refused by the
// write that replaces the Once here, and by their place on their own, as
// TestValueNotAtAFixedPlaceIsRefused shows.
func TestReplacingAOnceIsRefused(t *testing.T) {
	path := contract(t, "Count", countWork, "AtMostOnce")
	for _, test := range []onceCase{
		{"onceOuter.throughEmbedded", "o.once", nil, "o.onceBox is assigned while the function runs, and it points to a value that holds a sync.Once"},
		{"enclosing", "p.once", nil, "*b is assigned while the function runs, and it holds a sync.Once"},
		{"generic", "b.v", map[string]string{"zeroBox": "zeroBox"}, "*b is assigned while the function runs, and its type shapes.box[T] has a type parameter"},
		{"onceBox.twice", "b.once", map[string]string{"b.reset": "onceBox.reset"}, "reset.go:6:2: *b is assigned while the function runs, and it holds a sync.Once"},
	} {
		t.Run(test.function, func(t *testing.T) {
			model := modelcheck.Model{
				File: shapes, Function: test.function, Actors: []string{"Only"},
				Calls:  map[string][]string{test.key + ".Do": {"Work"}},
				Follow: test.follow,
				Sync:   map[string]modelcheck.Primitive{test.key: {Kind: modelcheck.Once, Name: "the once"}},
			}
			if _, err := modelcheck.Generate(model, "Count"); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Errorf("want %q, got %v", test.want, err)
			}
			model.Sync = nil
			modelcheck.ExpectViolation(t, model, path, "AtMostOnce")
		})
	}
	// Control: a Once at a fixed place that nothing replaces runs once.
	model := modelcheck.Model{
		File: shapes, Function: "server.start", Actors: []string{"First", "Second"},
		Calls: map[string][]string{"s.once.Do": {"Work"}},
		Sync:  map[string]modelcheck.Primitive{"s.once": {Kind: modelcheck.Once}},
	}
	modelcheck.Verify(t, model, path)
	modelcheck.ExpectViolation(t, without(model, "s.once"), path, "AtMostOnce")
}

// A package variable that holds a function made by sync.OnceFunc and is only
// called is one Once for every caller. A local is one for each caller.
func TestOnceFuncHolderRunsOnce(t *testing.T) {
	path := contract(t, "Count", countWork, "AtMostOnce")
	shared := modelcheck.Model{
		File: holders, Function: "global", Actors: []string{"First", "Second"},
		Calls: map[string][]string{"loadOnce": {"Work"}},
		Sync:  map[string]modelcheck.Primitive{"loadOnce": {Kind: modelcheck.Once}},
	}
	modelcheck.Verify(t, shared, path)
	modelcheck.ExpectViolation(t, without(shared, "loadOnce"), path, "AtMostOnce")

	// One caller calls its local twice and runs the work once.
	own := modelcheck.Model{
		File: holders, Function: "local", Actors: []string{"Only"},
		Calls: map[string][]string{"cleanup": {"Work"}},
		Sync:  map[string]modelcheck.Primitive{"cleanup": {Kind: modelcheck.Once}},
	}
	modelcheck.Verify(t, own, path)
	modelcheck.ExpectViolation(t, without(own, "cleanup"), path, "AtMostOnce")
	// Two callers each make their own, so the work runs twice.
	own.Actors = []string{"First", "Second"}
	modelcheck.ExpectViolation(t, own, path, "AtMostOnce")
	// A Name would make the two one, which they are not.
	own.Sync = map[string]modelcheck.Primitive{"cleanup": {Kind: modelcheck.Once, Name: "one"}}
	rejectedBy(t, own, "Count", "it is a local, which each call of its function makes anew")
}

// A function made by sync.OnceFunc held anywhere else is refused, naming the
// use, and the reason says to bind its calls by hand.
func TestOnceFuncHolderTheCheckCannotFollowIsRefused(t *testing.T) {
	for _, test := range []onceCase{
		{"holder.field", "h.release", nil, "h.release is a struct field that holds a function made by sync.OnceFunc"},
		{"reassign", "reassigned", nil, "reassigned is assigned, which replaces the function"},
		{"address", "addressed", nil, "addressed has its address taken"},
		{"pass", "passed", nil, "passed is passed to a call"},
		{"capture", "captured", nil, "captured is used in a function literal"},
		{"viaReturn", "f", nil, "f is declared Once in Sync, but it is neither a sync.Once nor a variable that holds a function made by sync.OnceFunc"},
		{"loop", "do", nil, "do is declared inside a loop, so Go makes a new one on each pass"},
		{"viaHelper", "do", map[string]string{"helper": "helper"}, "do is declared Once in Sync, but the walk reaches it through the call helper"},
		{"param", "do", nil, "do is declared Once in Sync, but it is neither a sync.Once nor a variable that holds a function made by sync.OnceFunc"},
		{"deferred", "cleanup", nil, "a deferred Once.Do is not supported: it takes more than one step; leave cleanup out of Sync"},
	} {
		test.checkRefusal(t, holders)
	}
}

// A check reads the types of the build the test runs in. With the feature
// tag the mutex is a gate that keeps nobody out.
func TestCheckReadsTheTypesOfTheTestsBuild(t *testing.T) {
	const run = "package lock\n\nfunc (x *s) start() {}\nfunc (x *s) end()   {}\n\nfunc (x *s) run() {\n\tx.mu.Lock()\n\tx.start()\n\tx.end()\n\tx.mu.Unlock()\n}\n"
	dir := writePackage(t, map[string]string{
		"run.go":     run,
		"default.go": "//go:build !feature\n\npackage lock\n\nimport \"sync\"\n\ntype s struct{ mu sync.Mutex }\n",
		"feature.go": "//go:build feature\n\npackage lock\n\ntype gate struct{}\n\nfunc (*gate) Lock()   {}\nfunc (*gate) Unlock() {}\n\ntype s struct{ mu gate }\n",
	})
	path := contract(t, "OneAtATime", oneAtATime, "OneAtATime")
	model := modelcheck.Model{
		File: filepath.Join(dir, "run.go"), Function: "s.run", Actors: []string{"First", "Second"},
		Calls: map[string][]string{"x.start": {"Start"}, "x.end": {"End"}},
		Sync:  map[string]modelcheck.Primitive{"x.mu": {Kind: modelcheck.Mutex}},
	}
	// Control: the build without the tag has a sync.Mutex, whatever tags
	// this test runs with.
	modelcheck.BuildTagsForTest(t, "")
	modelcheck.Verify(t, model, path)
	modelcheck.BuildTagsForTest(t, "feature")
	const want = "x.mu.Lock is a method of lock.gate, not sync.Mutex"
	if err := modelcheck.Check(t.Context(), model, path); err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("want %q in the feature build, got %v", want, err)
	}
	modelcheck.ExpectViolation(t, without(model, "x.mu"), path, "OneAtATime")
}

// Two functions that each declare a local holder of one name have one each,
// and so does each caller: no choice is asked.
func TestLocalHoldersOfOneNameInTwoFunctionsAreEachCallersOwn(t *testing.T) {
	path := contract(t, "Count", countWork, "AtMostOnce")
	model := modelcheck.Model{
		Actors:    []string{"First", "Second"},
		Processes: map[string]modelcheck.Process{"First": {File: holders, Function: "first"}, "Second": {File: holders, Function: "second"}},
		Calls:     map[string][]string{"cleanup": {"Work"}},
		Sync:      map[string]modelcheck.Primitive{"cleanup": {Kind: modelcheck.Once}},
	}
	// Each runs its own once, so the work runs twice in all.
	modelcheck.ExpectViolation(t, model, path, "AtMostOnce")
	// Control: one caller runs its own once.
	model.Actors = []string{"First"}
	delete(model.Processes, "Second")
	modelcheck.Verify(t, model, path)
}

// Two declarations of one holder name in one function are two values, so a
// caller that runs both runs the work twice. One declaration called twice
// runs it once.
func TestTwoDeclarationsOfALocalHolderAreTwoValues(t *testing.T) {
	path := contract(t, "Count", countWork, "AtMostOnce")
	model := modelcheck.Model{
		File: holders, Function: "blocks", Actors: []string{"Only"},
		Calls: map[string][]string{"cleanup": {"Work"}},
		Sync:  map[string]modelcheck.Primitive{"cleanup": {Kind: modelcheck.Once}},
	}
	modelcheck.ExpectViolation(t, model, path, "AtMostOnce")
	// Control: one declaration called twice.
	model.Function = "block"
	modelcheck.Verify(t, model, path)
}

// Sync gives its meaning in the function an actor runs and in methods called
// directly on its receiver, and on through methods called on theirs. The
// lock in a method called on the receiver keeps two callers apart, and
// without it they lose an update.
func TestSyncInAMethodCalledOnTheActorsReceiver(t *testing.T) {
	path := contract(t, "StaleWrite", staleWrite, "NoLostUpdate")
	for function, follow := range map[string]map[string]string{
		"keeper.add":     {"k.locked": "keeper.locked", "k.update": "keeper.update"},
		"keeper.addDeep": {"k.outer": "keeper.outer", "k.locked": "keeper.locked", "k.update": "keeper.update"},
	} {
		model := modelcheck.Model{
			File: shapeHelpers, Function: function, Actors: []string{"First", "Second"},
			Follow:  follow,
			Calls:   map[string][]string{"write": {"Write"}},
			Assigns: map[string][]string{"n": {"Read"}},
			Sync:    map[string]modelcheck.Primitive{"k.mu": {Kind: modelcheck.Mutex}},
		}
		modelcheck.Verify(t, model, path)
		modelcheck.ExpectViolation(t, without(model, "k.mu"), path, "NoLostUpdate")
	}
}

// Every other way into a function the walk follows is refused, naming the
// call: a value passed as an argument, a method on another variable or
// through an interface, a method expression, a function held in a field,
// a function literal's parameter, and a method promoted from an embedded
// field, which runs on that field. Without Sync each runs the work once
// per caller, which a shared Once in the model would have hidden.
func TestSyncReachedThroughAnyOtherCallIsRefused(t *testing.T) {
	for _, test := range []onceCase{
		{"localThroughHelper", "b.once", map[string]string{"helpOnce": "helpOnce"}, "the walk reaches it through the call helpOnce, which is not a method called on the actor's own receiver"},
		{"owner.receiverThroughHelper", "s.box.once", map[string]string{"helpOnce": "helpOnce"}, "the walk reaches it through the call helpOnce"},
		{"owner.otherVariable", "o.box.once", map[string]string{"o.useBox": "owner.useBox"}, "the walk reaches it through the call o.useBox"},
		{"viaInterface", "h.once", map[string]string{"h.do": "onceBox.do"}, "the walk reaches it through the call h.do"},
		{"owner.methodExpression", "s.box.once", map[string]string{"(*owner).helpM": "owner.helpM"}, "the walk reaches it through the call (*owner).helpM"},
		{"caller.throughField", "c.box.once", map[string]string{"c.invoke": "helpOnce"}, "the walk reaches it through the call c.invoke"},
		{"literalLocal", "b.once", nil, "p is a parameter of a function the actor runs through a call, which holds whatever the call passed"},
		{"wrapper.viaEmbedded", "w.base.once", map[string]string{"w.useOnce": "base.useOnce"}, "the walk reaches it through the call w.useOnce"},
	} {
		test.checkRefusal(t, shapeHelpers)
	}
	// Control: the local each caller passes is its own, so the work runs
	// once for each.
	path := contract(t, "Count", countWork, "AtMostOnce")
	model := modelcheck.Model{
		File: shapeHelpers, Function: "localThroughHelper", Actors: []string{"First", "Second"},
		Follow: map[string]string{"helpOnce": "helpOnce"},
		Calls:  map[string][]string{"b.once.Do": {"Work"}},
	}
	modelcheck.ExpectViolation(t, model, path, "AtMostOnce")
}

// A value receiver is a copy of what the actor shares. A method called on
// it runs on that copy, so a value rooted in its receiver is refused, naming
// the call. Without Sync each caller runs the work, which one shared Once in
// the model would have hidden.
func TestValueReachedThroughACopiedReceiverIsRefused(t *testing.T) {
	path := contract(t, "Count", countWork, "AtMostOnce")
	for _, test := range []struct {
		function string
		follow   map[string]string
		call     string
	}{
		{"copyS.run", map[string]string{"s.use": "copyS.use"}, "s.use"},
		{"copyS.viaValue", map[string]string{"s.middle": "copyS.middle", "s.use": "copyS.use"}, "s.use"},
		{"copyS.runDeep", map[string]string{"s.useDeep": "copyS.useDeep", "s.use": "copyS.use"}, "s.useDeep"},
	} {
		t.Run(test.function, func(t *testing.T) {
			model := modelcheck.Model{
				File: shapeHelpers, Function: test.function, Actors: []string{"First", "Second"},
				Follow: test.follow,
				Calls:  map[string][]string{"s.once.Do": {"Work"}},
				Sync:   map[string]modelcheck.Primitive{"s.once": {Kind: modelcheck.Once}},
			}
			want := "s is the receiver of a method that runs on a copy, made where " + test.call + " is called on a value receiver"
			var place *modelcheck.SyncPlaceError
			if _, err := modelcheck.Generate(model, "Count"); !errors.As(err, &place) || !strings.Contains(err.Error(), want) {
				t.Errorf("want %q, got %v", want, err)
			}
			modelcheck.ExpectViolation(t, without(model, "s.once"), path, "AtMostOnce")
		})
	}
}

// A package variable is the same value whatever receiver reaches it, so it
// is followed through a value receiver, and through a method whose receiver
// has no name.
func TestPackageVariableThroughAnyReceiverIsShared(t *testing.T) {
	path := contract(t, "Count", countWork, "AtMostOnce")
	for function, follow := range map[string]map[string]string{
		"copyS.global":     {"s.useGlobal": "copyS.useGlobal"},
		"copyS.viaUnnamed": {"s.unnamed": "copyS.unnamed"},
		"copyS.globalDeep": {"s.relay": "copyS.relay", "s.useGlobal": "copyS.useGlobal"},
	} {
		t.Run(function, func(t *testing.T) {
			model := modelcheck.Model{
				File: shapeHelpers, Function: function, Actors: []string{"First", "Second"},
				Follow: follow,
				Calls:  map[string][]string{"globalOnce.Do": {"Work"}},
				Sync:   map[string]modelcheck.Primitive{"globalOnce": {Kind: modelcheck.Once}},
			}
			modelcheck.Verify(t, model, path)
			modelcheck.ExpectViolation(t, without(model, "globalOnce"), path, "AtMostOnce")
		})
	}
}
