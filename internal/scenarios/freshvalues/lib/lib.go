// Package lib is another package of the module whose cache keeps the
// factory it is given, as a client cache keeps its settings.
package lib

import "log/slog"

// Store is where a factory finds credentials.
type Store interface{ Get(string) string }

// Factory holds what a cache needs to reach a server.
type Factory struct {
	Name   string
	Strict bool
	Counts *int
	Store  Store
	Logger *slog.Logger
}

// Cache keeps a factory and what it has looked up.
type Cache struct {
	factory Factory
	entries map[string]int
}

// NewCache keeps a copy of the factory, without its store.
func NewCache(factory Factory) *Cache { return NewCacheWithSize(factory, 0) }

// NewCacheWithSize keeps a copy of the factory, without its store, and
// room for size entries.
func NewCacheWithSize(factory Factory, size int) *Cache {
	factory.Store = nil
	return &Cache{factory: factory, entries: make(map[string]int, size)}
}

// NewCacheFrom keeps the factory it is pointed at.
func NewCacheFrom(factory *Factory) *Cache {
	factory.Store = nil
	return &Cache{factory: *factory, entries: map[string]int{}}
}

// Bump adds one to the count the factory points at.
func (c *Cache) Bump() {
	if c.factory.Counts != nil {
		*c.factory.Counts++
	}
}
