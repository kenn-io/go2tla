//go:build conformancetag

package tagged

import (
	"testing"

	"go.kenn.io/go2tla"
)

func TestWorkConforms(t *testing.T) {
	model := modelcheck.Model{
		File: "locked.go", Function: "thing.work", Actors: []string{"First", "Second"},
		Sync: map[string]modelcheck.Primitive{"c.mu": {Kind: modelcheck.Mutex}},
	}
	modelcheck.Conform(t, model, "Nothing.tla", func() map[string]func() {
		c := &thing{}
		return map[string]func(){"First": c.work, "Second": c.work}
	})
}
