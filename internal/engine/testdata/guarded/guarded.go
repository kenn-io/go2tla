// Package guarded is a fixture: code whose callers are kept apart by Go's
// sync types. Each type is one way production code uses them.
package guarded

import (
	"sync"
	"sync/atomic"

	"golang.org/x/sync/errgroup"
	"golang.org/x/sync/singleflight"
)

// counter adds under a mutex. Without it two callers read the same value
// and one addition is lost.
type counter struct {
	mu sync.Mutex
	n  int
}

func (c *counter) add() {
	c.mu.Lock()
	n := c.n
	c.n = n + 1
	c.mu.Unlock()
}

// addLater releases the lock with defer.
func (c *counter) addLater() {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := c.n
	c.n = n + 1
}

// drain reaches the same mutex through another name.
func drain(st *counter) {
	st.mu.Lock()
	n := st.n
	st.n = n + 1
	st.mu.Unlock()
}

// embedded locks a mutex it embeds.
type embedded struct {
	sync.Mutex
	n int
}

func (e *embedded) add() {
	e.Lock()
	n := e.n
	e.n = n + 1
	e.Unlock()
}

// table is read by many callers and written by one at a time.
type table struct {
	mu      sync.RWMutex
	rows    map[string]string
	version int
	metrics metrics
}

type metrics struct{ reads atomic.Int64 }

func (m *metrics) observe() { m.reads.Add(1) }

func (t *table) get(key string) string {
	t.mu.RLock()
	value := t.rows[key]
	t.metrics.observe()
	t.mu.RUnlock()
	return value
}

func (t *table) set(key, value string) {
	t.mu.Lock()
	t.rows[key] = value
	t.version++
	t.mu.Unlock()
}

// lookup reads under the read lock and takes it again for a second row. With
// a writer waiting between the two, the second RLock never returns.
func (t *table) lookup(first, second string) string {
	t.mu.RLock()
	defer t.mu.RUnlock()
	value := t.rows[first]
	t.mu.RLock()
	value += t.rows[second]
	t.mu.RUnlock()
	return value
}

// peek reads only when no writer holds or waits for the lock.
func (t *table) peek(key string) string {
	if !t.mu.TryRLock() {
		return ""
	}
	value := t.rows[key]
	t.metrics.observe()
	t.mu.RUnlock()
	return value
}

// replace writes only when nobody reads or writes.
func (t *table) replace(key, value string) bool {
	if !t.mu.TryLock() {
		return false
	}
	t.rows[key] = value
	t.version++
	t.mu.Unlock()
	return true
}

// job runs one cycle at a time. A caller that finds a cycle running skips.
type job struct {
	mu    sync.Mutex
	force bool
}

func (j *job) cycle() {}

func (j *job) runOnce() bool {
	if !j.mu.TryLock() {
		return false
	}
	defer j.mu.Unlock()
	j.cycle()
	return true
}

// runIgnoring drops what TryLock returned, so nothing keeps two cycles apart.
func (j *job) runIgnoring() bool {
	j.mu.TryLock()
	j.cycle()
	return true
}

// runLocal keeps the result of TryLock in a local before branching on it.
func (j *job) runLocal() bool {
	locked := j.mu.TryLock()
	if !locked {
		return false
	}
	j.cycle()
	j.mu.Unlock()
	return true
}

// runForced overwrites the local, so it no longer says who holds the lock.
func (j *job) runForced() bool {
	locked := j.mu.TryLock()
	if j.force {
		locked = true
	}
	if !locked {
		return false
	}
	j.cycle()
	return true
}

// conn dials on first use. Every caller sends only after the dial is done.
type conn struct {
	once    sync.Once
	started atomic.Bool
	ready   bool
}

func (c *conn) dial() { c.ready = true }

func (c *conn) transmit() {}

func (c *conn) send() {
	c.once.Do(c.dial)
	c.transmit()
}

// sendHasty marks the dial as taken before it is done. A second caller skips
// the dial and transmits while the first is still dialing.
func (c *conn) sendHasty() {
	if !c.started.Swap(true) {
		c.dial()
	}
	c.transmit()
}

// server releases its listener once, however many callers stop it.
type server struct {
	release func()
}

func newServer(closeListener func()) *server {
	return &server{release: sync.OnceFunc(closeListener)}
}

func (s *server) stop() {
	s.release()
}

type settings struct{ name string }

