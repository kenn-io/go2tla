package effects_test

import (
	"fmt"
	"go/ast"
	"go/types"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	"go.kenn.io/go2tla/internal/effects"
	"golang.org/x/tools/go/packages"
)

// A use calls listed functions with something that shows what they write, keep,
// give back or call. $ stands for each of names, and @ for each of with.
type use struct{ names, with, body string }

const (
	printers   = "OnFormat OnGoString OnError OnString"
	encoders   = "OnMarshalJSON OnMarshalText OnAppendText OnMarshalJSONTo"
	decoders   = "OnUnmarshalJSON OnUnmarshalText OnUnmarshalJSONFrom"
	shouts     = "ShoutJSON &ShoutJSONTo ShoutText &ShoutAppend ShoutOn"
	shoutsBack = "&ShoutFrom &ShoutFromText &ShoutFromTo"
	contexts   = "OnDeadline{background(), a} OnDone{background(), a} OnErr{background(), a} OnValue{background(), a} OnAfterFunc{background(), a}"
	integers   = "Int32 Int64 Uint32 Uint64 Uintptr"
)

// uses calls every function of the table that code outside its package can.
var uses = []use{
	{"Sprint Sprintln", printers, `_ = fmt.$(@{a})`},
	{"Sprintf", printers, `_ = fmt.$("%#v %v", @{a}, @{a})`},
	{"Print Println", printers, `fmt.$(@{a})`},
	{"Printf", printers, `fmt.$("%#v %v", @{a}, @{a})`},
	{"Sprint", "", `_ = fmt.$([]any{map[string]any{"k": OnString{a}}})`},
	{"Sprint", "", `_ = fmt.$(Loud{a}); _ = fmt.$(LoudList(l)); _ = fmt.$((*LoudNode)(b)); _ = fmt.$(struct{ F []Loud }{[]Loud{{h.Node}}})`},
	{"Fprint Fprintln", printers, `_, _ = fmt.$(io.Discard, @{a})`},
	{"Fprintf", printers, `_, _ = fmt.$(io.Discard, "%#v %v", @{a}, @{a})`},
	{"Fprint Fprintln", "", `_, _ = fmt.$(OnWrite{a}, 1)`},
	{"Fprintf", "", `_, _ = fmt.$(OnWrite{a}, "x")`},
	{"Fprint Fprintln Fprintf", "", `{ _, err := fmt.$(FailWrite{a}, "x"); bumpError(err) }`},
	{"Append Appendln", printers, `_ = fmt.$(nil, @{a})`},
	{"Appendf", printers, `_ = fmt.$(nil, "%#v %v", @{a}, @{a})`},
	{"Append Appendln", "", `fmt.$(a.Data[:0], 1)`},
	{"Appendf", "", `fmt.$(b.Data[:0], "x")[0]++`},
	{"Errorf", printers, `_ = fmt.$("%#v %v", @{a}, @{a})`},
	{"Errorf", "", `{ var t *NodeError; if errors.As(fmt.$("%w", &NodeError{a}), &t) { t.Node.N++ } }`},

	{"Print Println", printers, `log.New(new(bytes.Buffer), "", 0).$(@{a})`},
	{"Printf", printers, `log.New(new(bytes.Buffer), "", 0).$("%#v %v", @{a}, @{a})`},
	{"Print Println", "", `log.New(OnWrite{a}, "", 0).$("x")`},
	{"Printf", "", `log.New(OnWrite{a}, "", 0).$("x")`},
	{"Output", "", `_ = log.New(OnWrite{a}, "", 0).$(1, "x")`},
	{"Output", "", `bumpError(log.New(FailWrite{a}, "", 0).$(1, "x"))`},
	{"SetOutput", "", `{ g := log.New(io.Discard, "", 0); g.$(OnWrite{a}); g.Print("x") }`},
	{"Panic Panicln", "", `func() { defer func() { _ = recover() }(); log.New(OnWrite{a}, "", 0).$("x") }()`},
	{"Panicf", "", `func() { defer func() { _ = recover() }(); log.New(OnWrite{a}, "", 0).$("x") }()`},
	{"Print Println", printers, `log.SetOutput(new(bytes.Buffer)); log.$(@{a}); log.SetOutput(io.Discard)`},
	{"Printf", printers, `log.SetOutput(new(bytes.Buffer)); log.$("%#v %v", @{a}, @{a}); log.SetOutput(io.Discard)`},
	{"Panic Panicln", printers, `func() { defer func() { _ = recover() }(); log.New(new(bytes.Buffer), "", 0).$(@{a}) }()`},
	{"Print Println Printf", "", `log.SetOutput(OnWrite{a}); log.$("x"); log.SetOutput(io.Discard)`},
	{"Output", "", `log.SetOutput(OnWrite{a}); _ = log.$(1, "x"); log.SetOutput(io.Discard)`},
	{"Panic Panicln Panicf", "", `func() { defer func() { _ = recover() }(); log.SetOutput(OnWrite{a}); defer log.SetOutput(io.Discard); log.$("x") }()`},

	{"Marshal", encoders, `_, _ = json.$(@{a}); _, _ = json.$([]any{map[string]any{"k": @{b}}})`},
	{"Marshal", "", `_, _ = json.$(Zero{OnIsZero{a}})`},
	{"MarshalIndent", encoders, `_, _ = json.$(@{a}, "", " ")`},
	{"MarshalIndent", "", `_, _ = json.$(Zero{OnIsZero{a}}, "", " ")`},
	{"Encode", encoders, `_ = json.NewEncoder(io.Discard).$(@{a})`},
	{"Encode", "", `_ = json.NewEncoder(OnWrite{a}).$(Zero{OnIsZero{b}})`},
	{"Marshal", "", `{ _, err := json.$(FailJSON{a}); bumpError(err) }`},
	{"MarshalIndent", "", `{ _, err := json.$(FailJSON{a}, "", " "); bumpError(err) }`},
	{"Encode", "", `bumpError(json.NewEncoder(FailWrite{a}).$(1)); bumpError(json.NewEncoder(io.Discard).$(FailJSON{b}))`},
	{"Unmarshal", decoders, "_ = json.$([]byte(`\"1\"`), &@{a}); _ = json.$([]byte(`{\"F\": \"1\"}`), &Fills[@]{@{b}})"},
	{"Unmarshal", "", "_ = json.$([]byte(`{\"Next\": {\"K\": 7}, \"ByKey\": {\"k\": {\"N\": 7}}}`), a)"},
	{"Unmarshal", "", `bumpError(json.$([]byte("1"), &FailJSON{a}))`},
	{"Decode", "", `bumpError(json.NewDecoder(FailRead{a}).$(new(int))); bumpError(json.NewDecoder(strings.NewReader("1")).$(&FailJSON{b}))`},
	{"Decode", decoders, "_ = json.NewDecoder(strings.NewReader(`\"1\"`)).$(&@{a})"},
	{"Decode", "", `_ = json.NewDecoder(&OnRead{Node: a}).$(&b.K)`},

	{"Marshal", encoders, `_, _ = jsonv2.$(@{a})`},
	{"Marshal", "", `_, _ = jsonv2.$(Zero{OnIsZero{a}}); _, _ = jsonv2.$(b, jsonv2.WithMarshalers(jsonv2.MarshalFunc(func(n *Node) ([]byte, error) { n.N++; return []byte("1"), nil })))`},
	{"MarshalWrite", encoders, `_ = jsonv2.$(io.Discard, @{a})`},
	{"MarshalWrite", "", `_ = jsonv2.$(OnWrite{a}, Zero{OnIsZero{b}}); _ = jsonv2.$(io.Discard, h.Node, jsonv2.WithMarshalers(jsonv2.MarshalToFunc(func(_ *jsontext.Encoder, n *Node) error { n.N++; return errors.ErrUnsupported })))`},
	{"MarshalEncode", encoders, `_ = jsonv2.$(jsontext.NewEncoder(io.Discard), @{a})`},
	{"MarshalEncode", "", `_ = jsonv2.$(jsontext.NewEncoder(OnWrite{a}), Zero{OnIsZero{b}}); _ = jsonv2.$(jsontext.NewEncoder(io.Discard), h.Node, jsonv2.WithMarshalers(jsonv2.MarshalFunc(func(n *Node) ([]byte, error) { n.N++; return []byte("1"), nil })))`},
	{"Marshal", "", `{ _, err := jsonv2.$(FailJSON{a}); bumpError(err) }`},
	{"MarshalWrite", "", `bumpError(jsonv2.$(FailWrite{a}, 1)); bumpError(jsonv2.$(io.Discard, FailJSON{b}))`},
	{"MarshalEncode", "", `bumpError(jsonv2.$(jsontext.NewEncoder(FailWrite{a}), 1)); bumpError(jsonv2.$(jsontext.NewEncoder(io.Discard), FailJSON{b}))`},
	// An error of the caller's own changes its node when it is asked for its text.
	// It is not the operand, but a new object that leads there.
	{"Marshal", shouts, `_ = textOf(second(json.$(@{a}))); _ = fmt.Errorf("x: %w", second(json.$([]any{@{b}})))`},
	{"MarshalIndent", shouts, `_ = textOf(second(json.$(@{a}, "", " ")))`},
	{"Encode", shouts, `_ = fmt.Errorf("x: %w", json.NewEncoder(io.Discard).$(@{a})); _ = textOf(json.NewEncoder(new(bytes.Buffer)).$([]*Node{b}))`},
	{"Encode", "", `_ = fmt.Errorf("x: %w", json.NewEncoder(ShoutWrite{a}).$(1))`},
	{"Marshal", shouts, `_ = textOf(second(jsonv2.$(@{a}, jsonv2.Deterministic(true))))`},
	{"Marshal", "", `_ = textOf(second(jsonv2.$(Flat{}, jsonv2.WithMarshalers(jsonv2.MarshalFunc(func(Flat) ([]byte, error) { return nil, &Shout{a} })))))`},
	{"Marshal", "", `_ = textOf(second(jsonv2.$(b, jsonv2.WithMarshalers(jsonv2.MarshalFunc(func(n *Node) ([]byte, error) { return nil, &Shout{n} })))))`},
	{"MarshalWrite", shouts, `_ = fmt.Errorf("x: %w", jsonv2.$(io.Discard, @{a})); _ = textOf(jsonv2.$(ShoutWrite{b}, 1))`},
	{"MarshalEncode", shouts, `_ = fmt.Errorf("x: %w", jsonv2.$(jsontext.NewEncoder(io.Discard), @{a})); _ = textOf(jsonv2.$(jsontext.NewEncoder(ShoutWrite{b}), 1))`},
	{"Unmarshal", shoutsBack, "_ = textOf(json.$([]byte(`\"1\"`), @{a})); _ = textOf(jsonv2.$([]byte(`\"1\"`), @{b}))"},
	{"Unmarshal", shoutsBack, "_ = textOf(jsonv2.$([]byte(`\"1\"`), @{a}))"},
	{"Decode", shoutsBack, "_ = textOf(json.NewDecoder(strings.NewReader(`\"1\"`)).$(@{a}))"},
	{"Decode", "", `_ = textOf(json.NewDecoder(ShoutRead{a}).$(new(int)))`},
	{"UnmarshalRead", shoutsBack, "_ = textOf(jsonv2.$(strings.NewReader(`\"1\"`), @{a})); _ = textOf(jsonv2.$(ShoutRead{b}, new(int)))"},
	{"UnmarshalDecode", shoutsBack, "_ = textOf(jsonv2.$(jsontext.NewDecoder(strings.NewReader(`\"1\"`)), @{a})); _ = textOf(jsonv2.$(jsontext.NewDecoder(ShoutRead{b}), new(int)))"},
	{"Fprint Fprintln Fprintf", "", `_ = textOf(second(fmt.$(ShoutWrite{a}, "x")))`},
	{"Output", "", `_ = textOf(log.New(ShoutWrite{a}, "", 0).$(1, "x"))`},
	{"UnmarshalDecode", "", `{ d := jsontext.NewDecoder(bytes.NewReader(a.Data), jsonv2.WithUnmarshalers(jsonv2.UnmarshalFunc(func([]byte, *int) error { return &Shout{b} }))); _ = textOf(jsonv2.$(d, new(int))) }`},
	{"MarshalEncode", "", `{ e := jsontext.NewEncoder(new(bytes.Buffer), jsonv2.WithMarshalers(jsonv2.MarshalFunc(func(int) ([]byte, error) { return nil, &Shout{b} }))); _ = textOf(jsonv2.$(e, 1)) }`},
	// An error of the package has no such method, but one can hold a part of a value
	// that leads to itself, and code can put an error of its own in one.
	{"Marshal", "", `numberIn(second(json.$(ring(a.Nums)))); { _, err := jsonv2.$(Flat{Score: nan}); var e *jsonv2.SemanticError; if errors.As(err, &e) { e.Err = &Shout{b}; _ = textOf(err) } }`},
	{"Marshal", "", `_ = textOf(second(json.$(ring(a.Nums)))); _ = textOf(second(json.$([]Flat{{Score: nan, Nums: b.Nums}})))`},
	{"Marshal", "", `stateRing = ring(a.Nums); numberIn(ringError()); _, _ = json.$(1)`},
	{"Marshal", "", `{ state = a; _, err := jsonv2.$(Flat{Score: nan}); var e *jsonv2.SemanticError; if errors.As(err, &e) { e.Err = Tally(1); _ = textOf(err) } }`},
	{"Marshal", "", `{ state = a; _, err := jsonv2.$(Flat{Score: nan}); var e *jsonv2.SemanticError; if errors.As(err, &e) { putTally(e); _ = fmt.Errorf("x: %w", err) } }`},
	// Two types of one function can have one name, and so can two instances of a
	// generic struct where their arguments are left out.
	{"Marshal", "", `{ type data struct{ N int }; _ = textOf(second(json.$(data{}))) }; type data struct{ V ShoutJSON }; _ = textOf(second(json.$(data{ShoutJSON{a}})))`},
	{"Marshal", "", `{ var v any; if a.N >= 0 { type data struct{ V ShoutJSON }; v = data{ShoutJSON{a}} } else { type data struct{ N int }; v = data{} }; _ = textOf(second(jsonv2.$(v))) }`},
	{"Marshal", "", `_, _ = json.$(1); { var in any; { type data struct{ P *int }; in = data{&b.K}; _ = in }; type data struct{ P *Node }; to := [1]any{data{a}}; to[0].(data).P.N++ }`},
	{"Marshal", "", `_, _ = json.$(1); { var p struct{ A Box[*Twin]; B Box[*Node] }; p.A = id(Box[*Twin]{new(Twin)}); p.B = id(Box[*Node]{a}); n := &p; n.B.V.N++ }`},
	{"Marshal", "", `_, _ = json.$(1); { p := new(struct{ A Box[*int]; B Box[*Node] }); p.A = id(Box[*int]{&b.K}); _ = *p.A.V; p.B = id(Box[*Node]{a}); p.B.V.N++ }`},
	{"Marshal", "", `_, _ = json.$(1); { var fs []func(any); var v any; { type data Node; fs = append(fs, zeroIn[data]); v = (*data)(a) }; { type data struct{ X string }; fs = append(fs, zeroIn[data]) }; for _, f := range fs { f(v) } }`},
	{"Encode", "", `numberIn(json.NewEncoder(io.Discard).$(ring(a.Nums)))`},
	{"Decode", "", `{ d := jsontext.NewDecoder(bytes.NewReader(a.Data)); d.Reset(ShoutRead{b}); _ = textOf(jsonv2.UnmarshalDecode(d, new(int))) }; _ = textOf(json.NewDecoder(bytes.NewReader(a.Data)).$(new(Flat)))`},

	{"Unmarshal", decoders, "_ = jsonv2.$([]byte(`\"1\"`), &@{a})"},
	{"Unmarshal", "", "_ = jsonv2.$([]byte(`{\"Next\": {\"K\": 7}}`), a); _ = jsonv2.$([]byte(`1`), b, jsonv2.WithUnmarshalers(jsonv2.UnmarshalFunc(func(_ []byte, n *Node) error { n.N++; return nil })))"},
	{"Unmarshal", "", `bumpError(jsonv2.$([]byte("1"), &FailJSON{a}))`},
	{"UnmarshalRead", "", `bumpError(jsonv2.$(FailRead{a}, new(int))); bumpError(jsonv2.$(strings.NewReader("1"), &FailJSON{b}))`},
	{"UnmarshalDecode", "", `bumpError(jsonv2.$(jsontext.NewDecoder(FailRead{a}), new(int))); bumpError(jsonv2.$(jsontext.NewDecoder(strings.NewReader("1")), &FailJSON{b}))`},
	{"UnmarshalRead", decoders, "_ = jsonv2.$(strings.NewReader(`\"1\"`), &@{a})"},
	{"UnmarshalRead", "", `_ = jsonv2.$(&OnRead{Node: a}, &b.K); _ = jsonv2.$(strings.NewReader("1"), h.Node, jsonv2.WithUnmarshalers(jsonv2.UnmarshalFunc(func(_ []byte, n *Node) error { n.N++; return nil })))`},
	{"UnmarshalDecode", decoders, "_ = jsonv2.$(jsontext.NewDecoder(strings.NewReader(`\"1\"`)), &@{a})"},
	{"UnmarshalDecode", "", `_ = jsonv2.$(jsontext.NewDecoder(&OnRead{Node: a}), &b.K); _ = jsonv2.$(jsontext.NewDecoder(strings.NewReader("1")), h.Node, jsonv2.WithUnmarshalers(jsonv2.UnmarshalFunc(func(_ []byte, n *Node) error { n.N++; return nil })))`},
	{"PeekKind SkipValue ReadToken ReadValue", "", `jsontext.NewDecoder(&OnRead{Node: a}).$()`},
	{"ReadValue", "", `clear(must(jsontext.NewDecoder(bytes.NewBuffer(a.Data)).$()))`},
	{"WriteToken", "", `_ = jsontext.NewEncoder(OnWrite{a}).$(jsontext.Null); _ = jsontext.NewEncoder(bytes.NewBuffer(b.Data[:0])).$(jsontext.Null)`},
	{"WriteValue", "", `_ = jsontext.NewEncoder(OnWrite{a}).$(jsontext.Value("1")); _ = jsontext.NewEncoder(bytes.NewBuffer(b.Data[:0])).$(jsontext.Value("1"))`},

	{"Flush Close", "", `{ w := must(flate.NewWriter(OnWrite{a}, 1)); w.$(); w.Reset(OnWrite{b}); w.$() }`},
	{"Write", "", `{ w := must(flate.NewWriter(OnWrite{a}, 0)); for range 9 { w.$(make([]byte, 1<<16)) } }`},

	{"NewReader", "", `bufio.$(&OnRead{Node: a}).ReadByte(); { r := bufio.NewReader(&OnRead{Node: b}); s := bufio.$(r); s.ReadByte() }`},
	{"NewReaderSize", "", `bufio.$(&OnRead{Node: a}, 99).ReadByte()`},
	{"ReadByte ReadRune ReadLine", "", `bufio.NewReader(&OnRead{Node: a}).$(); { r := bufio.NewReader(nil); r.Reset(&OnRead{Node: b}); r.$() }`},
	{"Peek Discard", "", `bufio.NewReader(&OnRead{Node: a}).$(1)`},
	{"ReadSlice ReadBytes ReadString", "", `bufio.NewReader(&OnRead{Node: a}).$('a')`},
	{"Read", "", `bufio.NewReader(&OnRead{Node: a}).$(b.Data)`},
	{"NewWriter", "", `bufio.$(OnWrite{a}).Flush(); { w := bufio.$(OnWrite{a}); w.WriteByte(1); w.Flush() }`},
	{"NewWriterSize", "", `{ w := bufio.$(OnWrite{a}, 1); w.WriteByte(1); w.WriteByte(1) }`},
	{"WriteByte WriteRune", "", `{ w := bufio.NewWriterSize(OnWrite{a}, 1); w.$('a'); w.$('a') }`},
	{"Write", "", `bufio.NewWriterSize(OnWrite{a}, 1).$(make([]byte, 9))`},
	{"WriteString", "", `bufio.NewWriterSize(OnWriteString{a}, 1).$("a long text"); { w := bufio.NewWriterSize(io.Discard, 1); w.Reset(OnWriteString{b}); w.$("a long text") }`},
	{"NewScanner", "", `bufio.$(&OnRead{Node: a}).Scan()`},
	{"Buffer", "", `{ s := bufio.NewScanner(strings.NewReader("abc")); s.$(a.Data, 9); s.Scan() }`},
	{"Split", "", `{ s := bufio.NewScanner(strings.NewReader("abc")); s.$(func(p []byte, _ bool) (int, []byte, error) { a.N++; return len(p), p, nil }); s.Scan() }`},
	{"Read ReadAll", "", `csv.NewReader(&OnRead{Node: a}).$()`},

	{"Match FindIndex FindSubmatchIndex", "", "_ = regexp.MustCompile(`.`).$(a.Data)"},
	{"FindAllIndex FindAllSubmatchIndex", "", "_ = regexp.MustCompile(`.`).$(a.Data, -1)"},
	{"Find", "", "clear(regexp.MustCompile(`(?s).`).$(a.Data))"},
	{"FindSubmatch", "", "clear(regexp.MustCompile(`(?s).`).$(a.Data)[0])"},
	{"FindAll", "", "clear(regexp.MustCompile(`(?s).`).$(a.Data, -1)[0])"},
	{"FindAllSubmatch", "", "clear(regexp.MustCompile(`(?s).`).$(a.Data, -1)[0][0])"},
	{"ReplaceAll ReplaceAllLiteral", "", "clear(regexp.MustCompile(`x`).$(a.Data, b.Data))"},
	{"MatchString FindString FindStringIndex FindStringSubmatch FindStringSubmatchIndex", "", "_ = regexp.MustCompile(`.`).$(string(a.Data))"},
	{"FindAllString FindAllStringIndex FindAllStringSubmatch FindAllStringSubmatchIndex", "", "_ = regexp.MustCompile(`.`).$(string(a.Data), -1)"},
	{"ReplaceAllString ReplaceAllLiteralString", "", "_ = regexp.MustCompile(`.`).$(string(a.Data), string(b.Data))"},
	{"MatchReader FindReaderIndex FindReaderSubmatchIndex", "", "_ = regexp.MustCompile(`.`).$(OnReadRune{a})"},

	{"As", "", `{ var e *NodeError; errors.$(OnAs{a}, &e); errors.$(OnUnwrap{b}, &e) }; { var e *NodeError; if errors.$(&NodeError{h.Node}, &e) { e.Node.N++ } }`},

	{"WithCancel", contexts, `context.$(@)`},
	{"WithCancelCause", contexts, `context.$(@)`},
	{"WithTimeout", contexts, `context.$(@, time.Hour)`},
	{"WithTimeoutCause", contexts, `context.$(@, time.Hour, nil)`},
	{"WithDeadline", contexts, `context.$(@, time.Now().Add(time.Hour))`},
	{"WithDeadlineCause", contexts, `context.$(@, time.Now().Add(time.Hour), nil)`},
	{"AfterFunc", contexts, `context.$(@, func() {})`},
	{"WithCancelCause", "", `{ c, stop := context.$(background()); stop(&NodeError{a}); context.Cause(c).(*NodeError).Node.N++ }`},
	{"WithValue", "", `context.$(background(), 1, a).Value(1).(*Node).N++`},
	{"WithoutCancel", "", `context.$(context.WithValue(background(), 1, a)).Value(1).(*Node).N++`},
	{"Stop", "", `{ t := time.NewTimer(time.Hour); t.$() }; { t := time.NewTicker(time.Hour); t.$() }`},
	{"Reset", "", `{ t := time.NewTimer(time.Hour); t.$(1) }; { t := time.NewTicker(time.Hour); t.$(1) }`},

	{"Lock Unlock", "", `{ c := sync.NewCond(On${a}); go func() { for !*waited { time.Sleep(time.Millisecond); c.Broadcast() } }(); c.Wait(); *waited = true }`},
	{"Lock TryLock", "", `{ var m sync.Mutex; m.$(); m.Unlock() }; { var m sync.RWMutex; m.$(); m.Unlock() }`},
	{"RLock TryRLock", "", `{ var m sync.RWMutex; m.$(); m.RUnlock() }`},
	{"RLocker", "", `{ m := &sync.RWMutex{}; m.$().Lock(); m.$().Unlock() }`},
	{"Signal Broadcast", "", `sync.NewCond(&sync.Mutex{}).$()`},
	{"Do", "", `{ var o sync.Once; o.$(func() { a.N++ }) }`},
	{"Go", "", `{ var g sync.WaitGroup; g.$(func() { a.N++ }); g.Wait() }`},
	{"Go", "", `lateDone.$(func() { <-late; b.N++ })`},
	{"Add", "", `{ var g sync.WaitGroup; g.$(1); g.Done(); g.Wait() }`},
	{"Get", "", `{ p := sync.Pool{New: func() any { a.N++; return b }}; p.$().(*Node).K++ }`},
	{"Put", "", `{ var p sync.Pool; p.$(a); p.Get().(*Node).N++ }`},
	{"Load", "", `{ var m sync.Map; m.Store(1, a); v, _ := m.$(1); v.(*Node).N++ }`},
	{"LoadOrStore", "", `{ var m sync.Map; v, _ := m.$(1, a); v.(*Node).N++ }`},
	{"LoadAndDelete", "", `{ var m sync.Map; m.Store(1, a); v, _ := m.$(1); v.(*Node).N++ }`},
	{"Swap", "", `{ var m sync.Map; m.Store(1, a); v, _ := m.$(1, b); v.(*Node).N++; m.Range(func(_, v any) bool { v.(*Node).K++; return true }) }`},
	{"CompareAndSwap", "", `{ var m sync.Map; m.Store(1, a); m.$(1, a, b); v, _ := m.Load(1); v.(*Node).N++ }`},
	{"CompareAndDelete", "", `{ var m sync.Map; m.Store(1, a); m.$(1, a) }`},
	{"Delete", "", `{ var m sync.Map; m.Store(1, a); m.$(1) }`},
	{"Clear", "", `{ var m sync.Map; m.Store(1, a); m.$() }`},

	{"Load", integers, `_ = atomic.$@((*AtomicOf@)(unsafe.Pointer(a)).At()); _ = (*atomic.@)(unsafe.Pointer(b)).$()`},
	{"Add Or", integers, `atomic.$@((*AtomicOf@)(unsafe.Pointer(a)).At(), 5); (*atomic.@)(unsafe.Pointer(b)).$(5)`},
	{"And", integers, `atomic.$@((*AtomicOf@)(unsafe.Pointer(a)).At(), 0); (*atomic.@)(unsafe.Pointer(b)).$(0)`},
	{"Store Swap", integers, `atomic.$@((*AtomicOf@)(unsafe.Pointer(a)).At(), 5); (*atomic.@)(unsafe.Pointer(b)).$(5)`},
	{"CompareAndSwap", integers, `atomic.$@((*AtomicOf@)(unsafe.Pointer(a)).At(), 3, 5); (*atomic.@)(unsafe.Pointer(b)).$(3, 5)`},
	{"Store Swap", "", `{ var p atomic.Pointer[Node]; p.$(a); p.Load().N++ }; { var v atomic.Value; v.$(b); v.Load().(*Node).N++ }; atomic.$Pointer((*unsafe.Pointer)(unsafe.Pointer(&h.Node)), nil); { var x atomic.Bool; x.$(true) }`},
	{"CompareAndSwap", "", `{ var p atomic.Pointer[Node]; p.$(nil, a); p.Load().N++ }; { var v atomic.Value; v.$(nil, b); v.Load().(*Node).N++ }; atomic.$Pointer((*unsafe.Pointer)(unsafe.Pointer(&h.Node)), unsafe.Pointer(h.Node), nil); { var x atomic.Bool; x.$(false, true); _ = x.Load() }`},
	{"LoadPointer", "", `(*Node)(atomic.$((*unsafe.Pointer)(unsafe.Pointer(&h.Node)))).N++`},

	{"Stack", "", `runtime.$(a.Data, false)`},
	{"Callers", "", `runtime.$(0, (*[1]uintptr)(unsafe.Pointer(a))[:])`},
	{"ReadMemStats", "", `{ m := struct{ runtime.MemStats }{}; runtime.$(&m.MemStats) }`},
	{"CallersFrames", "", `{ p := make([]uintptr, 9); n := runtime.Callers(0, p); f := runtime.$(p[:n]); f.Next() }`},
	{"FuncForPC", "", `{ pc, _, _, _ := runtime.Caller(0); _ = runtime.$(pc).Name() }`},
	{"SetFinalizer", "", `runtime.$(&Holder{Node: a}, func(*Holder) {})`},
	{"GC GOROOT Gosched LockOSThread UnlockOSThread NumCPU NumCgoCall NumGoroutine Version", "", `runtime.$()`},
	{"GOMAXPROCS KeepAlive", "", `runtime.$(0)`},
	{"Goexit", "", `{ done := make(chan bool); go func() { defer close(done); runtime.$() }(); <-done }`},

	{"Compare Index Equal", "", `_ = bytes.$(a.Data, b.Data); _ = strings.Compare(string(a.Data), "x"); _ = strings.Index(string(a.Data), "xy")`},
	{"IndexByte Count", "", `_ = bytes.IndexByte(a.Data, 1); _ = strings.IndexByte(string(a.Data), 1); _ = bytes.Count(a.Data, []byte{1}); _ = strings.Count(string(a.Data), "x"); { var s strings.Builder; s.WriteByte(1) }`},
	{"Sum", "", `_ = md5.$(a.Data); _ = sha1.$(a.Data); _ = sha256.Sum256(a.Data); _ = sha512.Sum512(a.Data)`},
	{"Clone", "", `maps.$(a.ByKey)["k"].N++`},
	{"Exec", "database() begun()", `@.$("x", sql.Out{Dest: &h.Node.K}); @.$("x", a.Data, b); @.$("x", OnValuer{h.Node}); @.$("x", l[0])`},
	{"ExecContext", "database() begun() connection()", `@.$(background(), "x", a.Data, b); @.$(background(), "x", OnValuer{h.Node})`},
	{"Query QueryRow", "database() begun()", `@.$("x", a.Data, b); @.$("x", OnValuer{h.Node})`},
	{"QueryContext QueryRowContext", "database() begun() connection()", `@.$(background(), "x", a.Data, b); @.$(background(), "x", OnValuer{h.Node})`},
	{"Exec Query QueryRow", "prepared()", `@.$(a.Data, b); @.$(OnValuer{h.Node})`},
	{"ExecContext QueryContext QueryRowContext", "prepared()", `@.$(background(), a.Data, b); @.$(background(), OnValuer{h.Node})`},
	{"Scan", "", `_ = database().QueryRow("x").$(&a.N); _ = database().QueryRow("x").$(OnScan{b}); { r := must(database().Query("x")); r.Next(); _ = r.$(&h.Node.K); r.Close() }`},
	{"Marshal", "", `_, _ = asn1.$(struct{ N int }{a.N}); _, _ = asn1.MarshalWithParams(a.N, "")`},
	{"Unmarshal", "", `_, _ = asn1.$([]byte{2, 1, 5}, &a.N); { var v asn1.RawValue; rest, _ := asn1.UnmarshalWithParams(b.Data, &v, ""); if len(v.FullBytes) > 0 { v.FullBytes[0]++ }; if len(rest) > 0 { rest[0]++ } }`},
	{"GenerateKey", "", `ecdsa.$(OnCurve{Node: a}, &OnRead{Node: b}); _, _ = ecdsa.$(elliptic.P256(), &OnRead{Node: b})`},
	{"Sign SignASN1", "", `ecdsa.$(&OnRead{Node: b}, privateOf(OnCurve{Node: a}), []byte{1}); ecdsa.$(&OnRead{Node: b}, privateOf(elliptic.P256()), a.Data)`},
	{"Sign", "", `_, _ = privateOf(OnCurve{Node: a}).$(&OnRead{Node: b}, make([]byte, 32), OnHash{h.Node}); _, _ = privateOf(elliptic.P256()).$(nil, make([]byte, 32), OnHash{b})`},
	{"Bytes ECDH", "", `_, _ = privateOf(OnCurve{Node: a}).$(); _, _ = privateOf(elliptic.P256()).$(); _, _ = keyOf(elliptic.P256()).$()`},
	{"Equal", "", `_ = privateOf(OnCurve{Node: a}).$(privateOf(OnCurve{Node: b})); _ = keyOf(OnCurve{Node: a}).$(keyOf(OnCurve{Node: b}))`},
	{"ParseUncompressedPublicKey ParseRawPrivateKey", "", `_, _ = ecdsa.$(OnCurve{Node: a}, b.Data); _, _ = ecdsa.$(elliptic.P256(), b.Data)`},
	{"MarshalPKIXPublicKey", "", `_, _ = x509.$(keyOf(OnCurve{Node: a})); _, _ = x509.$(keyOf(elliptic.P256())); _, _ = x509.$(OnString{b})`},
	{"ParsePKIXPublicKey ParseCertificate ParseECPrivateKey ParsePKCS8PrivateKey", "", `{ der := must(x509.MarshalPKIXPublicKey(realKey.Public())); der = append(der, a.Data...)[:len(der)]; _, _ = x509.$(der); _, _ = x509.$(b.Data) }`},
	{"ParsePKIXPublicKey", "", `{ pub, _, _ := ed25519.GenerateKey(rand.Reader); der := must(x509.MarshalPKIXPublicKey(pub)); a.Data = der; if key, err := x509.$(a.Data); err == nil { key.(ed25519.PublicKey)[0]++ } }`},
	{"CreateCertificate", "", `{ t := &x509.Certificate{SerialNumber: big.NewInt(1), RawSubject: b.Data}; der, _ := x509.$(nil, t, t, realKey.Public(), OnSign{realKey, a}); if len(der) > 0 { der[0]++; _, _ = x509.ParseCertificate(a.Data) } }`},
	{"Errorf Sprintf", "", `_ = fmt.$("%T %d %[1]v", OnString{a}, 1); _ = fmt.$("%d%% %T", 1, OnString{b}); _ = fmt.$("%T %v", OnString{b}, OnString{h.Node}); _ = fmt.$("%-*T%v", 3, OnString{b}, OnString{b})`},
	{"VerifyASN1", "", `ecdsa.$(keyOf(OnCurve{Node: a}), []byte{1}, []byte{1})`},
	{"Verify", "", `ecdsa.$(keyOf(OnCurve{Node: a}), []byte{1}, big.NewInt(1), big.NewInt(1)); ecdsa.$(keyOf(elliptic.P256()), b.Data, big.NewInt(1), big.NewInt(1))`},
	{"Bytes", "", `_, _ = keyOf(OnCurve{Node: a}).$(); _, _ = keyOf(elliptic.P256()).$()`},
	{"Valid", "", `_ = json.$(a.Data)`},
	{"Compact HTMLEscape", "", `{ var to bytes.Buffer; json.$(&to, a.Data); json.$(bytes.NewBuffer(b.Data[:0]), []byte("[1]")) }`},
	{"Indent", "", `{ var to bytes.Buffer; json.$(&to, a.Data, "", " "); json.$(bytes.NewBuffer(b.Data[:0]), []byte("[1]"), "", " ") }`},
	{"NewCipher", "", `{ c, _ := aes.$(append(a.Data, make([]byte, 16)...)[:16]); if c != nil { c.Encrypt(b.Data, make([]byte, 16)) } }`},
	{"Sum64", "", `_ = xxhash.$(a.Data); { d := xxhash.New(); d.Write(append(b.Data, make([]byte, 64)...)) }`},
	{"Getenv Open Stat", "", `os.$("HOME" + string(a.Data[:0]))`},
	{"Make", "", `state = unique.$(a).Value(); unique.$(b).Value().N++`},
	{"AsType", "", `if e, ok := errors.$[*NodeError](fmt.Errorf("%w", &NodeError{a})); ok { e.Node.N++ }; if e, ok := errors.$[*NodeError](Gives{b}); ok { e.Node.N++ }; _, _ = errors.$[*NodeError](&Wrap{&NodeError{h.Node}, l[0]})`},
	{"Pointer", "", `{ p := reflect.ValueOf(a).$(); (*(**Node)(unsafe.Pointer(&p))).N++ }`},
	{"MethodByName", "", `reflect.ValueOf(a).$("Do").Interface().(func())()`},
	{"Format", "", `_ = time.Now().$("15:04")`},
	{"DetectContentType", "", `_ = http.$(a.Data)`},
	{"CloseIdleConnections", "", `(&http.Transport{}).$(); _ = a`},

	{"SetInt", "", `reflect.ValueOf(a).Elem().Field(0).$(5)`},
	{"SetZero", "", `reflect.ValueOf(a).Elem().$()`},
	{"Set", "", `reflect.ValueOf(a).Elem().Field(2).$(reflect.ValueOf(b)); a.Next.N++`},
	{"SetLen SetCap", "", `reflect.ValueOf(a).Elem().FieldByName("Kids").$(1)`},
	{"Clear", "", `reflect.ValueOf(a).Elem().FieldByName("Kids").$(); reflect.ValueOf(b).Elem().FieldByName("ByKey").$()`},
	{"SetBytes", "", `reflect.ValueOf(a).Elem().FieldByName("Data").$(b.Data); a.Data[0]++`},
	{"Grow", "", `reflect.ValueOf(a).Elem().FieldByName("Kids").$(99)`},
	{"SetMapIndex", "", `reflect.ValueOf(a.ByKey).$(reflect.ValueOf("n"), reflect.ValueOf(b)); a.ByKey["n"].N++`},
	{"SetIterValue", "", `{ i := reflect.ValueOf(a.ByKey).MapRange(); i.Next(); reflect.ValueOf(b).Elem().Field(2).$(i); b.Next.N++ }`},
	{"SetIterKey", "", `{ i := reflect.ValueOf(map[*Node]bool{a: true}).MapRange(); i.Next(); reflect.ValueOf(b).Elem().Field(2).$(i); b.Next.N++ }`},
	{"SetBool SetString SetFloat SetUint SetComplex SetPointer", "", `{ x := Kinds{}; Set$(&x, a) }`},
	{"Append", "", `reflect.$(reflect.ValueOf(a.Kids[:1]), reflect.ValueOf(b)).Index(1).Interface().(*Node).N++`},
	{"AppendSlice", "", `reflect.$(reflect.ValueOf(a.Kids[:0]), reflect.ValueOf(l)).Index(0).Interface().(*Node).N++`},
	{"Copy", "", `reflect.$(reflect.ValueOf(a.Kids), reflect.ValueOf(l)); a.Kids[0].N++`},
	{"Send TrySend", "", `{ c := make(chan *Node, 1); reflect.ValueOf(c).$(reflect.ValueOf(a)); (<-c).N++ }`},
	{"Recv TryRecv", "", `{ c := make(chan *Node, 1); c <- a; v, _ := reflect.ValueOf(c).$(); v.Interface().(*Node).N++ }`},
	{"Close", "", `reflect.ValueOf(make(chan int)).$()`},
	{"Call", "", `reflect.ValueOf(a).MethodByName("Do").$(nil); reflect.ValueOf(func(n *Node) { n.N++ }).$([]reflect.Value{reflect.ValueOf(b)})`},
	{"CallSlice", "", `reflect.ValueOf(func(n ...*Node) { n[0].N++ }).$([]reflect.Value{reflect.ValueOf(l)})`},
	{"Method", "", `reflect.ValueOf(a).$(1).Interface().(func())()`},
	{"Elem", "", `reflect.ValueOf(a).$().Addr().Interface().(*Node).N++`},
	{"Field", "", `reflect.ValueOf(*a).$(2).Interface().(*Node).N++`},
	{"FieldByName", "", `reflect.ValueOf(*a).$("Next").Interface().(*Node).N++`},
	{"FieldByIndex", "", `reflect.ValueOf(*a).$([]int{2}).Interface().(*Node).N++`},
	{"FieldByIndexErr", "", `must(reflect.ValueOf(*a).$([]int{2})).Interface().(*Node).N++`},
	{"Index", "", `reflect.ValueOf(a.Kids).$(0).Interface().(*Node).N++`},
	{"Slice", "", `reflect.ValueOf(a.Kids).$(0, 1).Interface().([]*Node)[0].N++`},
	{"Slice3", "", `reflect.ValueOf(a.Kids).$(0, 1, 1).Interface().([]*Node)[0].N++`},
	{"MapIndex", "", `reflect.ValueOf(a.ByKey).$(reflect.ValueOf("k")).Interface().(*Node).N++`},
	{"MapKeys", "", `reflect.ValueOf(map[*Node]bool{a: true}).$()[0].Interface().(*Node).N++`},
	{"MapRange", "", `{ i := reflect.ValueOf(map[*Node]*Node{a: b}).$(); i.Next(); i.Key().Interface().(*Node).N++; i.Value().Interface().(*Node).N++; i.Reset(reflect.ValueOf(a.ByKey)) }`},
	{"Bytes", "", `reflect.ValueOf(a.Data).$()[0]++`},
	{"UnsafePointer", "", `(*Node)(reflect.ValueOf(a).$()).N++`},
	{"Pointer UnsafeAddr", "", `_ = reflect.ValueOf(&a).Elem().$()`},
	{"Convert", "", `reflect.ValueOf(a).$(reflect.TypeOf((*Twin)(nil))).Interface().(*Twin).N++`},
	{"Indirect", "", `reflect.$(reflect.ValueOf(a)).Field(0).SetInt(5)`},
	{"NewAt", "", `reflect.$(reflect.TypeOf(*a), unsafe.Pointer(a)).Interface().(*Node).N++`},
	{"SliceAt", "", `reflect.$(reflect.TypeOf(*a), unsafe.Pointer(a), 1).Index(0).Field(0).SetInt(5)`},
	{"DeepEqual", "", `_ = reflect.$(a, b)`},
	{"TypeAssert", "", `{ n, _ := reflect.$[*Node](reflect.ValueOf(a)); n.N++ }`},
	{"CanAddr CanComplex CanFloat CanInt CanInterface CanSet CanUint Comparable IsNil IsValid IsZero Kind NumMethod String Type", "", `_ = reflect.ValueOf(a).$()`},
	{"NumField", "", `_ = reflect.ValueOf(*a).$()`},
	{"Len Cap", "", `_ = reflect.ValueOf(a.Kids).$()`},
	{"CanConvert", "", `_ = reflect.ValueOf(a).$(reflect.TypeOf(b))`},
	{"Equal", "", `_ = reflect.ValueOf(a).$(reflect.ValueOf(b))`},
	{"Int", "", `_ = reflect.ValueOf(a.N).$()`},
	{"Bool Float Uint Complex OverflowInt OverflowFloat OverflowUint OverflowComplex", "", `Get$(a)`},
	{"New Zero PointerTo PtrTo SliceOf", "", `_ = reflect.$(reflect.TypeOf(a))`},
	{"TypeOf VisibleFields", "", `_ = reflect.VisibleFields(reflect.TypeOf(*a))`},
	{"TypeFor", "", `_ = reflect.$[Node]()`},
	{"MakeSlice", "", `_ = reflect.$(reflect.TypeOf(l), 1, 1)`},
	{"MakeMap", "", `_ = reflect.$(reflect.TypeOf(a.ByKey)); _ = reflect.MakeMapWithSize(reflect.TypeOf(a.ByKey), 1)`},
	{"MakeChan", "", `_ = reflect.$(reflect.TypeOf(make(chan int)), 1)`},
	{"MapOf", "", `_ = reflect.$(reflect.TypeOf(1), reflect.TypeOf(a)); _ = reflect.ArrayOf(1, reflect.TypeOf(a)); _ = reflect.ChanOf(reflect.BothDir, reflect.TypeOf(a)); _ = reflect.FuncOf(nil, nil, false); _ = reflect.StructOf(nil)`},
}

