// Package outside holds the fixtures for the outside call policy: a call
// of another package that no stub stands in for returns any value of its
// result types, and changes nothing the scenario shares.
package outside

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"image"

	"go.kenn.io/go2tla/internal/scenarios/outside/lib"
	"io"
	"log"
	"math/cmplx"
	"net/http"
	"os"
	"os/user"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type notFound struct{ name string }

func (e *notFound) Error() string { return e.name + " not found" }

type box struct {
	text    string
	data    []byte
	list    []string
	names   []string
	rec     *lib.Record
	held    lib.Record
	src     *lib.Source
	reader  *bytes.Reader
	w       io.Writer
	records map[string]*lib.Record
	saved   map[string]bool
	holder  *lib.Holder
	ch      chan int
	sb      strings.Builder
	re      *regexp.Regexp
	waits   []time.Duration
	samples []complex128
	items   []int
	when    time.Time
	locker  sync.Locker
	n       int
	ok      bool
	done    bool
	present bool
}

func fresh() *box { return &box{text: "12"} }

// withPattern gives the box a compiled pattern, which the check holds as
// an identity of another package.
func withPattern() *box { return &box{re: regexp.MustCompile("a+")} }

// parse calls strconv.Atoi, which may give any integer and any error.
func (b *box) parse() {
	n, err := strconv.Atoi(b.text)
	b.n = n
	b.ok = err == nil
	b.done = true
}

// eof asks whether the error is io.EOF: an error another package returned
// may wrap anything, so either answer may come.
func (b *box) eof() {
	_, err := strconv.Atoi(b.text)
	b.ok = errors.Is(err, io.EOF)
}

// describe keeps the text of an error another package returned.
func (b *box) describe() {
	if _, err := strconv.Atoi(b.text); err != nil {
		b.text = err.Error()
		b.done = true
	}
}

// asOwn asks for an error type of the package in an error another package
// returned, whose chain the check cannot follow.
func (b *box) asOwn() {
	_, err := strconv.Atoi(b.text)
	var nf *notFound
	b.ok = errors.As(err, &nf)
}

// match calls a method of a compiled pattern.
func (b *box) match() { b.ok = b.re.MatchString(b.text) }

// compile compiles a pattern and uses it where the compile worked: Go
// returns a nil *regexp.Regexp only with an error.
func (b *box) compile() {
	re, err := regexp.Compile(b.text)
	if err != nil {
		return
	}
	b.present = true
	b.ok = re.MatchString(b.text)
}

// compileUnchecked uses what regexp.Compile gave without asking for the
// error.
func (b *box) compileUnchecked() {
	re, _ := regexp.Compile(b.text)
	b.ok = re.MatchString(b.text)
}

// compare calls a generic function of another package.
func (b *box) compare() { b.n = cmp.Compare(1, 2) }

// index evaluates an index into an empty slice for a call's argument.
func (b *box) index() { b.n, _ = strconv.Atoi(b.list[0]) }

// build calls a method of the module with a pointer receiver on a record
// the box holds, which may change it.
func (b *box) build() { b.held.Clear() }

// built writes into a strings.Builder the box holds, through a pointer,
// which a method of another module is taken to read, and keeps its text.
func (b *box) built() {
	b.sb.WriteString("x")
	b.text = b.sb.String()
	b.done = true
}

// splitDropped drops what strings.Split gives, which then needs no value.
func (b *box) splitDropped() {
	_ = strings.Split(b.text, ",")
	strings.Fields(b.text)
	b.done = true
}

// readDir drops the entries os.ReadDir gives, which the check cannot make
// up, and keeps the error beside them.
func (b *box) readDir() {
	_, err := os.ReadDir(b.text)
	b.ok = err == nil
	b.done = true
}

// isEOF compares the error with io.EOF using ==, which an error of another
// package may or may not be.
func (b *box) isEOF() {
	_, err := strconv.Atoi(b.text)
	b.ok = err == io.EOF
}

