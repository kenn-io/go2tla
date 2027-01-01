package oneway

import (
	"sync"
	"sync/atomic"
	"time"
)

// shop sells up to a limit. Each method has a variant that breaks a rule the
// method keeps.
type shop struct {
	mu           sync.Mutex
	sold, limit  int
	open, strict bool
	wait         time.Duration
	byN          map[int]int
	level        *atomic.Int64
	flag         *bool
	hits         *int
	size         span
}

type span struct{ hits int }

func (s *shop) sell() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sold < s.limit {
		s.sold++
	}
}

func (s *shop) sellInTwoSteps() {
	s.mu.Lock()
	ok := s.sold < s.limit
	s.mu.Unlock()
	if ok {
		s.mu.Lock()
		s.sold++
		s.mu.Unlock()
	}
}

// try counts first, and takes it back when the shop is full.
func (s *shop) try() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sold++
	if s.sold > s.limit {
		s.sold--
	}
}

func (s *shop) tryAndKeep() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sold++
}

func (s *shop) sellAndRefund() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sold++
	s.sold--
}

func (s *shop) refundTwice() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sold++
	s.sold--
	s.sold--
}

// copies writes through copies of the map and of the pointer to the level,
// which name no field of the shop.
func (s *shop) copies(n int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	byN, level := s.byN, s.level
	if n > 5 {
		byN[1] = n
		level.Store(int64(n))
	}
}

// through writes a field by the pointer to it that the shop keeps.
func (s *shop) through(n int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if n > 5 {
		*s.flag = true
	}
}

func (s *shop) resize(n int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if n > 5 {
		s.size = span{hits: n}
	}
}

func (s *shop) waits(d time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.wait += d
}

// hit writes the hits by the pointer to them that the shop keeps.
func (s *shop) hit(n int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if n > 5 {
		*s.hits = n
	}
}

// stockTake counts the stock in several steps, and strict says that it does.
func (s *shop) stockTake() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.strict = true
	s.sold += 3
	s.mu.Unlock()
	s.mu.Lock()
	s.sold -= 3
	s.strict = false
}

func (s *shop) stockTakeLetsGo() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.strict = true
	s.sold += 3
	s.strict = false
	s.mu.Unlock()
	s.mu.Lock()
	s.sold -= 3
}

// machine reads its settings by the fields of what it embeds.
type machine struct {
	mu   sync.Mutex
	busy bool
	*settings
	next *settings
}

type settings struct{ bad bool }

// reload takes other settings while the machine is busy.
func (m *machine) reload() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.busy = true
	m.settings = m.next
}

func (m *machine) reloadUnseen() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.settings = m.next
}

// transfer sells one and takes one from the limit, and cancel puts both back.
func (s *shop) transfer() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sold++
	s.limit--
	s.cancel()
}

func (s *shop) transferAndKeep() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sold++
	s.limit--
}

func (s *shop) cancel() {
	s.sold--
	s.limit++
}

// plant has gauges of types that other code names in another way.
type plant struct {
	mu      sync.Mutex
	unnamed *struct{ heat int }
	inline  struct{ heat int }
	probe   *probe
	box     *box[int]
}

type probe struct{ heat int }

// reading has the fields of a probe.
type reading struct{ heat int }

type box[T any] struct{ heat T }

func (b *box[T]) set(v T) { b.heat = v }

// heatUp writes the type of its parameter out again.
func heatUp(g *struct{ heat int }, by int) {
	if by > 5 {
		g.heat = by
	}
}

func (p *plant) heats(by int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	heatUp(p.unnamed, by)
}

func (p *plant) replaces(by int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if by > 5 {
		p.inline = struct{ heat int }{by}
	}
}

func (p *plant) converts(by int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if by > 5 {
		*p.probe = probe(reading{by})
	}
}

func (p *plant) fills(by int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if by > 5 {
		p.box.set(by)
	}
}

// bank activates the accounts that are not frozen.
type bank struct {
	mu            sync.Mutex
	first, second *account
}

type account struct{ active, frozen bool }

func (b *bank) activate() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.first.frozen {
		b.first.active = true
	}
	if !b.second.frozen {
		b.second.active = true
	}
}

func (b *bank) activateAll() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.first.active = true
	b.second.active = true
}

// belt loads its first item while another one is the current one.
type belt struct {
	mu                    sync.Mutex
	first, current, other *item
}

type item struct {
	mu   sync.Mutex
	n    int
	self *item
}

func (b *belt) loads() {
	b.mu.Lock()
	b.current = b.other
	b.first.n++
	b.mu.Unlock()
	b.mu.Lock()
	b.first.n--
	b.current = b.first
	b.mu.Unlock()
}

func (b *belt) loadsMany() {
	b.mu.Lock()
	b.current = b.other
	b.first.n += 3
	b.mu.Unlock()
	b.mu.Lock()
	b.first.n -= 3
	b.current = b.first
	b.mu.Unlock()
}

// loadsManyInPlace forgets to put the other item in place.
func (b *belt) loadsManyInPlace() {
	b.mu.Lock()
	b.first.n += 3
	b.mu.Unlock()
	b.mu.Lock()
	b.first.n -= 3
	b.mu.Unlock()
}

// line is a belt whose current item is in a struct without a name.
type line struct {
	mu           sync.Mutex
	at           struct{ current *item }
	first, other *item
}

func (l *line) loads() {
	l.mu.Lock()
	l.at.current = l.other
	l.first.n += 3
	l.mu.Unlock()
	l.mu.Lock()
	l.first.n -= 3
	l.at.current = l.first
	l.mu.Unlock()
}

// loadsInPlace forgets to put the other item in place.
func (l *line) loadsInPlace() {
	l.mu.Lock()
	l.first.n += 3
	l.mu.Unlock()
	l.mu.Lock()
	l.first.n -= 3
	l.mu.Unlock()
}

func (i *item) leaves() {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.self = nil
	i.n += 3
}

// office opens its first desk once the stock is counted.
type office struct {
	mu    sync.Mutex
	stock int
	first *ledger
}

type ledger struct{ closed bool }

func (o *office) counts() {
	o.mu.Lock()
	o.stock += 3
	o.mu.Unlock()
	o.mu.Lock()
	o.stock -= 3
	o.mu.Unlock()
}

func (o *office) opens() {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.first = &ledger{}
}

// lease is a number one holds.
type lease struct {
	id   int
	held bool
}

type leases struct {
	mu   sync.Mutex
	next int
}

func (d *leases) take() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.next++
	l := &lease{id: d.next}
	l.held = true
}

func (d *leases) takeInTwoSteps() {
	d.mu.Lock()
	n := d.next + 1
	d.mu.Unlock()
	d.mu.Lock()
	defer d.mu.Unlock()
	d.next = n
	l := &lease{id: n}
	l.held = true
}

// gate lets b through once a has come.
type gate struct {
	ch          chan struct{}
	strict, lax bool
}

func (g *gate) opens() { g.ch <- struct{}{} }

func (g *gate) waits() { <-g.ch }

func (g *gate) hurries() {
	select {
	case <-g.ch:
	default:
	}
}
