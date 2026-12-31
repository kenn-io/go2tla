package ignored

import (
	"testing"

	"go.kenn.io/go2tla"
)

func model() go2tla.Model {
	return go2tla.Model{
		File: "box.go", Function: "box.run", Actors: []string{"Runner", "Watcher"},
		Processes: map[string]go2tla.Process{"Watcher": {File: "box.go", Function: "box.watch"}},
		Follow: map[string]string{
			"c.step": "box.step", "c.lock": "box.lock", "k.lock": "box.lock",
			// retry calls itself, and only the call from run is followed.
			"box.run: c.retry": "box.retry",
		},
		Sync: map[string]go2tla.Primitive{"c.mu": {Kind: go2tla.Mutex}},
	}
}

// Each caller has its own box: the model does not know that the watcher's
// mutex is the runner's.
func TestRunConforms(t *testing.T) {
	go2tla.Conform(t, model(), "Nothing.tla", func() map[string]func() {
		runner, watcher := &box{}, &box{}
		return map[string]func(){"Runner": runner.run, "Watcher": watcher.watch}
	})
}
