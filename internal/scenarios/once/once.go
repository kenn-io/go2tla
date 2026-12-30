// Package once holds the fixtures for sync.Once.
package once

import "sync"

type cache struct {
	mu    sync.Mutex
	once  sync.Once
	loads int
	value int
	// stale counts the callers that read the value before it was loaded.
	stale int
	done  bool
	// shared is a Once held through a pointer.
	shared *sync.Once
}

func fresh() *cache { return &cache{} }

// loaded is a cache whose Setup loads it through the Once.
func loaded() *cache {
	c := &cache{}
	c.once.Do(c.load)
	return c
}

// load takes the lock twice, so another caller can reach Do while it runs.
func (c *cache) load() {
	c.mu.Lock()
	c.loads++
	c.mu.Unlock()
	c.mu.Lock()
	c.value = 42
	c.mu.Unlock()
}

func (c *cache) check() {
	c.mu.Lock()
	if c.value != 42 {
		c.stale++
	}
	c.mu.Unlock()
}

// get loads the value once, through a method value, and reads it.
func (c *cache) get() {
	c.once.Do(c.load)
	c.check()
}

// getLiteral loads it through a function literal.
func (c *cache) getLiteral() {
	c.once.Do(func() {
		c.load()
	})
	c.check()
}

// getUnguarded checks a flag and loads without holding the lock between,
// so two callers can both load.
func (c *cache) getUnguarded() {
	c.mu.Lock()
	done := c.done
	c.mu.Unlock()
	if !done {
		c.load()
		c.mu.Lock()
		c.done = true
		c.mu.Unlock()
	}
	c.check()
}

// getNoWait claims the load under the lock, so one caller loads, but a
// caller that comes while it loads goes on without waiting for it.
func (c *cache) getNoWait() {
	c.mu.Lock()
	first := !c.done
	c.done = true
	c.mu.Unlock()
	if first {
		c.load()
	}
	c.check()
}

// again calls Do from inside the function Do runs, which waits for good.
func (c *cache) again() {
	c.once.Do(func() {
		c.once.Do(c.load)
	})
}

func withShared() *cache { return &cache{shared: &sync.Once{}} }

// byPointer runs Do through a *sync.Once.
func (c *cache) byPointer() {
	c.shared.Do(c.load)
	c.check()
}

// fanOut loads through a Once that is a local variable, from two
// goroutines that capture it.
func (c *cache) fanOut() {
	var once sync.Once
	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			once.Do(c.load)
		}()
	}
	wg.Wait()
	c.check()
}

// fanOutUnguarded is fanOut without the Once.
func (c *cache) fanOutUnguarded() {
	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c.load()
		}()
	}
	wg.Wait()
	c.check()
}

// pool hands out a slot and a function that gives it back.
type pool struct {
	mu       sync.Mutex
	held     int
	released int
	release  func()
	value    func() int
	pair     func() (int, error)
	loads    int
	stale    int
}

func newPool() *pool { return &pool{} }

func (p *pool) giveBack() {
	p.mu.Lock()
	p.held--
	p.released++
	p.mu.Unlock()
}

func (p *pool) take() {
	p.mu.Lock()
	p.held++
	p.mu.Unlock()
}

// acquire gives a release that gives the slot back once, however often it
// is called.
func (p *pool) acquire() func() {
	p.take()
	return sync.OnceFunc(func() { p.giveBack() })
}

// acquirePlain gives a release that gives the slot back each time.
func (p *pool) acquirePlain() func() {
	p.take()
	return func() { p.giveBack() }
}

func (p *pool) releaseTwice() {
	release := p.acquire()
	defer release()
	release()
}

func (p *pool) releasePlainTwice() {
	release := p.acquirePlain()
	defer release()
	release()
}

// shared is a pool whose Setup takes a slot and keeps one release, which
// the callers share.
func shared() *pool {
	p := &pool{}
	p.take()
	p.release = sync.OnceFunc(p.giveBack)
	return p
}

func sharedPlain() *pool {
	p := &pool{}
	p.take()
	p.release = p.giveBack
	return p
}

func (p *pool) callRelease() { p.release() }

func (p *pool) load() int {
	p.mu.Lock()
	p.loads++
	p.mu.Unlock()
	return 42
}

func (p *pool) loadPair() (int, error) {
	p.mu.Lock()
	p.loads++
	p.mu.Unlock()
	return 42, nil
}

// cached is a pool whose value is loaded once by whoever asks first.
func cached() *pool {
	p := &pool{}
	p.value = sync.OnceValue(p.load)
	p.pair = sync.OnceValues(p.loadPair)
	return p
}

func uncached() *pool {
	p := &pool{}
	p.value = p.load
	p.pair = p.loadPair
	return p
}

func (p *pool) readValue() {
	v := p.value()
	p.mu.Lock()
	if v != 42 {
		p.stale++
	}
	p.mu.Unlock()
}

func (p *pool) readPair() {
	v, err := p.pair()
	p.mu.Lock()
	if v != 42 || err != nil {
		p.stale++
	}
	p.mu.Unlock()
}

// twoReleases takes two slots, and gives each back with its own release.
func (p *pool) twoReleases() {
	first, second := p.acquire(), p.acquire()
	first()
	second()
	first()
}

// panics runs a function that panics through the Once.
func (c *cache) panics() {
	c.once.Do(func() {
		var m map[string]int
		m["x"] = 1
	})
}

// explicit names the type arguments of OnceValue and OnceValues.
func explicit() *pool {
	p := &pool{}
	p.value = sync.OnceValue[int](p.load)
	p.pair = sync.OnceValues[int, error](p.loadPair)
	return p
}

// gate runs a slow step once and lets callers through when it is done.
type gate struct {
	mu    sync.Mutex
	open  func()
	ready bool
	// early counts the callers that went on before the step finished.
	early   int
	claimed bool
}

func (g *gate) step() {
	g.mu.Lock()
	g.mu.Unlock()
	g.mu.Lock()
	g.ready = true
	g.mu.Unlock()
}

func gated() *gate {
	g := &gate{}
	g.open = sync.OnceFunc(g.step)
	return g
}

// claimedGate runs the step once too, but a caller that comes while it
// runs goes on without waiting.
func claimedGate() *gate {
	g := &gate{}
	g.open = func() {
		g.mu.Lock()
		first := !g.claimed
		g.claimed = true
		g.mu.Unlock()
		if first {
			g.step()
		}
	}
	return g
}

func (g *gate) pass() {
	g.open()
	g.mu.Lock()
	if !g.ready {
		g.early++
	}
	g.mu.Unlock()
}

// embedsOnce reaches Do through an embedded *sync.Once.
type embedsOnce struct {
	*sync.Once
	n int
}

func (c *cache) promoted() {
	e := &embedsOnce{Once: &sync.Once{}}
	e.Do(c.load)
}
