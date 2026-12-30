// Package libreads holds the fixtures for pointers given to calls outside
// the package: a library outside the module is taken to read what a
// pointer points to, or to keep it, and a function of the module is read
// for what it writes, into the functions it passes the value on to.
package libreads

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ecdsa"
	"encoding/asn1"
	"encoding/pem"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"sync"
	"time"

	sdktrace "go.opentelemetry.io/otel/sdk/trace"

	"go.kenn.io/go2tla/internal/scenarios/libreads/keys"
)

// handler is a slog.Handler of the package, which a logger keeps.
type handler struct{ n int }

func (h *handler) Enabled(context.Context, slog.Level) bool  { return true }
func (h *handler) Handle(context.Context, slog.Record) error { return nil }
func (h *handler) WithAttrs([]slog.Attr) slog.Handler        { return h }
func (h *handler) WithGroup(string) slog.Handler             { return h }

// processor is a span processor of the package, which a tracer provider
// option keeps.
type processor struct{ n int }

func (p *processor) OnStart(context.Context, sdktrace.ReadWriteSpan) {}
func (p *processor) OnEnd(sdktrace.ReadOnlySpan)                     {}
func (p *processor) Shutdown(context.Context) error                  { return nil }
func (p *processor) ForceFlush(context.Context) error                { return nil }

type signer struct {
	mu         sync.Mutex
	key        *ecdsa.PrivateKey
	handler    *handler
	proc       *processor
	logger     *slog.Logger
	buf        bytes.Buffer
	counter    *keys.Counter
	tag        keys.Stamp
	bag        keys.Bag
	crew       keys.Crew
	byName     map[string]*keys.Counter
	found      bool
	embed      keys.Embedded
	ref        keys.Ref
	both       keys.Clean2
	block      []byte
	reasons    []string
	print      string
	nums       []int
	sum        int
	stamps     []keys.Stamp
	meter      *keys.Meter
	flag       *keys.Flag
	job        *keys.Job
	wrapped    *keys.Wrapped
	state      *keys.State
	box        *keys.Boxed
	plainState *keys.Plain
	proof      keys.Proof
	log        *keys.Log
	pool       *keys.Pool
	outcome    keys.Outcome
	moment     *keys.Moment
	errs       []error
	entryList  []keys.Entry
	result     keys.Result
	tallied    keys.Tallied
	noResult   *keys.Result
	cands      []keys.Cand
	session    keys.Session
	window     keys.Window
	same       bool
	batch      keys.Batch
	batches    []keys.Batch
	tally      keys.Tally2
	getter     keys.Getter
	n          int
}

func fresh() *signer {
	return &signer{getter: &keys.Counter{}, batch: keys.Batch{Counts: []int{0}}, batches: []keys.Batch{{Counts: []int{0}}}, key: &ecdsa.PrivateKey{}, handler: &handler{}, proc: &processor{}, counter: &keys.Counter{N: 3}, tag: keys.Stamp{N: 1, At: new(int)}, bag: keys.Bag{Items: []*keys.Counter{{}}}, crew: keys.Crew{Items: []*keys.Counter{{}}}, byName: map[string]*keys.Counter{}, embed: keys.Embedded{Counter: &keys.Counter{}}, ref: keys.Ref{C: &keys.Counter{}}, both: keys.Clean2{Counter: &keys.Counter{}}, nums: []int{1}, stamps: []keys.Stamp{{At: new(int)}}, meter: &keys.Meter{}, flag: &keys.Flag{}, job: &keys.Job{}, wrapped: &keys.Wrapped{Meter: &keys.Meter{}}, state: &keys.State{}, box: &keys.Boxed{Writer: &keys.Meter{}}, plainState: &keys.Plain{}, proof: keys.Proof{Keys: []string{"k"}}, log: &keys.Log{}, pool: &keys.Pool{}, outcome: keys.Outcome{Names: []string{"a"}}, reasons: []string{"a"}, moment: &keys.Moment{At: &time.Time{}}, errs: []error{&keys.Fault{}}, cands: []keys.Cand{{Org: "a", Names: []string{"n"}}}, session: keys.Session{Hashes: []string{"h"}}, result: keys.Result{Outcome: "start", Count: 5, Items: []int{1}}, entryList: []keys.Entry{{Err: &keys.Fault{}}}}
}

