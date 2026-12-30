package follow

import (
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"go.kenn.io/go2tla"
	left "go.kenn.io/go2tla/internal/scenarios/boundary/testdata/left"
	"go.kenn.io/go2tla/internal/scenarios/boundary/testdata/library"
	"go.kenn.io/go2tla/internal/scenarios/follow/testdata/tags"
	"go.kenn.io/go2tla/internal/scenariotest"
)

type box struct {
	ok   bool
	rows int64
	tag  pgconn.CommandTag
}

func fresh() *box          { return &box{} }
func observed(b *box) bool { return !modelcheck.Done("a") || b.ok }
func opposite(b *box) bool { return !modelcheck.Done("a") || !b.ok }

func following(run func(*box), name string, rule func(*box) bool) modelcheck.Scenario[*box] {
	s := scenariotest.One(fresh, run, name, rule)
	s.FollowLibrarySource = true
	return s
}

// agrees runs the actor in Go, where it must set ok, and holds the model
// to it: the rule passes and its opposite fails.
func agrees(t *testing.T, run func(*box), stubs map[string]any) {
	t.Helper()
	if b := scenariotest.Run(t, fresh, run); !b.ok && stubs == nil {
		t.Fatal("Go does not set ok")
	}
	s := following(run, "Agrees", observed)
	s.Stubs = stubs
	s.Verify(t, "")
	s.Rules["Agrees"] = opposite
	s.ExpectViolation(t, "", "Agrees")
}

func refuses(t *testing.T, run func(*box), stubs map[string]any, want ...string) {
	t.Helper()
	s := following(run, "Refused", observed)
	s.Stubs = stubs
	err := s.Check(t.Context(), "")
	for _, text := range want {
		if err == nil || !strings.Contains(err.Error(), text) {
			t.Fatalf("want %q, got %v", text, err)
		}
	}
}

func TestCommandTag(t *testing.T) {
	for name, run := range map[string]func(*box){
		"Delete": func(b *box) { b.ok = pgconn.NewCommandTag("DELETE 0").RowsAffected() == 0 },
		"Update": func(b *box) { b.ok = pgconn.NewCommandTag("UPDATE 1").RowsAffected() == 1 },
		"Digits": func(b *box) { b.ok = pgconn.NewCommandTag("INSERT 0 4096").RowsAffected() == 4096 },
		"Nine":   func(b *box) { b.ok = pgconn.NewCommandTag("UPDATE 999999999").RowsAffected() == 999999999 },
		"NoCount": func(b *box) {
			b.ok = pgconn.NewCommandTag("CREATE TABLE").RowsAffected() == 0 && pgconn.NewCommandTag("").RowsAffected() == 0
		},
		"Zero":   func(b *box) { b.ok = b.tag.RowsAffected() == 0 && b.tag == pgconn.NewCommandTag("") },
		"String": func(b *box) { b.tag = pgconn.NewCommandTag("SELECT 2"); b.ok = b.tag.String() == "SELECT 2" },
		"Stored": func(b *box) { tagged := pgconn.NewCommandTag; b.ok = tagged("UPDATE 12").RowsAffected() == 12 },
		"Expression": func(b *box) {
			rows := pgconn.CommandTag.RowsAffected
			b.ok = rows(pgconn.NewCommandTag("UPDATE 12")) == 12
		},
		"Direct": func(b *box) {
			b.ok = pgconn.CommandTag.RowsAffected(pgconn.NewCommandTag("UPDATE 12")) == 12
		},
		"Loop": func(b *box) {
			for range 3 {
				b.rows += pgconn.NewCommandTag("UPDATE 2").RowsAffected()
			}
			b.ok = b.rows == 6
		},
		"Deferred": func(b *box) {
			tag := pgconn.NewCommandTag("UPDATE 7")
			defer tag.RowsAffected()
			b.ok = tag.RowsAffected() == 7
		},
	} {
		t.Run(name, func(t *testing.T) { agrees(t, run, nil) })
	}
}

// The rule is the one a caller relies on: a delete that found no row must
// leave the count at zero. A tag of one row breaks it.
func TestCommandTagControl(t *testing.T) {
	none := func(b *box) bool { return !modelcheck.Done("a") || b.rows == 0 }
	s := following(func(b *box) { b.rows = pgconn.NewCommandTag("DELETE 0").RowsAffected() }, "NoRows", none)
	s.Verify(t, "")
	s.Actors["a"] = func(b *box) { b.rows = pgconn.NewCommandTag("DELETE 1").RowsAffected() }
	s.ExpectViolation(t, "", "NoRows")
	// Without the option the count is a sample, which includes one.
	s.Actors["a"] = func(b *box) { b.rows = pgconn.NewCommandTag("DELETE 0").RowsAffected() }
	s.FollowLibrarySource = false
	s.ExpectViolation(t, "", "NoRows")
}

