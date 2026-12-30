package lib

import (
	"encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"math"
	"time"
)

// Record is encoded by its fields alone, and leads to itself. NaN and a cycle
// have no encoding.
type Record struct {
	Name  string
	Score float64
	Nums  []int
	Data  []byte
	At    time.Time
	Raw   json.RawMessage
	By    map[string][]int
	Next  *Record
}

// Flat is a Record that does not.
type Flat struct {
	Score float64
	Nums  []int
	Data  []byte
	By    map[string][]int
}

// Open holds a value of any type.
type Open struct{ Any any }

var nan = math.NaN()

// ring is a cycle, which an encoder ends with an error that holds a part of it.
func ring(nums []int) *Record {
	r := &Record{Nums: nums}
	r.Next = r
	return r
}

// Shout is an error that changes its node when it is asked for its text. Each
// type after it gives one where an encoder, a decoder, a writer or a reader does.
type (
	Shout         struct{ Node *Node }
	ShoutJSON     struct{ Node *Node }
	ShoutJSONTo   struct{ Node *Node }
	ShoutText     struct{ Node *Node }
	ShoutAppend   struct{ Node *Node }
	ShoutFrom     struct{ Node *Node }
	ShoutFromText struct{ Node *Node }
	ShoutFromTo   struct{ Node *Node }
	ShoutWrite    struct{ Node *Node }
	ShoutRead     struct{ Node *Node }
	// ShoutIn gets the method from the type it embeds, and ShoutField has it in a
	// field. ShoutOn has more methods than that one.
	ShoutOn    struct{ *Node }
	ShoutIn    struct{ ShoutJSON }
	ShoutField struct {
		Name string
		In   *ShoutText
	}
)

func (s ShoutOn) MarshalJSON() ([]byte, error) { return nil, &Shout{s.Node} }

func (s *Shout) Error() string { s.Node.N++; return "shout" }

func (s ShoutJSON) MarshalJSON() ([]byte, error)                 { return nil, &Shout{s.Node} }
func (s *ShoutJSONTo) MarshalJSONTo(*jsontext.Encoder) error     { return &Shout{s.Node} }
func (s ShoutText) MarshalText() ([]byte, error)                 { return nil, &Shout{s.Node} }
func (s *ShoutAppend) AppendText([]byte) ([]byte, error)         { return nil, &Shout{s.Node} }
func (s *ShoutFrom) UnmarshalJSON([]byte) error                  { return &Shout{s.Node} }
func (s *ShoutFromText) UnmarshalText([]byte) error              { return &Shout{s.Node} }
func (s *ShoutFromTo) UnmarshalJSONFrom(*jsontext.Decoder) error { return &Shout{s.Node} }
func (s ShoutWrite) Write([]byte) (int, error)                   { return 0, &Shout{s.Node} }
func (s ShoutRead) Read([]byte) (int, error)                     { return 0, &Shout{s.Node} }

// textOf asks an error for its text, and numberIn changes the value that an
// encoder says it could not encode.
func textOf(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func numberIn(err error) {
	var u *json.UnsupportedValueError
	if errors.As(err, &u) && u.Value.IsValid() {
		if r, ok := u.Value.Interface().(*Record); ok {
			r.Nums[0]++
		}
	}
}

// ringError gives an error that holds a part of what a package variable leads to.
func ringError() error {
	_, err := json.Marshal(stateRing)
	return err
}

var stateRing *Record

// Tally is an error with no pointer in it, whose text changes package state.
type Tally int

func (Tally) Error() string { state.N++; return "tally" }

func putTally(e *jsonv2.SemanticError) { e.Err = Tally(1) }

func second[T any](_ T, err error) error { return err }

// zeroIn sets what v points to, where that is a T. Its own type does not name T.
func zeroIn[T any](v any) {
	if p, ok := v.(*T); ok {
		var none T
		*p = none
	}
}
