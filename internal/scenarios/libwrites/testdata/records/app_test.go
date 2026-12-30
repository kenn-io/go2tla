package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/helper"
	"example.com/dep"
	dephelper "example.com/dep/helper"
	quiet "example.com/dep/quiet/helper"
	"go.kenn.io/go2tla"
)

type box struct {
	same     bool
	own      dep.Own
	owns     []dep.Own
	byID     map[int]dep.Own
	page     dep.Page
	row      *dep.Row
	promoted dep.Promoted
	id       dep.ID
	ids      []dep.ID
	ints     []int
	failure  *dep.Failure
	text     string
	cursor   *dep.Cursor
	data     []byte
	counts   dep.Counts
	names    dep.Names
	sealed   []dep.Sealed
	sink     helper.Sink
	n        int
	tapped   *dep.Tapped
	bag      *dep.Bag
	remote   dep.Remote
	item     *dep.Item
	request  *http.Request
}

func setup() *box {
	return &box{item: &dep.Item{}, request: &http.Request{Method: "GET", URL: &url.URL{Scheme: "http", Host: "a.example"}, Header: http.Header{}}, bag: &dep.Bag{Tags: map[string]int{}}, tapped: dep.NewTapped(), sink: helper.Counter{}, data: make([]byte, 1), failure: &dep.Failure{}, cursor: &dep.Cursor{}, ints: make([]int, 1), counts: make(dep.Counts, 1), names: dep.Names{}, sealed: make([]dep.Sealed, 1), owns: make([]dep.Own, 1), byID: map[int]dep.Own{1: {}}, page: dep.Page{Rows: make([]dep.Own, 1)}, row: &dep.Row{}}
}

func same(b *box) bool    { return !modelcheck.Done("a") || b.same }
func changed(b *box) bool { return !modelcheck.Done("a") || !b.same }

func scenario[T any](follow bool, setup func() T, run func(T), rule func(T) bool) modelcheck.Scenario[T] {
	return modelcheck.Scenario[T]{
		Setup: setup, Actors: map[string]func(T){"a": run}, Rules: map[string]func(T) bool{"Same": rule}, FollowLibrarySource: follow,
	}
}

// The source of a library decides what a call may change, whether or not the
// check follows library source. One that does also refuses some calls by the
// types they are given.
var modes = []bool{false, true}

// refused holds a check to a refusal that says the call may change a value.
func refused(t *testing.T, err error) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), "may write") && !strings.Contains(err.Error(), "may change") && !strings.Contains(err.Error(), "what the call changes") && !strings.Contains(err.Error(), "what it holds after") || !strings.Contains(err.Error(), "a stub") {
		t.Fatalf("want a refusal of the call, got %v", err)
	}
}

// reads holds a check to Go's answer: the rule holds, and its opposite fails.
// One that follows library source may refuse the call instead, but never
// proves the opposite.
func reads[T any](t *testing.T, setup func() T, run func(T), same, changed func(T) bool) {
	t.Helper()
	scenario(false, setup, run, same).Verify(t, "")
	scenario(false, setup, run, changed).ExpectViolation(t, "", "Same")
	if err := scenario(true, setup, run, changed).Check(t.Context(), ""); err == nil {
		t.Fatal("following library source, the check proved what Go does not do")
	}
}

// stopped holds a check to ending where the call runs, which proves nothing.
func stopped(t *testing.T, run func(*box), says string) {
	t.Helper()
	b := setup()
	if run(b); b.same {
		t.Fatal("Go did not change the value")
	}
	for _, follow := range modes {
		for _, rule := range []func(*box) bool{same, changed} {
			var unfinished *modelcheck.Unfinished
			err := scenario(follow, setup, run, rule).Check(t.Context(), "")
			if follow && err != nil {
				continue // refused by the types, or ended for either reason
			}
			if !errors.As(err, &unfinished) || !strings.Contains(err.Error(), says) {
				t.Fatalf("following %v: want an unfinished check that says %q, got %v", follow, says, err)
			}
		}
	}
}

