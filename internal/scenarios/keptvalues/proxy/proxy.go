// Package proxy holds the fixtures for a kept handler that passes a call
// on to an interface it holds, along with values the library did not
// give it.
package proxy

import (
	"net/http"
	"time"
)

type box struct{ done bool }

func fresh() *box { return &box{} }

var written int

// countingRW is a response writer that counts what is written to it.
type countingRW struct{ h http.Header }

func (c *countingRW) Header() http.Header { return c.h }

func (c *countingRW) Write(p []byte) (int, error) {
	written++
	return len(p), nil
}

func (c *countingRW) WriteHeader(int) {}

// proxyHTTP passes each request on to the handler it holds, with the
// response writer it holds in place of the one it is given.
type proxyHTTP struct {
	inner http.Handler
	rw    http.ResponseWriter
}

func (p *proxyHTTP) ServeHTTP(_ http.ResponseWriter, r *http.Request) { p.inner.ServeHTTP(p.rw, r) }

func (b *box) serveProxy() {
	_ = http.TimeoutHandler(&proxyHTTP{inner: http.NotFoundHandler()}, time.Second, "")
}

// source reads into what it is given.
type source interface{ Read([]byte) (int, error) }

// sourceHTTP reads into the buffer it holds from the source it holds.
type sourceHTTP struct {
	src source
	buf []byte
}

func (h *sourceHTTP) ServeHTTP(http.ResponseWriter, *http.Request) { _, _ = h.src.Read(h.buf) }

func (b *box) serveSource() { _ = http.TimeoutHandler(&sourceHTTP{}, time.Second, "") }
