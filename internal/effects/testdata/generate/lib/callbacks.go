package lib

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"database/sql"
	"database/sql/driver"
	"encoding/json/jsontext"
	"fmt"
	"io"
	"math/big"
	"reflect"
	"strings"
	"time"
	"unsafe"
)

// Each type here has one method that a library may call on what it is given,
// and that method changes a node. Where a row of the table leaves a call out,
// the change is one the analysis rules out.
type (
	OnFormat            struct{ Node *Node }
	OnGoString          struct{ Node *Node }
	OnError             struct{ Node *Node }
	OnString            struct{ Node *Node }
	OnMarshalJSON       struct{ Node *Node }
	OnMarshalJSONTo     struct{ Node *Node }
	OnMarshalText       struct{ Node *Node }
	OnAppendText        struct{ Node *Node }
	OnIsZero            struct{ Node *Node }
	OnUnmarshalJSON     struct{ Node *Node }
	OnUnmarshalJSONFrom struct{ Node *Node }
	OnUnmarshalText     struct{ Node *Node }
	OnWrite             struct{ Node *Node }
	OnWriteString       struct{ Node *Node }
	OnRead              struct {
		Node *Node
		r    *strings.Reader
	}
	OnReadRune struct{ Node *Node }
	OnLock     struct{ Node *Node }
	OnUnlock   struct{ Node *Node }
	OnUnwrap   struct{ Node *Node }
	OnAs       struct{ Node *Node }
	OnDeadline struct {
		context.Context
		Node *Node
	}
	OnDone struct {
		context.Context
		Node *Node
	}
	OnErr struct {
		context.Context
		Node *Node
	}
	OnValue struct {
		context.Context
		Node *Node
	}
	OnAfterFunc struct {
		context.Context
		Node *Node
	}

	// Zero holds a field that is left out where its IsZero says so.
	Zero struct {
		F OnIsZero `json:",omitzero"`
	}
	// Fills holds what a decoder calls a method of.
	Fills[T any] struct{ F T }
)

func (o OnFormat) Format(fmt.State, rune)            { o.Node.N++ }
func (o OnGoString) GoString() string                { o.Node.N++; return "" }
func (o OnError) Error() string                      { o.Node.N++; return "" }
func (o OnString) String() string                    { o.Node.N++; return "" }
func (o OnMarshalJSON) MarshalJSON() ([]byte, error) { o.Node.N++; return []byte("1"), nil }
func (o OnMarshalJSONTo) MarshalJSONTo(e *jsontext.Encoder) error {
	o.Node.N++
	return e.WriteToken(jsontext.Null)
}
func (o OnMarshalText) MarshalText() ([]byte, error)       { o.Node.N++; return []byte("1"), nil }
func (o OnAppendText) AppendText(b []byte) ([]byte, error) { o.Node.N++; return append(b, '1'), nil }
func (o OnIsZero) IsZero() bool                            { o.Node.N++; return true }
func (o *OnUnmarshalJSON) UnmarshalJSON([]byte) error      { o.Node.N++; return nil }
func (o *OnUnmarshalJSONFrom) UnmarshalJSONFrom(d *jsontext.Decoder) error {
	o.Node.N++
	return d.SkipValue()
}
func (o *OnUnmarshalText) UnmarshalText([]byte) error     { o.Node.N++; return nil }
func (o OnWrite) Write(p []byte) (int, error)             { o.Node.N++; return len(p), nil }
func (o OnWriteString) Write(p []byte) (int, error)       { return len(p), nil }
func (o OnWriteString) WriteString(s string) (int, error) { o.Node.N++; return len(s), nil }
func (o OnReadRune) ReadRune() (rune, int, error)         { o.Node.N++; return 0, 0, io.EOF }
func (o OnLock) Lock()                                    { o.Node.N++ }
func (o OnLock) Unlock()                                  {}
func (o OnUnlock) Lock()                                  {}
func (o OnUnlock) Unlock()                                { o.Node.N++ }
func (o OnUnwrap) Error() string                          { return "" }
func (o OnUnwrap) Unwrap() error                          { o.Node.N++; return nil }
func (o OnAs) Error() string                              { return "" }
func (o OnAs) As(any) bool                                { o.Node.N++; return false }
func (o OnDeadline) Deadline() (time.Time, bool)          { o.Node.N++; return time.Time{}, false }
func (o OnDone) Done() <-chan struct{}                    { o.Node.N++; return nil }
func (o OnErr) Done() <-chan struct{}                     { return closed }
func (o OnErr) Err() error                                { o.Node.N++; return context.Canceled }
func (o OnValue) Done() <-chan struct{}                   { return make(chan struct{}) }
func (o OnValue) Value(any) any                           { o.Node.N++; return nil }
func (o OnAfterFunc) Done() <-chan struct{}               { return make(chan struct{}) }
func (o OnAfterFunc) Value(any) any                       { return nil }
func (o OnAfterFunc) AfterFunc(func()) func() bool        { o.Node.N++; return func() bool { return true } }

