package everystate

// The functions of the check in install_go2tla_test.go at the top of the
// module, which reads them by name. This package cannot import go2tla to hold
// the check itself: go2tla imports it.

import (
	"context"
	"io"
	"io/fs"
	"sync"
)

// What a file holds, as its one byte.
const (
	half    = 9 // a file that is not written to its end
	whole   = 1 // the archive of the release
	program = 2 // the checker in it
	other   = 7 // a file that is not go2tla's
)

// shelf is the directory the processes share, and what came of them. Another
// process can take a step between any two calls on it.
type shelf struct {
	mu       sync.Mutex
	files    map[string]int
	parts    int
	ran      bool
	ranOther bool
}

func emptyShelf() *shelf { return &shelf{files: map[string]int{}} }

func damagedArchive() *shelf { return &shelf{files: map[string]int{"archive": half}} }

func damagedChecker() *shelf {
	return &shelf{files: map[string]int{"archive": whole, "checker": other}}
}

func (s *shelf) read(name string) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	held, ok := s.files[name]
	if !ok {
		return nil, fs.ErrNotExist
	}
	return []byte{byte(held)}, nil
}

func (s *shelf) reserve(string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.parts++
	switch s.parts {
	case 1:
		return "part 1", nil
	case 2:
		return "part 2", nil
	case 3:
		return "part 3", nil
	}
	return "part 4", nil
}

// fill writes a file in two parts, and another process can read between them.
func (s *shelf) fill(part string, data []byte, _ fs.FileMode) error {
	s.mu.Lock()
	s.files[part] = half
	s.mu.Unlock()
	s.mu.Lock()
	s.files[part] = int(data[0])
	s.mu.Unlock()
	return nil
}

func (s *shelf) rename(from, to string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.files[to] = s.files[from]
	delete(s.files, from)
	return nil
}

func (s *shelf) remove(string) {}

func (s *shelf) run(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ran = true
	if s.files[name] != program {
		s.ranOther = true
	}
}

func installAndRun(s *shelf) {
	path, err := install(context.Background(), s, io.Discard, copyOf{archive: archive{name: "archive"}, binary: "checker"})
	if err != nil {
		return
	}
	s.run(path)
}

// The rules.

func onlyTheCheckerRuns(s *shelf) bool { return !s.ranOther }

// The opposite of what the check must reach.
func nothingRuns(s *shelf) bool { return !s.ran }

// The controls.

// installInPlace writes the checker under the name the others run.
func installInPlace(s *shelf) {
	if have, err := s.read("checker"); err != nil || have[0] != program {
		if s.fill("checker", []byte{program}, 0) != nil {
			return
		}
	}
	s.run("checker")
}

// installTrusting runs a checker that is there without a look at its bytes.
func installTrusting(s *shelf) {
	if _, err := s.read("checker"); err == nil {
		s.run("checker")
		return
	}
	installAndRun(s)
}

// The stubs.

func fetchStub(copyOf, context.Context, io.Writer) ([]byte, error) { return []byte{whole}, nil }

func matchesStub(_ archive, data []byte) bool { return data[0] == whole }

// unpackStub gives what the archive holds.
func unpackStub(packed []byte, _ string) ([]byte, error) {
	if packed[0] != whole {
		return []byte{other}, nil
	}
	return []byte{program}, nil
}

func equalStub(a, b []byte) bool { return a[0] == b[0] }

func fileStub(_ copyOf, name string) string { return name }
