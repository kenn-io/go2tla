package followed

import (
	"testing"

	"go.kenn.io/go2tla"
)

func model() modelcheck.Model {
	return modelcheck.Model{
		File: "ledger.go", Function: "ledger.post", Actors: []string{"First", "Second"},
		Follow:  map[string]string{"l.add": "ledger.add"},
		Assigns: map[string][]string{"l.total": {"Add"}},
		Sync:    map[string]modelcheck.Primitive{"l.mu": {Kind: modelcheck.Mutex}},
	}
}

// Second posts between two of First's entries. First has unlocked after its
// first entry and waits before the Lock of its second, so Second's whole
// post fits in between.
func TestPostConformsInterleaved(t *testing.T) {
	modelcheck.Conform(t, model(), "Posted.tla", func() map[string]func() {
		l := &ledger{}
		return map[string]func(){
			"First":  func() { l.post([]int{1, 2}) },
			"Second": func() { l.post(nil) },
		}
	}, modelcheck.Interleave("First", "First", "First", "Second", "Second", "Second"))
}

// add runs in two places of post, and a different number of times for each
// caller. The model must follow every run of it.
func TestPostConforms(t *testing.T) {
	modelcheck.Conform(t, model(), "Posted.tla", func() map[string]func() {
		l := &ledger{}
		return map[string]func(){
			"First":  func() { l.post([]int{1, 2}) },
			"Second": func() { l.post(nil) },
		}
	})
}
