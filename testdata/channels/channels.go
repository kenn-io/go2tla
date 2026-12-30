// Package channels is a fixture for channel operations, select and go
// statements.
package channels

import (
	"context"
	"sync"
)

type queue struct {
	wake chan struct{}
}

func (q *queue) dropped() {}

// kick wakes the worker. A wake that is already pending covers this one too,
// so the kick is dropped.
func (q *queue) kick() {
	select {
	case q.wake <- struct{}{}:
	default:
		q.dropped()
	}
}

type gate struct {
	opened chan struct{}
}

func (g *gate) prepare() {}
func (g *gate) enter()   {}

// wait lets the caller in once the gate is open, unless the caller gives up.
func (g *gate) wait(ctx context.Context) error {
	select {
	case <-g.opened:
		g.enter()
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// open prepares what is behind the gate, then lets every waiter in.
func (g *gate) open() {
	g.prepare()
	close(g.opened)
}

type limiter struct {
	slots chan struct{}
}

func (l *limiter) work() {}

// run does one job at a time: slots holds one token.
func (l *limiter) run() {
	l.slots <- struct{}{}
	l.work()
	<-l.slots
}

type consumer struct {
	jobs chan int
}

func (c *consumer) handle(int) {}
func (c *consumer) finish()    {}

// drain handles every job, then reports that the queue is finished.
func (c *consumer) drain() {
	for job := range c.jobs {
		c.handle(job)
	}
	c.finish()
}

// produce queues one job and closes the queue.
func (c *consumer) produce() {
	c.jobs <- 1
	close(c.jobs)
}

type reader struct {
	mu         sync.Mutex
	refreshing bool
}

func (r *reader) read()   {}
func (r *reader) finish() {}

// current starts a refresh unless one is running.
func (r *reader) current() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.refreshing {
		r.refreshing = true
		go r.refresh()
	}
}

// refresh reads, then lets the next refresh start.
func (r *reader) refresh() {
	r.read()
	r.finish()
}

type manager struct {
	done chan struct{}
}

func (m *manager) run()    {}
func (m *manager) stop()   {}
func (m *manager) report() {}

// begin starts an attempt and returns while it runs.
func (m *manager) begin() {
	go func() {
		defer close(m.done)
		m.run()
	}()
}

// cancel stops the attempt and reports once it has ended.
func (m *manager) cancel() {
	m.stop()
	<-m.done
	m.report()
}

type server struct {
	requests chan int
	quit     chan struct{}
}

func (s *server) handle(int) {}
func (s *server) shutdown()  {}

// loop handles requests until it is told to quit.
func (s *server) loop() {
	for {
		select {
		case request := <-s.requests:
			s.handle(request)
		case <-s.quit:
			s.shutdown()
			return
		}
	}
}

// submit sends one request, then tells the server to quit.
func (s *server) submit() {
	s.requests <- 1
	close(s.quit)
}

// relay passes on the next value. The receive is nested in the send.
func (s *server) relay(out chan int) {
	out <- (<-s.requests + 1)
}

type pair struct {
	left, right chan struct{}
}

func (p *pair) workLeft()  {}
func (p *pair) workRight() {}

// startLeft and startRight each start their own worker.
func (p *pair) startLeft() {
	go func() {
		p.workLeft()
		close(p.left)
	}()
}

func (p *pair) startRight() {
	go func() {
		p.workRight()
		close(p.right)
	}()
}

func (s *server) next() int { return 0 }

// offer passes on the next value if someone is ready for it. The call is part
// of the case.
func (s *server) offer(out chan int) {
	select {
	case out <- s.next():
	default:
	}
}

// forward passes one request on, unless the server quits first. The receive
// is part of the send's case.
func (s *server) forward(out chan int) {
	select {
	case out <- <-s.requests:
	case <-s.quit:
	}
}

type nest struct {
	done chan struct{}
}

func (n *nest) outer() {}
func (n *nest) inner() {}

// spawn starts a goroutine that starts another.
func (n *nest) spawn() {
	go func() {
		n.outer()
		go func() {
			n.inner()
			close(n.done)
		}()
	}()
}

type forms struct {
	in   chan int
	flag chan bool
}

func (f *forms) value() int { return 0 }

// each receives in every place a receive can be the whole of what a
// statement evaluates, and sends the value of a call.
func (f *forms) each(out chan int) int {
	<-f.in
	v := <-f.in
	w, ok := <-f.in
	var x = <-f.in
	out <- <-f.in
	if <-f.flag {
		out <- f.value()
	}
	_, _, _, _ = v, w, ok, x
	return <-f.in
}

// both starts two workers from two function literals.
func (p *pair) both() {
	go func() {
		p.workLeft()
	}()
	go func() {
		p.workRight()
	}()
}

type group struct {
	wg sync.WaitGroup
}

func (g *group) work()    {}
func (g *group) collect() {}

// fanOut starts a worker and collects once it has finished.
func (g *group) fanOut() {
	g.wg.Add(1)
	go func() {
		defer g.wg.Done()
		g.work()
	}()
	g.wg.Wait()
	g.collect()
}

// stopped returns at once. Nothing after the return runs.
func (s *server) stopped(out chan int) {
	s.shutdown()
	return
	out <- <-s.requests
	close(s.quit)
	go s.loop()
	for request := range s.requests {
		s.handle(request)
	}
}

type batch struct{}

func (b *batch) handle(int) {}

// run handles every job of a slice. It waits for nothing.
func (b *batch) run(jobs []int) {
	for i := range jobs {
		b.handle(jobs[i])
	}
}

// take receives one job from a channel that is spelled like the slice.
func take(jobs chan int) int {
	return <-jobs
}

type sched struct{}

func (s *sched) tick() {}
func (s *sched) run()  { s.tick() }

// start starts the scheduler's loop.
func (s *sched) start() {
	go s.run()
}

type front struct{}

func (s *front) pre() {}
func (s *front) run() {}

// start prepares, then starts the front's loop. Its go statement is spelled
// like the scheduler's.
func (s *front) start() {
	s.pre()
	go s.run()
}

type relay struct {
	in, out chan int
	last    int
}

// pump starts a goroutine that uses each kind of statement a model can bind.
func (r *relay) pump() {
	go func() {
		for v := range r.in {
			r.last = v
			r.out <- v
		}
		<-r.in
		go r.pump()
	}()
}

// twice waits on one of two channels that share a name.
func (g *gate) twice(first bool) {
	if first {
		done := make(chan struct{})
		<-done
	} else {
		done := make(chan struct{})
		<-done
	}
}

// twice goes over the same jobs with one variable, then with two.
func (b *batch) twice(jobs []int) {
	for i := range jobs {
		b.handle(i)
	}
	for _, job := range jobs {
		b.handle(job)
	}
}

type hub struct {
	mu   sync.Mutex
	open bool
}

// start marks the hub open, then starts a goroutine that takes the same lock.
func (h *hub) start() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.open = true
	go func() {
		h.mu.Lock()
		h.open = false
		h.mu.Unlock()
	}()
}

