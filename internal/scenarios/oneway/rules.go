package oneway

import "sync"

// pool counts the jobs that run. enter and leave are one step, so no state
// between two steps ever has a job running.
type pool struct {
	mu             sync.Mutex
	running, limit int
	peak           int
	closed, paused bool
	broken         bool
}

func (p *pool) run() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.running++
	p.peak++
	p.broken = p.broken || p.running > p.limit
	p.running--
}

// runApart lets go of the lock while the job runs.
func (p *pool) runApart() {
	p.mu.Lock()
	p.running++
	p.broken = p.broken || p.running > p.limit
	p.mu.Unlock()
	p.mu.Lock()
	p.running--
	p.mu.Unlock()
}

// runIfOpen lets go of the lock while the job runs, and runs none once closed.
func (p *pool) runIfOpen() {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return
	}
	p.running++
	p.mu.Unlock()
	p.mu.Lock()
	p.running--
	p.mu.Unlock()
}

// lookups holds what the callbacks below are for.
type lookups struct {
	mu     sync.Mutex
	hits   int
	misses int
	last   *entry
	note   *entry
	size   int
	shown  *view
}

type view struct{ hits, other int }

type entry struct{ n int }

type visit func(l *lookups, n int)

func countHit(l *lookups, n int) {
	if n > 5 {
		l.hits++
	}
}

func countMiss(l *lookups, n int) {
	if n > 5 {
		l.misses++
	}
	if n < 0 {
		l.misses = 0
	}
}

func (l *lookups) each(n int, f visit) {
	l.mu.Lock()
	defer l.mu.Unlock()
	f(l, n)
}

func (l *lookups) hit(n int)  { l.each(n, countHit) }
func (l *lookups) miss(n int) { l.each(n, countMiss) }

// touch has a condition for each kind of code one can keep a search from.
func (l *lookups) touch(n int) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	text := "none"
	if n > 1 {
		text = "some"
	}
	if n > 2 {
		l.size = n
	}
	if n > 3 {
		l.record(n)
	}
	if l.last != nil {
		l.hits = l.last.n
	}
	if l.note != nil {
		l.size = l.note.n
	}
	if n > 6 {
		*l.shown = view{hits: n}
	}
	return text
}

func (l *lookups) record(n int) {
	if n > 4 && n < 9 {
		l.hits++
	}
}
