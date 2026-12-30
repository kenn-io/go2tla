// Package donechan holds the fixtures for a Done method of an interface
// that no type of the package implements, whose channel the check makes
// up.
package donechan

import (
	"time"

	"go.kenn.io/go2tla/internal/scenarios/donechan/lib"
)

// watcher says when what it watches is over.
type watcher interface{ Done() <-chan struct{} }

type box struct {
	w      watcher
	seen   bool
	missed bool
	done   bool
}

func fresh() *box { return &box{w: lib.New()} }

func freshNil() *box { return &box{} }

// wait waits until what the box watches is over.
func (b *box) wait() {
	<-b.w.Done()
	b.seen = true
}

// poll asks once, without waiting.
func (b *box) poll() {
	select {
	case <-b.w.Done():
		b.seen = true
	default:
		b.missed = true
	}
	b.done = true
}

// waitThenPoll waits on one call's channel, then asks another call's,
// which is the same channel, so closed too.
func (b *box) waitThenPoll() {
	<-b.w.Done()
	select {
	case <-b.w.Done():
		b.seen = true
	default:
		b.missed = true
	}
	b.done = true
}

// only asks for the channel and never waits on it.
func (b *box) only() {
	_ = b.w.Done()
	b.done = true
}

// notifier gives a channel of events, which is no Done.
type notifier interface{ Events() <-chan struct{} }

// both gives a Done channel a caller could also send on.
type both interface{ Done() chan struct{} }

type other struct {
	n notifier
	d both
	p byPointer
	t byTime
	w byPair
}

func freshOther() *other { return &other{} }

// listen waits for an event.
func (o *other) listen() { <-o.n.Events() }

// waitBoth waits on a channel a caller could send on.
func (o *other) waitBoth() { <-o.d.Done() }

// done is a type of the package that happens to be named done.
type done struct{ n int }

// count makes one and keeps its number.
func (b *box) count() {
	d := &done{n: 1}
	b.seen = d.n == 1
	b.done = true
}

// journeys gives the channel of each journey it knows.
type journeys interface {
	Done(id int) (<-chan struct{}, bool)
}

type trip struct {
	j       journeys
	seen    bool
	missed  bool
	unknown bool
	nilOK   bool
	done    bool
}

func freshTrip() *trip { return &trip{j: lib.NewJourneys()} }

// waitOne waits on journey 1, then asks journey 2 without waiting.
func (t *trip) waitOne() {
	one, ok := t.j.Done(1)
	if !ok {
		return
	}
	<-one
	two, ok := t.j.Done(2)
	if !ok {
		return
	}
	select {
	case <-two:
		t.seen = true
	default:
		t.missed = true
	}
	t.done = true
}

// waitSame waits on journey 1, then asks journey 1 again without waiting.
func (t *trip) waitSame() {
	one, ok := t.j.Done(1)
	if !ok {
		return
	}
	<-one
	again, ok := t.j.Done(1)
	if !ok {
		return
	}
	select {
	case <-again:
		t.seen = true
	default:
		t.missed = true
	}
	t.done = true
}

// journeysByKey is journeys, with another name for the parameter.
type journeysByKey interface {
	Done(key int) (<-chan struct{}, bool)
}

// waitSameByKey is waitSame, which asks again through the other interface.
func (t *trip) waitSameByKey() {
	one, ok := t.j.Done(1)
	if !ok {
		return
	}
	<-one
	var byKey journeysByKey = t.j
	again, ok := byKey.Done(1)
	if !ok {
		return
	}
	select {
	case <-again:
		t.seen = true
	default:
		t.missed = true
	}
	t.done = true
}

// ask asks for journey 1 and says what it got.
func (t *trip) ask() {
	c, ok := t.j.Done(1)
	if !ok {
		t.unknown = true
		t.nilOK = c == nil
	}
	t.done = true
}

// byPointer keys its channels by a pointer, which it could write through.
type byPointer interface {
	Done(n *int) (<-chan struct{}, bool)
}

// byTime keys its channels by a time.
type byTime interface {
	Done(at time.Time) <-chan struct{}
}

// byPair keys its channels by two numbers.
type byPair interface {
	Done(a, b int) (<-chan struct{}, bool)
}

func pair() (int, int) { return 1, 2 }

func (o *other) waitPointer() {
	n := 1
	if c, ok := o.p.Done(&n); ok {
		<-c
	}
}

func (o *other) waitTime() { <-o.t.Done(time.Time{}) }

func (o *other) waitPair() {
	if c, ok := o.w.Done(pair()); ok {
		<-c
	}
}

// shared watches through a value of another package that holds a channel
// of the box's own.
type shared struct {
	w    watcher
	own  chan struct{}
	seen bool
}

func freshShared() *shared {
	own := make(chan struct{})
	return &shared{w: &lib.Exposed{C: own}, own: own}
}

// closeAndPoll closes its own channel, then asks the watcher without
// waiting, which Go answers from the same channel.
func (s *shared) closeAndPoll() {
	close(s.own)
	select {
	case <-s.w.Done():
		s.seen = true
	default:
	}
}

// byLetter and byNumber have one method, whose parameter each writes in its
// own way: byte is another name of uint8, and rune of int32.
type byLetter interface {
	Done(k struct {
		Letter byte
		Rune   rune
	}) <-chan struct{}
}

type byNumber interface {
	Done(k struct {
		Letter uint8
		Rune   int32
	}) <-chan struct{}
}

type spelling struct {
	l    byLetter
	same bool
	done bool
}

func freshSpelling() *spelling { return &spelling{l: lib.NewLetters()} }

// compare asks for one letter through both interfaces.
func (s *spelling) compare() {
	var n byNumber = s.l
	one := s.l.Done(struct {
		Letter byte
		Rune   rune
	}{'a', 'a'})
	two := n.Done(struct {
		Letter uint8
		Rune   int32
	}{'a', 'a'})
	s.same = one == two
	s.done = true
}
