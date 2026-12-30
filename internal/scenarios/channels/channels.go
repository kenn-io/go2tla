// Package channels holds the fixtures for channels and select in a
// scenario check.
package channels

type pipe struct {
	ch     chan int
	done   chan bool
	got    int
	sum    int
	ok     bool
	sent   bool
	seen   bool
	picked int
}

func unbuffered() *pipe { return &pipe{ch: make(chan int)} }
func buffered() *pipe   { return &pipe{ch: make(chan int, 2)} }

// filled has its values sent and its channel closed in Setup.
func filled() *pipe {
	p := &pipe{ch: make(chan int, 3)}
	p.ch <- 1
	p.ch <- 2
	p.ch <- 3
	close(p.ch)
	return p
}

func (p *pipe) sendSeven() { p.ch <- 7 }
func (p *pipe) receive()   { p.got = <-p.ch }

// produce sends three numbers and closes the channel.
func (p *pipe) produce() {
	for i := 1; i <= 3; i++ {
		p.ch <- i
	}
	close(p.ch)
}

// consume adds up what it receives until the channel is closed.
func (p *pipe) consume() {
	for v := range p.ch {
		p.sum += v
	}
}

// drained receives once more after the channel is closed and empty.
func (p *pipe) drained() {
	for range 3 {
		<-p.ch
	}
	v, ok := <-p.ch
	p.got, p.ok = v, ok
}

// handOff writes before it sends, and the receiver reads after it got
// the value.
func (p *pipe) handOff() {
	p.sent = true
	p.ch <- 1
}

// handOffLate writes after it sends.
func (p *pipe) handOffLate() {
	p.ch <- 1
	p.sent = true
}

func (p *pipe) look() {
	<-p.ch
	p.seen = p.sent
}

// trySend sends if there is room, and gives up otherwise.
func (p *pipe) trySend() {
	select {
	case p.ch <- 1:
		p.ok = true
	default:
		p.ok = false
	}
}

// either takes from whichever channel has something.
func (p *pipe) either() {
	select {
	case v := <-p.ch:
		p.picked = v
	case <-p.done:
		p.picked = -1
	}
}

func (p *pipe) finish() { p.done <- true }

func both() *pipe { return &pipe{ch: make(chan int, 1), done: make(chan bool, 1)} }

func (p *pipe) closeTwice() {
	close(p.ch)
	close(p.ch)
}

func (p *pipe) sendClosed() {
	close(p.ch)
	p.ch <- 1
}

func (p *pipe) closeNil() {
	var c chan int
	close(c)
}

type signal struct {
	done   chan struct{}
	closed bool
	n      int
}

func signalled() *signal { return &signal{done: make(chan struct{})} }

// work closes done when it ends, as a deferred call.
func (s *signal) work() {
	defer close(s.done)
	s.n = 1
}

// wait waits for done, and reads what work wrote.
func (s *signal) wait() {
	<-s.done
	s.closed = s.n == 1
}

// tell sends an empty struct.
func (s *signal) tell() { s.done <- struct{}{} }

func (s *signal) length() { s.n = len(s.done) }

// nilReceive receives from a nil channel.
func (p *pipe) nilReceive() {
	var c chan int
	p.got = <-c
}

// stuck receives in Setup from a channel nobody sends on.
func stuck() *pipe {
	p := &pipe{ch: make(chan int)}
	p.got = <-p.ch
	return p
}

// next receives one value in a helper.
func (p *pipe) next() int {
	v := <-p.ch
	return v
}

// nextTwice calls the helper twice, which receives twice.
func (p *pipe) nextTwice() {
	a := p.next()
	b := p.next()
	p.got = a*10 + b
}

// counted gives the channel, and counts how often it was asked.
func (p *pipe) counted() chan int {
	p.picked++
	return p.ch
}

// selectCounted reads its channel through a call, once.
func (p *pipe) selectCounted() {
	select {
	case v := <-p.counted():
		p.got = v
	}
}

func (p *pipe) closeThrough() { close(p.counted()) }

func (p *pipe) self() *pipe { return p }

// throughCall assigns a received value through a call.
func (p *pipe) throughCall() { p.self().got = <-p.ch }

// ordered receives three values from a buffer of two that a third send
// waits on.
func (p *pipe) ordered() {
	a := <-p.ch
	b := <-p.ch
	c := <-p.ch
	p.got = a*100 + b*10 + c
}

func (p *pipe) sendThree() {
	p.ch <- 1
	p.ch <- 2
	p.ch <- 3
}

// bothReady has a value waiting on each of the two channels.
func bothReady() *pipe {
	p := both()
	p.ch <- 7
	p.done <- true
	return p
}

// closedTwice closes its channel twice in Setup.
func closedTwice() *pipe {
	p := unbuffered()
	close(p.ch)
	close(p.ch)
	return p
}