// The parser multiplies by ten once more after the last digit, which the
// checker's integers do not hold after a tenth digit.
func TestCommandTagTenDigits(t *testing.T) {
	run := func(b *box) { b.ok = pgconn.NewCommandTag("UPDATE 1000000000").RowsAffected() == 1000000000 }
	if !scenariotest.Run(t, fresh, run).ok {
		t.Fatal("Go does not count ten digits")
	}
	scenariotest.Unfinished(t, following(run, "Ten", observed), "")
	scenariotest.Unfinished(t, following(run, "Ten", opposite), "")
}

func TestSealedSiblings(t *testing.T) {
	insert := func(b *box) { b.ok = pgconn.NewCommandTag("INSERT 0 1").Insert() }
	refuses(t, insert, nil, "pgconn.CommandTag).Insert -> strings.HasPrefix -> internal/stringslite.HasPrefix: body outside the admission list")
	refuses(t, func(b *box) { b.ok = tags.Limit().Size() == 3 }, nil, "tags.Limit: body outside the admission list: it uses limit")
	refuses(t, func(b *box) {
		tag, err := tags.Parse("abc")
		b.ok = err == nil && tag.Size() == 3
	}, nil, "cannot combine")
}

var stored = tags.Quotient(6, 2).Size

// A method value carries a receiver, which may come from a place the check
// does not read, as a package variable's initializer.
func TestStoredMethod(t *testing.T) {
	const want = "kept in a value"
	refuses(t, func(b *box) {
		rows := pgconn.NewCommandTag("UPDATE 12").RowsAffected
		b.ok = rows() == 12
	}, nil, want)
	refuses(t, func(b *box) { b.ok = stored() == 3 }, nil, want)
}

func prefixed(s, p string) bool { return starts(s, p) && len(p) == 6 }
func starts(s, p string) bool   { return s[0] == p[0] }
func sampled(s, p string) bool  { return library.Other() == 2 && len(s) > len(p) }

// A stub runs as the scenario's own code, also where a library body calls
// it. What it samples still cannot meet a followed value.
func TestStubInFollowedBody(t *testing.T) {
	insert := func(b *box) { b.ok = pgconn.NewCommandTag("INSERT 0 1").Insert() }
	agrees(t, insert, map[string]any{"strings.HasPrefix": prefixed})
	refuses(t, insert, map[string]any{"strings.HasPrefix": sampled}, "cannot combine")
}

func makeSeed() int { return 5 }

// Go initializes seed before Setup runs. Only stubs that library bodies
// call read it.
var seed = makeSeed()

func TestStubReadsInitializedVariable(t *testing.T) {
	const read = "go.kenn.io/go2tla/internal/scenarios/boundary/testdata/right.Read"
	for name, tc := range map[string]struct {
		run          func(*box)
		key          string
		stub, broken any
	}{
		"direct": {
			func(b *box) { b.ok = tags.Remote().Size() == 5 }, read,
			func() int { return seed },
			func() int { return seed + 1 },
		},
		"forwarded": {
			func(b *box) { b.ok = tags.Forwarded(2).Size() == 5 }, "library.Pick[int]",
			func(_, _ int, _ bool) int { return seed },
			func(_, _ int, _ bool) int { return seed + 1 },
		},
		"generic receiver": {
			func(b *box) { b.ok = tags.NewCount(3).Twice() == 10 }, "tags.Count[int].Value",
			func(tags.Count[int]) int { return seed },
			func(tags.Count[int]) int { return seed + 1 },
		},
	} {
		t.Run(name, func(t *testing.T) {
			agrees(t, tc.run, map[string]any{tc.key: tc.stub})
			s := following(tc.run, "Agrees", observed)
			s.Stubs = map[string]any{tc.key: tc.broken}
			s.ExpectViolation(t, "", "Agrees")
		})
	}
}

// With its count stubbed, nothing looks into the tag. Its constructor then
// stays an ordinary call, so the sample beside it does not refuse the check.
func TestStubbedReader(t *testing.T) {
	run := func(b *box) {
		tag := pgconn.NewCommandTag("DELETE 0")
		if library.Other() != 2 {
			b.rows = tag.RowsAffected()
		}
		b.ok = b.rows == 0
	}
	const count = "pgconn.CommandTag.RowsAffected"
	agrees(t, run, map[string]any{count: func(pgconn.CommandTag) int64 { return 0 }})
	s := following(run, "Agrees", observed)
	s.Stubs = map[string]any{count: func(pgconn.CommandTag) int64 { return 1 }}
	s.ExpectViolation(t, "", "Agrees")
	refuses(t, run, nil, "cannot combine")
	// A method the constructor's own body calls says nothing about the
	// scenario.
	inner := func(b *box) {
		tag := tags.Longest("a", "bcd")
		b.ok = tag.Size() == 3 || library.Other() != 2 && tag.Size() == 3
	}
	agrees(t, inner, map[string]any{"tags.Tag.Size": func(tags.Tag) int { return 3 }})
	// Another method is still read, and commits the constructor.
	both := func(b *box) {
		tag := pgconn.NewCommandTag("INSERT 0 3")
		b.ok = tag.Insert() && tag.RowsAffected() == 3
	}
	agrees(t, both, map[string]any{"pgconn.CommandTag.Insert": func(pgconn.CommandTag) bool { return true }})
}

