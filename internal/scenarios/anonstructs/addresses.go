package anonstructs

import "encoding/json"

// handler holds what a request body with no type name fills.
type handler struct {
	got  int
	kept *struct{ N int }
	ok   bool
	done bool
}

func newHandler() *handler { return &handler{} }

// fillBody sets the field of the struct it is given.
func fillBody(body *struct{ N int }) { body.N = 7 }

// decodeInto hands a destination to a decoder as any, as decodeJSON does.
func decodeInto(dest any) bool { return json.Unmarshal([]byte(`{"N": 3}`), dest) == nil }

// filled takes the address of a local struct with no name and fills it
// through a function of the package: the local sees what was written.
func (h *handler) filled() {
	var body struct{ N int }
	fillBody(&body)
	h.got = body.N
	h.done = true
}

// decoded gives a decoder the address of such a local, as a handler does
// with a request body.
func (h *handler) decoded() {
	var body struct{ N int }
	h.ok = decodeInto(&body)
	h.done = true
}

// stored keeps the address in a field: a write through it is a write to
// the local.
func (h *handler) stored() {
	var body struct{ N int }
	h.kept = &body
	h.kept.N = 4
	h.got = body.N
	h.done = true
}

// holdOne keeps a value of a type parameter in a struct with no name whose
// address it takes. No scenario calls it, and the package is still read.
func holdOne[T any](v T) *struct{ V T } {
	var body struct{ V T }
	body.V = v
	return &body
}

// holdNamed keeps a type parameter in a type it declares, in a struct with
// no name whose address it takes. No scenario calls it either.
func holdNamed[T any](v T) *struct{ P any } {
	type payload struct{ V T }
	var body struct{ P payload }
	body.P = payload{V: v}
	_ = &body
	return nil
}
