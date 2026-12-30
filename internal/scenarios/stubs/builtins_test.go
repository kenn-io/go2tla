package stubs

import (
	"iter"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

func settingSeven(*atomic.Pointer[event]) *event { return &event{n: 7} }
func settingEight(*atomic.Pointer[event]) *event { return &event{n: 8} }
func fetchSeven(*dials) *event                   { return &event{n: 7} }
func fetchEight(*dials) *event                   { return &event{n: 8} }
func countSevenOf(*atomic.Int64) int64           { return 7 }
func noLock(*sync.Mutex)                         {}
func noWait(*sync.WaitGroup)                     {}
func noDo(*sync.Once, func())                    {}
func noneOf([]int) iter.Seq2[int, int]           { return func(func(int, int) bool) {} }
func noError(string) error                       { return nil }
func noErrorf(string, ...any) error              { return nil }
func noText(int) string                          { return "" }
func textSeven(error) string                     { return "7 bytes" }
func textEight(error) string                     { return "8 bytes." }
func onceSeven(func() int) func() int            { return func() int { return 7 } }
func onceValues(func() (int, bool)) func() (int, bool) {
	return func() (int, bool) { return 7, true }
}
func sevenSeconds(time.Duration) float64 { return 7 }

func gauging(run func(*dials), stubs map[string]any) modelcheck.Scenario[*dials] {
	s := scenariotest.One(freshDials, run, "Seven", func(g *dials) bool { return !modelcheck.Done("a") || g.got == 7 })
	s.Stubs = stubs
	return s
}

// The check gives a lock, an atomic and a few more operations a meaning of
// its own, and runs no stub for them. It refuses a stub for one that the
// scenario calls, however the code calls it.
func TestAStubForAnOperationTheCheckReadsItselfIsRefused(t *testing.T) {
	for _, test := range []struct {
		run  func(*dials)
		name string
		stub any
	}{
		{(*dials).inGeneric, "atomic.Pointer[event].Load", settingSeven},
		{(*dials).inMethod, "atomic.Pointer[event].Load", settingSeven},
		{(*dials).byValue, "atomic.Pointer[event].Load", settingSeven},
		{(*dials).byExpression, "atomic.Pointer[event].Load", settingSeven},
		{(*dials).inMethod, "sync/atomic.Pointer[event].Load", settingSeven},
		{(*dials).counted, "atomic.Int64.Load", countSevenOf},
		{(*dials).locked, "sync.Mutex.Lock", noLock},
		{(*dials).unlocksLater, "sync.Mutex.Unlock", noLock},
		{(*dials).waited, "sync.WaitGroup.Wait", noWait},
		{(*dials).ranOnce, "sync.Once.Do", noDo},
		{(*dials).inferred, "sync.OnceValue[int]", onceSeven},
		{(*dials).explicit, "sync.OnceValue[int]", onceSeven},
		{(*dials).explicit, "sync.OnceValue", onceSeven},
		{(*dials).twoValues, "sync.OnceValues[int, bool]", onceValues},
		{(*dials).backwards, "slices.Backward[[]int, int]", noneOf},
		{(*dials).backwards, "slices.Backward", noneOf},
		{(*dials).readsUnset, "errors.New", noError},
		{(*dials).readsWrapped, "errors.New", noError},
		{(*dials).readsWrapped, "fmt.Errorf", noErrorf},
		{(*dials).readsRenamed, "errors.New", noError},
		{(*dials).readsSeventh, "strconv.Itoa", noText},
		{(*dials).inSeconds, "time.Duration.Seconds", sevenSeconds},
	} {
		scenariotest.Refused(t, gauging(test.run, map[string]any{test.name: test.stub}), "the stub for "+test.name+" would not run")
	}
}

// The refusal says to stub a function around the call. That stub runs, also
// beside one for an operation the scenario does not call.
func TestAStubAroundAnOperationTheCheckReadsItselfRuns(t *testing.T) {
	gauging((*dials).inMethod, map[string]any{"dials.fetch": fetchSeven, "atomic.Pointer[event].Load": settingSeven}).Verify(t, "")
	gauging((*dials).inMethod, map[string]any{"dials.fetch": fetchEight, "atomic.Pointer[event].Load": settingSeven}).ExpectViolation(t, "", "Seven")
	gauging((*dials).inGeneric, map[string]any{"setting[event]": settingSeven}).Verify(t, "")
	gauging((*dials).inGeneric, map[string]any{"setting[event]": settingEight}).ExpectViolation(t, "", "Seven")
}

// Without a stub each of these reads what Go gives. A stub for a call that
// sets a package variable is kept where the scenario does not read the
// variable, so scenarios can share it.
func TestAPackageVariableSetByACall(t *testing.T) {
	for _, run := range []func(*dials){(*dials).readsUnset, (*dials).readsWrapped, (*dials).readsRenamed, (*dials).readsSeventh, (*dials).backwards} {
		gauging(run, nil).Verify(t, "")
	}
	shared := map[string]any{"errors.New": noError, "fmt.Errorf": noErrorf, "strconv.Itoa": noText, "dials.fetch": fetchSeven}
	gauging((*dials).inMethod, shared).Verify(t, "")
	shared["dials.fetch"] = fetchEight
	gauging((*dials).inMethod, shared).ExpectViolation(t, "", "Seven")
}

// A stub for error.Error runs for an error the library made too.
func TestAStubForTheTextOfAnError(t *testing.T) {
	gauging((*dials).textOf, nil).ExpectViolation(t, "", "Seven")
	gauging((*dials).textOf, map[string]any{"error.Error": textSeven}).Verify(t, "")
	gauging((*dials).textOf, map[string]any{"error.Error": textEight}).ExpectViolation(t, "", "Seven")
}