// stamp calls functions of libraries outside the module given pointers
// that reach what the callers share, under the lock.
func (s *signer) stamp() {
	s.mu.Lock()
	// &x of a value of another package's type is taken to be read.
	s.same = s.key.PublicKey.Equal(&s.key.PublicKey)
	// &T{...} is a new object no other value reaches.
	s.block = pem.EncodeToMemory(&pem.Block{Type: "KEY"})
	// A logger keeps the handler of the package it is made around.
	s.logger = slog.New(s.handler)
	// An option keeps the processor of the package it is made with.
	_ = sdktrace.WithSpanProcessor(s.proc)
	// A method of bytes.Buffer, with a pointer receiver, on a value the
	// scenario holds.
	s.buf.WriteString("x")
	// A function of the module that reads the key through a method of
	// crypto/ecdsa.
	s.same = keys.Valid(&s.key.PublicKey)
	// A function of the module that reads a map, and passes on only a bool.
	s.found = keys.Lookup(s.byName)
	// A method of the module given a copy of a struct of values.
	s.found = keys.Check(s.crew)
	// A function of the module that changes only its own copy of a struct.
	s.tag = keys.Clean(s.tag)
	s.tag = keys.Checked(s.tag)
	s.n++
	s.mu.Unlock()
}

// stampRelocked lets go of the lock between the read and the write of n.
func (s *signer) stampRelocked() {
	s.mu.Lock()
	n := s.n
	s.mu.Unlock()
	s.same = keys.Valid(&s.key.PublicKey)
	s.mu.Lock()
	s.n = n + 1
	s.mu.Unlock()
}

// reset passes the counter to a function of the module that passes it on
// to one that writes into it.
func (s *signer) reset() {
	s.mu.Lock()
	keys.Reset(s.counter)
	s.mu.Unlock()
}

// mark gives a struct by value to a function of the module that writes
// through the pointer it holds.
func (s *signer) mark() { keys.Mark(s.tag) }

// touch, promote and shadow give structs by value to functions of the
// module that write through a pointer the struct holds.
func (s *signer) touch()         { keys.Touch(s.tag) }
func (s *signer) promote()       { keys.Promote(s.embed) }
func (s *signer) shadow()        { keys.Shadow(s.ref) }
func (s *signer) shadowForward() { keys.ShadowForward(s.ref) }
func (s *signer) dispatched()    { keys.Both(s.both) }

// followed gives what the callers share to functions of the module that
// pass it on to functions and methods of the module that only read it,
// under the lock.
func (s *signer) followed() {
	s.mu.Lock()
	s.print = keys.Fingerprint(&s.key.PublicKey)
	s.sum = keys.Sum(s.nums)
	s.sum = keys.Head(s.nums)
	s.sum = keys.Peek(s.counter)
	s.sum = keys.Count(s.bag.Items)
	s.sum = keys.Sign(s.block)
	s.print = keys.Encode(s.block)
	s.n++
	s.mu.Unlock()
}

// checked gives the key to a function of the module that passes it on to
// one the type checker's view of the package does not have, under the
// lock.
func (s *signer) checked() {
	s.mu.Lock()
	s.same = keys.CheckedKey(&s.key.PublicKey)
	s.same = keys.Marshal(&s.key.PublicKey)
	s.sum = keys.Digest(s.proof)
	s.n++
	s.mu.Unlock()
}

// quiet gives the bytes to a function of the module that copies them
// through a generic function, and the counter to one that passes it on to
// a function that does not name it, under the lock.
func (s *signer) quiet() {
	s.mu.Lock()
	s.sum = keys.Dup(s.block)
	s.sum = keys.ReadCopy(s.block)
	keys.Ignored(s.counter)
	s.n++
	s.mu.Unlock()
}

// returned gives the pool to a function that calls a method of the module
// that gives back the handle it holds, and the outcome to functions that
// give back its error and count its names through a local policy, under
// the lock.
func (s *signer) returned() {
	s.mu.Lock()
	s.same = keys.Handle(s.pool)
	_ = keys.Failed(s.outcome)
	s.sum = keys.Count2(s.outcome)
	s.same = keys.LoadPair(s.block, s.block)
	s.sum = keys.Define("x", s.reasons...)
	s.same = keys.Matches(s.block)
	s.sum = keys.NamesOf(s.outcome)
	s.sum = len(keys.MatchCands(s.cands, "a"))
	s.n++
	s.mu.Unlock()
}

