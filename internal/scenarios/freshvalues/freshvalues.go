// Package freshvalues holds the fixtures for a struct literal a call
// outside the package is given by value, and keeps.
package freshvalues

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"sort"
	"time"

	"go.kenn.io/go2tla/internal/scenarios/freshvalues/lib"
)

type box struct {
	logger  *slog.Logger
	cache   *lib.Cache
	counts  *int
	rt      *roundTripper
	written int
	done    bool
}

func fresh() *box {
	return &box{logger: slog.New(slog.NewTextHandler(os.Stderr, nil)), counts: new(int), rt: &roundTripper{}}
}

// newCache gives NewCache a factory of constants, a string read from the
// environment and a logger the function is given, as a daemon builds its
// verifier.
func newCache(name string, logger *slog.Logger) *lib.Cache {
	return lib.NewCache(lib.Factory{
		Name:   name + os.Getenv("FRESHVALUES_SUFFIX"),
		Strict: true,
		Logger: logger,
	})
}

func (b *box) build() {
	b.cache = newCache("a", b.logger)
	b.done = true
}

// buildCounting points the factory at the box's count, which the cache
// may change later.
func (b *box) buildCounting() {
	b.cache = lib.NewCache(lib.Factory{Name: "a", Counts: b.counts})
	b.cache.Bump()
}

// buildFromField gives the factory the box's logger, read from a field
// that another actor may set.
func (b *box) buildFromField() { b.cache = lib.NewCache(lib.Factory{Logger: b.logger}) }

// buildReassigned gives it a local logger the function sets again after.
func (b *box) buildReassigned() {
	logger := b.logger
	b.cache = lib.NewCache(lib.Factory{Logger: logger})
	logger = nil
	_ = logger
}

// listed is a store of the package whose lookups count in a variable of
// the package. It holds no reference itself.
type listed struct{}

var lookups int

func (listed) Get(string) string {
	lookups++
	return ""
}

// buildStore gives the factory's store field a store of the package,
// which the cache may call.
func (b *box) buildStore() { b.cache = lib.NewCache(lib.Factory{Name: "a", Store: listed{}}) }

// order is a sort.Interface of the package that holds a reference it
// leaves nil, and counts its swaps in a variable of the package.
type order struct{ next *order }

var swaps int

func (order) Len() int           { return 2 }
func (order) Less(i, j int) bool { return i > j }
func (order) Swap(i, j int)      { swaps++ }

// sortLiteral gives sort.Sort a literal of it, which it is given as an
// interface and whose Swap it runs.
func (b *box) sortLiteral() { sort.Sort(order{}) }

// buildPointer gives NewCacheFrom a pointer to a literal.
func (b *box) buildPointer() { b.cache = lib.NewCacheFrom(&lib.Factory{Name: "a"}) }

// buildHeld gives NewCache a factory held in a variable.
func (b *box) buildHeld() {
	f := lib.Factory{Name: "a"}
	b.cache = lib.NewCache(f)
}

// roundTripper counts the requests it is given, in the box.
type roundTripper struct{ n int }

func (r *roundTripper) RoundTrip(*http.Request) (*http.Response, error) {
	r.n++
	return nil, errors.New("no network")
}

// listen calls a method of a library on a net.ListenConfig made where it
// is called, as a server opens its port.
func (b *box) listen() {
	l, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err == nil {
		b.written = 1
		_ = l.Close()
	}
	b.done = true
}

// closeClient calls a method of a library on a client made where it is
// called, of a constant timeout.
func (b *box) closeClient() {
	(&http.Client{Timeout: time.Second}).CloseIdleConnections()
	b.done = true
}

// closeShared calls a method of a library on a client made where it is
// called around the box's round tripper, which the client may run.
func (b *box) closeShared() {
	(&http.Client{Transport: b.rt}).CloseIdleConnections()
	b.done = true
}

// idleCounter counts the times a client closes its idle connections, in a
// variable of the package, though it holds no reference.
type idleCounter struct{}

var idleClosed int

func (idleCounter) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("no network")
}

func (idleCounter) CloseIdleConnections() { idleClosed++ }

// closeCounted calls a method of a library on a client made where it is
// called around a transport of the package, whose CloseIdleConnections
// the client runs.
func (b *box) closeCounted() {
	(&http.Client{Transport: idleCounter{}}).CloseIdleConnections()
	b.written = idleClosed
	b.done = true
}
