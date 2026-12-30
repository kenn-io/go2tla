package clockmix

import (
	"bytes"
	"encoding/gob"
	"encoding/json"
	"fmt"
	"strconv"
	"sync/atomic"
	"time"

	"go.kenn.io/go2tla/internal/scenarios/clockmix/lib"
)

// The programs of gen call these. Each moves a value some way, or has a library
// make one up.

func dur(d time.Duration) time.Duration { return d }
func num(n int64) int64                 { return n }

func parsed(text string) time.Duration { d, _ := time.ParseDuration(text); return d }
func number(text string) int64         { n, _ := strconv.Atoi(text); return int64(n) }

func sameTime(t time.Time) time.Time { held := []time.Time{t}; return held[0] }
func sameNumber(n int64) int64       { held := map[string]int64{"n": n}; return held["n"] }
func sameText(s string) string       { held := &state{note: s}; return held.note }
func inField(d time.Duration) time.Duration {
	held := key{d: d}
	copied := held
	return copied.d
}

func same(d time.Duration) time.Duration { p := &d; return *p }

func boxed(d time.Duration) time.Duration {
	var held any = d
	if v, ok := held.(time.Duration); ok {
		return v
	}
	return 0
}

func deferred(d time.Duration) (given time.Duration) {
	defer func() { given = d }()
	return 0
}

func swapped(n int64) int64 {
	var held atomic.Int64
	held.Store(n)
	held.CompareAndSwap(num(1000), num(1001))
	return held.Load()
}

func received(t time.Time) time.Time {
	c := make(chan time.Time, 1)
	c <- t
	given := <-c
	return given
}

type absolute interface{ Abs() time.Duration }
type counter interface{ Milliseconds() int64 }

func absOf(d time.Duration) time.Duration { var held absolute = d; return held.Abs() }
func counted(d time.Duration) int64       { var held counter = d; return held.Milliseconds() }
func stringOf(d time.Duration) string     { var held fmt.Stringer = d; return held.String() }
func printed(d time.Duration) string      { var held any = d; return fmt.Sprint(held) }

func monthOf(t time.Time) string      { var held fmt.Stringer = t.Month(); return held.String() }
func printedMonth(t time.Time) string { var held any = t.Month(); return fmt.Sprint(held) }

func inError(s string) string  { err := fmt.Errorf("%s", s); return fmt.Sprint(err) }
func inRecord(s string) string { held := struct{ all []string }{[]string{s}}; return fmt.Sprint(held) }
func inArray(s string) string  { return fmt.Sprintf("%v", [1]string{s}) }

func marshaled(s string) string {
	raw, _ := json.Marshal(struct{ S *string }{&s})
	return string(raw)
}

func isOne(d, of time.Duration) bool {
	switch d {
	case of, time.Second:
		return true
	}
	return false
}

func decodedTime(t time.Time, raw []byte) time.Time { _ = t.UnmarshalText(raw); return t }

func decodedSlice(raw []byte) []time.Duration {
	var all []time.Duration
	_ = json.Unmarshal(raw, &all)
	if len(all) == 0 {
		return []time.Duration{time.Minute}
	}
	return all
}

func decodedArray(raw []byte) [2]time.Duration {
	var all [2]time.Duration
	_ = json.Unmarshal(raw, &all)
	return all
}

func decodedPointer(raw []byte) *time.Duration {
	var d *time.Duration
	_ = json.Unmarshal(raw, &d)
	if d == nil {
		return new(time.Duration)
	}
	return d
}

func decodedAny(raw []byte) config {
	c := &config{}
	decode(raw, c)
	return *c
}

func decode(raw []byte, into any) { _ = json.Unmarshal(raw, into) }

func decodedMap(raw []byte) map[time.Duration]int64 {
	var m map[time.Duration]int64
	_ = json.Unmarshal(raw, &m)
	return m
}

// decodedPairs gives a map through a library, which holds what it was given.
func decodedPairs(d, e time.Duration) map[[2]time.Duration]int64 {
	var raw bytes.Buffer
	_ = gob.NewEncoder(&raw).Encode(map[[2]time.Duration]int64{{d, e}: 1})
	var m map[[2]time.Duration]int64
	_ = gob.NewDecoder(&raw).Decode(&m)
	return m
}

// held is a key that holds a duration in a struct, in an array, in a struct.
type held struct{ all [1]key }

// These have a library hide the number, or the text, behind an interface or an
// object.
func hidden(n int64) int64 {
	h := lib.Hold(n)
	if h.G == nil {
		return 0
	}
	return h.G.N()
}

func buried(n int64) int64 {
	d := lib.Bury(n)
	if d == nil || d.In.G == nil {
		return 0
	}
	return d.In.G.N()
}

func opened(n int64) int64 {
	g, err := lib.Open(n)
	if err != nil || g == nil {
		return 0
	}
	return g.N()
}

func complaint(n int64) string {
	if err := lib.Save(n); err != nil {
		return err.Error()
	}
	return ""
}

func within(n int64) int64 {
	held, _ := lib.With(n, "").Value(lib.Number{}).(int64)
	return held
}

func noted(note string) string {
	held, _ := lib.With(0, note).Value(lib.Note{}).(string)
	return held
}

func sealed(n int64) int64 {
	s := lib.Seal(n)
	if s == nil {
		return 0
	}
	return s.N()
}

func failure(text string) string {
	f := lib.Fail(text)
	if f.Err == nil {
		return ""
	}
	return f.Err.Error()
}

// The stubs of programs that have some, and what number and parsed give with
// them.
func stubNow() time.Time                      { return time.Unix(1000, 0) }
func stubAtoi(string) (int, error)            { return 1970, nil }
func stubParse(string) (time.Duration, error) { return 90 * time.Second, nil }
func stubUntil(t time.Time) time.Duration     { return t.Sub(stubNow()) }
func stubNumber(text string) int64            { n, _ := stubAtoi(text); return int64(n) }
func stubParsed(text string) time.Duration    { d, _ := stubParse(text); return d }

var stubs = map[string]any{"time.Now": stubNow, "strconv.Atoi": stubAtoi, "time.ParseDuration": stubParse}

func moment(t time.Time) string { return fmt.Sprintf("%d.%d", t.Unix(), t.Nanosecond()) }
