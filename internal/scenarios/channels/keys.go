package channels

// hub keeps the channels of its waiters as the keys of a map, as a
// long-poll listener does.
type hub struct {
	waiters map[chan struct{}]struct{}
	n       int
	ok      bool
	done    bool
}

func newHub() *hub { return &hub{waiters: map[chan struct{}]struct{}{}} }

// wakeAll keys the map by two channels, one of them twice, wakes each, and
// deletes one: a channel keys the map by its identity.
func (h *hub) wakeAll() {
	a, b := make(chan struct{}, 1), make(chan struct{}, 1)
	h.waiters[a] = struct{}{}
	h.waiters[b] = struct{}{}
	h.waiters[a] = struct{}{}
	for wake := range h.waiters {
		wake <- struct{}{}
		h.n++
	}
	delete(h.waiters, a)
	_, hasB := h.waiters[b]
	_, hasA := h.waiters[a]
	sent := false
	select {
	case <-a:
		sent = true
	default:
	}
	h.ok = h.n == 2 && len(h.waiters) == 1 && hasB && !hasA && sent
	h.done = true
}

// wakeAllControl expects a key for each write.
func (h *hub) wakeAllControl() {
	a, b := make(chan struct{}, 1), make(chan struct{}, 1)
	h.waiters[a] = struct{}{}
	h.waiters[b] = struct{}{}
	h.waiters[a] = struct{}{}
	h.ok = len(h.waiters) == 3
	h.done = true
}