// settled gives the result to a function of the module that stores an
// outcome and a count into it, and reads the outcome after, under the lock.
func (s *signer) settled() {
	s.mu.Lock()
	keys.Settle(&s.result, false)
	s.print = s.result.Outcome
	s.sum = len(s.result.Items)
	keys.Tally(&s.tallied)
	s.n++
	s.mu.Unlock()
}

// returnedRelocked makes the calls returned makes, and lets go of the lock
// between the read and the write of n.
func (s *signer) returnedRelocked() {
	s.mu.Lock()
	n := s.n
	s.same = keys.Handle(s.pool)
	_ = keys.Failed(s.outcome)
	s.sum = keys.Count2(s.outcome)
	s.sum = keys.Define("x", s.reasons...)
	s.same = keys.Matches(s.block)
	s.sum = keys.NamesOf(s.outcome)
	s.sum = len(keys.MatchCands(s.cands, "a"))
	s.mu.Unlock()
	s.mu.Lock()
	s.n = n + 1
	s.mu.Unlock()
}

// followedRelocked lets go of the lock between the read and the write of n.
func (s *signer) followedRelocked() {
	s.mu.Lock()
	n := s.n
	s.mu.Unlock()
	s.print = keys.Fingerprint(&s.key.PublicKey)
	s.mu.Lock()
	s.n = n + 1
	s.mu.Unlock()
}

// Each of these gives what the callers share to a function of the module
// that passes it on to one that does more than read it, or that the check
// does not follow.
func (s *signer) zeroSame()  { keys.ZeroSame(s.counter) }
func (s *signer) markEach()  { keys.MarkEach(s.stamps) }
func (s *signer) walked()    { s.n = keys.Walk(s.counter, 2) }
func (s *signer) deep()      { s.n = keys.Deep(s.counter) }
func (s *signer) kept()      { s.n = keys.Kept(s.counter) }
func (s *signer) scanInto()  { keys.ScanInto(s.counter) }
func (s *signer) setEach()   { keys.SetEach(s.counter) }
func (s *signer) copyOut()   { keys.CopyOut(s.bag.Items) }
func (s *signer) second()    { keys.ZeroSecond(s.counter) }
func (s *signer) swap()      { keys.SwapFirst(s.nums) }
func (s *signer) measure()   { keys.Measure(s.meter) }
func (s *signer) fprint()    { keys.Printed(s.meter) }
func (s *signer) raise()     { keys.Raise(s.flag) }
func (s *signer) shown()     { keys.Shown(s.counter) }
func (s *signer) find()      { s.n = keys.Find(s.job) }
func (s *signer) push()      { keys.Push(s.block) }
func (s *signer) wrap()      { keys.Wrap(s.block) }
func (s *signer) embedded()  { keys.PrintWrapped(s.wrapped) }
func (s *signer) rerun()     { keys.Rerun(s.block) }
func (s *signer) decode()    { keys.Decode(s.state) }
func (s *signer) serve()     { keys.Serve(s.counter) }
func (s *signer) boxed()     { keys.PrintBoxed(s.box) }
func (s *signer) plain()     { keys.DecodePlain(s.plainState) }
func (s *signer) stamped()   { keys.Stamped(s.counter, s.tag) }
func (s *signer) decodeN()   { keys.DecodeInt(&s.n) }
func (s *signer) touched()   { s.same = keys.Touched(s.bag.Items) }
func (s *signer) unsafe()    { keys.Unsafe(&s.n) }
func (s *signer) strip()     { keys.Strip(s.proof) }
func (s *signer) forward()   { keys.Forward(s.embed) }
func (s *signer) clone()     { keys.CloneZero(s.bag.Items) }
func (s *signer) clobber()   { keys.Clobber(s.log) }
func (s *signer) leak()      { s.n = keys.Leak(s.pool) }
func (s *signer) cleared()   { keys.Cleared(s.outcome) }
func (s *signer) redefine()  { keys.Redefine("x", s.reasons...) }
func (s *signer) entries()   { keys.HandleEntries(s.entryList) }
func (s *signer) guarded()   { s.n = keys.Guarded(s.outcome) }
func (s *signer) wiped()     { s.n = keys.Wiped(s.outcome) }
func (s *signer) rewind()    { keys.Rewind(s.moment) }
func (s *signer) handled()   { keys.HandleAll(s.errs) }
func (s *signer) grow()      { keys.Grow(&s.result) }
func (s *signer) passedOn()  { keys.Forwarded(&s.result) }
func (s *signer) later()     { _ = keys.Later(&s.result) }
func (s *signer) renamed()   { keys.RenameCands(s.cands) }
func (s *signer) settleNil() { keys.Settle(s.noResult, false) }