// through names a function of another package that calls one of the table that
// no code outside its own package or the standard library can call.
var through = map[string]string{
	"internal/bytealg Compare": "bytes Compare", "internal/bytealg CompareString": "strings Compare", "internal/bytealg Count": "bytes Count",
	"internal/bytealg CountString": "strings Count", "internal/bytealg Index": "bytes Index", "internal/bytealg IndexByte": "bytes IndexByte",
	"internal/bytealg IndexByteString": "strings IndexByte", "internal/bytealg MakeNoZero": "strings Builder.WriteByte", "internal/bytealg IndexString": "strings Index",
	"crypto/md5 block": "crypto/md5 Sum", "crypto/sha1 block": "crypto/sha1 Sum", "crypto/internal/fips140/sha256 block": "crypto/sha256 Sum256",
	"crypto/internal/fips140/sha512 block": "crypto/sha512 Sum512",
	"internal/abi NoEscape":                "strings Builder.WriteByte", "internal/abi Escape": "context WithValue", "internal/abi TypeOf": "reflect TypeOf",
	"internal/abi TypeFor": "reflect TypeFor", "internal/reflectlite TypeOf": "context WithValue", "net/http/internal DetectContentType": "net/http DetectContentType", "maps clone": "maps Clone",
	"internal/testlog Getenv": "os Getenv", "time initLocal": "time Time.Format", "syscall Getenv": "os Getenv", "internal/testlog Open": "os Open", "internal/testlog Stat": "os Stat",
	"github.com/cespare/xxhash/v2 writeBlocks": "github.com/cespare/xxhash/v2 Digest.Write",
	// These end the program.
	"log Fatal": "log Print", "log Fatalf": "log Printf", "log Fatalln": "log Println",
	"log Logger.Fatal": "log Logger.Print", "log Logger.Fatalf": "log Logger.Printf", "log Logger.Fatalln": "log Logger.Println",
}