// firstWait calls a method on an element of an empty slice, which Go
// evaluates first and stops on.
func (b *box) firstWait() { b.text = b.waits[0].String() }

// sleepDivided sleeps for a duration that divides by zero.
func (b *box) sleepDivided() { time.Sleep(time.Duration(10 / b.n)) }

// fatal stops the program.
func (b *box) fatal() { log.Fatalf("stop %d", b.n) }

// exit stops the program.
func (b *box) exit() { os.Exit(1) }

// lockThrough takes a lock through sync.Locker.
func (b *box) lockThrough() { b.locker.Lock() }

// isNaN reads an element of a []float64, which the check does not hold.
func (b *box) isNaN() { b.ok = cmplx.IsNaN(b.samples[0]) }

// later adds a duration that divides by zero.
func (b *box) later() { b.when = time.Now().Add(time.Duration(10 / b.n)) }

// swap swaps through sort.Interface, which holds a sort.IntSlice of the
// box's own slice.
func (b *box) swap() {
	var s sort.Interface = sort.IntSlice(b.items)
	s.Swap(0, 1)
}

// compareStrings compares strings, which the model orders by their bytes.
func (b *box) compareStrings() { b.n = cmp.Compare("a", "b") }

// compareStringsAfter compares them the other way round.
func (b *box) compareStringsAfter() { b.n = cmp.Compare("b", "a") }

// point gets a struct another package returns.
func (b *box) point() {
	p := image.Pt(1, 2)
	b.n = p.X
}

// current gets a pointer another package returns beside an error.
func (b *box) current() {
	u, err := user.Current()
	if err != nil {
		return
	}
	b.text = u.Username
	b.done = true
}

// request gets a *http.Request, whose header map the check cannot make up.
func (b *box) request() {
	r, err := http.NewRequest("GET", "/", nil)
	b.ok = err == nil && r != nil
	b.done = true
}

// record keeps how many tags a record has, and its name.
func (b *box) record() {
	r := lib.Load()
	b.n = len(r.Tags) + len(r.Owners)
	b.text = r.Name
	b.present = r.Version != nil || r.Parent != nil
	b.done = true
}

// optional asks for an info that may be missing.
func (b *box) optional() {
	info := lib.Find("a")
	b.ok = info == nil
}

// manyDropped drops the info twenty times.
func (b *box) manyDropped() {
	for range 20 {
		_ = lib.Find("a")
	}
	b.done = true
}

func (b *box) pair()     { b.ok = len(fmt.Sprint(lib.Pair())) > 0 }
func (b *box) whenever() { b.ok = lib.When() != nil }

// asLib asks for the *lib.Error in an error another package returned.
func (b *box) asLib() {
	err := lib.Fail()
	if e, ok := errors.AsType[*lib.Error](err); ok {
		b.text = e.Code
		b.n = len(e.Path)
		b.ok = true
	}
	b.done = true
}

// asOwnType finds the package's own error inside one it wrapped.
func (b *box) asOwnType() {
	err := fmt.Errorf("wrap: %w", &notFound{name: b.text})
	if nf, ok := errors.AsType[*notFound](err); ok {
		b.text = nf.name
		b.ok = true
	}
	b.done = true
}

// asMadeHere finds a *lib.Error the package made itself.
func (b *box) asMadeHere() {
	err := fmt.Errorf("wrap: %w", &lib.Error{Code: "c"})
	if e, ok := errors.AsType[*lib.Error](err); ok {
		b.text = e.Code
		b.ok = true
	}
	b.done = true
}

// asOwnInOutside asks an error another package returned for the package's
// own type, whose chain the check cannot follow.
func (b *box) asOwnInOutside() {
	_, err := strconv.Atoi(b.text)
	_, b.ok = errors.AsType[*notFound](err)
}

// asInterface asks for an interface.
func (b *box) asInterface() {
	_, b.ok = errors.AsType[interface {
		error
		Timeout() bool
	}](lib.Fail())
}

