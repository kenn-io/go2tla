package atomics

import (
	"fmt"
	"sync/atomic"
	"testing"

	"go.kenn.io/go2tla/internal/scenariotest"
)

func TestAtomicResultsAgreeWithGo(t *testing.T) {
	scenariotest.AsGo(t, fresh, map[string]func(*counter){
		"failed swap preserves the value for the next attempt": func(c *counter) {
			c.n.Store(7)
			if !c.n.CompareAndSwap(0, 1) && c.n.CompareAndSwap(7, 2) {
				c.got = c.n.Swap(3)
			}
		},
		"deferred add saves the delta before the swap": func(c *counter) {
			atomic.StoreInt64(&c.plain, 4)
			defer atomic.AddInt64(&c.plain, -atomic.LoadInt64(&c.plain))
			c.got = atomic.SwapInt64(&c.plain, 9)
		},
		"swap returns the old flag and add returns the new count": func(c *counter) {
			if !c.flag.Swap(true) && c.flag.Swap(false) {
				c.got = c.n.Add(5)
				c.n.Add(-2)
			}
		},
	}, func(c *counter) string {
		return fmt.Sprintf(`Box["got"] = %d /\ Box["n"] = %d /\ Box["plain"] = %d`, c.got, c.n.Load(), c.plain)
	})
}
