// Package keptvalues holds the fixtures for values of the module a
// library keeps to call later, as http.TimeoutHandler keeps a handler, and
// for the Value method database/sql calls on what it is given.
package keptvalues

import (
	"context"
	"database/sql/driver"
	"io"
	"log/slog"
	"net/http"
	"sync"
	"time"
)

type box struct {
	logger *slog.Logger
	h      http.Handler
	done   bool
}

func fresh() *box { return &box{} }

var handled int

// counting is a handler that counts each record it handles.
type counting struct{ n int }

func (*counting) Enabled(context.Context, slog.Level) bool { return true }

func (*counting) Handle(context.Context, slog.Record) error {
	handled++
	return nil
}

func (c *counting) WithAttrs([]slog.Attr) slog.Handler { return c }

func (c *counting) WithGroup(string) slog.Handler { return c }

// logCounting makes a logger around the counting handler. slog runs it
// only from log calls, which the model takes to do nothing more.
func (b *box) logCounting() { b.logger = slog.New(&counting{}) }

var served int

// countingHTTP is an HTTP handler that counts each request it serves.
type countingHTTP struct{ n int }

func (*countingHTTP) ServeHTTP(http.ResponseWriter, *http.Request) { served++ }

// serveCounting wraps it in a handler that times out, which keeps it to
// call for each request.
func (b *box) serveCounting() { _ = http.TimeoutHandler(&countingHTTP{}, time.Second, "") }

// wrappingHTTP passes each request on to the handler it holds, which may
// be the counting one.
type wrappingHTTP struct{ inner http.Handler }

func (w *wrappingHTTP) ServeHTTP(rw http.ResponseWriter, r *http.Request) { w.inner.ServeHTTP(rw, r) }

func (b *box) serveWrapping() {
	_ = http.TimeoutHandler(&wrappingHTTP{inner: http.NotFoundHandler()}, time.Second, "")
}

// fixed is a value whose Value only reads.
type fixed struct{ n int64 }

func (f fixed) Value() (driver.Value, error) { return f.n, nil }

// convertFixed converts it as database/sql converts an argument.
func (b *box) convertFixed() {
	_, _ = driver.DefaultParameterConverter.ConvertValue(fixed{n: 1})
	b.done = true
}

// tallied counts each time database/sql asks it for its value.
type tallied struct{}

var asked int

func (tallied) Value() (driver.Value, error) {
	asked++
	return int64(1), nil
}

func (b *box) convertTallied() { _, _ = driver.DefaultParameterConverter.ConvertValue(tallied{}) }

// readingHTTP reads into the buffer it holds from the reader it holds on
// each request.
type readingHTTP struct {
	r   io.Reader
	buf []byte
}

func (h *readingHTTP) ServeHTTP(http.ResponseWriter, *http.Request) { _, _ = h.r.Read(h.buf) }

func (b *box) serveReading() { _ = http.TimeoutHandler(&readingHTTP{}, time.Second, "") }

// lockingHTTP locks the locker it holds on each request.
type lockingHTTP struct{ mu sync.Locker }

func (h *lockingHTTP) ServeHTTP(http.ResponseWriter, *http.Request) {
	h.mu.Lock()
	h.mu.Unlock()
}

func (b *box) serveLocking() { _ = http.TimeoutHandler(&lockingHTTP{}, time.Second, "") }

// embeddingHTTP gets its ServeHTTP from the handler it embeds, which may
// be the counting one.
type embeddingHTTP struct{ http.Handler }

func (b *box) serveEmbedding() {
	_ = http.TimeoutHandler(embeddingHTTP{http.NotFoundHandler()}, time.Second, "")
}

// serveHeld gives the timeout handler the handler the box holds, set to
// the counting one.
func (b *box) serveHeld() {
	b.h = &countingHTTP{}
	_ = http.TimeoutHandler(b.h, time.Second, "")
	b.done = true
}
