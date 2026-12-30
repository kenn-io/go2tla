package leasestore

import (
	"errors"
	"sync"
	"testing"

	"go.kenn.io/go2tla"
)

// memStore is the Store the test gives the candidates: a map in memory,
// behind a lock, as a fake of a real store would be.
type memStore struct {
	mu     sync.Mutex
	values map[string]string
}

func (m *memStore) Get(key string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.values[key]
}

func (m *memStore) CompareAndSet(key, old, value string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.values[key] != old {
		return errors.New(key + " is taken")
	}
	m.values[key] = value
	return nil
}

// cluster is what the candidates share: only the store.
type cluster struct{ store Store }

func newCluster() *cluster {
	return &cluster{store: &memStore{values: map[string]string{}}}
}

// noSplitBrain is the rule that two candidates never both lead.
func noSplitBrain(c *cluster) bool {
	for _, a := range modelcheck.All[*candidate]() {
		for _, b := range modelcheck.All[*candidate]() {
			if a != b && a.leading && b.leading {
				return false
			}
		}
	}
	return true
}

// someoneLeads is the rule that once every candidate has campaigned, one
// of them leads.
func someoneLeads(c *cluster) bool {
	if !modelcheck.Done("a") || !modelcheck.Done("b") || !modelcheck.Done("c") {
		return true
	}
	for _, x := range modelcheck.All[*candidate]() {
		if x.leading {
			return true
		}
	}
	return false
}

// loserKnowsWhy is the rule that a candidate the store turned away holds
// the store's reason, and a leader holds none.
func loserKnowsWhy(c *cluster) bool {
	for _, x := range modelcheck.All[*candidate]() {
		if x.leading && x.lost != "" {
			return false
		}
		if x.lost != "" && x.lost != "jobs/leader is taken" {
			return false
		}
	}
	return true
}

var candidates = map[string]func(*cluster){
	"a": func(c *cluster) { newCandidate("a", "jobs", c.store).campaign() },
	"b": func(c *cluster) { newCandidate("b", "jobs", c.store).campaign() },
	"c": func(c *cluster) { newCandidate("c", "jobs", c.store).campaign() },
}

var rules = map[string]func(*cluster) bool{"NoSplitBrain": noSplitBrain, "SomeoneLeads": someoneLeads, "LoserKnowsWhy": loserKnowsWhy}

// Three candidates campaign through one store at once. The checker tries
// every order of their steps.
func TestNoSplitBrain(t *testing.T) {
	modelcheck.Scenario[*cluster]{Setup: newCluster, Actors: candidates, Rules: rules}.Verify(t, "")
}

// blindStore sets whatever it is asked to, without comparing: a store
// that offers no compare-and-set.
type blindStore struct {
	mu     sync.Mutex
	values map[string]string
}

func (m *blindStore) Get(key string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.values[key]
}

func (m *blindStore) CompareAndSet(key, old, value string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.values[key] = value
	return nil
}

func newBlindCluster() *cluster {
	return &cluster{store: &blindStore{values: map[string]string{}}}
}

// Control: with a store that sets blindly, two candidates that both saw
// nobody leading both lead.
func TestABlindStoreSplitsTheBrain(t *testing.T) {
	modelcheck.Scenario[*cluster]{Setup: newBlindCluster, Actors: candidates, Rules: rules}.ExpectViolation(t, "", "NoSplitBrain")
}

// curtStore turns a candidate away with a reason that does not name the
// place it lost.
type curtStore struct {
	mu     sync.Mutex
	values map[string]string
}

func (m *curtStore) Get(key string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.values[key]
}

func (m *curtStore) CompareAndSet(key, old, value string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.values[key] != old {
		return errors.New("taken")
	}
	m.values[key] = value
	return nil
}

func newCurtCluster() *cluster {
	return &cluster{store: &curtStore{values: map[string]string{}}}
}

// Control: a candidate that loses the compare-and-set holds the reason the
// store gave, so a store whose reason does not name the place fails.
func TestACurtStoreHidesTheReason(t *testing.T) {
	modelcheck.Scenario[*cluster]{Setup: newCurtCluster, Actors: candidates, Rules: rules}.ExpectViolation(t, "", "LoserKnowsWhy")
}

// stuckStore never takes a write: a store that is read-only.
type stuckStore struct {
	mu     sync.Mutex
	values map[string]string
}

func (m *stuckStore) Get(key string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.values[key]
}

func (m *stuckStore) CompareAndSet(key, old, value string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return errors.New(key + " is taken")
}

func newStuckCluster() *cluster {
	return &cluster{store: &stuckStore{values: map[string]string{}}}
}

// Control: with a store that takes no write, every candidate campaigns
// and none leads.
func TestAStuckStoreElectsNobody(t *testing.T) {
	modelcheck.Scenario[*cluster]{Setup: newStuckCluster, Actors: candidates, Rules: rules}.ExpectViolation(t, "", "SomeoneLeads")
}
