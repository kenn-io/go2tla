// Package printing holds the fixtures for the text fmt.Sprintf prints with
// the verbs %q, %x, %X, %c, %T and %p, and for values whose String or
// Error method fmt calls.
package printing

import (
	"errors"
	"fmt"
	"sync"

	"go.kenn.io/go2tla/internal/scenarios/printing/other"
)

var errTaken = errors.New("taken")

type box struct {
	mu   sync.Mutex
	text string
	ok   bool
	n    int
}

func fresh() *box { return &box{} }

// role is an enum whose String method the package declares.
type role int

const (
	daemon role = iota
	owner
)

func (r role) String() string {
	switch r {
	case daemon:
		return "daemon"
	case owner:
		return "owner"
	}
	return fmt.Sprintf("role(%d)", int(r))
}

// conn prints through a String method with a pointer receiver.
type conn struct{ name string }

func (c *conn) String() string { return "conn " + c.name }

// notFound prints through its Error method, which fmt calls before String.
type notFound struct{ key string }

func (e notFound) Error() string  { return e.key + " not found" }
func (e notFound) String() string { return "never" }

// level has a Format method, which fmt calls for every verb.
type level int

func (l level) Format(f fmt.State, verb rune) { fmt.Fprint(f, "level") }

type point struct{ x, y int }

// label is another name for string.
type label = string

func (b *box) quoted() {
	b.mu.Lock()
	b.text = fmt.Sprintf("name %q, tab %q", `a"b\c`, "x\ty")
	b.mu.Unlock()
}

func (b *box) hex() {
	b.mu.Lock()
	b.text = fmt.Sprintf("%x-%X-%x-%x", 255, 3054, 0, -26)
	b.mu.Unlock()
}

func (b *box) char() {
	b.mu.Lock()
	b.text = fmt.Sprintf("%c%c%c", 'o', 107, '~')
	b.mu.Unlock()
}

func (b *box) typeOf() {
	var v any = 3
	var none any
	b.mu.Lock()
	b.text = fmt.Sprintf("%T %T %T %T", v, b, none, owner)
	b.mu.Unlock()
}

// runtimeNames prints types as Go's runtime names them.
func (b *box) runtimeNames() {
	var c byte = 'a'
	b.mu.Lock()
	var err error = errTaken
	b.text = fmt.Sprintf("%T %T %T %T %T", c, label("x"), nil, err, owner)
	b.mu.Unlock()
}

// nilErrors prints a nil error with each verb.
func (b *box) nilErrors() {
	var none error
	b.mu.Lock()
	b.text = fmt.Sprintf("%s|%q|%v", none, none, none)
	b.mu.Unlock()
}

// errorfText prints an error of the package with Errorf, which calls its
// Error method.
func (b *box) errorfText() {
	err := fmt.Errorf("lookup: %v", notFound{key: "k"})
	b.mu.Lock()
	b.text = err.Error()
	b.mu.Unlock()
}

func (b *box) roleText() {
	r := owner
	b.mu.Lock()
	b.text = fmt.Sprintf("role %s, %v, %q, %d, %s", r, r, r, r, role(7))
	b.mu.Unlock()
}

// pick branches on the text fmt prints for a role, with Role given.
func (b *box) pick(r role) {
	b.mu.Lock()
	if fmt.Sprintf("%v", r) == "owner" {
		b.n = 1
	}
	b.mu.Unlock()
}

func (b *box) pickOwner()  { b.pick(owner) }
func (b *box) pickDaemon() { b.pick(daemon) }

func (b *box) connText() {
	c := &conn{name: "x"}
	b.mu.Lock()
	b.text = fmt.Sprintf("%v", c)
	b.mu.Unlock()
}

func (b *box) errorText() {
	var err error = errTaken
	var none error
	b.mu.Lock()
	b.text = fmt.Sprintf("%v; %s; %v", notFound{key: "k"}, err, none)
	b.mu.Unlock()
}

// madeUp prints values whose text the check does not read, a UUID whose
// String is of another package and an array of bytes, and branches on it.
func (b *box) madeUp() {
	id, sum := other.UUID{1}, [4]byte{1, 2}
	b.mu.Lock()
	b.ok = fmt.Sprintf("%s", id) == fmt.Sprintf("%x", sum)
	b.mu.Unlock()
}

func (b *box) pointers() {
	p, q := &conn{}, &conn{}
	var none *conn
	b.mu.Lock()
	b.ok = fmt.Sprintf("%p", p) == fmt.Sprintf("%p", p) && fmt.Sprintf("%p", p) != fmt.Sprintf("%p", q) && fmt.Sprintf("%p", none) == "0x0"
	b.mu.Unlock()
}

func (b *box) formatted()  { b.text = fmt.Sprintf("%v", level(1)) }
func (b *box) structText() { b.text = fmt.Sprintf("%v", point{1, 2}) }
func (b *box) hexText()    { b.text = fmt.Sprintf("%x", "ab") }
func (b *box) width() {
	b.n = 3
	b.text = fmt.Sprintf("chunk-%06d.frag.zst|%5d|%04x|%02X|%03d", b.n, -7, -10, 4095, 0)
}
func (b *box) precision() { b.text = fmt.Sprintf("%.2d", 3) }
func (b *box) textWidth() { b.text = fmt.Sprintf("%06x", "abc") }
func (b *box) arrayType() { b.text = fmt.Sprintf("%T", [2]int{}) }
func (b *box) nilConn() {
	var c *conn
	b.text = fmt.Sprintf("%v", c)
}
func (b *box) wideChar() { b.text = fmt.Sprintf("%c", 'é') }

// wrappedType branches on the name of the type an Errorf error holds.
func (b *box) wrappedType() {
	err := fmt.Errorf("b: %w", errTaken)
	b.mu.Lock()
	b.ok = fmt.Sprintf("%T", err) == "*fmt.wrapError"
	b.mu.Unlock()
}

// shortHash formats an array made from a slice too short for it.
func (b *box) shortHash() {
	var buf []byte
	b.mu.Lock()
	b.text = fmt.Sprintf("%x", [2]byte{buf[0], 1})
	b.mu.Unlock()
}
