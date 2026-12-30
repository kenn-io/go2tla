// Package waitgroups holds the fixtures for sync.WaitGroup in a scenario
// check.
package waitgroups

import "sync"

type crew struct {
	wg    sync.WaitGroup
	mu    sync.Mutex
	n     int
	seen  int
	jobs  []int
	total int
}

func fresh() *crew { return &crew{jobs: []int{1, 2, 3}} }

// add counts one job's worth under the lock.
func (c *crew) add(j int) {
	c.mu.Lock()
	c.total += j
	c.mu.Unlock()
}

// keep records what the workers added, once they are done.
func (c *crew) keep() {
	c.mu.Lock()
	c.seen = c.total
	c.mu.Unlock()
}

// loop is the shape most Go code waits for its goroutines in.
func (c *crew) loop() {
	var wg sync.WaitGroup
	for _, j := range c.jobs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c.add(j)
		}()
	}
	wg.Wait()
	c.keep()
}

// loopWithoutWaiting does not wait.
func (c *crew) loopWithoutWaiting() {
	var wg sync.WaitGroup
	for _, j := range c.jobs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c.add(j)
		}()
	}
	c.keep()
}

// withPointer passes the WaitGroup to each worker by pointer.
func (c *crew) withPointer() {
	var wg sync.WaitGroup
	for _, j := range c.jobs {
		wg.Add(1)
		go c.worker(&wg, j)
	}
	wg.Wait()
	c.keep()
}

func (c *crew) worker(wg *sync.WaitGroup, j int) {
	defer wg.Done()
	c.add(j)
}

// viaGo starts each worker with WaitGroup.Go.
func (c *crew) viaGo() {
	var wg sync.WaitGroup
	for _, j := range c.jobs {
		wg.Go(func() { c.add(j) })
	}
	wg.Wait()
	c.keep()
}

// work counts one and says it is done, on the WaitGroup of the crew.
func (c *crew) work() {
	defer c.wg.Done()
	c.add(1)
}

// run starts three workers on the crew's WaitGroup and waits for all.
func (c *crew) run() {
	for range 3 {
		c.wg.Add(1)
		go c.work()
	}
	c.wg.Wait()
	c.keep()
}

// runWithoutWaiting does not wait.
func (c *crew) runWithoutWaiting() {
	for range 3 {
		c.wg.Add(1)
		go c.work()
	}
	c.keep()
}

// doneTooOften says it is done without having been added.
func (c *crew) doneTooOften() { c.wg.Done() }

// expecting has Setup add the workers the callers are.
func expecting() *crew {
	c := fresh()
	c.wg.Add(2)
	return c
}

func (c *crew) waitAll() {
	c.wg.Wait()
	c.keep()
}

// waitsInSetup waits in Setup on a count nobody brings down.
func waitsInSetup() *crew {
	c := fresh()
	c.wg.Add(1)
	c.wg.Wait()
	return c
}

// nilGroup gives a worker no WaitGroup.
func (c *crew) nilGroup() { c.worker(nil, 1) }

// madeGroup makes its WaitGroup with &sync.WaitGroup{}.
func (c *crew) madeGroup() {
	wg := &sync.WaitGroup{}
	for _, j := range c.jobs {
		wg.Add(1)
		go c.worker(wg, j)
	}
	wg.Wait()
	c.keep()
}

// embedded promotes the methods of a *sync.WaitGroup it embeds.
type embedded struct{ *sync.WaitGroup }

func (c *crew) embeddedPointer() {
	e := &embedded{}
	e.Add(1)
}
