// Package helper is a package of the module that a scenario calls, whose
// functions call methods of library types on what they are given.
package helper

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"encoding/xml"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"
)

func output(w *bytes.Buffer)   { _ = w.WriteByte(7) }
func size(w *bytes.Buffer) int { return w.Len() }

// Forward writes a byte into a buffer built over b's bytes.
func Forward(b []byte) { output(bytes.NewBuffer(b[:0])) }

// Measure only asks the length of a buffer built over b's bytes.
func Measure(b []byte) { _ = size(bytes.NewBuffer(b[:0])) }

func authorize(req http.Request) { req.SetBasicAuth("a", "b") }

// Authorize sets basic auth on a copy of a request that shares h.
func Authorize(h http.Header) { authorize(http.Request{Header: h}) }

// Wrapped holds a writer behind an interface.
type Wrapped struct {
	Data []byte
	W    io.Writer
}

func unpack(p *Wrapped) *bytes.Buffer { return p.W.(*bytes.Buffer) }

// WithoutData writes through a buffer over b's bytes that a function of
// the package gives back from a struct holding it.
func WithoutData(b []byte) {
	p := &Wrapped{W: bytes.NewBuffer(b[:0])}
	w := unpack(p)
	_ = w.WriteByte(7)
}

// Stamped holds a time.
type Stamped struct{ At time.Time }

func stamp(s *Stamped) { _ = s.At.UnmarshalText([]byte("2020-01-01T00:00:00Z")) }

// Stamp sets the time of what it is given through a method with a pointer
// receiver.
func Stamp(s *Stamped) { stamp(s) }

// Pool holds a database handle, whose state the model does not follow.
type Pool struct {
	DB *sql.DB
	N  int
}

func open(p *Pool) int { return p.DB.Stats().OpenConnections }

// Open reads the handle's statistics, where there is one.
func Open(p *Pool) {
	if p.DB != nil {
		_ = open(p)
	}
}

// Local writes a byte into a buffer over b's bytes that it keeps in a
// variable of its own.
func Local(b []byte) {
	var w *bytes.Buffer = bytes.NewBuffer(b[:0])
	_ = w.WriteByte(7)
}

// Digest changes a digest of b, an array of its own.
func Digest(b []byte) int {
	sum := sha256.Sum256(b)
	sum[0]++
	return int(sum[1])
}

// CloneBytes changes a clone of b, which shares nothing with it.
func CloneBytes(b []byte) {
	c := bytes.Clone(b)
	if len(c) > 0 {
		c[0]++
	}
}

// Ping pings the handle, whose state the model does not follow.
func Ping(p *Pool) {
	if p.DB != nil {
		_ = p.DB.Ping()
	}
}

// Logged holds a logger.
type Logged struct {
	Logger *slog.Logger
	N      int
}

// Observe logs through the logger the state holds.
func Observe(s *Logged) {
	if s.Logger != nil {
		s.Logger.Info("x")
	}
}

// StampDirect sets the time of what it is given itself.
func StampDirect(s *Stamped) { _ = s.At.UnmarshalText([]byte("2020-01-01T00:00:00Z")) }

// Encoded writes through an encoder over a buffer over b's bytes.
func Encoded(b []byte) {
	enc := xml.NewEncoder(bytes.NewBuffer(b[:0]))
	_ = enc.Encode(1)
}

// Copied writes a reader's text into a buffer over b's bytes.
func Copied(b []byte) {
	r := strings.NewReader("x")
	_, _ = r.WriteTo(bytes.NewBuffer(b[:0]))
}

// Trimmed writes a byte through a buffer over a view of b that
// bytes.TrimSpace gives.
func Trimmed(b []byte) {
	dst := bytes.TrimSpace(b)
	w := bytes.NewBuffer(dst[:0])
	_ = w.WriteByte(7)
}

// TrimmedSlice writes a byte through a buffer over a view of b[:].
func TrimmedSlice(b []byte) {
	dst := bytes.TrimSpace(b[:])
	w := bytes.NewBuffer(dst[:0])
	_ = w.WriteByte(7)
}

// TrimmedLocal writes a byte through a buffer over a view of a local that
// holds b.
func TrimmedLocal(b []byte) {
	src := b
	dst := bytes.TrimSpace(src)
	w := bytes.NewBuffer(dst[:0])
	_ = w.WriteByte(7)
}

// MeasureTrimmed only asks the length of a buffer over a view of b.
func MeasureTrimmed(b []byte) {
	dst := bytes.TrimSpace(b)
	w := bytes.NewBuffer(dst)
	_ = w.Len()
}

// Proof holds keys.
type Proof struct{ Keys []string }

