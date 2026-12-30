package keys

import (
	"bytes"
	"strings"
)

// Log holds a buffer of bytes.
type Log struct{ Buf bytes.Buffer }

// Clobber passes the log on to a function that writes into the bytes its
// buffer gives back, which share the buffer's storage.
func Clobber(l *Log) { clobber(l) }

func clobber(l *Log) {
	p := l.Buf.Bytes()
	p[0] = 0
}

// ReadCopy reads from a reader of a string made from the bytes, a copy.
func ReadCopy(b []byte) int {
	n, _ := strings.NewReader(string(b)).Read(make([]byte, 1))
	return n
}
