package defers

import (
	"fmt"
	"testing"

	"go.kenn.io/go2tla/internal/scenariotest"
)

func (c *counter) nextDigit() int {
	c.n++
	return c.n
}

func TestDeferredCallsAgreeWithGo(t *testing.T) {
	scenariotest.AsGo(t, fresh, map[string]func(*counter){
		"arguments are saved before the closure reads the final value": func(c *counter) {
			defer c.push(c.nextDigit())
			defer func() { c.push(c.n) }()
			defer c.push(c.nextDigit())
			c.n = 3
		},
		"the receiver stays bound after reassignment": func(c *counter) {
			other := &counter{}
			dst := c
			defer func() { c.push(dst.out) }()
			defer dst.push(1)
			dst = other
			defer dst.push(2)
		},
	}, func(c *counter) string {
		return fmt.Sprintf(`Box["out"] = %d`, c.out)
	})
}
