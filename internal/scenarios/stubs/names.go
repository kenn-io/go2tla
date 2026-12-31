package stubs

import "go.kenn.io/go2tla/internal/scenarios/stubs/feed"

// event is what the reader's stream gives.
type event struct{ n int }

// reader reads a stream of another package, whose type is generic, a clock,
// and a clock whose interface the field writes out and gives no name.
type reader struct {
	stream *feed.Stream[event]
	clock  Clock
	watch  interface{ Now() int }
	panel  panel
	got    int
	at     int
	host   string
}

func freshReader() *reader { return &reader{} }

// next takes the stream's next event.
func (r *reader) next() {
	e, err := r.stream.Recv()
	if err != nil {
		return
	}
	r.got = e.n
}

// timed reads the clock.
func (r *reader) timed() { r.at = r.clock.Now() }

// watched reads the clock whose interface has no name.
func (r *reader) watched() { r.at = r.watch.Now() }

// dial has a method, and panel has it by embedding dial.
type dial struct{ level int }

func (g dial) read() int { return g.level }

type panel struct{ dial }

// measured reads the dial the reader's panel embeds.
func (r *reader) measured() { r.at = r.panel.read() }

// hosted reads an address through feed's name for url.URL, so this package
// does not import net/url.
func (r *reader) hosted(a *feed.Address) { r.host = a.String() }

func (r *reader) instances() {
	if feed.Identity("x") == "x" {
		r.got = feed.Identity[int](7)
	}
}
func (r *reader) concrete() {
	if feed.Text("x") == "x" {
		r.got = feed.Number(7)
	}
}

func (r *reader) tags() { r.got = feed.Tag[int]() + feed.Tag[string]() }

func nextNumber(s *feed.Stream[int]) (int, error) { return s.Recv() }

func (r *reader) tagValues() {
	f := feed.Tag[int]
	r.got = f()
	f = feed.Tag[string]
	r.got += f()
}

func (r *reader) callback()      { r.got = feed.Apply(feed.Identity[int]) }
func (r *reader) plainCallback() { r.got = feed.Apply(feed.Number) }

func identityValue[T any]() func(T) T { return feed.Identity[T] }

func (r *reader) returnedIdentity() {
	f := identityValue[int]()
	r.got = f(7)
}

type transform func(int) int

func (r *reader) namedIdentity() {
	var f transform = feed.Identity[int]
	r.got = f(7)
}

var recvNumber = feed.NewStream(-1).Recv

func (r *reader) storedMethod() {
	n, _ := recvNumber()
	if n < 0 || n >= 0 {
		r.got = 7
	}
}
func (r *reader) storedMethodControl() {
	n, _ := recvNumber()
	if n >= 0 {
		r.got = 7
	}
}
