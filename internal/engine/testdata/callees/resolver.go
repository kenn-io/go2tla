// Package callees holds functions whose locking lives in the helpers they
// call, in function literals, and in several deferred calls. It is never
// built.
package callees

import "sync"

type resolver struct {
	issuers map[string]*issuer
}

type issuer struct {
	mu       sync.Mutex
	keys     map[string]string
	fetching bool
}

// get returns the key for kid, fetching the issuer's keys when the cache does
// not hold it. Every lock it needs is taken inside a helper.
func (r *resolver) get(st *issuer, kid string) (string, bool) {
	if key, ok := st.lookup(kid); ok {
		return key, true
	}
	if !r.reserve(st) {
		return "", false
	}
	keys := fetch()
	r.publish(st, keys, true)
	return st.lookup(kid)
}

// refresh fetches the issuer's keys unless a fetch is running. The deferred
// publish lets the next caller fetch once this one has returned.
func (r *resolver) refresh(st *issuer) {
	if !r.reserve(st) {
		return
	}
	defer r.publish(st, nil, true)
	fetch()
}

// getEagerly is get with the mistake of publishing before it fetches.
func (r *resolver) getEagerly(st *issuer, kid string) (string, bool) {
	if !r.reserve(st) {
		return "", false
	}
	r.publish(st, nil, true)
	fetch()
	return st.lookup(kid)
}

func fetch() map[string]string { return nil }