// asLibInto asks for the *lib.Error with errors.As.
func (b *box) asLibInto() {
	var e *lib.Error
	if errors.As(lib.Fail(), &e) {
		b.text = e.Code
		b.ok = true
	}
	b.done = true
}

// asProblemsOutside asks an error another package returned for one.
func (b *box) asProblemsOutside() {
	_, b.ok = errors.AsType[lib.Problems](lib.Fail())
}

func named() *box { return &box{names: []string{"a"}, rec: &lib.Record{Name: "r"}} }

// joined gives a library call a slice the box shares; it reads it.
func (b *box) joined() {
	b.text = strings.Join(b.names, ",")
	b.done = true
}

// filledModule reads into the box's bytes from a reader of the module.
func (b *box) filledModule() { b.n, _ = b.src.Read(b.data) }

// counted gives a function of the module a slice it reads.
func (b *box) counted() {
	b.n = lib.Count(b.names)
	b.done = true
}

// filledLib gives a function of the module a slice it writes into.
func (b *box) filledLib() { lib.Fill(b.names) }

// appended gives a function of the module a slice it appends to.
func (b *box) appended() { _ = lib.Add(b.names) }

// sortedLib gives a function of the module a slice it sorts.
func (b *box) sortedLib() { lib.SortAll(b.names) }

// reset gives a function of the module a record it clears through a
// method.
func (b *box) reset() { lib.Reset(b.rec) }

// touched calls a method of the module that writes its receiver.
func (b *box) touched() {
	if e, ok := errors.AsType[*lib.Error](lib.Fail()); ok {
		e.Touch()
	}
}

// message calls a method of the module that reads an error the policy
// made up.
func (b *box) message() {
	if e, ok := errors.AsType[*lib.Error](lib.Fail()); ok {
		b.text = e.Message()
		b.ok = true
	}
	b.done = true
}

func (b *box) cleared()     { lib.ClearAll(b.saved) }
func (b *box) aliased()     { lib.Alias(b.names) }
func (b *box) sortedTail()  { lib.SortTail(b.names) }
func (b *box) readInto()    { lib.ReadInto(b.reader, b.data) }
func (b *box) clearedHeld() { lib.ClearHeld(b.holder) }
func (b *box) wrapped()     { lib.Wrap(b.names) }
func (b *box) drained()     { lib.Drain(b.ch) }
func (b *box) swapped()     { sort.IntSlice(b.items).Swap(0, 1) }
func (b *box) ran()         { lib.Keep(b.bump) }
func (b *box) bump()        { b.n++ }

// copiedFrom gives a function of the module a map it only reads.
func (b *box) copiedFrom() {
	b.n = lib.CopyFrom(b.saved)
	b.done = true
}

// nilMessage calls a method of the module on a nil error.
func (b *box) nilMessage() {
	var e *lib.Error
	b.text = e.Message()
}

// madeNegative makes a slice of a negative length for a call's argument.
func (b *box) madeNegative() { b.n = lib.Count(make([]string, b.n-2)) }

// described gives a function of the module a record by value, which it
// passes on.
func (b *box) described() {
	b.text = lib.Describe(lib.Record{Name: "r", Tags: b.names})
	b.done = true
}

// peekFirst gives a call the address of an element of an empty slice,
// which Go stops on before the call.
func (b *box) peekFirst() { b.n = lib.Peek(&b.items[0]) }

// copiedOut copies into a writer the box holds.
func (b *box) copiedOut() { _, _ = io.CopyBuffer(b.w, b.reader, nil) }

func (b *box) forwardedRenamed() { lib.ForwardRenamed(b.names) }
func (b *box) lookedUp()         { lib.LookupStore(b.records) }

func (b *box) filledPrivately() { lib.FillPrivately(b.names) }

// countedPrivately gives a function of the module a slice whose length
// it passes on, which is a copy.
func (b *box) countedPrivately() {
	b.n = lib.CountPrivately(b.names)
	b.done = true
}

