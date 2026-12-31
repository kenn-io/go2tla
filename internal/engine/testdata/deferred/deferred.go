// Package deferred is a fixture: calls on sync values that have no built-in
// meaning where they are, such as a deferred Once.Do.
package deferred

import (
	"sync"

	"golang.org/x/sync/singleflight"
)

type conn struct {
	once    sync.Once
	rw      sync.RWMutex
	flights singleflight.Group
}

func (c *conn) dial()              {}
func (c *conn) load() (any, error) { return nil, nil }

func (c *conn) later() {
	defer c.once.Do(c.dial)
}

func (c *conn) writeLater() {
	defer c.rw.Lock()
}

func (c *conn) shareLater(key string) {
	defer c.flights.Do(key, c.load)
}

func (c *conn) share(key string) {
	c.flights.DoChan(key, c.load)
}

func (c *conn) forget(key string) {
	c.flights.Forget(key)
}

func (c *conn) readLocker() {
	c.rw.RLocker()
}
