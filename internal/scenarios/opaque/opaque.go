// Package opaque holds the fixtures for values a scenario check holds
// whole, for len, min and max, and for package variables.
package opaque

import (
	"go.kenn.io/go2tla/internal/scenarios/opaque/other"

	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/netip"
	"os"
	"sync"
)

// ID is held whole, as a uuid.UUID is.
type ID [16]byte

var (
	errTaken = errors.New("taken")
	limit    = 2
	nobody   ID
	first, _ = ID{1}, 0
	homeAddr netip.Addr
)

type registry struct {
	mu      sync.Mutex
	owners  map[ID]string
	pairs   map[pair]int
	reading other.Reading
	won     int
	text    string
	same    bool
	n       int
}

func fresh() *registry { return &registry{owners: map[ID]string{}} }

// claim gives id to who, unless someone has it.
func (r *registry) claim(id ID, who string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.owners[id]; ok {
		return errTaken
	}
	r.owners[id] = who
	r.won++
	return nil
}

func (r *registry) claimOne() { r.report(r.claim(ID{1}, "a")) }
func (r *registry) claimTwo() { r.report(r.claim(ID{2}, "b")) }
func (r *registry) claimOneAgain() {
	r.report(r.claim(ID{0: 1}, "b"))
}

func (r *registry) report(err error) {
	if err == errTaken {
		r.mu.Lock()
		r.text = err.Error()
		r.mu.Unlock()
	}
}

// compare checks what the model holds whole compares as Go does.
func (r *registry) compare() {
	var addr, homeAddr netip.Addr
	var nobody ID
	first := ID{1}
	r.same = ID{} == nobody && ID{0} == nobody && ID{1} != ID{2} && addr == homeAddr && errTaken != io.EOF && first == ID{1}
	name := "abcd"
	r.n = len(name)*100 + min(limit, 5, 1)*10 + max(1, limit, 7)
}

// field reads a field of another package's struct with a field the model
// does not hold.
func (r *registry) field() {
	r.reading.Name = "a"
	r.text = r.reading.Name
}

var (
	paired, _ = pair2()
	config    settings
	mixed     = [1]float64{0}
	chosen    = 3
)

type settings struct{ n int }

func pair2() (int, int) { return 1, 2 }

func init() {
	config.n = 7
	chosen = 4
}

func (r *registry) readPaired() { r.n = paired }
func (r *registry) readConfig() { r.n = config.n }
func (r *registry) readChosen() { r.n = chosen }
func (r *registry) readEOF() {
	r.same = os.ErrNotExist == fs.ErrNotExist && io.EOF != io.ErrUnexpectedEOF
}
func (r *registry) readMixed()   { r.same = mixed == [1]float64{0} }
func (r *registry) pointToAddr() { var p *netip.Addr; r.same = p == nil }

// pair keys a map: a struct of values the model holds.
type pair struct {
	id  ID
	who string
}

// count counts a pair under the lock, and keeps how often it saw it.
func (r *registry) count(p pair) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.pairs == nil {
		r.pairs = map[pair]int{}
	}
	r.pairs[p]++
	r.won = r.pairs[p]
}

func (r *registry) countA()      { r.count(pair{ID{1}, "a"}) }
func (r *registry) countAAgain() { r.count(pair{id: ID{1}, who: "a"}) }
func (r *registry) countB()      { r.count(pair{ID{1}, "b"}) }

// count has a method that changes it in place.
type count int

func (c *count) set() { *c = 7 }

var counted count = 2

func (r *registry) readCounted() { r.n = int(counted) }

// invalidBytes keeps bytes that are not UTF-8.
func (r *registry) invalidBytes() { r.text = "\xff" }

// accentedFormat formats text outside ASCII, as a message may hold.
func (r *registry) accentedFormat() {
	r.text = fmt.Sprintf("é %d", 1)
}