type shadows struct {
	a, b chan int
}

func (s *shadows) work() {}

// ranges goes over one of two channels that share a name.
func (s *shadows) ranges(first bool) {
	if first {
		jobs := s.a
		for range jobs {
			s.work()
		}
	} else {
		jobs := s.b
		for range jobs {
			s.work()
		}
	}
}

// literal waits on a channel while its goroutine closes another of that name.
func (s *shadows) literal() {
	done := make(chan struct{})
	go func() {
		done := make(chan struct{})
		close(done)
	}()
	<-done
}

// lookups reads a map in the function and in its goroutine, into one name.
func (s *shadows) lookups(m map[int]bool) {
	v, ok := m[1]
	go func() {
		v, ok := m[2]
		_, _ = v, ok
	}()
	_, _ = v, ok
}

// contexts waits on a context, then on another one of the same name.
func (s *shadows) contexts(ctx context.Context) {
	<-ctx.Done()
	{
		ctx := context.Background()
		<-ctx.Done()
	}
}

// chosen waits on one of two channels of one name, one of them in a select.
func (s *shadows) chosen() {
	done := s.a
	{
		done := s.b
		select {
		case <-done:
		}
	}
	<-done
}

type runner struct{}

func (runner) Run() {}

type other struct{}

func (other) Run() {}

// callees starts Run on one of two values that share a name.
func (s *shadows) callees(first bool) {
	if first {
		w := runner{}
		go w.Run()
	} else {
		w := other{}
		go w.Run()
	}
}

// both calls hit and also starts it.
func both() {
	hit()
	go hit()
}

func hit() {}

// captured waits on the channel its goroutine closes. Both use one variable.
func (s *shadows) captured() {
	done := make(chan struct{})
	ok := false
	go func() {
		ok = true
		close(done)
	}()
	<-done
	ok = false
}

// own locks the hub, then starts a goroutine with a lock of its own that is
// spelled the same.
func (h *hub) own() {
	h.mu.Lock()
	go func() {
		h := &hub{}
		h.mu.Lock()
		h.mu.Unlock()
	}()
	h.mu.Unlock()
}

// either closes the gate, with or without parentheses round the built-in.
func (g *gate) either(first bool) {
	if first {
		close(g.opened)
	} else {
		(close)(g.opened)
	}
}

func use(int) {}

// reuse receives in the function, and inside a call in its goroutine.
func (s *server) reuse() {
	<-s.requests
	go func() {
		use(<-s.requests)
	}()
}

// selects waits in two selects, each on its own channel of one name.
func (s *shadows) selects(first bool) {
	if first {
		done := s.a
		select {
		case <-done:
		}
	} else {
		done := s.b
		select {
		case <-done:
		}
	}
}

type ticker struct {
	run func()
}

func (t *ticker) tick() {}

// spin starts a worker that ticks for ever.
func (t *ticker) spin() {
	go func() {
		for {
			t.tick()
		}
	}()
}

// deliver receives inside a call. take, above, receives from a channel of
// the same name as a whole value.
func deliver(jobs chan int) {
	use(<-jobs)
}

// elsewhere is given its function by forever.go.
var elsewhere func()
