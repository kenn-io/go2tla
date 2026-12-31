//go:build conformancetag

package tagged

import (
	"testing"

	"go.kenn.io/go2tla"
)

func TestWorkConforms(t *testing.T) {
	model := go2tla.Model{
		File: "locked.go", Function: "thing.work", Actors: []string{"First", "Second"},
		Sync: map[string]go2tla.Primitive{"c.mu": {Kind: go2tla.Mutex}},
	}
	go2tla.Conform(t, model, "Nothing.tla", func() map[string]func() {
		c := &thing{}
		return map[string]func(){"First": c.work, "Second": c.work}
	})
}
