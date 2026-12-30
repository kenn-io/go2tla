// Package sealed holds the fixtures for values of another package whose
// fields no other package can name: a struct Go cannot compare, as a
// slog.Value, is held whole, and a pointer to a struct that embeds only an
// unexported field, as an *os.File, is held as a library object.
package sealed

import (
	"bytes"
	"encoding/json"
	"expvar"
	"io"
	"log/slog"
	"net/netip"
	"os"
	"strings"
	"sync"

	"go.kenn.io/go2tla/internal/scenarios/sealed/sib"
)

// code is a value of another package that Go cannot compare, which a
// constructor of its package gives.
var code = slog.StringValue("server")

// stats holds a lock, so a copy of it would copy the lock.
var stats expvar.Map

type box struct {
	mu    sync.Mutex
	table sib.Table
	out   *os.File
	buf   bytes.Buffer
	text  string
	n     int
	ok    bool
	done  bool
}

func fresh() *box { return &box{out: os.Stdout} }

// write writes to a file and reads the text of a code, under the lock.
func (b *box) write() {
	b.mu.Lock()
	_, err := b.out.WriteString("x")
	b.ok = err == nil
	b.text = strings.ToUpper(code.String())
	b.n++
	b.done = true
	b.mu.Unlock()
}

// writeRelocked lets go of the lock between the read and the write of n.
func (b *box) writeRelocked() {
	b.mu.Lock()
	n := b.n
	b.mu.Unlock()
	_, _ = b.out.WriteString("x")
	b.mu.Lock()
	b.n = n + 1
	b.mu.Unlock()
}

// count reads a package variable that holds a lock.
func (b *box) count() {
	b.mu.Lock()
	b.text = stats.String()
	b.mu.Unlock()
}

// cleared gives a table of the module, which keeps a map, to a function
// of the module that empties the map.
func (b *box) cleared() {
	b.mu.Lock()
	sib.Clear(b.table)
	b.mu.Unlock()
}

// encode gives the address of a buffer of its own, and of one the box
// holds, to a function of the package that writes a frame into it, under
// the lock.
func (b *box) encode() {
	b.mu.Lock()
	var buf bytes.Buffer
	b.ok = frame(&buf, "x") == nil
	b.ok = frame(&b.buf, "y") == nil
	b.text = buf.String()
	b.n++
	b.done = true
	b.mu.Unlock()
}

// encodeRelocked lets go of the lock between the read and the write of n.
func (b *box) encodeRelocked() {
	b.mu.Lock()
	n := b.n
	b.mu.Unlock()
	var buf bytes.Buffer
	_ = frame(&buf, "x")
	b.mu.Lock()
	b.n = n + 1
	b.mu.Unlock()
}

// frame writes text to w.
func frame(w io.Writer, text string) error {
	_, err := io.WriteString(w, text)
	return err
}

// holder holds a map of expvar, which holds a lock, so the check does
// not copy it whole.
type holder struct{ stats expvar.Map }

// encodeNil takes the address of the map of a nil holder, which stops the
// program.
func (b *box) encodeNil() {
	var h *holder
	count(&h.stats)
	b.done = true
}

// count reads nothing of the map it is given.
func count(*expvar.Map) {}

// encodeNilKept keeps the address of the map of a nil holder, which stops
// the program.
func (b *box) encodeNilKept() {
	var h *holder
	p := &h.stats
	b.ok = p != nil
	b.done = true
}

// parse decodes an address into a value held whole, through its address.
func (b *box) parse() {
	b.mu.Lock()
	var a netip.Addr
	_ = json.Unmarshal([]byte(`"192.0.2.1"`), &a)
	b.ok = a == netip.Addr{}
	b.done = true
	b.mu.Unlock()
}
