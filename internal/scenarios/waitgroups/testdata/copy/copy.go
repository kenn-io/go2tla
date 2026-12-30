// Package copy copies a sync.WaitGroup, which go vet reports, so it is
// under testdata, where it is read and never built.
package copy

import "sync"

type crew struct{ wg sync.WaitGroup }

func fresh() *crew { return &crew{} }

func copyIt(c *crew) {
	wg := c.wg
	wg.Wait()
}

type holder struct{ wg sync.WaitGroup }

func copyHolder(c *crew) {
	h := &holder{}
	g := *h
	g.wg.Wait()
}
