package scenariotest

import (
	"fmt"
	"runtime"
	"testing"

	"go.kenn.io/go2tla/internal/everystate"
)

// ended records how a test ends.
type ended struct {
	testing.TB
	how string
}

func (e *ended) Helper()      {}
func (e *ended) Skip(...any)  { e.how = "skip"; runtime.Goexit() }
func (e *ended) Fatal(...any) { e.how = "fail"; runtime.Goexit() }

// A damaged checker fails everywhere. A missing one skips on a developer's
// machine alone.
func TestOnlyAMissingCheckerSkips(t *testing.T) {
	missing, damaged := fmt.Errorf("%w: no network", everystate.ErrNone), fmt.Errorf("%w: archive", everystate.ErrChecksum)
	for _, tc := range []struct {
		err     error
		setting string
		want    string
	}{
		{nil, "", ""}, {nil, "CI", ""},
		{missing, "", "skip"}, {missing, "CI", "fail"}, {missing, "GO2TLA_REQUIRE_EVERYSTATE", "fail"},
		{damaged, "", "fail"}, {damaged, "CI", "fail"}, {damaged, "GO2TLA_REQUIRE_EVERYSTATE", "fail"},
	} {
		t.Run(fmt.Sprintf("%v/%s", tc.err, tc.setting), func(t *testing.T) {
			t.Setenv("CI", "")
			t.Setenv("GO2TLA_REQUIRE_EVERYSTATE", "")
			if tc.setting != "" {
				t.Setenv(tc.setting, "1")
			}
			var got ended
			done := make(chan struct{})
			go func() {
				defer close(done)
				unchecked(&got, tc.err)
			}()
			<-done
			if got.how != tc.want {
				t.Errorf("the test ends with %q, want %q", got.how, tc.want)
			}
		})
	}
}
