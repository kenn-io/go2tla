// Package rwmutex holds the fixtures for sync.RWMutex in a scenario check.
package rwmutex

import "sync"

type store struct {
	mu  sync.RWMutex
	log sync.Mutex
	n   int
}

// user marks what one caller is doing while it holds the store's lock.
type user struct {
	s       *store
	reading bool
	writing bool
	seen    int
	took    bool
}

func fresh() *store { return &store{} }

func newUser(s *store) *user { return &user{s: s} }

// pause is a step another caller can run beside: a call on another lock.
func (s *store) pause() {
	s.log.Lock()
	s.log.Unlock()
}

// read holds the lock to read, across a pause.
func (u *user) read() {
	u.s.mu.RLock()
	defer u.s.mu.RUnlock()
	u.reading = true
	u.s.pause()
	u.seen = u.s.n
	u.reading = false
}

// write holds the lock to write, across a pause.
func (u *user) write() {
	u.s.mu.Lock()
	defer u.s.mu.Unlock()
	u.writing = true
	u.s.pause()
	u.s.n++
	u.writing = false
}

// upgrade reads under the read lock and writes what it read under the
// write lock: two callers can both read 0.
func (u *user) upgrade() {
	u.s.mu.RLock()
	n := u.s.n
	u.s.mu.RUnlock()
	u.s.mu.Lock()
	defer u.s.mu.Unlock()
	u.s.n = n + 1
}

// readTwice takes the read lock again while it holds it. A writer that
// asks between the two waits for the first, and keeps the second out.
func (u *user) readTwice() {
	u.s.mu.RLock()
	defer u.s.mu.RUnlock()
	u.s.pause()
	u.s.mu.RLock()
	defer u.s.mu.RUnlock()
}

// tryRead takes the read lock if it can.
func (u *user) tryRead() {
	if u.s.mu.TryRLock() {
		u.took = true
		u.s.mu.RUnlock()
	}
}

func (u *user) unlockUnlocked() { u.s.mu.Unlock() }

func (u *user) runlockUnlocked() { u.s.mu.RUnlock() }

// The callers of the checks, each as a function of the store.
func (s *store) reader()      { newUser(s).read() }
func (s *store) writer()      { newUser(s).write() }
func (s *store) upgrader()    { newUser(s).upgrade() }
func (s *store) twiceReader() { newUser(s).readTwice() }
func (s *store) tryReader()   { newUser(s).tryRead() }
func (s *store) unlocker()    { newUser(s).unlockUnlocked() }
func (s *store) runlocker()   { newUser(s).runlockUnlocked() }
func (s *store) idle()        {}

// writeUnlocked marks itself writing without the lock: a reader can be in
// beside it.
func (u *user) writeUnlocked() {
	u.writing = true
	u.s.pause()
	u.s.n++
	u.writing = false
}

// tryWrite takes the write lock if it can, and holds it across a pause.
func (u *user) tryWrite() {
	if !u.s.mu.TryLock() {
		return
	}
	defer u.s.mu.Unlock()
	u.took = true
	u.writing = true
	u.s.pause()
	u.writing = false
}

// tryRead takes the read lock if it can, and holds it across a pause.
func (u *user) tryReadHeld() {
	if !u.s.mu.TryRLock() {
		return
	}
	defer u.s.mu.RUnlock()
	u.took = true
	u.reading = true
	u.s.pause()
	u.reading = false
}

func (s *store) unlockedWriter() { newUser(s).writeUnlocked() }
func (s *store) tryWriter()      { newUser(s).tryWrite() }
func (s *store) tryHeldReader()  { newUser(s).tryReadHeld() }

type pointerToLock struct{ mu *sync.RWMutex }

func freshPointer() *pointerToLock { return &pointerToLock{mu: &sync.RWMutex{}} }

func (p *pointerToLock) lock() { p.mu.Lock() }
