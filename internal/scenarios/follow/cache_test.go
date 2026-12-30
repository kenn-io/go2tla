package follow

import (
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"

	lru "github.com/hashicorp/golang-lru/v2"
	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

type cached struct {
	ok      bool
	size    int
	cache   *lru.Cache[int, string]
	evicted int
	// lost holds the key that a lookup no longer finds, and hits how many
	// lookups found theirs.
	lost, hits  int
	first, next bool
	lock        sync.RWMutex
}

func empty() *cached            { return &cached{} }
func shared() *cached           { c, _ := lru.New[int, string](1); return &cached{cache: c, size: 1} }
func latest(b *cached) bool     { return !modelcheck.Done("a") || b.ok }
func latestLost(b *cached) bool { return !modelcheck.Done("a") || !b.ok }

func caching(setup func() *cached, run func(*cached), rule func(*cached) bool) modelcheck.Scenario[*cached] {
	s := scenariotest.One(setup, run, "Latest", rule)
	s.FollowLibrarySource = true
	return s
}

func cacheRoundTrip(b *cached) {
	c, _ := lru.New[int, string](1)
	first := c.Add(1, "first")
	second := c.Add(2, "second")
	_, old := c.Get(1)
	value, ok := c.Get(2)
	b.ok = !first && second && !old && ok && value == "second"
}

// The same calls on a cache of two keep the first key.
func roomyRoundTrip(b *cached) {
	c, _ := lru.New[int, string](2)
	first := c.Add(1, "first")
	second := c.Add(2, "second")
	_, old := c.Get(1)
	value, ok := c.Get(2)
	b.ok = !first && second && !old && ok && value == "second"
}

func TestCache(t *testing.T) {
	if !scenariotest.Run(t, empty, cacheRoundTrip).ok || scenariotest.Run(t, empty, roomyRoundTrip).ok {
		t.Fatal("unexpected eviction in Go")
	}
	caching(empty, cacheRoundTrip, latest).Verify(t, "")
	caching(empty, cacheRoundTrip, latestLost).ExpectViolation(t, "", "Latest")
	caching(empty, roomyRoundTrip, latest).ExpectViolation(t, "", "Latest")
	// Without the option New can give a nil cache and an error.
	s := caching(empty, cacheRoundTrip, latest)
	s.FollowLibrarySource = false
	if err := s.Check(t.Context(), ""); err == nil {
		t.Fatal("a sampled cache agrees with Go")
	}
}

// reuse reads key 1 before it adds key 3, so key 2 is the oldest. It counts
// what Add reports as evicted and then looks every key up.
func reuse(b *cached) {
	c, err := lru.New[int, string](2)
	c.Add(1, "one")
	c.Add(2, "two")
	c.Get(1)
	if c.Add(3, "three") {
		b.evicted++
	}
	if c.Add(3, "again") {
		b.evicted++
	}
	for k := 1; k <= 3; k++ {
		if _, ok := c.Get(k); ok {
			b.hits++
		} else {
			b.lost = k
		}
	}
	three, _ := c.Get(3)
	b.ok = err == nil && three == "again"
}

func TestCacheEvictsAsGo(t *testing.T) {
	// The library's own callback says which key Go evicts, and how often.
	var keys []int
	c, err := lru.NewWithEvict(2, func(k int, _ string) { keys = append(keys, k) })
	if err != nil {
		t.Fatal(err)
	}
	c.Add(1, "one")
	c.Add(2, "two")
	c.Get(1)
	c.Add(3, "three")
	c.Add(3, "again")
	b := scenariotest.Run(t, empty, reuse)
	if !slices.Equal(keys, []int{2}) || b.evicted != len(keys) || b.lost != keys[0] || b.hits != 2 || !b.ok {
		t.Fatalf("Go evicted %v, and the actor saw %+v", keys, b)
	}
	caching(empty, reuse, func(b *cached) bool {
		return !modelcheck.Done("a") || b.evicted == 1 && b.lost == 2 && b.hits == 2 && b.ok
	}).Verify(t, "")
	caching(empty, reuse, func(b *cached) bool { return b.lost != 2 }).ExpectViolation(t, "", "Latest")
	caching(empty, reuse, func(b *cached) bool { return b.evicted == 0 }).ExpectViolation(t, "", "Latest")
}

func addOne(b *cached) { b.cache.Add(1, "one"); _, b.first = b.cache.Get(1) }
func addTwo(b *cached) { b.cache.Add(2, "two"); _, b.next = b.cache.Get(2) }

// Two callers share the cache. The one that adds last finds its own key,
// and the other can lose its key between its two calls.
func TestSharedCache(t *testing.T) {
	s := caching(shared, addOne, func(b *cached) bool {
		return !modelcheck.Done("a") || !modelcheck.Done("b") || b.first || b.next
	})
	s.Actors["b"] = addTwo
	s.Verify(t, "")
	s.Rules["Latest"] = func(b *cached) bool {
		return !modelcheck.Done("a") || !modelcheck.Done("b") || b.first && b.next
	}
	s.ExpectViolation(t, "", "Latest")
}

// Two new errors of one text differ, also beside a cache the check follows.
func TestCacheErrorIdentity(t *testing.T) {
	run := func(b *cached) {
		_, err := lru.New[int, string](1)
		first, second := errors.New("size"), errors.New("size")
		b.ok = err == nil && first != nil && first != second
	}
	if !scenariotest.Run(t, empty, run).ok {
		t.Fatal("Go reused an error")
	}
	caching(empty, run, latest).Verify(t, "")
	caching(empty, run, latestLost).ExpectViolation(t, "", "Latest")
}

// The scenario's own reader and Try locks are approximations.
func TestCacheBesideInexactLocks(t *testing.T) {
	for name, run := range map[string]func(*cached){
		"reader": func(b *cached) { b.lock.RLock(); cacheRoundTrip(b); b.lock.RUnlock() },
		"try":    func(b *cached) { b.lock.TryLock(); cacheRoundTrip(b); b.lock.Unlock() },
	} {
		t.Run(name, func(t *testing.T) {
			err := caching(empty, run, latest).Check(t.Context(), "")
			if err == nil || !strings.Contains(err.Error(), "cannot combine") {
				t.Fatalf("want a mixing refusal, got %v", err)
			}
		})
	}
}

// A size of zero takes the branch that one of one leaves out. Go gives back
// an error, and a cache with nothing in it.
func TestCacheOfNoSize(t *testing.T) {
	run := func(b *cached) { c, err := lru.New[int, string](0); b.ok = c != nil && err != nil }
	if !scenariotest.Run(t, empty, run).ok {
		t.Fatal("Go gives no error or no cache")
	}
	caching(empty, run, latest).Verify(t, "")
	caching(empty, run, latestLost).ExpectViolation(t, "", "Latest")
}

// The callback refuses the check until a stub stands in for the constructor.
func TestBoundCallback(t *testing.T) {
	run := func(b *cached) { c, err := lru.NewWithEvict(1, countEvicted); b.ok = c != nil && err == nil }
	if !scenariotest.Run(t, empty, run).ok {
		t.Fatal("Go made no cache")
	}
	s := caching(empty, run, latest)
	s.Stubs = map[string]any{"lru.NewWithEvict[int, string]": func(int, func(int, string)) (*lru.Cache[int, string], error) {
		return &lru.Cache[int, string]{}, nil
	}}
	s.Verify(t, "")
	s.Rules["Latest"] = latestLost
	s.ExpectViolation(t, "", "Latest")
}

func countEvicted(int, string) {}

func TestCacheRefusals(t *testing.T) {
	for name, tc := range map[string]struct {
		run  func(*cached)
		want string
	}{
		"capacity from the scenario": {func(b *cached) { c, _ := lru.New[int, string](b.size); b.ok = c.Add(1, "one") }, "b.size is not a constant, and the check reads lru.New for one size at a time: write the number in the call, or give the call a stub"},
		"callback": {func(b *cached) {
			c, _ := lru.NewWithEvict(1, func(int, string) { b.evicted++ })
			b.ok = c != nil
		}, "NewWithEvict"},
		"reader": {func(b *cached) { c, _ := lru.New[int, string](1); b.ok = c.Contains(1) }, `c.Contains (lru.Cache[int, string].Contains) takes or returns a type the check reads field by field, and is no function it follows: add a stub for it, "lru.Cache[int, string].Contains", to the scenario's Stubs`},
	} {
		t.Run(name, func(t *testing.T) {
			err := caching(empty, tc.run, latest).Check(t.Context(), "")
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want %q, got %v", tc.want, err)
			}
		})
	}
}
