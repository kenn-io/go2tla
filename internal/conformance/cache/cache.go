// Package cache is a fixture that runs: a value loaded on first use behind
// a mutex, released by a deferred call. Its test checks the model against
// real runs of get.
package cache

import "sync"

type cache struct {
	mu     sync.Mutex
	loaded bool
	value  string
}

// get loads the value on first use. Callers that arrive together must not
// both load it.
func (c *cache) get(load func() string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.loaded {
		c.value = load()
		c.loaded = true
	}
	return c.value
}

// has reports whether the value is loaded, unless told not to look. When it
// does not look it returns before it has deferred the unlock.
func (c *cache) has(skip bool) bool {
	if skip {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.loaded
}