func TestNestedHelpers(t *testing.T) {
	agrees(t, func(b *box) {
		one, none := tags.New("abc"), tags.New("")
		b.ok = one.Size() == 3 && none.Size() == -1 && none.Text() == "none" && none.Longer(one) == one
	}, nil)
	// Each refusal names the call path and the file of the body it is in.
	refuses(t, func(b *box) { b.ok = tags.Deep("abc").Size() == 3 }, nil,
		"library.go:", "tags.Deep -> go.kenn.io/go2tla/internal/scenarios/boundary/testdata/library.Last: body outside the admission list")
	refuses(t, func(b *box) { b.ok = tags.Shallow("abc").Size() == 3 }, nil,
		"tags.go:", "tags.Shallow: body outside the admission list: its variable sizes")
}

// Go stops at the division before the second write.
func TestFollowedPanic(t *testing.T) {
	run := func(b *box) { b.rows = 1; b.rows = int64(tags.Quotient(1, len(b.tag.String())).Size()) }
	b := fresh()
	want := scenariotest.GoPanic(t, b, run)
	if b.rows != 1 {
		t.Fatalf("Go left %d", b.rows)
	}
	scenariotest.Panic(t, following(run, "Rows", func(b *box) bool { return b.rows == 0 || b.rows == 1 }), "", want)
}

// This package refers to one client.Read. The other is reached only in the
// body of tags.Remote, where the short name must not bind it.
func TestStubOwners(t *testing.T) {
	run := func(b *box) { b.ok = tags.Remote().Size() == left.Read() }
	one := func() int { return 1 }
	refuses(t, run, map[string]any{"client.Read": one}, `ambiguous stub "client.Read"`)
	const path = "go.kenn.io/go2tla/internal/scenarios/boundary/testdata/"
	stubs := map[string]any{path + "left.Read": one, path + "right.Read": one}
	agrees(t, run, stubs)
	stubs[path+"right.Read"] = func() int { return 2 }
	s := following(run, "Agrees", observed)
	s.Stubs = stubs
	s.ExpectViolation(t, "", "Agrees")
	// The short name still binds the one function this package can mean.
	s = scenariotest.One(fresh, func(b *box) { b.ok = left.Read() == 1 }, "Short", observed)
	s.Stubs = map[string]any{"client.Read": one}
	s.Verify(t, "")
}

func sameLeft(a, b left.Item) bool { return library.Same(a, b) }

func TestInstancePaths(t *testing.T) {
	run := func(b *box) { b.ok = sameLeft(left.Item{N: 1}, left.Item{N: 1}) }
	s := scenariotest.One(fresh, run, "Same", observed)
	const key = "library.Same[go.kenn.io/go2tla/internal/scenarios/boundary/testdata/left.Item]"
	s.Stubs = map[string]any{key: func(a, b left.Item) bool { return a == b }}
	s.Verify(t, "")
	s.Stubs[key] = func(a, b left.Item) bool { return a != b }
	s.ExpectViolation(t, "", "Same")
}

func twice[N int | int64](n N) N { return tags.NewCount(n).Plus(n).Value() }

// A generic receiver is read with the type arguments of the call, also
// inside a generic function of the scenario's package.
func TestGenericReceivers(t *testing.T) {
	agrees(t, func(b *box) {
		small, large := tags.NewCount(2), tags.NewCount[int64](40)
		b.ok = small.Plus(1).Value() == 3 && large.Plus(2).Value() == 42 && small == tags.NewCount(2)
	}, nil)
	agrees(t, func(b *box) { b.ok = twice(3) == 6 && twice(int64(4)) == 8 }, nil)
	// The result is a tag only in this instance of Keep.
	agrees(t, func(b *box) { b.ok = tags.Keep(tags.New("abc")).Size() == 3 }, nil)
}

// A stub is named by the instance, also where the call is in a generic body
// of the scenario or of the library.
func TestGenericMethodStubs(t *testing.T) {
	run := func(b *box) { b.ok = twice(3) == 6 }
	s := following(run, "Agrees", observed)
	s.Stubs = map[string]any{"tags.Count[int].Plus": func(c tags.Count[int], n int) tags.Count[int] { return tags.NewCount(c.Value() + n) }}
	s.Verify(t, "")
	s.Stubs = map[string]any{"tags.Count[int].Plus": func(c tags.Count[int], _ int) tags.Count[int] { return c }}
	s.ExpectViolation(t, "", "Agrees")

	s = following(func(b *box) { b.ok = tags.NewCount(3).Twice() == 6 }, "Agrees", observed)
	s.Verify(t, "")
	s.Stubs = map[string]any{"tags.Count[int].Value": func(tags.Count[int]) int { return 3 }}
	s.Verify(t, "")
	s.Stubs = map[string]any{"tags.Count[int].Value": func(tags.Count[int]) int { return 4 }}
	s.ExpectViolation(t, "", "Agrees")
}
