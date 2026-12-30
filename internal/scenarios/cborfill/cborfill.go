// Package cborfill holds the fixtures for a decoder of
// github.com/fxamacker/cbor/v2, a library outside the module, which the
// outside call policy fills as it fills json.Unmarshal.
package cborfill

import (
	"bytes"
	"sync"

	"github.com/fxamacker/cbor/v2"
)

// Reuse the same modes for each round trip.
var (
	encoder = newEncoder()
	decoder = newDecoder()
)

func newEncoder() cbor.EncMode {
	mode, err := cbor.EncOptions{}.EncMode()
	if err != nil {
		panic(err)
	}
	return mode
}

func newDecoder() cbor.DecMode {
	mode, err := cbor.DecOptions{}.DecMode()
	if err != nil {
		panic(err)
	}
	return mode
}

type store struct {
	mu   sync.Mutex
	data []byte
	n    int
	ok   bool
	held bool
	done bool
	keys int
}

func fresh() *store { return &store{data: []byte{0xa0}} }

// roundTrips passes the value filled by the decoder back to the encoder.
func roundTrips(data []byte) bool {
	var value any
	if decoder.Unmarshal(data, &value) != nil {
		return false
	}
	encoded, err := encoder.Marshal(value)
	return err == nil && bytes.Equal(encoded, data)
}

func (s *store) check() {
	s.mu.Lock()
	s.ok = roundTrips(s.data)
	s.n++
	s.done = true
	s.mu.Unlock()
}

// checkRelocked lets go of the lock between the read and the write of n.
func (s *store) checkRelocked() {
	s.mu.Lock()
	n := s.n
	s.ok = roundTrips(s.data)
	s.mu.Unlock()
	s.mu.Lock()
	s.n = n + 1
	s.done = true
	s.mu.Unlock()
}

// decodeShared decodes into an any the store's data was given to first,
// which may hold a pointer the decoder writes through.
func (s *store) decodeShared() {
	s.mu.Lock()
	var generic any = &s.n
	_ = decoder.Unmarshal(s.data, &generic)
	s.mu.Unlock()
}

// decode decodes the store's data into an any declared nil just before,
// and records whether it holds a value after.
func (s *store) decode() {
	s.mu.Lock()
	var generic any
	_ = decoder.Unmarshal(s.data, &generic)
	s.held = generic != nil
	s.done = true
	s.mu.Unlock()
}

// decodeCBOR forwards the destination through an interface.
func decodeCBOR(data []byte, dst any) error {
	return decoder.Unmarshal(data, dst)
}

// readColumns reports whether the row has column 1 and how many columns it has.
func readColumns(data []byte) (bool, int) {
	var columns map[uint64]any
	if decodeCBOR(data, &columns) != nil {
		return false, 0
	}
	_, present := columns[1]
	return present, len(columns)
}

// peek reads the columns under the lock and counts the call.
func (s *store) peek() {
	s.mu.Lock()
	s.held, s.keys = readColumns(s.data)
	s.n++
	s.done = true
	s.mu.Unlock()
}

// peekRelocked lets go of the lock between the read and the write of n.
func (s *store) peekRelocked() {
	s.mu.Lock()
	n := s.n
	s.held, s.keys = readColumns(s.data)
	s.mu.Unlock()
	s.mu.Lock()
	s.n = n + 1
	s.done = true
	s.mu.Unlock()
}

// mergeColumns decodes into a map that already holds an entry, which the
// decoder adds to rather than replaces.
func mergeColumns(data []byte) int {
	raw := map[uint64]any{7: "seven"}
	_ = decodeCBOR(data, &raw)
	return len(raw)
}

// merge decodes the store's data into a map that holds an entry already.
func (s *store) merge() {
	s.mu.Lock()
	s.keys = mergeColumns(s.data)
	s.done = true
	s.mu.Unlock()
}

// fillDirect decodes straight into a nil map of byte slices, given by
// address.
func fillDirect(data []byte) int {
	var raw map[string][]byte
	_ = decoder.Unmarshal(data, &raw)
	return len(raw)
}

// direct decodes the store's data straight into a nil map.
func (s *store) direct() {
	s.mu.Lock()
	s.keys = fillDirect(s.data)
	s.done = true
	s.mu.Unlock()
}

// fillExisting decodes straight into a map that holds no entry but is not
// nil, which other code may hold.
func fillExisting(data []byte) int {
	raw := map[string][]byte{}
	_ = decoder.Unmarshal(data, &raw)
	return len(raw)
}

func (s *store) existing() { s.keys = fillExisting(s.data) }

// entries decodes the store's data into a map declared nil just before,
// counts its entries, and records whether one holds a value.
func (s *store) entries() {
	s.mu.Lock()
	var raw map[uint64]any
	_ = decodeCBOR(s.data, &raw)
	s.keys = len(raw)
	for _, v := range raw {
		s.held = v != nil
	}
	s.done = true
	s.mu.Unlock()
}