// splitCount keeps how many parts strings.Split gives.
func (b *box) splitCount() {
	b.n = len(strings.Split(b.text, ","))
	b.done = true
}

// splitFirst keeps the first part strings.Split gives.
func (b *box) splitFirst() {
	parts := strings.Split(b.text, ",")
	if len(parts) > 0 {
		b.text = parts[0]
	}
	b.done = true
}

// upperLen keeps how many bytes bytes.ToUpper gives of one byte.
func (b *box) upperLen() {
	b.n = len(bytes.ToUpper([]byte{'a'}))
	b.done = true
}

// lstat asks whether a path is a directory.
func (b *box) lstat() {
	info, err := os.Lstat(b.text)
	if err == nil {
		b.ok = info.IsDir()
	}
	b.done = true
}

// detached keeps whether a context another package gives is live.
func (b *box) detached() {
	ctx := context.WithoutCancel(context.Background())
	b.ok = ctx.Err() == nil
	b.done = true
}

// acquired holds what lib.Acquire takes and releases it on return.
func (b *box) acquired() {
	release, err := lib.Acquire()
	if err != nil {
		return
	}
	defer release()
	b.n = 3
	b.done = true
}

// sameInfo compares what two calls of os.Lstat give.
func (b *box) sameInfo() {
	first, err := os.Lstat(b.text)
	second, err2 := os.Lstat(b.text)
	if err == nil && err2 == nil {
		b.ok = first == second
	}
	b.done = true
}

// releasedMade gives the release a slice made with a negative length.
func (b *box) releasedMade() {
	release, err := lib.AcquireWith()
	if err != nil {
		return
	}
	release(make([]string, b.n-2))
}

// failureIsEOF asks a Failure another package gave whether it is io.EOF.
func (b *box) failureIsEOF() {
	b.ok = errors.Is(lib.Fail2(), io.EOF)
	b.done = true
}

// sources keeps how many readers lib.Sources gives.
func (b *box) sources() {
	b.n = len(lib.Sources())
	b.done = true
}

// assertOutsideError asks whether an error another package returned holds
// a *lib.Error, which it does in Go.
func (b *box) assertOutsideError() {
	err := lib.Fail()
	if e, ok := err.(*lib.Error); ok {
		b.text = e.Code
		b.ok = true
	}
	b.done = true
}

// assertOutsideNil asks only where the call returned no error, so the
// assertion meets nil.
func (b *box) assertOutsideNil() {
	err := lib.Fail()
	if err == nil {
		_, b.ok = err.(*lib.Error)
	}
	b.done = true
}

// assertOutsideValue asks whether a value another package returned holds a
// *lib.Info, which it does in Go.
func (b *box) assertOutsideValue() {
	_, b.ok = lib.Thing().(*lib.Info)
	b.done = true
}

// hooked calls through a variable of another package that holds a
// function, and defers the function it returns.
func (b *box) hooked() {
	release, ok := lib.Hook(2)
	defer release()
	b.ok = ok
	b.done = true
}

// foundInfo reads the info a lookup gives where it says there is one.
func (b *box) foundInfo() {
	info, ok := lib.Lookup(b.text)
	if ok {
		b.n = info.N
	}
	b.done = true
}

// foundInfoWrong reads the info where the lookup says there is none.
func (b *box) foundInfoWrong() {
	info, ok := lib.Lookup(b.text)
	if !ok {
		b.n = info.N
	}
	b.done = true
}

// failureText reads the text of a Failure an error is, where it is one.
func (b *box) failureText() {
	f, ok := lib.AsFailure(lib.Fail())
	if ok {
		b.text = f.Error()
	}
	b.ok = ok
	b.done = true
}

// contextFound keeps whether a context lookup found one.
func (b *box) contextFound() {
	_, ok := lib.ContextOf(b.text)
	b.ok = ok
	b.done = true
}

// nameFound keeps a name lookup's text and whether it found one.
func (b *box) nameFound() {
	b.text, b.ok = lib.NameOf("k")
	b.done = true
}
