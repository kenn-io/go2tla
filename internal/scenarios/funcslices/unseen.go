package funcslices

import (
	"context"
	"slices"
	"time"

	"go.kenn.io/go2tla/internal/scenarios/funcslices/lib"
)

// The functions below put a function in a slice whose literal lists another
// one that the check could take it for.

// prober holds a method of an object a library made.
type prober struct {
	shared *lib.Prober
	text   string
	done   bool
}

func newProber() *prober { return &prober{shared: lib.NewProber()} }

func (p *prober) made() {
	runs := []func(string) string{lib.NewProber().Running}
	p.text = runs[0]("x")
	p.done = true
}

// madeOfNone stops: Running of a nil Prober reads through it.
func (p *prober) madeOfNone() {
	for _, run := range []func(string) string{lib.NoProber().Running} {
		p.text = run("x")
	}
	p.done = true
}

// sharedByRange calls the same method of the object the scenario holds.
func (p *prober) sharedByRange() {
	runs := []func(string) string{lib.NewProber().Running}
	runs[0] = p.shared.Running
	for _, run := range runs {
		p.text = run("x")
	}
	p.done = true
}

// grown is an error that a library can change.
type grown struct{ s *store }

func (g *grown) Error() string { return "grown" }
func (g *grown) Bump()         { g.s.trace++ }

// cancels ends two contexts, as a function that cleans up does.
func (s *store) cancels() {
	_, first := context.WithCancel(context.Background())
	_, second := context.WithCancel(context.Background())
	for _, cancel := range []context.CancelFunc{first, second} {
		cancel()
		s.one()
	}
}

// released calls a library's function where the literal lists a cancel, which
// changes nothing.
func (s *store) released() {
	_, cancel := context.WithCancelCause(context.Background())
	runs := []func(error){cancel}
	runs[0] = lib.Release()
	runs[0](&grown{s})
}

// takenBack takes the element back into the variable the literal lists, so the
// check finds the cancel first on a way that leads through no slice.
func (s *store) takenBack() {
	_, cancel := context.WithCancelCause(context.Background())
	var end func(error) = cancel
	ends := []func(error){end}
	ends[0] = lib.Release()
	end = ends[0]
	end(&grown{s})
}

func epoch() time.Time { return time.Time{} }

// asked reads the clock the slice holds, which is not time.Now.
func (s *store) asked() {
	clocks := []func() time.Time{time.Now}
	clocks[0] = epoch
	s.failed = clocks[0]().IsZero()
}

func (s *store) askedByRange() {
	clocks := []func() time.Time{time.Now}
	clocks[0] = epoch
	for _, now := range clocks {
		s.failed = now().IsZero()
	}
}

func isOne(n int) bool { return n == 1 }
func isTwo(n int) bool { return n == 2 }

// searched gives a function of a library each element in turn.
func (s *store) searched() {
	for _, is := range []func(int) bool{isTwo, isOne} {
		if slices.ContainsFunc([]int{3, 1}, is) {
			s.trace = s.trace*10 + 1
		} else {
			s.trace = s.trace*10 + 2
		}
	}
}

func (s *store) searchedStored() {
	tests := []func(int) bool{isTwo}
	tests[0] = isOne
	for _, is := range tests {
		s.handed = slices.ContainsFunc([]int{3, 1}, is)
	}
}

func (s *store) searchedByIndex() {
	tests := []func(int) bool{isTwo}
	tests[0] = isOne
	s.handed = slices.ContainsFunc([]int{3, 1}, tests[0])
}

// resliced leaves out the first function.
func (s *store) resliced() {
	runs := []func(){s.one, s.two, s.three}
	for _, run := range runs[1:] {
		run()
	}
}

// copied runs what copy put in the slice.
func (s *store) copied() {
	runs := []func(){s.one, s.two}
	copy(runs, []func(){s.four})
	runs[0]()
}

func markOne(s *store) { s.one() }
func markTwo(s *store) { s.two() }

var (
	marks = []func(*store){markOne, markTwo}
	steps = []func(*store){(*store).one, (*store).two}
)

// marked ranges over a slice of functions a package variable holds, and
// tabled over one of method expressions.
func (s *store) marked() {
	for _, mark := range marks {
		mark(s)
	}
	marks[0](s)
}

func (s *store) tabled() {
	for _, step := range steps {
		step(s)
	}
}

// halted is an error that holds nothing and whose text only reads, so any
// function may be given one.
type halted struct{}

func (halted) Error() string { return "halted" }

// caused ends a context with a cause through an element, where the literal
// lists a function of another library.
func (s *store) caused() {
	ctx, cancel := context.WithCancelCause(context.Background())
	ends := []func(error){lib.Release()}
	ends[0] = cancel
	ends[0](halted{})
	s.failed = context.Cause(ctx) != nil
}

// causedByEither does so through a variable that two libraries' functions are
// set to.
func (s *store) causedByEither() {
	ctx, cancel := context.WithCancelCause(context.Background())
	end := lib.Release()
	end = cancel
	end(halted{})
	s.failed = context.Cause(ctx) != nil
}

// counted calls a library's function that is no cancel, as it takes no error,
// and asks a context that has no cause for one.
func (s *store) counted() {
	runs := []func(int){lib.Count()}
	runs[0](3)
	s.failed = context.Cause(context.Background()) != nil
	s.one()
}

// quiet is an error whose text has a side effect the check would miss.
type quiet struct{}

var asked int

func (quiet) Error() string { asked++; return "quiet" }

// releasedQuiet gives a value that leads to no memory.
func (s *store) releasedQuiet() {
	_, cancel := context.WithCancelCause(context.Background())
	runs := []func(error){cancel}
	runs[0] = lib.Release()
	runs[0](quiet{})
}
