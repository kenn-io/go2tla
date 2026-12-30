// Package libvalues holds the fixtures for package variables whose type is
// another package's, which a scenario check reads as values it does not
// look into: a library object, a value held whole, and an interface.
package libvalues

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"io"
	"net/netip"
	"regexp"
	"strings"
	"sync/atomic"

	"go.kenn.io/go2tla/internal/scenarios/libvalues/code"
)

var (
	// word and digits are library objects the package makes once. Two of
	// them compare only with nil.
	word   = regexp.MustCompile(`^[a-z]+$`)
	digits = regexp.MustCompile(`^[0-9]+$`)
	// here and there are values of another package held whole, which Go
	// finds equal.
	here  = netip.MustParseAddr("10.0.0.1")
	there = netip.MustParseAddr("10.0.0.1")
	// registered is a value of another package whose fields are all
	// unexported, one a map, so Go cannot compare it.
	registered = code.Define("stopped")
	// compiled is a library object a function of the package gives, which
	// may give nil.
	compiled = compile()
	// source is an interface a function of another package gives.
	source io.Reader = strings.NewReader("x")
	// unset is a library object the package never makes.
	unset *regexp.Regexp
	// own is an interface a function of the package gives, which holds a
	// value of the package's.
	own = makeReader()
	// built and direct are what functions of the package give that return
	// what another package's function made; loose may be nil.
	built  = mustCompile()
	direct = makeDirect()
	loose  = compileLoosely()
	// Each of these may be nil, so each is refused.
	maybe    = compileMaybe()
	optional = compileOptional()
	reset    = compileAndReset()
	loaded   = load()
	// made comes from a method of an interface another package declares,
	// which the package's own type implements, and gives nil.
	made    = theMaker.Make()
	viaMade = makeVia()
)

type ownReader struct{}

func (ownReader) Read([]byte) (int, error) { return 0, io.EOF }

func makeReader() io.Reader { return ownReader{} }

func mustCompile() *regexp.Regexp {
	re, err := regexp.Compile(`^x$`)
	if err != nil {
		panic(err)
	}
	return re
}

func makeDirect() io.Reader { return strings.NewReader("z") }

var enabled bool

func compileMaybe() *regexp.Regexp {
	var re *regexp.Regexp
	if enabled {
		re = regexp.MustCompile(`^x$`)
	}
	return re
}

func compileOptional() *regexp.Regexp {
	re, err := regexp.Compile(`(`)
	if err != nil {
		if !enabled {
			return re
		}
		panic(err)
	}
	return re
}

func clear(re **regexp.Regexp) { *re = nil }

func compileAndReset() *regexp.Regexp {
	re := regexp.MustCompile(`^x$`)
	clear(&re)
	return re
}

type maker struct{}

func (maker) Make() *regexp.Regexp { return nil }

var theMaker code.Maker = maker{}

func makeVia() *regexp.Regexp { return theMaker.Make() }

var cache atomic.Pointer[regexp.Regexp]

func load() *regexp.Regexp { return cache.Load() }

func compileLoosely() *regexp.Regexp {
	re, err := regexp.Compile(`^x$`)
	if err != nil {
		println(err.Error())
	}
	return re
}

func compile() *regexp.Regexp { return nil }

type box struct {
	kept    code.Code
	input   string
	matched bool
	same    bool
	set     bool
	unset   bool
	length  int
	order   string
	done    bool
}

func fresh() *box { return &box{input: "abc"} }

// match calls a method of a library object a package variable holds.
func (b *box) match() {
	b.matched = word.MatchString(b.input)
	b.set = word != nil
	b.unset = unset == nil
	b.done = true
}

// others reads variables of other packages: a library object, a value
// held whole, and an interface.
func (b *box) others() {
	b.length = base64.RawURLEncoding.EncodedLen(3)
	b.order = binary.BigEndian.String()
	b.same = base64.RawURLEncoding != nil && base64.StdEncoding != nil
	b.set = rand.Reader != nil && source != nil
	b.unset = digits != nil
	b.done = true
}

// compare compares two values held whole, which Go finds equal.
func (b *box) compare() { b.same = here == there }

// keep keeps a value of another package that a package variable holds.
func (b *box) keep() {
	b.kept = registered
	b.done = true
}

// ownCompiled reads a library object that a function of the package gives.
func (b *box) ownCompiled() { b.set = compiled != nil }

// constructed reads what functions of the package give that return what
// another package's function made.
func (b *box) constructed() { b.set = built != nil && direct != nil }

// constructedLoosely reads one that may be nil.
func (b *box) constructedLoosely() { b.set = loose != nil }

func (b *box) readMaybe()    { b.set = maybe != nil }
func (b *box) readOptional() { b.set = optional != nil }
func (b *box) readReset()    { b.set = reset != nil }
func (b *box) readLoaded()   { b.set = loaded != nil }
func (b *box) readMade()     { b.set = made != nil }
func (b *box) readViaMade()  { b.set = viaMade != nil }

// ownReader reads an interface that a function of the package gives.
func (b *box) ownReader() { b.set = own != nil }
