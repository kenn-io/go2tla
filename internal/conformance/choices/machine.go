// Package choices is a fixture that runs: code that makes many choices in
// one run. Each choice has a probe, so a recording is one trace however
// many there are. Its tests check the shapes that once had no verdict.
package choices

import "sync"

type machine struct {
	mu         sync.Mutex
	once, a, b sync.Once
	stop       chan bool
	n          int
}

// apply acts on each command: a switch on a value, in a loop, with a
// select after it.
func (m *machine) apply(commands []int) {
	for _, command := range commands {
		switch command {
		case 1:
			m.n++
		// A list may be written over several lines.
		case 2,
			3:
			m.n--
		default:
		}
		select {
		case <-m.stop:
			return
		default:
		}
		m.mu.Lock()
		m.mu.Unlock()
	}
}

// route has its default first, falling through into a case. That case is
// entered two ways: by its value, and from the default.
func (m *machine) route(command int) {
	switch command {
	default:
		m.n--
		fallthrough
	case 1:
		m.n++
	}
}

// overlap falls from its first case into its second, one of whose values
// is the first's again.
func (m *machine) overlap(command, same int) {
	switch command {
	case same:
		m.n++
		fallthrough
	case same, 7:
		m.n--
	}
}

// warm asks for the setup seven times. The first call runs it.
func (m *machine) warm() {
	for range 7 {
		m.once.Do(m.setup)
	}
}

// both sets two things up, each once.
func (m *machine) both() {
	m.a.Do(m.setup)
	m.b.Do(m.setup)
}

func (m *machine) setup() {}
