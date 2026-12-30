// Package madeup holds the fixtures for results of calls outside the
// package that the policy makes up as maps and as pointers to values: nil,
// or a new map of one made-up entry, or a new cell of a made-up value.
package madeup

import (
	"mime"
	"net/url"
	"sync"

	"google.golang.org/protobuf/proto"

	"go.kenn.io/go2tla/internal/scenarios/madeup/pairs"
)

type box struct {
	mu    sync.Mutex
	text  string
	key   string
	n     int
	found bool
	isNil bool
	done  bool
}

func fresh() *box { return &box{text: "a=1"} }

// query ranges over the url.Values url.ParseQuery gives.
func (b *box) query() {
	b.mu.Lock()
	values, err := url.ParseQuery(b.text)
	b.isNil = values == nil
	if err == nil {
		for k, vs := range values {
			b.key = k
			b.n = len(vs)
		}
	}
	b.done = true
	b.mu.Unlock()
}

// params reads the parameters mime.ParseMediaType gives.
func (b *box) params() {
	b.mu.Lock()
	_, params, err := mime.ParseMediaType(b.text)
	b.isNil = params == nil
	if err == nil {
		_, b.found = params["charset"]
		b.n = len(params)
	}
	b.done = true
	b.mu.Unlock()
}

// pointed reads the *int64 proto.Int64 gives.
func (b *box) pointed() {
	b.mu.Lock()
	p := proto.Int64(5)
	b.isNil = p == nil
	if p != nil {
		b.n = int(*p)
	}
	b.done = true
	b.mu.Unlock()
}

// paired reads the first byte of the *[2]byte another package gives.
func (b *box) paired() {
	b.mu.Lock()
	p := pairs.Pair()
	b.isNil = p == nil
	if p != nil {
		a := *p
		b.n = int(a[0])
	}
	b.done = true
	b.mu.Unlock()
}
