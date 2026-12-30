// Package funcfields holds the fixtures for a call of a function that
// another package of the module holds in a field of a value the scenario
// shares.
package funcfields

import (
	"sync"

	"go.kenn.io/go2tla/internal/scenarios/funcfields/atomicbump"
	"go.kenn.io/go2tla/internal/scenarios/funcfields/files"
	"go.kenn.io/go2tla/internal/scenarios/funcfields/ordered"
	"go.kenn.io/go2tla/internal/scenarios/funcfields/pkgread"
	"go.kenn.io/go2tla/internal/scenarios/funcfields/stores"
	"go.kenn.io/go2tla/internal/scenarios/funcfields/stores/arguments"
)

type box struct {
	mu            sync.Mutex
	files         files.Store
	ordered       ordered.Store
	tally         stores.Tally
	hook          stores.Hook
	address       stores.Address
	wiped         stores.Wiped
	copied        stores.Copied
	captured      stores.Captured
	capturedValue stores.CapturedValue
	variadic      stores.Variadic
	elided        stores.Elided
	atomics       stores.Atomics
	reflected     stores.Reflected
	global        stores.Global
	pointer       stores.Pointer
	helper        stores.Helper
	bufferWrite   stores.BufferWrite
	pread         pkgread.Store
	getter        stores.Getter
	mapRunes      stores.MapRunes
	literalSink   stores.LiteralSink
	filled        stores.Filled
	bufferWrap    stores.BufferWrap
	zeroSink      stores.ZeroSink
	writer        arguments.Writer
	exit          stores.Exit
	tuple         arguments.Tuple
	pointerSink   stores.PointerSink
	error         arguments.Error
	library       arguments.Library
	array         stores.Array
	unset         stores.Unset
	guarded       stores.Guarded
	generic       stores.Generic
	byValue       stores.ByValue
	exported      stores.Exported
	nilWriter     stores.NilWriter
	ctr           *atomicbump.Counter
	ready         bool
	n             int
}

func fresh() *box {
	return &box{
		files:         files.New("d"),
		ordered:       ordered.New(),
		tally:         stores.NewTally(),
		hook:          stores.QuietHook(),
		address:       stores.NewAddress(),
		wiped:         stores.NewWiped(),
		copied:        stores.NewCopied(),
		captured:      stores.NewCaptured(),
		capturedValue: stores.NewCapturedValue(),
		variadic:      stores.NewVariadic(),
		elided:        stores.NewElided(),
		atomics:       stores.NewAtomics(),
		reflected:     stores.NewReflected(),
		global:        stores.NewGlobal(),
		pointer:       stores.NewPointer(),
		helper:        stores.NewHelper(),
		bufferWrite:   stores.NewBufferWrite(),
		pread:         pkgread.New(),
		getter:        stores.NewGetter(),
		mapRunes:      stores.NewMapRunes(),
		literalSink:   stores.NewLiteralSink(),
		filled:        stores.NewFilled(),
		bufferWrap:    stores.NewBufferWrap(),
		zeroSink:      stores.NewZeroSink(),
		writer:        arguments.NewWriter(),
		exit:          stores.NewExit(),
		tuple:         arguments.NewTuple(),
		pointerSink:   stores.NewPointerSink(),
		error:         arguments.NewError(),
		library:       arguments.NewLibrary(),
		array:         stores.NewArray(),
		unset:         stores.NewUnset(),
		guarded:       stores.NewGuarded(),
		generic:       stores.NewGeneric(),
		byValue:       stores.NewByValue(),
		exported:      stores.NewExported(),
		nilWriter:     stores.NewNilWriter(),
		ctr:           &atomicbump.Counter{},
	}
}

func (b *box) saveFiles() {
	b.mu.Lock()
	_ = files.Persist(b.files)
	b.n++
	b.mu.Unlock()
}

// saveFilesRelocked lets go of the lock between reading the count and
// writing it back.
func (b *box) saveFilesRelocked() {
	b.mu.Lock()
	n := b.n
	b.mu.Unlock()
	_ = files.Persist(b.files)
	b.mu.Lock()
	b.n = n + 1
	b.mu.Unlock()
}

func (b *box) saveOrdered() {
	b.mu.Lock()
	_ = ordered.Persist(b.ordered)
	b.n++
	b.mu.Unlock()
}

