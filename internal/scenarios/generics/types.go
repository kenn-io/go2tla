package generics

import "sync"

// cache is a generic type of the package, as a memoized check keyed by
// its own key type is.
type cache[K comparable] struct {
	mu   sync.Mutex
	done map[K]bool
	hits int
}

// newCache makes a cache of any key type.
func newCache[K comparable]() *cache[K] {
	return &cache[K]{done: map[K]bool{}}
}

// pair holds two values of any types by value.
type pair[A, B any] struct {
	first  A
	second B
}

// keys holds caches of two instances, which are two types.
type keys struct {
	names *cache[string]
	ids   *cache[int]
	kept  pair[string, int]
	out   int
}

func freshKeys() *keys {
	return &keys{names: newCache[string](), ids: newCache[int]()}
}

// remember marks keys in both caches under their locks, and copies a pair
// before it changes the original: the copy keeps its values.
func (k *keys) remember() {
	k.names.mu.Lock()
	k.names.done["a"] = true
	k.names.done["b"] = true
	k.names.hits++
	k.names.mu.Unlock()
	k.ids.mu.Lock()
	k.ids.done[7] = true
	k.ids.mu.Unlock()
	k.kept = pair[string, int]{first: "x", second: 30}
	copied := k.kept
	k.kept.second = 1
	k.out = len(k.names.done)*5 + len(k.ids.done) + copied.second + k.names.hits
}

// rememberControl marks one key in the names cache.
func (k *keys) rememberControl() {
	k.names.mu.Lock()
	k.names.done["a"] = true
	k.names.hits++
	k.names.mu.Unlock()
	k.ids.mu.Lock()
	k.ids.done[7] = true
	k.ids.mu.Unlock()
	k.kept = pair[string, int]{first: "x", second: 30}
	copied := k.kept
	k.kept.second = 1
	k.out = len(k.names.done)*5 + len(k.ids.done) + copied.second + k.names.hits
}

// mark records a key under the lock, and counts a key it has seen.
func (c *cache[K]) mark(key K) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.done[key] {
		c.hits++
		return
	}
	c.done[key] = true
}

// size is how many keys the cache holds, under the lock.
func (c *cache[K]) size() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.done) + c.hits*10
}

// marks calls the methods of two instances: names holds a and b and saw a
// again, ids holds 7.
func (k *keys) marks() {
	k.names.mark("a")
	k.names.mark("b")
	k.names.mark("a")
	k.ids.mark(7)
	k.out = k.names.size() + k.ids.size() + 29
}

// marksControl marks b where it marked a again.
func (k *keys) marksControl() {
	k.names.mark("a")
	k.names.mark("b")
	k.names.mark("b")
	k.ids.mark(7)
	k.ids.mark(8)
	k.out = k.names.size() + k.ids.size() + 29
}

// reset clears the cache under the lock and closes done.
func (c *cache[K]) reset(done chan struct{}) {
	c.mu.Lock()
	clear(c.done)
	c.hits = 0
	c.mu.Unlock()
	close(done)
}

// resetInBackground marks two keys, clears them in a goroutine, waits for
// it, and marks one more.
func (k *keys) resetInBackground() {
	k.names.mark("a")
	k.names.mark("b")
	done := make(chan struct{})
	go k.names.reset(done)
	<-done
	k.names.mark("c")
	k.out = k.names.size() + 41
}

// resetInBackgroundControl marks without the goroutine.
func (k *keys) resetInBackgroundControl() {
	k.names.mark("a")
	k.names.mark("b")
	k.names.mark("c")
	k.out = k.names.size() + 41
}

// boxedCache puts an instance in an interface.
func (k *keys) boxedCache() {
	var held any = k.names
	_ = held
}

// sizeThroughType calls a method of an instance through its type.
func (k *keys) sizeThroughType() {
	k.names.mark("a")
	k.out = (*cache[string]).size(k.names) + 41
}

// sizeThroughTypeControl marks nothing first.
func (k *keys) sizeThroughTypeControl() { k.out = (*cache[string]).size(k.names) + 41 }

// key is another name of string.
type key = string

// aliased makes a cache whose type argument is spelled through an alias,
// which is the type cache[string].
func (k *keys) aliased() {
	other := newCache[key]()
	other.mark("a")
	k.names = other
	k.out = k.names.size() + 41
}

// box holds one value of any type.
type box[T any] struct{ value T }