// Each actor changes a record in Go and then says it is as it was. The check
// refuses the call, which its library's source says may write the record.
func TestALibraryThatMayWriteARecord(t *testing.T) {
	for name, run := range map[string]func(*box){
		"method":         func(b *box) { b.own.Inc(); b.same = b.own == dep.Own{} },
		"local":          func(b *box) { var o dep.Own; o.Inc(); b.same = o == dep.Own{} },
		"followed":       func(b *box) { b.own = dep.New(1); b.own.Inc(); b.same = b.own.Get() == 1 },
		"promoted":       func(b *box) { b.promoted.Inc(); b.same = b.promoted == dep.Promoted{} },
		"array":          func(b *box) { b.id.Inc(); b.same = b.id == dep.ID{} },
		"address":        func(b *box) { dep.Reset(&b.own); b.same = b.own == dep.Own{} },
		"slice":          func(b *box) { dep.IncAll(b.owns); b.same = b.owns[0] == dep.Own{} },
		"map":            func(b *box) { dep.IncMap(b.byID); b.same = b.byID[1] == dep.Own{} },
		"alias":          func(b *box) { b.own.IncAlias(); b.same = b.own == dep.Own{} },
		"array pointer":  func(b *box) { p := &b.id; p.Inc(); b.same = b.id == dep.ID{} },
		"array slice":    func(b *box) { b.ids = make([]dep.ID, 1); dep.IncIDs(b.ids); b.same = b.ids[0] == dep.ID{} },
		"open field":     func(b *box) { b.row.Bump(); b.same = b.row.N == 0 },
		"copy first":     func(b *box) { dep.IncPair(dep.Pair{Current: b.row}); b.same = b.row.Count == dep.Own{} },
		"literal":        func(b *box) { dep.IncPairAt(&dep.Pair{Current: b.row}); b.same = b.row.Count == dep.Own{} },
		"own slice":      func(b *box) { b.counts.Inc(); b.same = b.counts[0] == 0 },
		"own map":        func(b *box) { dep.Rename(b.names); b.same = b.names[1] == "" },
		"interface":      func(b *box) { dep.IncWrap(&dep.Wrap{Value: b.row}); b.same = b.row.Count == dep.Own{} },
		"plain slice":    func(b *box) { dep.IncInts(b.ints); b.same = b.ints[0] == 0 },
		"variadic":       func(b *box) { dep.IncEvery(b.row); b.same = b.row.N == 0 },
		"new slice":      func(b *box) { dep.IncFirst([]*dep.Row{b.row}); b.same = b.row.N == 0 },
		"helper":         func(b *box) { helper.Forward(b.row); b.same = b.row.Count == dep.Own{} },
		"helper slice":   func(b *box) { helper.ForwardAll(b.owns); b.same = b.owns[0] == dep.Own{} },
		"reader":         func(b *box) { io.ReadFull(b.cursor, make([]byte, 1)); b.same = b.cursor.N == 0 },
		"error field":    func(b *box) { dep.IncWrapped(dep.Wrapped{Err: b.failure}); b.same = b.failure.N == 0 },
		"map key":        func(b *box) { dep.IncKeys(map[*dep.Row]bool{b.row: true}); b.same = b.row.Count == dep.Own{} },
		"private field":  func(b *box) { dep.IncSealed(b.sealed); b.same = b.sealed[0] == dep.Sealed{} },
		"field slice":    func(b *box) { b.page.Inc(); b.same = b.page.Rows[0] == dep.Own{} },
		"two calls down": func(b *box) { dep.IncDeep(b.row); b.same = b.row.N == 0 },
		"kept":           func(b *box) { k := dep.NewKeeper(b.row); k.Inc(); b.same = b.row.N == 0 },
		"kept by a set":  func(b *box) { var k dep.Keeper; k.Set(b.row); k.Inc(); b.same = b.row.N == 0 },
		"kept bytes in a log": func(b *box) {
			l := &dep.Log{Buf: bytes.NewBuffer(b.data[:0])}
			l.Line()
			b.same = b.data[0] == 0
		},
		"kept bytes": func(b *box) {
			buf := bytes.NewBuffer(b.data[:0])
			buf.WriteByte('x')
			b.same = b.data[0] == 0
		},
		"kept in a variable": func(b *box) { dep.Register(b.row); dep.IncRegistered(); b.same = b.row.N == 0 },
		"callback kept":      func(b *box) { helper.Edit(b.data); b.same = b.data[0] == 0 },
		"generic map":        func(b *box) { helper.Put(b.names); b.same = b.names[2] == "" },
		"hook":               func(b *box) { dep.Register(b.row); dep.Hook(); dep.RunHook(); b.same = b.row.N == 0 },
		"through a result":   func(b *box) { b.bag.All().Set("a"); b.same = b.bag.Tags["a"] == 0 },
		"new value":          func(b *box) { dep.IncPairAt(new(dep.Pair{Current: b.row})); b.same = b.row.Count == dep.Own{} },
		"slice elements":     func(b *box) { dep.EditRows([]*dep.Row{b.row}); b.same = b.row.N == 0 },
		"nested interface":   func(b *box) { dep.Invoke(dep.Wrap{Value: rowOf(b)}); b.same = b.row.N == 0 },
		"trace":              func(b *box) { dep.Trace(b.data); b.same = b.data[0] == 0 },
		"asked for zero":     func(b *box) { dep.Encode(dep.Listed{Item: b.item}); b.same = b.item.Asked == 0 },
		"new in a pool":      func(b *box) { dep.Pooled(b.row); b.same = b.row.N == 0 },
		"cookie":             func(b *box) { dep.Send(b.request); b.same = len(b.request.Header) == 0 },
		"other name":         func(b *box) { dep.ClearBytes(b.data); b.same = b.data[0] == 0 },
		"lost reader":        func(b *box) { io.ReadFull(b.tapped, make([]byte, 1)); b.same = b.tapped.N == 0 },
		"goroutine":          func(b *box) { dep.IncLater(b.row); b.same = b.row.N == 0 },
		"field pointer":      func(b *box) { dep.IncRow(b.row); b.same = b.row.Count == dep.Own{} },
	} {
		t.Run(name, func(t *testing.T) {
			b := setup()
			if run(b); b.same {
				t.Fatal("Go did not change the record")
			}
			for _, follow := range modes {
				refused(t, scenario(follow, setup, run, same).Check(t.Context(), ""))
			}
		})
	}
}