// recorder is an io.Writer of the package that counts what it is given.
type recorder struct{ s *signer }

func (r *recorder) Write(p []byte) (int, error) {
	r.s.n++
	return len(p), nil
}

// generic passes the counter to a function of the module that passes it
// on to a generic function.
func (s *signer) generic() { keys.Generic(s.counter) }

// buffered gives a writer of the package to a constructor of a library,
// which may write to it at once.
func (s *signer) buffered() {
	s.mu.Lock()
	_ = bufio.NewWriter(&recorder{s: s})
	s.mu.Unlock()
}

// rangeBumped, varBumped and delegated give a bag by value to functions of
// the module that write through the counters it holds.
func (s *signer) rangeBumped() { keys.RangeBump(s.bag) }
func (s *signer) varBumped()   { keys.VarBump(s.bag) }
func (s *signer) worked()      { keys.Work(s.crew) }
func (s *signer) delegated()   { keys.Delegate(s.bag) }

// printed gives a new writer of the package, which reaches the signer, to
// a call that may write to it at once.
func (s *signer) printed() {
	s.mu.Lock()
	fmt.Fprint(&recorder{s: s}, "x")
	s.mu.Unlock()
}

// config is a value of the package a decoder would fill.
type config struct{ Port int }

// decodes gives &c, a value of the package, to a decoder of a library,
// which writes into it.
func (s *signer) decodes() {
	var c config
	s.mu.Lock()
	_, _ = asn1.Unmarshal(s.block, &c)
	s.n = c.Port
	s.mu.Unlock()
}

// logsTo gives the handler of the package to a call that returns no value
// of the library, which may call its methods at once.
func (s *signer) logsTo() {
	s.mu.Lock()
	_ = slog.NewLogLogger(s.handler, slog.LevelInfo)
	s.mu.Unlock()
}

func (s *signer) tail() { keys.Rest(s.block) }

// paired parses a key pair from the block through a function of the module
// that only reads it.
func (s *signer) paired() {
	s.mu.Lock()
	s.same = keys.LoadPair(s.block, s.block)
	s.n++
	s.mu.Unlock()
}

// Each of these gives a batch, which holds its counts by reference, to a
// function of the module that writes the counts through a copy of it.
func (s *signer) markBatch()   { keys.MarkBatch(s.batch) }
func (s *signer) markFirst()   { keys.MarkFirst(s.batches) }
func (s *signer) handleBatch() { keys.HandleBatch(s.batch) }
func (s *signer) markStored()  { keys.MarkStored(s.batch) }
func (s *signer) clearStored() { keys.ClearStored(s.counter) }
func (s *signer) sumStored()   { s.sum = keys.SumStored(s.batch) }
func (s *signer) copyStored()  { keys.CopyStored(s.counter) }
func (s *signer) clearNamed()  { keys.ClearNamed(s.counter) }

// Each of these builds a value of what it gives a function of the module,
// which writes through it.
func (s *signer) markLocal()     { keys.MarkLocal(s.nums) }
func (s *signer) markBuilt()     { keys.MarkBuilt(s.nums) }
func (s *signer) markAssigned()  { keys.MarkAssigned(s.nums) }
func (s *signer) markRange()     { keys.MarkRange(s.counter) }
func (s *signer) bumpConverted() { keys.BumpConverted(s.nums) }
func (s *signer) markKey()       { keys.MarkKey(s.counter) }
func (s *signer) markProjected() { keys.MarkProjected(s.nums) }
func (s *signer) sortedFirst()   { keys.SortedFirst(s.nums) }
func (s *signer) bumpGeneric()   { keys.BumpGeneric(s.nums) }
func (s *signer) bumpDirect()    { keys.BumpDirect(s.nums) }
func (s *signer) markDirect()    { keys.MarkDirect(s.nums) }

// scratched gives the counts to a function that changes only a scratch
// value of its own.
func (s *signer) scratched() { s.sum = keys.Scratched(s.nums) }