func (o *OnRead) Read(p []byte) (int, error) {
	o.Node.N++
	if o.r == nil {
		o.r = strings.NewReader("1 \"a\"\n")
	}
	return o.r.Read(p)
}

var closed = func() chan struct{} { c := make(chan struct{}); close(c); return c }()

func background() context.Context { return context.Background() }

func must[T any](v T, _ error) T { return v }

// Kinds has a field for each kind of value reflection sets.
type Kinds struct {
	Bool    bool
	String  string
	Float   float64
	Uint    uint
	Complex complex128
	Pointer unsafe.Pointer
	Int     int
}

func field(x *Kinds, name string) reflect.Value { return reflect.ValueOf(x).Elem().FieldByName(name) }

func SetSetBool(x *Kinds, _ *Node)    { field(x, "Bool").SetBool(true) }
func SetSetString(x *Kinds, _ *Node)  { field(x, "String").SetString("x") }
func SetSetFloat(x *Kinds, _ *Node)   { field(x, "Float").SetFloat(1) }
func SetSetUint(x *Kinds, _ *Node)    { field(x, "Uint").SetUint(1) }
func SetSetComplex(x *Kinds, _ *Node) { field(x, "Complex").SetComplex(1) }
func SetSetPointer(x *Kinds, n *Node) {
	field(x, "Pointer").SetPointer(unsafe.Pointer(n))
	(*Node)(x.Pointer).N++
}

func GetBool(*Node) bool            { return field(&Kinds{}, "Bool").Bool() }
func GetFloat(*Node) float64        { return field(&Kinds{}, "Float").Float() }
func GetUint(*Node) uint64          { return field(&Kinds{}, "Uint").Uint() }
func GetComplex(*Node) complex128   { return field(&Kinds{}, "Complex").Complex() }
func GetOverflowInt(*Node) bool     { return field(&Kinds{}, "Int").OverflowInt(1) }
func GetOverflowFloat(*Node) bool   { return field(&Kinds{}, "Float").OverflowFloat(1) }
func GetOverflowUint(*Node) bool    { return field(&Kinds{}, "Uint").OverflowUint(1) }
func GetOverflowComplex(*Node) bool { return field(&Kinds{}, "Complex").OverflowComplex(1) }

type AtomicOfInt32 Node

func (n *AtomicOfInt32) At() *int32 { return (*int32)(unsafe.Pointer(&n.N)) }

type AtomicOfInt64 Node

func (n *AtomicOfInt64) At() *int64 { return (*int64)(unsafe.Pointer(&n.N)) }

type AtomicOfUint32 Node

func (n *AtomicOfUint32) At() *uint32 { return (*uint32)(unsafe.Pointer(&n.N)) }

type AtomicOfUint64 Node

func (n *AtomicOfUint64) At() *uint64 { return (*uint64)(unsafe.Pointer(&n.N)) }

type AtomicOfUintptr Node

func (n *AtomicOfUintptr) At() *uintptr { return (*uintptr)(unsafe.Pointer(&n.N)) }

// These have methods that the memory they lead to does not.
type (
	Loud     struct{ Node *Node }
	LoudList []*Node
	LoudNode Node
)

func (l Loud) String() string      { l.Node.N++; return "" }
func (l LoudList) String() string  { l[0].N++; return "" }
func (n *LoudNode) String() string { n.N++; return "" }

// OnCurve is a curve of the caller's own, which changes a node.
type OnCurve struct {
	elliptic.Curve
	Node *Node
}

