package encoding

import "sync"

type entry struct {
	val   int
	label string
}

type node struct {
	active bool
	tag    int
	parent *node
}

type unused struct {
	x int
}

type state struct {
	mu    sync.Mutex
	a     int
	b     int
	sum   int
	acc   int
	items map[string]entry
	nodes []*node
	ch    chan int
}

// swap exercises simultaneous multi-assignment and frame return inside a
// directly compiled acyclic step.
func (s *state) swap() {
	s.mu.Lock()
	x, y := s.a, s.b
	x, y = y, x
	s.a, s.b = x, y
	s.mu.Unlock()
}

func (s *state) brokenSwap() {
	s.mu.Lock()
	x := s.a
	s.a = x
	s.b = x
	s.mu.Unlock()
}

// bigHelper1..bigHelper4 create > 32 local slots across sibling and nested
// calls (including a zero-parameter helper) to exercise stack-packed nested
// locals, GoFrom basic-block coalescing, and per-actor binary-search GoNext.
func zeroParamAlloc() *node {
	n := &node{active: true, tag: 1}
	return n
}

func addSeven(a, b, c, d, e, f, g int) int {
	t1 := a + b
	t2 := c + d
	t3 := e + f
	t4 := t1 + t2 + t3 + g
	return t4
}

func siblingWork(base int) (int, int) {
	p1 := addSeven(base, 1, 2, 3, 4, 5, 6)
	p2 := addSeven(base, 2, 3, 4, 5, 6, 7)
	n := zeroParamAlloc()
	if n.active {
		return p1, p2
	}
	return 0, 0
}

func (s *state) deepWork() { s.deepWorkWith(siblingWork) }

// deepWorkCorrupt is deepWork with a helper whose second result is lost, so
// the total it records is wrong.
func (s *state) deepWorkCorrupt() {
	s.deepWorkWith(func(base int) (int, int) {
		p1, _ := siblingWork(base)
		return p1, 0
	})
}

func (s *state) deepWorkWith(sibling func(int) (int, int)) {
	// Multiple loops and sync points so the actor gets >3 Tier-2 actions
	// (binary-search ActorStep) and >32 local slots (nested stack layout).
	a1, a2 := sibling(1)
	b1, b2 := sibling(2)
	c1, c2 := sibling(3)
	d1, d2 := sibling(4)
	acc := a1 + a2 + b1 + b2 + c1 + c2 + d1 + d2

	for i := 0; i < 2; i++ {
		s.mu.Lock()
		// Allocation inside a loop (poolCap = 16) vs zeroParamAlloc outside (poolCap = 1).
		nd := &node{active: true, tag: i + 1}
		s.nodes = append(s.nodes, nd)
		s.sum += 1
		s.mu.Unlock()
	}
	for i := 0; i < 2; i++ {
		s.mu.Lock()
		if acc > 0 {
			s.sum += 1
		}
		s.mu.Unlock()
	}
	s.mu.Lock()
	s.items["ok"] = entry{val: s.sum, label: "done"}
	s.acc = acc
	s.mu.Unlock()
}

func (s *state) deepWorkBroken() {
	a1, a2 := siblingWork(1)
	b1, b2 := siblingWork(2)
	c1, c2 := siblingWork(3)
	d1, d2 := siblingWork(4)
	acc := a1 + a2 + b1 + b2 + c1 + c2 + d1 + d2

	for i := 0; i < 2; i++ {
		s.mu.Lock()
		nd := &node{active: true, tag: i + 1}
		s.nodes = append(s.nodes, nd)
		s.sum += 1
		s.mu.Unlock()
	}
	for i := 0; i < 2; i++ {
		s.mu.Lock()
		if acc > 0 {
			s.sum += 1
		}
		s.mu.Unlock()
	}
	s.mu.Lock()
	s.items["ok"] = entry{val: -1, label: "bad"}
	s.mu.Unlock()
}

// spawnWorkers spawns two instances of a multi-instance goroutine with >32
// slots and >3 Tier-2 actions to exercise parameterized GoAt/GoStep dispatch.
func (s *state) spawnWorkers(breakRule, skip bool) {
	for w := 0; w < 2; w++ {
		bad := breakRule
		lose := skip && w == 0
		go func() {
			p1, p2 := siblingWork(1)
			q1, q2 := siblingWork(2)
			r1, r2 := siblingWork(3)
			s1, s2 := siblingWork(4)
			total := p1 + p2 + q1 + q2 + r1 + r2 + s1 + s2
			for i := 0; i < 2; i++ {
				s.mu.Lock()
				if total > 0 && !lose {
					s.sum++
				}
				s.mu.Unlock()
			}
			for i := 0; i < 2; i++ {
				s.mu.Lock()
				if bad {
					s.sum = -100
				}
				s.mu.Unlock()
			}
			s.ch <- 1
		}()
	}
	<-s.ch
	<-s.ch
}

func (s *state) spawnGood() { s.spawnWorkers(false, false) }
func (s *state) spawnBad()  { s.spawnWorkers(true, false) }

// spawnLossy is spawnGood with one worker that never increments.
func (s *state) spawnLossy() { s.spawnWorkers(false, true) }

// linkNodes creates a parentless root and a child linked to it, exercising
// guarded pointer reads in nested All[*node]() rules.
func (s *state) linkNodesGood() {
	s.mu.Lock()
	root := &node{active: true, tag: 10}
	child := &node{active: true, tag: 5, parent: root}
	s.nodes = append(s.nodes, root, child)
	s.mu.Unlock()
}

func (s *state) linkNodesBad() {
	s.mu.Lock()
	root := &node{active: true, tag: 1}
	child := &node{active: true, tag: 5, parent: root}
	s.nodes = append(s.nodes, root, child)
	s.mu.Unlock()
}