// makeBox returns the address of a local box.
func makeBox[T any](v T) *box[T] {
	b := box[T]{value: v}
	return &b
}

// boxed changes a box through the pointer makeBox gave, and takes the
// address of a local box of its own and changes it through that.
func (k *keys) boxed() {
	p := makeBox(30)
	p.value += 2
	local := box[int]{value: 5}
	q := &local
	q.value += 5
	k.out = p.value + local.value
}

// boxedControl changes neither.
func (k *keys) boxedControl() {
	p := makeBox(30)
	local := box[int]{value: 5}
	q := &local
	k.out = p.value + q.value
}

// markBoth marks two keys through another method of the same instance.
func (c *cache[K]) markBoth(a, b K) {
	c.mark(a)
	c.mark(b)
}

// counter counts what it is given, held by value in a struct.
type counter[T any] struct {
	n    int
	last T
}

// add counts one more value, through a pointer to the counter.
func (c *counter[T]) add(v T) {
	c.n++
	c.last = v
}

// wrapper embeds a cache of another instance than its own argument.
type wrapper[T any] struct {
	*cache[int]
	tag T
}

// holder holds a counter by value.
type holder struct {
	count counter[string]
	out   int
}

// nested marks keys of two instances through a method that calls
// another, marks through a method promoted from an embedded instance, and
// counts through a pointer method of a counter held by value.
func (k *keys) nested() {
	k.names.markBoth("a", "b")
	k.ids.markBoth(1, 1)
	w := &wrapper[string]{cache: newCache[int](), tag: "t"}
	w.mark(5)
	w.mark(6)
	h := &holder{}
	h.count.add("x")
	h.count.add("y")
	k.out = k.names.size() + k.ids.size() + w.size() + h.count.n + 25
}

// nestedControl marks one key fewer in each.
func (k *keys) nestedControl() {
	k.names.markBoth("a", "a")
	k.ids.markBoth(1, 2)
	w := &wrapper[string]{cache: newCache[int](), tag: "t"}
	w.mark(5)
	h := &holder{}
	h.count.add("x")
	k.out = k.names.size() + k.ids.size() + w.size() + h.count.n + 25
}

// send sends one value of any type.
func send[T any](ch chan T, v T) { ch <- v }

// sendNil starts send with nil for a pointer, which is a nil pointer.
func (k *keys) sendNil() {
	ch := make(chan *box[int], 1)
	go send(ch, nil)
	if got := <-ch; got == nil {
		k.out = 42
	}
}

// sendNilControl sends a box.
func (k *keys) sendNilControl() {
	ch := make(chan *box[int], 1)
	go send(ch, makeBox(1))
	if got := <-ch; got == nil {
		k.out = 42
	}
}

// startReset starts a reset of any cache.
func startReset[K comparable](c *cache[K], done chan struct{}) { go c.reset(done) }

// resetBoth reaches one go statement with two instances, each of which
// clears its own cache.
func (k *keys) resetBoth() {
	k.names.mark("a")
	k.ids.mark(7)
	a, b := make(chan struct{}), make(chan struct{})
	startReset(k.names, a)
	startReset(k.ids, b)
	<-a
	<-b
	k.out = k.names.size() + k.ids.size() + 42
}

// resetBothControl clears the names alone.
func (k *keys) resetBothControl() {
	k.names.mark("a")
	k.ids.mark(7)
	a := make(chan struct{})
	startReset(k.names, a)
	<-a
	k.out = k.names.size() + k.ids.size() + 42
}

// invert sends the complement of the zero value of T, which depends on its
// width.
func invert[T ~uint8 | ~uint16](out chan int) {
	var zero T
	out <- int(^zero)
}

// startInvert starts invert of T from one go statement.
func startInvert[T ~uint8 | ~uint16](out chan int) { go invert[T](out) }

// inverted reaches the go statement with uint8 and uint16: 255 + 65535.
func (k *keys) inverted() {
	out := make(chan int, 2)
	startInvert[uint8](out)
	startInvert[uint16](out)
	a := <-out
	b := <-out
	k.out = a + b - 65748
}

// invertedControl reaches it with uint8 twice.
func (k *keys) invertedControl() {
	out := make(chan int, 2)
	startInvert[uint8](out)
	startInvert[uint8](out)
	a := <-out
	b := <-out
	k.out = a + b - 65748
}