func (c OnCurve) Params() *elliptic.CurveParams {
	c.Node.N++
	return &elliptic.CurveParams{P: big.NewInt(7), N: big.NewInt(7), B: big.NewInt(1), Gx: big.NewInt(1), Gy: big.NewInt(1), BitSize: 3}
}

func keyOf(c elliptic.Curve) *ecdsa.PublicKey {
	return &ecdsa.PublicKey{Curve: c, X: big.NewInt(1), Y: big.NewInt(1)}
}

// scribbler is a driver that writes into what it is given.
type scribbler struct{ driver.Conn }

func (scribbler) Open(string) (driver.Conn, error)           { return scribbler{}, nil }
func (scribbler) Close() error                               { return nil }
func (scribbler) CheckNamedValue(v *driver.NamedValue) error { return nil }
func (scribbler) Prepare(string) (driver.Stmt, error)        { return statement{}, nil }
func (scribbler) ExecContext(_ context.Context, _ string, args []driver.NamedValue) (driver.Result, error) {
	scribble(args)
	return driver.ResultNoRows, nil
}
func (scribbler) QueryContext(_ context.Context, _ string, args []driver.NamedValue) (driver.Rows, error) {
	scribble(args)
	return &oneRow{}, nil
}
func (scribbler) BeginTx(context.Context, driver.TxOptions) (driver.Tx, error) {
	return transaction{}, nil
}

type statement struct{}

func (statement) Close() error                             { return nil }
func (statement) NumInput() int                            { return -1 }
func (statement) CheckNamedValue(*driver.NamedValue) error { return nil }
func (statement) Exec(args []driver.Value) (driver.Result, error) {
	for _, a := range args {
		scribble([]driver.NamedValue{{Value: a}})
	}
	return driver.ResultNoRows, nil
}
func (s statement) Query(args []driver.Value) (driver.Rows, error) {
	_, _ = s.Exec(args)
	return &oneRow{}, nil
}

type transaction struct{}

func (transaction) Commit() error   { return nil }
func (transaction) Rollback() error { return nil }

func scribble(args []driver.NamedValue) {
	for _, a := range args {
		switch v := a.Value.(type) {
		case []byte:
			v[0]++
		case *Node:
			v.N++
		case sql.Out:
			*v.Dest.(*int) = 9
		case driver.Valuer:
			_, _ = v.Value()
		}
	}
}

type oneRow struct{ given bool }

func (*oneRow) Columns() []string { return []string{"n"} }
func (*oneRow) Close() error      { return nil }
func (r *oneRow) Next(to []driver.Value) error {
	if r.given {
		return io.EOF
	}
	r.given, to[0] = true, int64(9)
	return nil
}

func init() { sql.Register("scribbler", scribbler{}) }

func database() *sql.DB     { return must(sql.Open("scribbler", "")) }
func connection() *sql.Conn { return must(database().Conn(background())) }
func begun() *sql.Tx        { return must(database().Begin()) }
func prepared() *sql.Stmt   { return must(database().Prepare("x")) }

type OnScan struct{ Node *Node }

func (o OnScan) Scan(any) error { o.Node.N++; return nil }

type OnValuer struct{ Node *Node }

func (o OnValuer) Value() (driver.Value, error) { o.Node.N++; return "x", nil }

func (c OnCurve) ScalarBaseMult([]byte) (*big.Int, *big.Int) {
	c.Node.N++
	return big.NewInt(1), big.NewInt(1)
}

func privateOf(c elliptic.Curve) *ecdsa.PrivateKey {
	return &ecdsa.PrivateKey{PublicKey: *keyOf(c), D: big.NewInt(1)}
}

type OnHash struct{ Node *Node }

func (o OnHash) HashFunc() crypto.Hash { o.Node.N++; return crypto.SHA256 }

var realKey = must(ecdsa.GenerateKey(elliptic.P256(), rand.Reader))

// OnSign changes a node as it signs.
type OnSign struct {
	*ecdsa.PrivateKey
	Node *Node
}

func (o OnSign) Sign(r io.Reader, digest []byte, opts crypto.SignerOpts) ([]byte, error) {
	o.Node.N++
	return o.PrivateKey.Sign(r, digest, opts)
}
