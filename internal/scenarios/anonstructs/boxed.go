package anonstructs

import (
	"errors"
	"fmt"
)

// envelope holds what a struct with no name is put in.
type envelope struct {
	dest any
	text string
	ok   bool
	done bool
}

func newEnvelope() *envelope { return &envelope{} }

// keep reads a destination given as any, as a decoder does, and fills it
// where it is the struct the caller made.
func (e *envelope) keep(dest any) bool {
	p, ok := dest.(*struct {
		ID   int `json:"id"`
		Name string
	})
	if ok {
		p.ID = 7
	}
	e.text = fmt.Sprintf("%T", dest)
	return ok
}

// keepUntagged asserts to the struct without the tag, which Go takes for
// another type.
func (e *envelope) keepUntagged(dest any) bool {
	_, ok := dest.(*struct {
		ID   int
		Name string
	})
	return ok
}

// fill gives keep a pointer to a struct with no name, as code gives one to
// a decoder, and reads what keep filled. Two struct{}{} in interfaces are
// equal.
func (e *envelope) fill() {
	body := &struct {
		ID   int `json:"id"`
		Name string
	}{}
	ok := e.keep(body)
	var a, b any = struct{}{}, struct{}{}
	e.ok = ok && body.ID == 7 && a == b
	e.done = true
}

// fillControl asserts to the struct without the tag.
func (e *envelope) fillControl() {
	body := &struct {
		ID   int `json:"id"`
		Name string
	}{}
	e.ok = e.keepUntagged(body)
	e.text = `*struct { ID int "json:\"id\""; Name string }`
	e.done = true
}

// nilEmpty puts a nil *struct{} in an interface after errors.New has made
// an error: the interface holds a *struct{}, not an error.
func (e *envelope) nilEmpty() {
	_ = errors.New("made")
	var none *struct{}
	var v any = none
	_, isEmpty := v.(*struct{})
	_, isErr := v.(error)
	e.text = fmt.Sprintf("%T", v)
	e.ok = isEmpty && !isErr
	e.done = true
}

// nilEmptyControl expects the interface to hold an error.
func (e *envelope) nilEmptyControl() {
	_ = errors.New("made")
	var none *struct{}
	var v any = none
	_, e.ok = v.(error)
	e.text = "*struct {}"
	e.done = true
}

// tally has a method a struct with no name promotes.
type tally struct{ n int }

func (t *tally) bump() { t.n++ }

// promoted puts a struct with no name that embeds *tally in an interface.
func (e *envelope) promoted() {
	var v any = struct{ *tally }{&tally{}}
	e.ok = v != nil
	e.done = true
}

// valueOfTally puts a struct with no name that embeds a tally value in an
// interface: bump has a pointer receiver, so the value promotes nothing.
func (e *envelope) valueOfTally() {
	var v any = struct{ tally }{}
	e.ok = v != nil
	e.done = true
}
