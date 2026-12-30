package outside

import (
	"log/slog"
	"os"
	"regexp"

	"go.kenn.io/go2tla/internal/scenarios/outside/lib"
)

// registry keys entries by handle, as a lock table per database pool does.
type registry struct {
	patterns map[*regexp.Regexp]int
	files    map[*os.File]int
	pools    map[*lib.Pool]int
	kept     *regexp.Regexp
	out      int
	same     bool
	done     bool
}

func freshRegistry() *registry {
	return &registry{patterns: map[*regexp.Regexp]int{}, files: map[*os.File]int{}, pools: map[*lib.Pool]int{}}
}

// twoPatterns registers two patterns regexp.MustCompile made: Go holds two
// entries, and each pattern is equal to itself and not to the other.
func (r *registry) twoPatterns() {
	a, b := regexp.MustCompile("a"), regexp.MustCompile("b")
	r.patterns[a]++
	r.patterns[b]++
	if a == a && a != b {
		r.out = len(r.patterns)
	}
	r.done = true
}

// twoPatternsControl registers one pattern twice.
func (r *registry) twoPatternsControl() {
	a := regexp.MustCompile("a")
	r.patterns[a]++
	r.patterns[a]++
	if a == a {
		r.out = len(r.patterns)
	}
	r.done = true
}

// inALoop makes two patterns at one place in the source.
func (r *registry) inALoop() {
	for i := range 2 {
		r.patterns[regexp.MustCompile("p")] = i
	}
	r.out = len(r.patterns)
	r.done = true
}

// pipe registers both files one call of os.Pipe makes.
func (r *registry) pipe() {
	read, write, err := os.Pipe()
	if err != nil {
		return
	}
	defer read.Close()
	defer write.Close()
	r.files[read]++
	r.files[write]++
	r.out = len(r.files)
	r.done = true
}

// byGetter keys a map by a pool a method gave, which may be one already in
// it.
func (r *registry) byGetter() {
	r.pools[lib.Current().Self()]++
	r.done = true
}

// byUnknown keys a map by a pool a function gives that the check does not
// know makes one, though its name says it does.
func (r *registry) byUnknown() {
	p, err := lib.NewPool("p")
	if err != nil {
		return
	}
	r.pools[p]++
	r.done = true
}

// byDefault keys the map by the pool the package keeps.
func (r *registry) byDefault() {
	r.pools[lib.Default()]++
	r.done = true
}

// comparedToGetter compares a pool with what a method gave.
func (r *registry) comparedToGetter() {
	a := lib.Current()
	r.same = a.Self() == a
	r.done = true
}

// poolHandle is an alias of the handle type.
type poolHandle = *lib.Pool

// byAlias compares a pool a method gave with another, through an alias.
func (r *registry) byAlias() {
	var held, other poolHandle = lib.Current().Self(), lib.Current()
	r.same = held == other
	r.done = true
}

// first and second hold the logger slog keeps, wrapped one a wrapper of
// the package gives, and made a pattern a known allocator makes.
var (
	first   = slog.Default()
	second  = slog.Default()
	wrapped = mustLogger()
	made    = regexp.MustCompile("made")
)

func mustLogger() *slog.Logger { return slog.Default() }

// defaults compares the two variables that hold the kept logger.
func (r *registry) defaults() {
	r.same = first == second
	r.done = true
}

// wrappedVar compares what a wrapper gave with the kept logger.
func (r *registry) wrappedVar() {
	r.same = wrapped == first
	r.done = true
}

// madeVar compares a variable that holds a pattern it made with itself.
func (r *registry) madeVar() {
	r.same = made == made
	r.done = true
}

// lookupByGetter asks whether a pool a method gave is in the map, which Go
// answers by which object it is.
func (r *registry) lookupByGetter() {
	_, r.same = r.pools[lib.Current().Self()]
	r.done = true
}

// keep registers a pattern and keeps it.
func (r *registry) keep() {
	r.kept = regexp.MustCompile("k")
	r.patterns[r.kept] = 1
	r.done = true
}
