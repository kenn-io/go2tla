package callees

// lookup reads the cache under the issuer's lock.
func (s *issuer) lookup(kid string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key, ok := s.keys[kid]
	return key, ok
}

// reserve reports whether the caller may fetch: nobody else is fetching.
func (r *resolver) reserve(state *issuer) bool {
	state.mu.Lock()
	defer state.mu.Unlock()
	if state.fetching {
		return false
	}
	state.fetching = true
	return true
}

// publish stores what a fetch returned. A fetch that is done lets the next
// caller fetch.
func (r *resolver) publish(target *issuer, keys map[string]string, done bool) {
	target.mu.Lock()
	target.keys = keys
	if done {
		target.fetching = false
	}
	target.mu.Unlock()
}
