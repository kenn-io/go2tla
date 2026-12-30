// Package fills holds the fixtures for the writers of the standard library
// that fill what they are given, which the outside call policy makes up.
package fills

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"

	"go.kenn.io/go2tla/internal/scenarios/outside/lib"
)

type config struct {
	Name string
	Port int
}

type store struct {
	conf   config
	target *config
	data   []byte
	names  []string
	reader io.Reader
	db     *sql.DB
	n      int
	ok     bool
	done   bool
}

func fresh() *store {
	return &store{data: []byte{'{', '}'}, reader: strings.NewReader("abcd"), target: &config{}}
}

// configured has a config set before the decode.
func configured() *store {
	s := fresh()
	s.conf = config{Name: "a", Port: 5}
	return s
}

// decode fills the store's config from JSON.
func (s *store) decode() {
	s.ok = json.Unmarshal(s.data, &s.conf) == nil
	s.done = true
}

// decodeLocal fills a local and copies one field of it.
func (s *store) decodeLocal() {
	var c config
	if err := json.Unmarshal(s.data, &c); err != nil {
		return
	}
	s.n = c.Port
	s.done = true
}

// decodeInto fills what a pointer points to.
func (s *store) decodeInto(into *config) {
	_ = json.NewDecoder(s.reader).Decode(into)
	s.done = true
}

func (s *store) decodeThrough() { s.decodeInto(s.target) }

// decodeNil gives the decoder a nil pointer, which it reports as an error.
func (s *store) decodeNil() {
	var none *config
	s.decodeInto(none)
}

// readAll fills a buffer from the reader.
func (s *store) readAll() {
	buf := make([]byte, 4)
	if _, err := io.ReadFull(s.reader, buf); err != nil {
		return
	}
	s.ok = buf[0] == buf[3]
	s.n = int(buf[0])
	s.done = true
}

// readTail fills all of a buffer but its first byte, which stays 7.
func (s *store) readTail() {
	buf := []byte{7, 0, 0}
	_, _ = io.ReadFull(s.reader, buf[1:])
	s.ok = buf[0] == 7
	s.done = true
}

// readWhole fills the whole buffer, its first byte too.
func (s *store) readWhole() {
	buf := []byte{7, 0, 0}
	_, _ = io.ReadFull(s.reader, buf)
	s.ok = buf[0] == 7
	s.done = true
}

// scan reads a number from text.
func (s *store) scan() {
	var n int
	_, _ = fmt.Sscan("12", &n)
	s.n = n
	s.done = true
}

// query reads a number from a row.
func (s *store) query() {
	db, err := sql.Open("driver", "dsn")
	if err != nil {
		return
	}
	var n int
	if err := db.QueryRow("SELECT 1").Scan(&n); err != nil {
		return
	}
	s.n = n
	s.done = true
}

// decodeMap fills a map of pointers, whose values the check cannot make
// up.
func (s *store) decodeMap() {
	var m map[string]*config
	_ = json.Unmarshal(s.data, &m)
}

// decodeAny fills what an any holds, which the check cannot tell.
func (s *store) decodeAny() {
	var v any = &s.conf
	_ = json.Unmarshal(s.data, v)
}

// counter is a reader of the package, which changes as it is read.
type counter struct{ reads int }

func (c *counter) Read(p []byte) (int, error) {
	c.reads++
	return len(p), nil
}

// readOwn reads from a reader of the package.
func (s *store) readOwn() {
	s.reader = &counter{}
	buf := make([]byte, 1)
	_, _ = io.ReadFull(s.reader, buf)
	s.done = true
}

// readOnce reads into a buffer through the reader's Read, a method of an
// interface that holds a reader of another package.
func (s *store) readOnce() {
	buf := make([]byte, 2)
	if _, err := s.reader.Read(buf); err != nil {
		return
	}
	s.ok = buf[0] == buf[1]
	s.n = int(buf[1])
	s.done = true
}

// reverse rearranges the store's bytes, which the policy does not make up.
func (s *store) reverse() { slices.Reverse(s.data) }

// scanAll scans into what a []any holds, which the check does not fill.
func (s *store) scanAll() {
	var n int
	args := []any{&n}
	_, _ = fmt.Sscan("1", args...)
}

// byValue is a reader of the package passed by value.
type byValue struct{ c *counter }

func (b byValue) Read(p []byte) (int, error) { return b.c.Read(p) }

