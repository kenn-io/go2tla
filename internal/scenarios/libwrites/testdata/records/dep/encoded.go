package dep

import (
	"bytes"
	jsonv1 "encoding/json"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"time"
)

// Result has no method, and nothing in it can have one.
type Result struct {
	ID    string
	Tags  map[string]int
	At    time.Time
	Until *time.Time
	Raw   jsonv1.RawMessage
	Parts [][]string
	hook  func()
}

// Tree leads to itself, so an encoder of v1 can give a part of it back in its error.
type Tree struct {
	Tags map[string]int
	Kids []*Tree
}

func wrap(err error) error {
	if err != nil {
		return fmt.Errorf("encode: %w", err)
	}
	return nil
}

// Each of these encodes, decodes or prints, and puts the error in one of its own.
func SaveV1(r Result) error  { _, err := jsonv1.Marshal(r); return wrap(err) }
func SaveV2(r *Result) error { _, err := json.Marshal(r); return wrap(err) }
func SaveIndented(r Result) error {
	if _, err := jsonv1.MarshalIndent(r, "", " "); err != nil {
		return fmt.Errorf("encode: %w", err)
	}
	return nil
}
func SaveWith(r Result) error {
	_, err := json.Marshal(r, json.Deterministic(true), jsontext.WithIndent(" "))
	return wrap(wrap(err))
}
func SaveList(r Result) error { _, err := json.Marshal([]Result{r}); return wrap(err) }
func SaveTree(t *Tree) error  { _, err := jsonv1.Marshal(t); return wrap(err) }
func SaveText(r Result) string {
	if err := jsonv1.NewEncoder(io.Discard).Encode(r); err != nil {
		return err.Error()
	}
	return ""
}
func SaveTo(w io.Writer, r Result) error { return wrap(json.MarshalWrite(w, r)) }
func PrintTo(w io.Writer, r Result) error {
	_, err := fmt.Fprintln(w, r.Tags)
	return wrap(err)
}
func Load(b []byte) error {
	var r Result
	return wrap(jsonv1.NewDecoder(bytes.NewReader(b)).Decode(&r))
}

// Touchy counts in the result it is of when it is asked for its text.
type Touchy struct{ Tags map[string]int }

func (t *Touchy) Error() string { t.Tags["asked"]++; return "touchy" }

// Each of these gives a Touchy where it encodes or decodes itself, or writes.
type (
	ByJSON     struct{ Tags map[string]int }
	ByJSONTo   struct{ Tags map[string]int }
	ByText     struct{ Tags map[string]int }
	ByAppend   struct{ Tags map[string]int }
	ByWrite    struct{ Tags map[string]int }
	InField    struct{ In *ByText }
	ByEmbedded struct{ ByJSON }
	ByAny      struct{ Any any }
)

func (v ByJSON) MarshalJSON() ([]byte, error)             { return nil, &Touchy{v.Tags} }
func (v *ByJSONTo) MarshalJSONTo(*jsontext.Encoder) error { return &Touchy{v.Tags} }
func (v ByText) MarshalText() ([]byte, error)             { return nil, &Touchy{v.Tags} }
func (v *ByAppend) AppendText([]byte) ([]byte, error)     { return nil, &Touchy{v.Tags} }
func (v ByWrite) Write([]byte) (int, error)               { return 0, &Touchy{v.Tags} }

// Each of these does what one above does, with a value that has such a method, or
// may have.
func SaveByJSON(m map[string]int) error   { _, err := jsonv1.Marshal(ByJSON{m}); return wrap(err) }
func SaveByJSONTo(m map[string]int) error { _, err := json.Marshal(&ByJSONTo{m}); return wrap(err) }
func SaveByText(m map[string]int) error   { _, err := json.Marshal([]ByText{{m}}); return wrap(err) }
func SaveByAppend(m map[string]int) error { return wrap(json.MarshalWrite(io.Discard, &ByAppend{m})) }
func SaveByField(m map[string]int) error {
	_, err := json.Marshal(InField{&ByText{m}})
	return wrap(err)
}
func SaveByEmbedded(m map[string]int) error {
	return wrap(jsonv1.NewEncoder(io.Discard).Encode(ByEmbedded{ByJSON{m}}))
}
func SaveByAny(m map[string]int) error { _, err := json.Marshal(ByAny{ByJSON{m}}); return wrap(err) }
func SaveByOption(m map[string]int) error {
	fail := func(int) ([]byte, error) { return nil, &Touchy{m} }
	_, err := json.Marshal(1, json.WithMarshalers(json.MarshalFunc(fail)))
	return wrap(err)
}
func SaveByWrite(m map[string]int) error  { return wrap(json.MarshalWrite(ByWrite{m}, 1)) }
func PrintByWrite(m map[string]int) error { _, err := fmt.Fprint(ByWrite{m}, 1); return wrap(err) }

// These each encode a value of a type called payload before one of another type
// called payload. Only the second has a method.
func SaveLocalV1(m map[string]int) error {
	{
		type payload struct{ N int }
		if _, err := jsonv1.Marshal(payload{}); err != nil {
			return wrap(err)
		}
	}
	type payload struct{ V ByJSON }
	_, err := jsonv1.Marshal(payload{ByJSON{m}})
	return wrap(err)
}
func SaveLocalV2(m map[string]int) error {
	if err := plainPayload(); err != nil {
		return err
	}
	type payload struct{ V ByJSON }
	_, err := json.Marshal([]payload{{ByJSON{m}}})
	return wrap(err)
}
func plainPayload() error {
	type payload struct{ N int }
	_, err := json.Marshal([]payload{{}})
	return wrap(err)
}

// SaveEither encodes one of two values whose types are called payload.
func SaveEither(m map[string]int, plain bool) error {
	var v any
	if plain {
		type payload struct{ N int }
		v = payload{}
	} else {
		type payload struct{ V ByJSON }
		v = payload{ByJSON{m}}
	}
	_, err := json.Marshal(v)
	return wrap(err)
}

// SaveChanged puts an error of its own in the one it was given.
func SaveChanged(m map[string]int) error {
	_, err := json.Marshal(func() {})
	if e, ok := errors.AsType[*json.SemanticError](err); ok {
		e.Err = &Touchy{m}
	}
	return wrap(err)
}
