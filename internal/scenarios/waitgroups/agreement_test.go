package waitgroups

import (
	"fmt"
	"testing"

	"go.kenn.io/go2tla/internal/scenariotest"
)

func TestWorkersAgreeWithGo(t *testing.T) {
	scenariotest.AsGo(t, fresh, map[string]func(*crew){
		"a worker starts another while the caller waits": func(c *crew) {
			c.wg.Go(func() {
				c.wg.Go(func() { c.add(3) })
				c.add(2)
			})
			c.wg.Wait()
			c.keep()
		},
		"deferred work runs before Done": func(c *crew) {
			c.wg.Add(1)
			go func() {
				defer c.wg.Done()
				defer c.add(4)
				c.add(1)
			}()
			c.wg.Wait()
			c.keep()
		},
		"each goroutine gets its own loop variable": func(c *crew) {
			for i, job := range c.jobs {
				c.wg.Go(func() { c.add((i + 1) * job) })
			}
			c.wg.Wait()
			c.keep()
		},
	}, func(c *crew) string {
		return fmt.Sprintf(`Box["seen"] = %d /\ Box["total"] = %d`, c.seen, c.total)
	})
}