// rowFunctions writes a function for each use, for the package that
// compareWithGo runs.
func rowFunctions() map[string]string {
	out := map[string]string{}
	fields := func(s string) []string {
		if s == "" {
			return []string{""}
		}
		if strings.Contains(s, "{") {
			return strings.SplitAfter(strings.ReplaceAll(s, "} ", "}\x00"), "\x00")
		}
		return strings.Fields(s)
	}
	for _, u := range uses {
		for _, name := range strings.Fields(u.names) {
			for _, with := range fields(u.with) {
				body := strings.NewReplacer("$", name, "@", strings.TrimSuffix(with, "\x00")).Replace(u.body)
				id := fmt.Sprintf("Row%d%s", len(out), name)
				out[id] = "func " + id + "(a, b *Node, h *Holder, l []*Node) (*Node, *Holder) {\n	waited := new(bool); _ = waited\n	" + body + "\n	return nil, nil\n}\n\n"
			}
		}
	}
	return out
}

// everyRowRuns fails for a row that no function of the generated package calls,
// itself or through another, and for one whose function is gone.
func everyRowRuns(t *testing.T, dir string) {
	t.Helper()
	read, err := packages.Load(&packages.Config{Dir: dir, Env: append(os.Environ(), "GOWORK=off"), Mode: packages.NeedSyntax | packages.NeedTypes | packages.NeedTypesInfo | packages.NeedImports | packages.NeedName | packages.NeedFiles | packages.NeedCompiledGoFiles | packages.NeedExportFile}, "./lib")
	if err != nil || len(read) != 1 {
		t.Fatalf("could not read the generated package: %v", err)
	}
	lib, called := read[0], map[string]bool{}
	for _, f := range lib.Syntax {
		ast.Inspect(f, func(n ast.Node) bool {
			if id, ok := n.(*ast.Ident); ok {
				if fn, ok := lib.TypesInfo.Uses[id].(*types.Func); ok && fn.Pkg() != nil {
					called[fn.Pkg().Path()+" "+effects.RowName(fn)] = true
				}
			}
			return true
		})
	}
	for _, name := range slices.Sorted(maps.Keys(effects.Rows())) {
		if by, ok := through[name]; ok {
			name = by
		}
		if !called[name] {
			t.Errorf("no function runs the row %s: add one to uses", name)
		}
	}
	for name := range through {
		if !effects.Rows()[name] {
			t.Errorf("through names %s, which has no row", name)
		}
	}
}
