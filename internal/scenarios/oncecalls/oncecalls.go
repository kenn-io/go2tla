// Package oncecalls holds the fixtures for functions given to calls of
// libraries: a call that runs its function once before it returns runs it
// in the model, context.AfterFunc registers one that never runs, and an
// option a library makes configures what the library is given.
package oncecalls

import (
	"context"
	"database/sql"
	"errors"
	"runtime/pprof"
	"runtime/trace"
	"sync"

	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

type tally struct {
	mu      sync.Mutex
	n       int
	stopped bool
	done    bool
}

func fresh() *tally { return &tally{} }

// region counts inside a region of a trace, which runs its function once.
func (t *tally) region() {
	t.mu.Lock()
	trace.WithRegion(context.Background(), "count", func() {
		t.n++
	})
	t.mu.Unlock()
}

// regionRelocked lets go of the lock inside the region, between the read
// and the write of n.
func (t *tally) regionRelocked() {
	t.mu.Lock()
	n := t.n
	t.mu.Unlock()
	trace.WithRegion(context.Background(), "count", func() {
		t.mu.Lock()
		t.n = n + 1
		t.mu.Unlock()
	})
}

// labelled counts inside pprof.Do, which gives its function a context.
func (t *tally) labelled() {
	pprof.Do(context.Background(), pprof.Labels("k", "v"), func(ctx context.Context) {
		t.mu.Lock()
		t.n++
		t.mu.Unlock()
	})
}

// afterDone registers a function to run when a context is done, which a
// context in a scenario never is, and keeps what stop says.
func (t *tally) afterDone() {
	ctx, cancel := context.WithCancel(context.Background())
	stop := context.AfterFunc(ctx, func() {
		t.mu.Lock()
		t.n = 100
		t.mu.Unlock()
	})
	t.stopped = stop()
	cancel()
	t.done = true
}

// afterRunDirectly runs the function it registers itself, too.
func (t *tally) afterRunDirectly() {
	f := func() {
		t.mu.Lock()
		t.n = 100
		t.mu.Unlock()
	}
	stop := context.AfterFunc(context.Background(), f)
	defer stop()
	f()
}

// configured gives a library an option the library made.
func (t *tally) configured() {
	t.mu.Lock()
	_ = sdktrace.WithBatcher(nil, sdktrace.WithMaxQueueSize(t.n+1), sdktrace.WithBatchTimeout(0))
	t.n++
	t.mu.Unlock()
}

// ownOption is an option the package makes, which the library runs.
func ownOption(t *tally) sdktrace.BatchSpanProcessorOption {
	return func(*sdktrace.BatchSpanProcessorOptions) { t.n = 7 }
}

// configuredOwn gives a library an option of the package.
func (t *tally) configuredOwn() {
	t.mu.Lock()
	_ = sdktrace.WithBatcher(nil, ownOption(t))
	t.mu.Unlock()
}

// runs gives a function to a library call that may run it at any time.
func (t *tally) runs() {
	t.mu.Lock()
	_ = sdktrace.WithBatcher(nil, func(*sdktrace.BatchSpanProcessorOptions) { t.n = 7 })
	t.mu.Unlock()
}

// errStop is what the function given to Raw returns to stop.
var errStop = errors.New("stop")

type conns struct {
	mu     sync.Mutex
	db     *sql.DB
	n      int
	stop   bool
	ok     bool
	failed bool
	done   bool
}

func newConns() *conns { return &conns{db: sql.OpenDB(nil)} }

// raw counts inside a connection's Raw, and returns errStop where stop
// is set.
func (c *conns) raw() {
	conn, err := c.db.Conn(context.Background())
	if err != nil {
		return
	}
	stop := c.stop
	err = conn.Raw(func(any) error {
		c.mu.Lock()
		c.n++
		c.mu.Unlock()
		if stop {
			return errStop
		}
		return nil
	})
	c.ok = errors.Is(err, errStop)
	c.failed = err != nil
	c.done = true
}

// key is the key of a value a context holds.
type key struct{}

// labelledValue reads, inside pprof.Do, a value of the context it gave.
func (t *tally) labelledValue() {
	ctx := context.WithValue(context.Background(), key{}, 1)
	pprof.Do(ctx, pprof.Labels("k", "v"), func(ctx context.Context) {
		if ctx.Value(key{}) != nil {
			t.mu.Lock()
			t.n++
			t.mu.Unlock()
		}
	})
}

// afterIndexed registers the first of no functions, which stops Go where
// it reads it.
func (t *tally) afterIndexed() {
	var fs []func()
	stop := context.AfterFunc(context.Background(), fs[0])
	defer stop()
	t.n = 1
}

// regionNamed names its region from the first of no bytes, which stops Go
// before the region runs.
func (t *tally) regionNamed() {
	var codes []byte
	trace.WithRegion(context.Background(), string([]byte{codes[0]}), func() {
		t.n = 100
	})
}

type hook struct{ n int }

func (h *hook) run() { h.n++ }

// afterMethod registers a method value of the first of no hooks, which
// stops Go where it reads the hook.
func (t *tally) afterMethod() {
	var hooks []*hook
	stop := context.AfterFunc(context.Background(), hooks[0].run)
	defer stop()
	t.n = 1
}

// rawDeferred defers Raw on a connection, then drops its own name for it.
func (c *conns) rawDeferred() {
	conn, err := c.db.Conn(context.Background())
	if err != nil {
		return
	}
	defer conn.Raw(func(any) error {
		c.mu.Lock()
		c.n++
		c.mu.Unlock()
		return nil
	})
	conn = nil
	c.done = conn == nil
}

// regionDeferred defers a region that runs a hook's method value, then
// drops the hooks: Go read the method value at the defer statement.
func (t *tally) regionDeferred() {
	hooks := []*hook{{}}
	defer trace.WithRegion(context.Background(), "cleanup", hooks[0].run)
	hooks = nil
	t.n = len(hooks) + 1
}
