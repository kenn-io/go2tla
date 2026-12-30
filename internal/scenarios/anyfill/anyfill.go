// Package anyfill holds the fixtures for a decoder given an any: the check
// fills what it holds where every caller gives it a pointer of a type it
// can tell, one type or several.
package anyfill

import (
	"encoding/json"
	"sync"
)

type config struct {
	Port int
	Name string
}

type other struct{ Size int }

type store struct {
	mu    sync.Mutex
	conf  *config
	other *other
	done  bool
}

func fresh() *store { return &store{conf: &config{Port: 5}, other: &other{}} }

// decode passes what it is given on to json.Unmarshal as an any.
func decode(raw []byte, dst any) error { return json.Unmarshal(raw, dst) }

// strict passes its any on to decode, as a strict decoder wraps a plain one.
func strict(raw []byte, dst any) error { return decode(raw, dst) }

// load decodes into the config through decode and strict.
func (s *store) load() {
	s.mu.Lock()
	_ = strict([]byte(`{"Port": 1}`), s.conf)
	s.done = true
	s.mu.Unlock()
}

// loose passes its any on to json.Unmarshal; two callers give it two types.
func loose(raw []byte, dst any) error { return json.Unmarshal(raw, dst) }

func (s *store) loadBoth() {
	s.mu.Lock()
	_ = loose([]byte(`{}`), s.conf)
	_ = loose([]byte(`{}`), s.other)
	s.done = true
	s.mu.Unlock()
}

// byValue passes its any on to json.Unmarshal; one caller gives it a
// pointer, and another a struct, which is no pointer.
func byValue(raw []byte, dst any) error { return json.Unmarshal(raw, dst) }

func (s *store) loadByValue() {
	s.mu.Lock()
	_ = byValue([]byte(`{}`), s.conf)
	_ = byValue([]byte(`{}`), config{})
	s.mu.Unlock()
}

// redirect points its any at a value of its own before it decodes.
func redirect(raw []byte, dst any) error {
	dst = &other{}
	return json.Unmarshal(raw, dst)
}

func (s *store) loadRedirected() {
	s.mu.Lock()
	_ = redirect([]byte(`{}`), s.conf)
	s.mu.Unlock()
}

// asValue uses a helper as a function value, whose callers the check
// cannot list.
func asValue(raw []byte, dst any) error { return json.Unmarshal(raw, dst) }

func (s *store) loadThroughValue() {
	s.mu.Lock()
	f := asValue
	_ = f([]byte(`{}`), s.conf)
	s.mu.Unlock()
}

// decoder is an interface a type of the package implements with a method
// that passes its any on to json.Unmarshal.
type decoder interface {
	Decode(raw []byte, dst any) error
}

type jsonDecoder struct{}

func (jsonDecoder) Decode(raw []byte, dst any) error { return json.Unmarshal(raw, dst) }

// loadDispatched calls Decode directly with a *config, and through the
// interface with an *other, which the check does not count.
func (s *store) loadDispatched() {
	var d decoder = jsonDecoder{}
	s.mu.Lock()
	_ = jsonDecoder{}.Decode([]byte(`{}`), s.conf)
	_ = d.Decode([]byte(`{}`), s.other)
	s.mu.Unlock()
}