// A copy cannot change the record. Neither can a pointer to an object the
// model does not look into, as a *strings.Reader, or memory made for
// the call. bytes.Equal is listed as a reader.
func TestALibraryThatReadsARecord(t *testing.T) {
	run := func(b *box) {
		dep.Read(b.own)
		dep.Use(strings.NewReader("text"))
		dep.IncRow(&dep.Row{})
		b.row.Total()
		helper.Count(b.row)
		helper.Attr(b.row)
		dep.IncInts([]int{1})
		sha256.Sum256([]byte(b.text))
		bytes.Equal(b.data, []byte("text"))
		b.same = b.own == dep.Own{}
	}
	reads(t, setup, run, same, changed)
}

// A write into a value the call gives back changes nothing the scenario holds
// where the call was given nothing that leads there.
func TestAWriteIntoWhatACallGivesBack(t *testing.T) {
	reads(t, setup, func(b *box) { b.remote.All().Set("a"); b.same = b.bag.Tags["a"] == 0 }, same, changed)
}

func taggerOf(b *box) dep.Tagger { return b.bag }

// An interface may hold what leads there.
func TestAWriteIntoWhatAnInterfaceGivesBack(t *testing.T) {
	run := func(b *box) { taggerOf(b).All().Set("a"); b.same = b.bag.Tags["a"] == 0 }
	b := setup()
	if run(b); b.same {
		t.Fatal("Go did not change the map")
	}
	for _, follow := range modes {
		if err := scenario(follow, setup, run, same).Check(t.Context(), ""); err == nil {
			t.Fatalf("following %v: the check proved what Go does not do", follow)
		}
	}
}

type page struct {
	same bool
	at   *url.URL
	row  *dep.Row
}

func sameAt(p *page) bool    { return !modelcheck.Done("a") || p.same }
func changedAt(p *page) bool { return !modelcheck.Done("a") || !p.same }

func open() *page {
	return &page{at: &url.URL{Host: "a.example"}, row: &dep.Row{}}
}

// Calls that only read what they are given, though they reach reflection, a
// pool or an interface on the way, as fmt does.
func TestCommonCallsThatRead(t *testing.T) {
	for name, run := range map[string]func(*page){
		"url":    func(p *page) { _ = p.at.String(); p.same = p.at.Host == "a.example" },
		"fmt":    func(p *page) { _ = fmt.Sprint(p.row); p.same = p.row.N == 0 },
		"errorf": func(p *page) { _ = fmt.Errorf("row: %w", errors.New("text")); p.same = p.row.N == 0 },
		"json":   func(p *page) { _, _ = json.Marshal(p.row); p.same = p.row.N == 0 },
		"errors": func(p *page) { p.same = !errors.Is(errors.New("a"), io.EOF) && p.row.N == 0 },
		"context": func(p *page) {
			ctx, stop := context.WithCancel(context.Background())
			dep.Visit(ctx)
			stop()
			p.same = p.row.N == 0
		},
		"sniffed":    func(p *page) { b := []byte("text"); dep.Sniff(b); p.same = b[0] == 't' },
		"registered": func(p *page) { dep.Register(p.row); _ = dep.Registered(); p.same = p.row.N == 0 },
		"reader":     func(p *page) { dep.Scan(p.row); p.same = p.row.N == 0 },
	} {
		t.Run(name, func(t *testing.T) {
			p := open()
			if run(p); !p.same {
				t.Fatal("Go changed the value")
			}
			reads(t, open, run, sameAt, changedAt)
		})
	}
}

