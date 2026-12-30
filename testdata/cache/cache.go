// Package cache is a fixture: a value loaded on first use behind a mutex.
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

// store shares the method name get with cache, so a check must name the
// receiver: Function "cache.get".
type store struct{ values map[string]string }

func (s *store) get(key string) string { return s.values[key] }
