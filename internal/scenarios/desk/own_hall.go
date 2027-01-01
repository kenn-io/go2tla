package desk

// Fill starts its step at line 11.
//
// The lines above it are here so that it does.
//
// See hall.go.

// Fill calls a method of the other file.
func (h *Hall) Fill() {
	h.mu.Lock()
	h.fill()
	h.mu.Unlock()
}
