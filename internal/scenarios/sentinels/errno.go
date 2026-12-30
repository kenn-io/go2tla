//go:build linux

package sentinels

import (
	"errors"
	"io/fs"
	"syscall"
)

// errno compares a syscall.Errno in an error with others: on Linux
// EWOULDBLOCK is EAGAIN, and not ENOENT.
func (b *box) errno() {
	var err error = syscall.EWOULDBLOCK
	b.ok = errors.Is(err, syscall.EAGAIN) && !errors.Is(err, syscall.ENOENT) && err == syscall.EAGAIN
}

// errnoControl expects EWOULDBLOCK to be ENOENT.
func (b *box) errnoControl() {
	var err error = syscall.EWOULDBLOCK
	b.ok = errors.Is(err, syscall.ENOENT)
}

// busy asks whether a lock the system refused was taken, as a clone's
// lock does; the error is one the outside call policy makes up.
func (b *box) busy() {
	err := syscall.Flock(0, syscall.LOCK_EX|syscall.LOCK_NB)
	b.ok = errors.Is(err, syscall.EWOULDBLOCK)
}

// notExist asks whether ENOENT is fs.ErrNotExist, which Errno's own Is
// answers and the check does not run.
func (b *box) notExist() {
	var err error = syscall.ENOENT
	b.ok = errors.Is(err, fs.ErrNotExist)
}
