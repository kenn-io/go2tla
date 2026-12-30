package outside

import "go.kenn.io/go2tla/internal/scenarios/outside/lib"

// subscriber holds a stream of a generic type of another package, as an
// event stream client is.
type subscriber struct {
	stream *lib.Stream[lib.Info]
	opened bool
	done   bool
}

func freshSubscriber() *subscriber { return &subscriber{} }

// reopen opens a stream where it holds none, then reads from it and
// closes it.
func (s *subscriber) reopen() {
	if s.stream == nil {
		stream, err := lib.Subscribe[lib.Info]()
		if err != nil {
			return
		}
		s.stream = stream
		s.opened = true
	}
	_, _ = s.stream.Recv()
	_ = s.stream.Close()
	s.done = true
}

// reopenControl opens one only where it already holds one.
func (s *subscriber) reopenControl() {
	if s.stream != nil {
		s.opened = true
	}
	s.done = true
}
