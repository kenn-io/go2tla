// Package generic holds the fixtures for a kept value that passes a call
// on to an interface where a generic type is involved, which the check
// does not follow.
package generic

import (
	"net/http"
	"time"
)

type box struct{ done bool }

func fresh() *box { return &box{} }

// Sink takes values of one type.
type Sink[T any] interface{ Put(T) }

// sinkHTTP puts each request's number into the sink it holds.
type sinkHTTP struct{ sink Sink[int] }

func (h *sinkHTTP) ServeHTTP(http.ResponseWriter, *http.Request) { h.sink.Put(1) }

func (b *box) serveSink() { _ = http.TimeoutHandler(&sinkHTTP{}, time.Second, "") }

// generic is a handler for values of any type.
type generic[T any] struct{ v T }

func (*generic[T]) ServeHTTP(http.ResponseWriter, *http.Request) {}

// wrapping passes each request on to the handler it holds, which may be a
// generic one.
type wrapping struct{ inner http.Handler }

func (w *wrapping) ServeHTTP(rw http.ResponseWriter, r *http.Request) { w.inner.ServeHTTP(rw, r) }

func (b *box) serveWrapping() {
	_ = http.TimeoutHandler(&wrapping{inner: http.NotFoundHandler()}, time.Second, "")
}
