package cache

import (
	"testing"

	"go.kenn.io/go2tla"
)

func model() modelcheck.Model {
	return modelcheck.Model{
		File: "cache.go", Function: "cache.get", Actors: []string{"First", "Second"},
		Calls:      map[string][]string{"load": {"Load"}},
		Assigns:    map[string][]string{"c.loaded": {"MarkLoaded"}},
		Conditions: map[string]string{"c.loaded": "loaded"},
		Sync:       map[string]modelcheck.Primitive{"c.mu": {Kind: modelcheck.Mutex}},
	}
}

func TestGetLoadsOnce(t *testing.T) {
	modelcheck.Verify(t, model(), "LoadOnce.tla")
}

// The second caller finds the value loaded and skips the load. The model
// must take the same branch, which it can only when it kept what the first
// caller's assignment did.
func TestGetConforms(t *testing.T) {
	modelcheck.Conform(t, model(), "LoadOnce.tla", func() map[string]func() {
		c := &cache{}
		get := func() { c.get(func() string { return "value" }) }
		return map[string]func(){"First": get, "Second": get}
	})
}

// has returns early, with its deferred unlock never registered.
func TestHasConforms(t *testing.T) {
	model := modelcheck.Model{
		File: "cache.go", Function: "cache.has", Actors: []string{"Only"},
		Sync: map[string]modelcheck.Primitive{"c.mu": {Kind: modelcheck.Mutex}},
	}
	modelcheck.Conform(t, model, "LoadOnce.tla", func() map[string]func() {
		c := &cache{}
		return map[string]func(){"Only": func() { c.has(true) }}
	})
}

// has looks: it locks, defers the unlock, and returns what it read.
func TestHasLooksConforms(t *testing.T) {
	model := modelcheck.Model{
		File: "cache.go", Function: "cache.has", Actors: []string{"Only"},
		Sync: map[string]modelcheck.Primitive{"c.mu": {Kind: modelcheck.Mutex}},
	}
	modelcheck.Conform(t, model, "LoadOnce.tla", func() map[string]func() {
		c := &cache{}
		return map[string]func(){"Only": func() { c.has(false) }}
	})
}