// readValue reads from a reader of the package held in no interface.
func (s *store) readValue() {
	buf := make([]byte, 1)
	_, _ = io.ReadFull(byValue{&counter{}}, buf)
}

// readLimited reads from a reader of another package around one of the
// package.
func (s *store) readLimited() {
	s.reader = &io.LimitedReader{R: &counter{}, N: 1}
	buf := make([]byte, 1)
	_, _ = io.ReadFull(s.reader, buf)
	s.done = true
}

// drain gives the reader to a function of the module that reads it.
func (s *store) drain() { lib.ReadOne(s.reader) }

// readFresh reads into a buffer made for the call, which nothing else
// reads, in a loop that would run out of objects if each read made more.
func (s *store) readFresh() {
	for range 10 {
		_, _ = io.ReadFull(s.reader, make([]byte, 1))
	}
	s.done = true
}

// readAppended reads into the store's buffer through append, which keeps
// its array where it has room, so the read reaches what a holds.
func (s *store) readAppended() {
	s.data = make([]byte, 0, 1)
	a := append(s.data, 0)
	_, _ = io.ReadFull(s.reader, append(s.data, []byte{0}...))
	s.n = int(a[0])
	s.done = true
}

// wrapped is a reader of the package that gets its Read from the reader it
// embeds.
type wrapped struct{ io.Reader }

// readWrapped reads from a wrapper around a reader of the package.
func (s *store) readWrapped() {
	buf := make([]byte, 1)
	_, _ = io.ReadFull(wrapped{&counter{}}, buf)
}

// readAnonymous reads from a struct of no name that gets its Read from a
// reader of the package.
func (s *store) readAnonymous() {
	buf := make([]byte, 1)
	_, _ = io.ReadFull(struct{ *counter }{&counter{}}, buf)
}

// decodeList fills a slice through its address, declared nil just
// before, which has no array the decoder could write into.
func (s *store) decodeList() {
	var names []string
	_ = json.Unmarshal(s.data, &names)
	s.n = len(names)
	s.done = true
}

// decodeTrailing decodes into an any declared nil just before, as a
// check for trailing data does.
func (s *store) decodeTrailing() {
	var trailing any
	err := json.Unmarshal(s.data, &trailing)
	s.ok = err == nil && trailing != nil
	s.done = true
}

// decodeShared fills a slice through its address after the slice was
// given the store's names, whose array the decoder may write into.
func (s *store) decodeShared() {
	var names []string
	names = s.names
	_ = json.Unmarshal(s.data, &names)
	s.n = len(names)
}

// decodeLoop fills a slice declared before a loop, which holds what the
// last turn decoded where the next one runs.
func (s *store) decodeLoop() {
	var names []string
	for range 2 {
		_ = json.Unmarshal(s.data, &names)
	}
	s.n = len(names)
}

// decodeHeader decodes in a loop's condition, which runs again after the
// body gives the slice the store's names.
func (s *store) decodeHeader() {
	var names []string
	for json.Unmarshal(s.data, &names) == nil && s.n < 2 {
		names = s.names
		s.n++
	}
}

// decodeLabeled decodes in the condition of a labeled loop.
func (s *store) decodeLabeled() {
	var names []string
loop:
	for json.Unmarshal(s.data, &names) == nil && s.n < 2 {
		names = s.names
		s.n++
		continue loop
	}
}

// decodeDeferred decodes when it returns, after the slice is given the
// store's names.
func (s *store) decodeDeferred() {
	var names []string
	defer json.Unmarshal(s.data, &names)
	names = s.names
}

// decodeGrouped declares a pointer to the slice beside it, and gives the
// slice the store's names through it.
func (s *store) decodeGrouped() {
	var (
		names []string
		alias = &names
	)
	*alias = s.names
	_ = json.Unmarshal(s.data, &names)
}

// decodeCase fills a slice declared nil just before, in a case.
func (s *store) decodeCase() {
	switch {
	case s.data != nil:
		var names []string
		_ = json.Unmarshal(s.data, &names)
		s.n = len(names)
	}
	s.done = true
}

// decodeAliased decodes into a pointer that already points to a local,
// which json.Unmarshal writes through.
func (s *store) decodeAliased() {
	n := 0
	p := &n
	_ = json.Unmarshal(s.data, &p)
	s.n = n
	s.done = true
}
