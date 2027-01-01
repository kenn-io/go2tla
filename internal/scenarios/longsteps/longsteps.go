// Package longsteps holds a service of the size real ones have: leases with
// many fields, times and an enum of phases, a context with a value and a
// read-write lock. A counterexample of it is long, and the lines a reader needs
// must not get lost in it.
package longsteps

import (
	"context"
	"errors"
	"sync"
	"time"
)

type phase int

const (
	idle phase = iota
	starting
	checking
	ready
	draining
	closed
)

// severity has two names for one value.
type severity int

const (
	low      severity = 1
	fallback severity = 1
	high     severity = 2
)

type id [16]byte

type peerKey struct{}

var errGone = errors.New("lease is gone")

type window struct {
	from, until time.Time
	grace       time.Duration
}

type lease struct {
	id, parent         id
	owner, region      string
	zone, host         string
	version, attempt   int
	limit, used        int
	created, renewed   time.Time
	ttl                time.Duration
	window             window
	pinned, shared     bool
	draining, orphaned bool
	level              severity
	labels             []string
	last               error
}

type request struct {
	id       id
	name     string
	peer     string
	wanted   int
	deadline time.Time
	window   window
	tags     []string
	force    bool
}

type admission struct {
	lease   lease
	granted bool
}

type service struct {
	mu      sync.RWMutex
	phase   phase
	leases  map[string]*lease
	tunnels int
	refused int
	stop    func()
}

func newService() *service {
	return &service{phase: ready, leases: map[string]*lease{"eu": {owner: "eu", version: 3, limit: 2, ttl: time.Minute}}, stop: sync.OnceFunc(func() {})}
}

func peer(ctx context.Context) string {
	name, _ := ctx.Value(peerKey{}).(string)
	return name
}

// lookup copies the lease a request is for.
func (s *service) lookup(r request) (lease, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	found, ok := s.leases[r.name]
	if !ok {
		return lease{}, errGone
	}
	return *found, nil
}

// admit decides on the copy, and the lease may be gone by then.
func (s *service) admit(ctx context.Context, r request) admission {
	held, err := s.lookup(r)
	if err != nil {
		return admission{}
	}
	held.attempt++
	return admission{lease: held, granted: held.used < held.limit && peer(ctx) != ""}
}

// open is the bug: it counts a tunnel on a lease it looked up before.
func (s *service) open(ctx context.Context, r request) {
	a := s.admit(ctx, r)
	s.mu.Lock()
	defer s.mu.Unlock()
	if !a.granted {
		s.refused++
		return
	}
	s.tunnels++
}

// revoke takes the lease away and closes the service's tunnels.
func (s *service) revoke(name string) {
	s.move(draining)
	s.mu.Lock()
	delete(s.leases, name)
	s.tunnels = 0
	s.mu.Unlock()
	s.move(checking)
}

func (s *service) move(to phase) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.phase = to
}

func client(s *service) {
	ctx := context.WithValue(context.Background(), peerKey{}, "client")
	s.open(ctx, request{name: "eu", peer: "client", wanted: 1})
}

func admin(s *service) { s.revoke("eu") }

// noTunnelOnAGoneLease is the rule.
func noTunnelOnAGoneLease(s *service) bool {
	return s.leases["eu"] != nil || s.tunnels == 0
}