// copies gives the batch to a function of the module that calls a method
// that only reads its copy, and a tally, which holds a count by value, to
// one that changes its own copy, under the lock.
func (s *signer) copies() {
	s.mu.Lock()
	s.sum = keys.SumBatch(s.batch)
	s.sum = keys.BumpTally(s.tally)
	s.sum = keys.Fetch(s.getter)
	s.sum = keys.TallyFirst(s.nums)
	s.sum = keys.LabelCount(s.reasons)
	s.n++
	s.mu.Unlock()
}

// copiesRelocked makes the calls copies makes, and lets go of the lock
// between the read and the write of n.
func (s *signer) copiesRelocked() {
	s.mu.Lock()
	n := s.n
	s.sum = keys.SumBatch(s.batch)
	s.sum = keys.BumpTally(s.tally)
	s.sum = keys.TallyFirst(s.nums)
	s.sum = keys.LabelCount(s.reasons)
	s.mu.Unlock()
	s.mu.Lock()
	s.n = n + 1
	s.mu.Unlock()
}

// valued gives a session to a function that compares its times, and the
// candidates to one that calls a method of a range variable given them,
// under the lock.
func (s *signer) valued() {
	s.mu.Lock()
	s.same = keys.ValidSession(s.session)
	s.same = keys.ValidWindow(s.window)
	s.sum = len(keys.Values(s.cands))
	s.n++
	s.mu.Unlock()
}

// valuedRelocked lets go of the lock between the read and the write of n.
func (s *signer) valuedRelocked() {
	s.mu.Lock()
	n := s.n
	s.same = keys.ValidSession(s.session)
	s.sum = len(keys.Values(s.cands))
	s.same = keys.ValidWindow(s.window)
	s.mu.Unlock()
	s.mu.Lock()
	s.n = n + 1
	s.mu.Unlock()
}

func (s *signer) clobbered() { s.sum = len(keys.Clobbered(s.cands)) }

func (s *signer) rescan()   { s.n = keys.Rescan(s.cands) }
func (s *signer) shadowed() { s.n = keys.Shadowed(s.cands) }
func (s *signer) interned() { keys.Interned(s.counter) }

// The scan rows: the scenario calls each helper itself (see scanrows.go).
func (s *signer) scanDispatch() { keys.ScanDispatch(s.counter) }
func (s *signer) scanAppended() { keys.ScanAppended(s.counter) }
func (s *signer) scanNested()   { keys.ScanNested(s.nums) }
func (s *signer) scanSet()      { keys.ScanSet(s.counter) }
func (s *signer) scanCloned()   { keys.ScanCloned(s.bag.Items) }
func (s *signer) scanTail()     { keys.ScanTail(s.block) }
func (s *signer) scanGot()      { keys.ScanGot(s.counter) }
func (s *signer) scanUnnamed()  { keys.ScanUnnamed(s.batch) }
func (s *signer) scanAction()   { keys.ScanAction(s.bag.Items) }
func (s *signer) scanNew()      { keys.ScanNew(s.nums) }
func (s *signer) scanTodo()     { keys.ScanTodo(s.counter) }
func (s *signer) scanCopied()   { keys.ScanCopied(s.bag.Items) }
func (s *signer) scanPrint()    { keys.ScanPrint(s.block) }
func (s *signer) scanTrimmed()  { keys.ScanTrimmed(s.block) }
func (s *signer) scanGrow()     { keys.ScanGrow(s.block) }
func (s *signer) scanEach()     { keys.ScanEach(s.bag.Items) }
func (s *signer) scanKeyed()    { s.n = keys.ScanKeyed(s.counter) }

func (s *signer) scanHeader() {
	h := http.Header{}
	keys.ScanHeader(h)
	s.n = len(h)
}

func (s *signer) scanKept()     { keys.ScanKept(s.counter, nil) }
func (s *signer) scanKeptBump() { keys.ScanKeptBump(s.counter, nil) }

func (s *signer) scanCloneCount() { s.n = keys.ScanCloneCount(s.bag.Items) }
func (s *signer) scanCloneDrop()  { s.n = keys.ScanCloneDrop(s.bag.Items) }

