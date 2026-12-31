// Package loops is a fixture for loops and switches on a value.
package loops

type client struct{}

func (c *client) try() bool { return false }
func (c *client) giveUp()   {}

// send tries up to attempts times before it gives up.
func (c *client) send(attempts int) {
	for i := 0; i < attempts; i++ {
		if c.try() {
			return
		}
	}
	c.giveUp()
}

type conn struct{}

func (conn) busy() bool { return false }
func (conn) close()     {}

type pool struct{}

func (p *pool) done() {}

// closeAll closes every idle connection, then reports that it finished.
func (p *pool) closeAll(conns []conn) {
	for _, c := range conns {
		if c.busy() {
			continue
		}
		c.close()
	}
	p.done()
}

type worker struct{}

func (w *worker) stop()  {}
func (w *worker) start() {}
func (w *worker) log()   {}

// handle acts on one command.
func (w *worker) handle(kind string) {
	switch kind {
	case "stop":
		w.stop()
	case "start", "restart":
		w.start()
	default:
		w.log()
	}
}

type lock struct{}

func (lock) Lock()   {}
func (lock) Unlock() {}

// lockEach defers an unlock on every iteration.
func lockEach(locks []lock) {
	for _, l := range locks {
		l.Lock()
		defer l.Unlock()
	}
}

type queue struct{}

func (q *queue) next() bool { return false }
func (q *queue) handle()    {}

// drain handles items until none is left.
func (q *queue) drain() {
	each := func(items []int) {
		for range items {
		}
	}
	_ = each
	for {
		if !q.next() {
			return
		}
		q.handle()
	}
}

// spin handles items in a loop whose condition is always true.
func (q *queue) spin() {
	for true {
		if !q.next() {
			return
		}
		q.handle()
	}
}

// stopEarly returns before its second loop, which never runs.
func (q *queue) stopEarly(items []int) {
	for range items {
		q.handle()
	}
	return
	for q.next() {
		q.handle()
	}
}

// drainUntil handles items until none is left or it is told to stop.
func (q *queue) drainUntil(stop bool) {
	for q.next() && !stop {
		q.handle()
	}
}

// pump handles items for ever. Nothing in it leaves the loop.
func (q *queue) pump() {
	for {
		q.handle()
	}
}