// Encode appends to the JSON of a copy of p, new bytes of its own.
func Encode(p Proof) string {
	v := p
	out, _ := json.Marshal(v)
	return string(append(out, '\n'))
}

// Split writes through a buffer over a part of b that bytes.Split gives.
func Split(b []byte) {
	src := bytes.TrimSpace(b)
	parts := bytes.Split(src, []byte{','})
	w := bytes.NewBuffer(parts[0][:0])
	_ = w.WriteByte(7)
}

// Grown writes through a buffer over b's array that slices.Grow gives.
func Grown(b []byte) {
	dst := slices.Grow(b[:0], 1)
	w := bytes.NewBuffer(dst)
	_ = w.WriteByte(7)
}

// Clipped writes through a buffer over a view of b that slices.Clip gives.
func Clipped(b []byte) {
	dst := bytes.TrimSpace(b)
	view := slices.Clip(dst)
	w := bytes.NewBuffer(view[:0])
	_ = w.WriteByte(7)
}

// Labelled holds a text beside a list.
type Labelled struct {
	Text  string
	Items []int
}

// Normalize sorts the words of a copy's text, a slice of its own.
func Normalize(c Labelled) []string {
	v := c
	words := strings.Fields(v.Text)
	words = append(words, "z")
	sort.Strings(words)
	return words
}

// Stamp2 embeds a pointer to a time, whose methods it brings along.
type Stamp2 struct{ *time.Time }

// Restamp sets the time a copy's embedded pointer points to.
func Restamp(s Stamp2) {
	v := s
	_ = v.UnmarshalText([]byte("2020-01-01T00:00:00Z"))
}

// Reset sets a copy of the time it is given, which shares nothing.
func Reset(t time.Time) {
	v := t
	_ = v.UnmarshalText([]byte("2020-01-01T00:00:00Z"))
}

// GrownExplicit writes through a buffer over b's array that slices.Grow,
// given its type argument, gives.
func GrownExplicit(b []byte) {
	dst := slices.Grow[[]byte](b[:0], 1)
	w := bytes.NewBuffer(dst)
	_ = w.WriteByte(7)
}

// Holder embeds a database handle.
type Holder struct {
	*sql.DB
	N int
}

// Stats reads the statistics of the handle it embeds.
func Stats(h *Holder) {
	if h.DB != nil {
		_ = h.Stats().OpenConnections
	}
}

// Decoded decodes the number b holds through a decoder of a reader of it.
func Decoded(b []byte) int {
	var n int
	_ = json.NewDecoder(bytes.NewReader(b)).Decode(&n)
	return n
}

// DecodedText decodes it through jsontext and encoding/json/v2, as a
// manifest parser does.
func DecodedText(b []byte) int {
	dec := jsontext.NewDecoder(bytes.NewReader(b))
	var n int
	_ = jsonv2.UnmarshalDecode(dec, &n)
	return n
}

// ReadOf reads all of a reader of b.
func ReadOf(b []byte) int {
	all, _ := io.ReadAll(bytes.NewReader(b))
	return len(all)
}

// BufferDecoded decodes through a buffer of b, whose methods may write it.
func BufferDecoded(b []byte) int {
	var n int
	_ = json.NewDecoder(bytes.NewBuffer(b)).Decode(&n)
	return n
}

// FilledFrom reads a reader of a string into b.
func FilledFrom(b []byte) { _, _ = io.ReadFull(strings.NewReader("7"), b) }

// DecodedLocal decodes the number b holds through a decoder of a reader
// of it, kept in a local.
func DecodedLocal(b []byte) int {
	dec := json.NewDecoder(bytes.NewReader(b))
	var n int
	_ = dec.Decode(&n)
	return n
}

// ReadFullOf reads a reader of b into a buffer of its own.
func ReadFullOf(b []byte) int {
	dst := make([]byte, 1)
	_, _ = io.ReadFull(bytes.NewReader(b), dst)
	return len(dst)
}

// Counting counts each read of it.
type Counting struct{ N int }

func (c *Counting) Read(p []byte) (int, error) { c.N++; return 0, io.EOF }

// Fallback reads all of the reader it is given, or of a reader of its
// own where it is given none.
func Fallback(r io.Reader) int {
	if r == nil {
		r = strings.NewReader("")
	}
	all, _ := io.ReadAll(r)
	return len(all)
}

// CSVOf reads the first record of a CSV reader of b.
func CSVOf(b []byte) int {
	rec, _ := csv.NewReader(bytes.NewReader(b)).Read()
	return len(rec)
}

// BufferedOf reads a byte of a buffered reader of b, kept in a local.
func BufferedOf(b []byte) int {
	r := bufio.NewReader(bytes.NewReader(b))
	c, _ := r.ReadByte()
	return int(c)
}