func (b *box) saveOrderedRelocked() {
	b.mu.Lock()
	n := b.n
	b.mu.Unlock()
	_ = ordered.Persist(b.ordered)
	b.mu.Lock()
	b.n = n + 1
	b.mu.Unlock()
}

func (b *box) savePkgreadCounted() {
	b.mu.Lock()
	_ = pkgread.Persist(b.pread)
	b.n++
	b.mu.Unlock()
}

func (b *box) savePkgreadRelocked() {
	b.mu.Lock()
	n := b.n
	b.mu.Unlock()
	_ = pkgread.Persist(b.pread)
	b.mu.Lock()
	b.n = n + 1
	b.mu.Unlock()
}

// bump gives a function of the module the box's counter, which it adds to
// through an atomic field.
func (b *box) bump() {
	b.mu.Lock()
	atomicbump.Bump(b.ctr)
	b.mu.Unlock()
}

// readReady gives a function of the module the box's counter, which it
// asks a method of its package whether it is open.
func (b *box) readReady() {
	b.mu.Lock()
	b.ready = atomicbump.Ready(b.ctr)
	b.n++
	b.mu.Unlock()
}

func (b *box) saveTally() {
	b.mu.Lock()
	_ = stores.SaveTally(b.tally)
	b.mu.Unlock()
}

// Each call must be refused during extraction, even under a lock as in
// saveTally. The Go checks call these methods sequentially on a fresh box.
func (b *box) saveHook()          { _ = stores.SaveHook(b.hook) }
func (b *box) saveAddress()       { _ = stores.SaveAddress(b.address) }
func (b *box) saveWiped()         { _ = stores.SaveWiped(b.wiped) }
func (b *box) saveCopied()        { _ = stores.SaveCopied(b.copied) }
func (b *box) saveCaptured()      { _ = stores.SaveCaptured(b.captured) }
func (b *box) saveCapturedValue() { _ = stores.SaveCapturedValue(b.capturedValue) }
func (b *box) saveVariadic()      { _ = stores.SaveVariadic(b.variadic) }
func (b *box) saveElided()        { _ = stores.SaveElided(b.elided) }
func (b *box) saveAtomics()       { _ = stores.SaveAtomics(b.atomics) }
func (b *box) saveReflected()     { _ = stores.SaveReflected(b.reflected) }

func (b *box) saveGlobal()      { _ = stores.SaveGlobal(b.global) }
func (b *box) savePointer()     { _ = stores.SavePointer(b.pointer) }
func (b *box) saveHelper()      { _ = stores.SaveHelper(b.helper) }
func (b *box) saveBufferWrite() { _ = stores.SaveBufferWrite(b.bufferWrite) }
func (b *box) saveGetter()      { _ = stores.SaveGetter(b.getter) }
func (b *box) saveMapRunes()    { _ = stores.SaveMapRunes(b.mapRunes) }
func (b *box) saveLiteralSink() { _ = stores.SaveLiteralSink(b.literalSink) }
func (b *box) saveFilled()      { _ = stores.SaveFilled(b.filled) }
func (b *box) saveBufferWrap()  { _ = stores.SaveBufferWrap(b.bufferWrap) }
func (b *box) saveZeroSink()    { _ = stores.SaveZeroSink(b.zeroSink) }

func (b *box) saveWriter()      { _ = arguments.SaveWriter(b.writer) }
func (b *box) saveExit()        { _ = stores.SaveExit(b.exit) }
func (b *box) saveTuple()       { _ = arguments.SaveTuple(b.tuple) }
func (b *box) savePointerSink() { _ = stores.SavePointerSink(b.pointerSink) }
func (b *box) saveError()       { _ = arguments.SaveError(b.error) }
func (b *box) saveLibrary()     { _ = arguments.SaveLibrary(b.library) }
func (b *box) saveArray()       { _ = stores.SaveArray(b.array) }
func (b *box) saveUnset()       { _ = stores.SaveUnset(b.unset) }
func (b *box) saveGuarded()     { _ = stores.SaveGuarded(b.guarded) }
func (b *box) saveGeneric()     { _ = stores.SaveGeneric(b.generic) }
func (b *box) saveByValue()     { _ = stores.SaveByValue(b.byValue) }
func (b *box) saveExported()    { _ = stores.SaveExported(b.exported) }
func (b *box) saveNilWriter()   { _ = stores.SaveNilWriter(b.nilWriter) }