func readSettings() settings { return settings{name: "default"} }

var loadSettings = sync.OnceValue(readSettings)

func current() settings {
	return loadSettings()
}

// stream closes its channel once. A second close of a channel panics.
type stream struct {
	closed atomic.Bool
	done   chan struct{}
}

func (s *stream) close() {
	if !s.closed.CompareAndSwap(false, true) {
		return
	}
	close(s.done)
}

// closeSwap claims the close with Swap.
func (s *stream) closeSwap() {
	if s.closed.Swap(true) {
		return
	}
	close(s.done)
}

// closeRacy checks and then sets. Two callers can both pass the check.
func (s *stream) closeRacy() {
	if s.closed.Load() {
		return
	}
	s.closed.Store(true)
	close(s.done)
}

// session uses its resource unless it was released.
type session struct {
	mu       sync.Mutex
	released atomic.Bool
}

func (s *session) use() {}

func (s *session) free() {}

// useStale reads the flag before taking the lock, so the value it branches on
// may be out of date by then.
func (s *session) useStale() {
	released := s.released.Load()
	s.mu.Lock()
	if !released {
		s.use()
	}
	s.mu.Unlock()
}

// useChecked reads the flag under the lock.
func (s *session) useChecked() {
	s.mu.Lock()
	if !s.released.Load() {
		s.use()
	}
	s.mu.Unlock()
}

func (s *session) release() {
	s.mu.Lock()
	s.released.Store(true)
	s.free()
	s.mu.Unlock()
}

// reports shares one read among the callers that ask while it is in flight.
type reports struct {
	flights singleflight.Group
	served  atomic.Int64
}

func (r *reports) refresh(key string) string { return key }

func (r *reports) report(key string) string {
	result, _, _ := r.flights.Do(key, func() (any, error) {
		return r.refresh(key), nil
	})
	r.served.Add(1)
	return result.(string)
}

// reportLater hands back a channel for the shared read. DoChan runs the read
// in another goroutine, which the generator cannot model.
func (r *reports) reportLater(key string) <-chan singleflight.Result {
	return r.flights.DoChan(key, func() (any, error) {
		return r.refresh(key), nil
	})
}

// tally guards its sum with a mutex it declares itself. Each caller has its
// own, so it keeps no two callers apart.
func tally(values []int) int {
	var mu sync.Mutex
	sum := 0
	for _, value := range values {
		mu.Lock()
		sum += value
		mu.Unlock()
	}
	return sum
}

// gauges has a refresh group of its own, spelled like reports' one.
type gauges struct {
	flights singleflight.Group
}

func (r *gauges) refresh(key string) string { return key }

func (r *gauges) report(key string) string {
	result, _, _ := r.flights.Do(key, func() (any, error) {
		return r.refresh(key), nil
	})
	return result.(string)
}

// Server and Session each have a mutex spelled s.mu. They are two locks, so
// the Session's does not protect the Server's count.
type Server struct {
	mu    sync.Mutex
	conns int
}

type Session struct {
	mu  sync.Mutex
	srv *Server
}

func (s *Server) open() {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := s.conns
	s.conns = n + 1
}

func (s *Session) close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := s.srv.conns
	s.srv.conns = n - 1
}

// closeGuarded takes the Server's lock for the Server's count.
func (s *Session) closeGuarded() {
	s.srv.mu.Lock()
	defer s.srv.mu.Unlock()
	n := s.srv.conns
	s.srv.conns = n - 1
}

// pool uses the rest of the sync types the generator gives no meaning.
type pool struct {
	ready   sync.Cond
	buffers sync.Pool
	latest  atomic.Pointer[settings]
	config  atomic.Value
	tasks   errgroup.Group
	guard   sync.Locker
}

func (p *pool) run() error {
	p.guard.Lock()
	p.ready.Wait()
	p.guard.Unlock()
	p.buffers.Put(p.buffers.Get())
	p.latest.Store(p.latest.Load())
	p.config.Store(p.config.Load())
	return p.tasks.Wait()
}

// workers uses sync types the generator gives no meaning.
type workers struct {
	wg    sync.WaitGroup
	seen  sync.Map
	count atomic.Int64
	total int64
}

func (w *workers) finish(id string) {
	w.seen.Store(id, true)
	w.count.Add(1)
	atomic.AddInt64(&w.total, 1)
	w.wg.Wait()
}