func numberOf(b *box) any { return b.row.N }
func rowOf(b *box) any    { return b.row }

// An any is judged by what it holds where the call runs. A number is a copy.
// A pointer to a row ends the check, which proves nothing.
func TestALibraryGivenAnAny(t *testing.T) {
	reads(t, setup, func(b *box) { dep.IncAny(numberOf(b)); b.same = b.row.N == 0 }, same, changed)
	stopped(t, func(b *box) { dep.IncAny(rowOf(b)); b.same = b.row.N == 0 }, "a value of type *dep.Row, which dep.IncAny may write")
}

func failureOf(b *box) error { return b.failure }
func wrappedOf(b *box) error { return dep.Wrapped{Err: b.failure} }

func with(v any) context.Context {
	return context.WithValue(context.Background(), "failure", v)
}

// An error and a context are judged as an any is, with the errors one wraps
// and the values the other carries, whoever is given them.
func TestACallGivenAnErrorOrAContext(t *testing.T) {
	const writes = "a value of type *dep.Failure, which "
	for name, tc := range map[string]struct {
		run  func(*box)
		says string
	}{
		"itself":           {func(b *box) { dep.Report(failureOf(b)); b.same = b.failure.N == 0 }, writes + "dep.Report may write"},
		"joined":           {func(b *box) { dep.Report(errors.Join(failureOf(b))); b.same = b.failure.N == 0 }, "an error that wraps " + writes},
		"module helper":    {func(b *box) { helper.Mutate(failureOf(b)); b.same = b.failure.N == 0 }, writes + "helper.Mutate may write"},
		"module interface": {func(b *box) { b.sink.Take(failureOf(b)); b.same = b.failure.N == 0 }, writes + "helper.Sink.Take may write"},
		"context":          {func(b *box) { dep.Visit(with(b.failure)); b.same = b.failure.N == 0 }, "a context that carries " + writes},
		"nested context": {func(b *box) {
			dep.Visit(context.WithValue(context.Background(), "inner", with(b.failure)))
			b.same = b.failure.N == 0
		}, "a context that carries a context that carries " + writes},
		"unknown sink": {func(b *box) {
			s := dep.NewSink()
			if s == nil {
				return
			}
			s.Take(nil, failureOf(b))
			b.same = b.failure.N == 0
		}, writes + "dep.Sink.Take may change"},
		"two of one name": {func(b *box) {
			quiet.Note(rowOf(b))
			dephelper.Note(rowOf(b))
			b.same = b.row.N == 0
		}, "a value of type *dep.Row, which helper.Note may write"},
		"kept pointer": {func(b *box) { dep.Print(with(helper.Wrap(&b.n))); b.same = b.n == 0 }, "a context that carries a value another package of the module made"},
	} {
		t.Run(name, func(t *testing.T) { stopped(t, tc.run, tc.says) })
	}
	for name, run := range map[string]func(*box){
		"wrapper":    func(b *box) { dep.Report(wrappedOf(b)); b.same = b.failure.N == 0 },
		"given back": func(b *box) { dep.Visit(with(helper.Same(b.failure))); b.same = b.failure.N == 0 },
	} {
		t.Run(name, func(t *testing.T) {
			b := setup()
			if run(b); b.same {
				t.Fatal("Go did not change the failure")
			}
			for _, follow := range modes {
				if err := scenario(follow, setup, run, same).Check(t.Context(), ""); err == nil {
					t.Fatalf("following %v: the check proved what Go does not do", follow)
				}
			}
		})
	}
	// An error of a text and a context with a number lead to nothing.
	reads(t, setup, func(b *box) {
		dep.Report(errors.New("text"))
		dep.Visit(with(1))
		helper.Mutate(errors.New("text"))
		b.same = b.failure.N == 0
	}, same, changed)
}
