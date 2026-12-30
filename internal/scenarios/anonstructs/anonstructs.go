// Package anonstructs holds the fixtures for values of struct types with
// no name.
package anonstructs

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"
)

type item struct{ N int }

type box struct {
	mu   sync.Mutex
	seen map[string]struct{}
	n    int
	ok   bool
}

func fresh() *box { return &box{seen: map[string]struct{}{}} }

// mark keeps a key in a set.
func (b *box) mark() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.seen["a"] = struct{}{}
	_, b.ok = b.seen["a"]
}

// markControl looks for another key.
func (b *box) markControl() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.seen["a"] = struct{}{}
	_, b.ok = b.seen["b"]
}

// single decodes one value, then asks for another into a value it drops,
// as code does to reject trailing data.
func (b *box) single() {
	dec := json.NewDecoder(bytes.NewReader([]byte(`{} {}`)))
	var first item
	if err := dec.Decode(&first); err != nil {
		return
	}
	b.ok = errors.Is(dec.Decode(&struct{}{}), io.EOF)
}

// pair makes a pointer to a struct with no name that has fields.
func (b *box) pair() {
	p := &struct {
		a, b int
	}{1, 2}
	p.b += p.a
	b.n = p.b
}

// pairControl gives the fields other values.
func (b *box) pairControl() {
	p := &struct {
		a, b int
	}{2, 2}
	p.b += p.a
	b.n = p.b
}

// compared compares two pointers to values with no size, which Go may
// find equal or not.
func (b *box) compared() {
	p, q := &struct{}{}, &struct{}{}
	b.ok = p == q
}

// printed prints the addresses of two pointers to values with no size,
// which Go may find equal or not.
func (b *box) printed() {
	b.ok = fmt.Sprintf("%p", &struct{}{}) == fmt.Sprintf("%p", &struct{}{})
}
