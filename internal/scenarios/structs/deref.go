package structs

// request is held through a pointer and copied whole with *.
type request struct {
	name string
	n    int
}

type holder struct {
	req  *request
	none *request
	kept request
	n    int
	done bool
}

func withRequest() *holder { return &holder{req: &request{name: "a", n: 1}} }

// snapshot copies the request through its pointer: a later change to the
// request leaves the copy.
func (h *holder) snapshot() {
	c := *h.req
	h.req.n = 5
	h.n = c.n
	h.done = true
}

// alias keeps the pointer instead: the change shows through it.
func (h *holder) alias() {
	c := h.req
	h.req.n = 5
	h.n = c.n
	h.done = true
}

// replace writes a whole request through the pointer.
func (h *holder) replace() {
	*h.req = request{name: "b", n: 2}
	h.n = h.req.n
	h.done = true
}

// passed gives a function a copy of the request.
func (h *holder) passed() {
	h.n = bumped(*h.req) + h.req.n
	h.done = true
}

func bumped(r request) int {
	r.n++
	return r.n
}

// nilCopy copies through a nil pointer.
func (h *holder) nilCopy() { h.kept = *h.none }