// The clone rows: promoted methods and callbacks over a clone (see scanrows.go).
func (s *signer) scanPromoted()         { keys.ScanPromoted(s.bag.Items) }
func (s *signer) scanPromotedRange()    { keys.ScanPromotedRange(s.bag.Items) }
func (s *signer) scanPromotedAppend()   { keys.ScanPromotedAppend(s.bag.Items) }
func (s *signer) scanPromotedMap()      { keys.ScanPromotedMap(s.bag.Items) }
func (s *signer) scanPromotedVar()      { keys.ScanPromotedVar(s.bag.Items) }
func (s *signer) scanContainsFunc()     { _ = keys.ScanContainsFunc(s.bag.Items) }
func (s *signer) scanDeleteValue()      { keys.ScanDeleteValue(s.bag.Items) }
func (s *signer) scanDeleteKey()        { keys.ScanDeleteKey(s.bag.Items) }
func (s *signer) scanContainsClear()    { _ = keys.ScanContainsClear(s.bag.Items) }
func (s *signer) scanContainsAppended() { _ = keys.ScanContainsAppended(s.bag.Items) }
func (s *signer) scanContainsHelper()   { _ = keys.ScanContainsHelper(s.bag.Items) }
func (s *signer) scanContainsAssign()   { _ = keys.ScanContainsAssign(s.bag.Items) }
func (s *signer) scanContainsRead()     { _ = keys.ScanContainsRead(s.bag.Items) }

func (s *signer) scanTrim() { s.n = keys.ScanTrim(s.block) }
func (s *signer) scanHas() {
	v := url.Values{}
	s.found = keys.ScanHas(v)
}

func (s *signer) scanMarkThrough() { keys.ScanMarkThrough(s.batch) }
func (s *signer) scanMarkClone()   { keys.ScanMarkClone(s.batches) }
func (s *signer) scanSetThrough() {
	h := http.Header{}
	keys.ScanSetThrough(h)
	s.n = len(h)
}
func (s *signer) scanClearNested()  { keys.ScanClearNested(s.bag.Items) }
func (s *signer) scanTotalThrough() { s.n = keys.ScanTotalThrough(s.batch) }
func (s *signer) scanGetThrough() {
	h := http.Header{}
	_ = keys.ScanGetThrough(h)
	s.n = len(h)
}

func (s *signer) scanRawSet()       { keys.ScanRawSet(s.block) }
func (s *signer) scanResetThrough() { keys.ScanResetThrough(s.batch) }

func (s *signer) scanArrayClone()  { keys.ScanArrayClone(s.bag.Items) }
func (s *signer) scanArrayNested() { keys.ScanArrayNested(s.nums) }
func (s *signer) scanArrayDrop()   { s.n = keys.ScanArrayDrop(s.bag.Items) }

func (s *signer) scanCallbackResult() { keys.ScanCallbackResult(s.counter) }
func (s *signer) scanCallbackCount()  { s.n = keys.ScanCallbackCount(s.counter) }

func (s *signer) scanCopyPublish()   { keys.ScanCopyPublish(s.counter) }
func (s *signer) scanSendPublish()   { keys.ScanSendPublish(s.counter) }
func (s *signer) scanAppendPublish() { keys.ScanAppendPublish(s.counter) }
func (s *signer) scanCopyLocal()     { s.n = keys.ScanCopyLocal(s.counter) }
func (s *signer) scanSendLocal()     { s.n = keys.ScanSendLocal(s.counter) }

func (s *signer) scanCopyAliasPublish() { keys.ScanCopyAliasPublish(s.counter) }
func (s *signer) scanCopyScalars()      { keys.ScanCopyScalars(s.nums) }
func (s *signer) scanAppendFull()       { s.n = keys.ScanAppendFull(s.counter) }

func (s *signer) scanCopyPointers() { keys.ScanCopyPointers(s.counter) }
func (s *signer) scanAppendLoaded() { s.n = keys.ScanAppendLoaded(s.counter) }

func (s *signer) scanAliasBump()     { keys.ScanAliasBump(s.counter) }
func (s *signer) scanAliasCopyBump() { keys.ScanAliasCopyBump(s.counter) }
func (s *signer) scanAliasKeep()     { s.n = keys.ScanAliasKeep(s.counter) }

func (s *signer) scanAliasChainBump() { keys.ScanAliasChainBump(s.counter) }
func (s *signer) scanAliasArrayBump() { keys.ScanAliasArrayBump(s.counter) }
func (s *signer) scanAliasArrayKeep() { s.n = keys.ScanAliasArrayKeep(s.counter) }

func (s *signer) scanAliasSibling() { s.n = keys.ScanAliasSibling(s.counter) }
