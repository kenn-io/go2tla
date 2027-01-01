// Package durations holds the model's time.Duration to Go's. The checker
// computes in 32 bits, which a duration of nanoseconds leaves after 2.1s.
package durations

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"math"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"uuid"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenarios/clockmix/lib"
	"go.kenn.io/go2tla/internal/scenariotest"
)

type box struct {
	ok     bool
	nilID  bool
	n      int
	d      time.Duration
	limits map[time.Duration]int
	waits  map[string]time.Duration
	legs   map[string]lib.Leg
	all    []time.Duration
	config config
	text   string
	err    error
	wait   wait
}

// wait gets the methods of a duration from the one it embeds.
type wait struct{ time.Duration }

// exactly is a lib.Getter of the package.
type exactly int64

func (n exactly) N() int64 { return int64(n) }

func held(int64) lib.Holder     { return lib.Holder{G: exactly(600_001)} }
func buried(int64) *lib.Deep    { return &lib.Deep{In: lib.Holder{G: exactly(600_001)}} }
func failed(string) lib.Failure { return lib.Failure{Err: errors.New("10m0s")} }

type config struct {
	name    string
	timeout time.Duration
}

// paced gets the fields of a config from the one it embeds.
type paced struct {
	config
	n int
}

func fresh() *box {
	return &box{n: 3, d: 10 * time.Minute, config: config{"poll", 90 * time.Second}}
}

func observed(b *box) bool { return !go2tla.Done("a") || b.ok }
func opposite(b *box) bool { return !go2tla.Done("a") || !b.ok }

// limit is a package variable the code reads, longer than 32 bits hold.
var limit = 36 * time.Hour

// interval is a type of its own, an integer in the model.
type interval time.Duration

// agrees runs the actor in Go, where it must set ok, and holds the model to
// it: the rule passes and its opposite fails. The actor also follows a
// library call, which the check refuses beside anything approximate, so a
// pass says the model computed each duration exactly.
func agrees(t *testing.T, run func(*box)) {
	t.Helper()
	if !scenariotest.Run(t, fresh, run).ok {
		t.Fatal("Go does not set ok")
	}
	check := scenariotest.One(fresh, run, "Agrees", observed)
	check.Verify(t)
	check.Rules["Agrees"] = opposite
	check.ExpectViolation(t, "Agrees")

	check.FollowLibrarySource = true
	check.Actors["b"] = func(b *box) { b.nilID = uuid.Nil() == uuid.UUID{} }
	check.Rules["Agrees"] = observed
	check.Verify(t)
}

func TestDurationsAgreeWithGo(t *testing.T) {
	for name, run := range map[string]func(*box){
		"minutes to days": func(b *box) {
			day := 24 * time.Hour
			b.ok = b.d+day == 24*time.Hour+10*time.Minute && b.d*144 == day && day/b.d == 144 && limit > day
		},
		"doubled": func(b *box) {
			d := 2 * time.Second
			d *= 2
			b.ok = d == 4*time.Second && int(d/time.Second) == 4
		},
		"an attempt times a unit": func(b *box) {
			wait := time.Duration(b.n) * time.Hour
			b.ok = wait == 3*time.Hour && wait < limit && time.Duration(b.n*b.n)*time.Second == 9*time.Second
		},
		"negative": func(b *box) {
			d := -b.d
			b.ok = d < 0 && d+b.d == 0 && d < -time.Minute && d/time.Minute == -10 && (d-1)%time.Second == -1 && d.Abs() == b.d
		},
		"stepped by one": func(b *box) {
			b.d++
			b.ok = b.d > 10*time.Minute
			b.d -= 2
			b.ok = b.ok && b.d < 10*time.Minute
			b.d++
			b.ok = b.ok && b.d == 10*time.Minute
		},
		"backoff": func(b *box) {
			wait := time.Second << b.n
			b.ok = wait == 8*time.Second && min(wait*100, time.Minute) == time.Minute && max(wait, b.d) == b.d && b.d>>1 == 5*time.Minute
		},
		"counted": func(b *box) {
			b.ok = b.d.Milliseconds() == 600_000 && (-1500*time.Microsecond).Milliseconds() == -1 && b.config.timeout.Microseconds() == 90_000_000 && time.Duration(b.n).Nanoseconds() == 3
		},
		"whole seconds": func(b *box) {
			b.ok = int(b.d.Seconds()) == 600 && int64((-b.config.timeout).Seconds()) == -90
		},
		"truncated": func(b *box) {
			d := b.d + 1500*time.Millisecond
			b.ok = d.Truncate(time.Second) == b.d+time.Second && (-d).Truncate(time.Minute) == -b.d && d.Truncate(0) == d
		},
		"converted": func(b *box) {
			short := 1500 * time.Millisecond
			b.ok = int(short) == 1_500_000_000 && time.Duration(int64(short)) == short && time.Duration(interval(short)) == short
		},
		"milliseconds from an integer": func(b *box) {
			ms := 86_400_000
			b.ok = time.Duration(ms)*time.Millisecond == 24*time.Hour
		},
		"the ends of the range": func(b *box) {
			top := time.Duration(math.MaxInt64)
			bottom := time.Duration(math.MinInt64)
			b.ok = bottom+top == -1 && top > limit && bottom < -limit && bottom.Abs() == top
		},
		"a key and a field": func(b *box) {
			b.limits = map[time.Duration]int{time.Minute: 1, time.Hour: 2}
			b.limits[b.config.timeout]++
			other := b.config
			other.timeout = 2*time.Minute - 30*time.Second
			b.ok = b.limits[90*time.Second] == 1 && b.limits[60*time.Minute] == 2 && other == b.config
		},
		"seconds as nanoseconds": func(b *box) {
			b.ok = time.Duration((1500*time.Millisecond+b.d).Seconds()) == 601 && time.Duration((b.d/1200).Seconds()) == 0
		},
		"sizes and indexes": func(b *box) {
			made := make([]bool, b.d/time.Minute)
			first := []int{7, 9, 11}
			b.ok = len(made) == 10 && first[b.config.timeout/time.Minute] == 9 && len(first[b.config.timeout/time.Minute:]) == 2
		},
		"beside bytes read as text": func(b *box) {
			b.config.name = string([]byte(b.config.name))
			b.d += time.Minute
			b.ok = b.config.name == "poll" && b.d == 11*time.Minute
		},
		"through a pointer": func(b *box) {
			d := 3 * time.Second
			p := &d
			b.ok = p.Milliseconds() == 3000 && p.Round(2*time.Second) == 4*time.Second && p.String() == "3s"
		},
		"embedded": func(b *box) {
			b.wait = wait{3 * time.Second}
			b.ok = b.wait.Milliseconds() == 3000 && b.wait.Truncate(2*time.Second) == 2*time.Second && b.wait.Abs() == b.wait.Duration
		},
		"rounded": func(b *box) {
			d := 3 * time.Second
			b.ok = d.Round(time.Second) == 3*time.Second && (1500*time.Millisecond).Round(time.Second) == 2*time.Second && (-1500*time.Millisecond).Round(time.Second) == -2*time.Second &&
				(b.d+29*time.Second).Round(time.Minute) == b.d && b.d.Round(0) == b.d && time.Duration(math.MaxInt64).Round(time.Hour) == math.MaxInt64 && time.Duration(math.MinInt64).Round(time.Hour) == math.MinInt64
		},
		"as text": func(b *box) {
			b.ok = b.d.String() == "10m0s" && (-b.config.timeout).String() == "-1m30s" && (1500*time.Microsecond).String() == "1.5ms" && time.Duration(b.n).String() == "3ns" && (b.d*0).String() == "0s"
		},
		"the bytes of a text": func(b *box) {
			// This file names the sign of a microsecond nowhere else.
			d := time.Duration(b.n) * time.Microsecond
			b.ok = len(d.String()) == 4 && d.String()[3] == 's'
		},
		"parsed from a constant": func(b *box) {
			d, err := time.ParseDuration("1h15m30.918273645s")
			b.ok = err == nil && d == time.Hour+15*time.Minute+30*time.Second+918273645
		},
		"switched on": func(b *box) {
			switch b.d {
			case time.Minute:
			case 600 * time.Second:
				b.ok = true
			}
		},
	} {
		t.Run(name, func(t *testing.T) { agrees(t, run) })
	}
}

// The model sorts by insertion, which a check that follows library source
// takes for an approximation, so these rows leave the followed call out. Each
// sorts a slice of its own, so one broken sort cannot hide behind another.
func TestSortedDurationsAgreeWithGo(t *testing.T) {
	for name, run := range map[string]func(*box){
		"Sort": func(b *box) {
			b.all = []time.Duration{time.Hour, -time.Hour, time.Minute}
			slices.Sort(b.all)
			b.ok = b.all[0] == -time.Hour && b.all[1] == time.Minute && b.all[2] == time.Hour
		},
		"SortFunc": func(b *box) {
			b.all = []time.Duration{time.Minute, time.Hour, -time.Hour}
			compare := cmp.Compare[time.Duration]
			slices.SortFunc(b.all, compare)
			b.ok = b.all[0] == -time.Hour && b.all[1] == time.Minute && b.all[2] == time.Hour
		},
		"Contains and Compare": func(b *box) {
			b.all = []time.Duration{time.Hour, time.Minute}
			b.ok = slices.Contains(b.all, 60*time.Second) && !slices.Contains(b.all, time.Second) && cmp.Compare(b.all[0], b.all[1]) == 1
		},
	} {
		t.Run(name, func(t *testing.T) {
			if !scenariotest.Run(t, fresh, run).ok {
				t.Fatal("Go does not set ok")
			}
			scenariotest.Verify(t, fresh, run, "Agrees", observed)
			scenariotest.Breaks(t, fresh, run, "Opposite", opposite)
		})
	}
}

// A rule reads durations as the code does.
func TestARuleComparesDurations(t *testing.T) {
	run := func(b *box) { b.d *= 6 }
	scenariotest.Verify(t, fresh, run, "Hour", func(b *box) bool {
		return !go2tla.Done("a") || b.d == time.Hour && b.d > 59*time.Minute && b.d <= 3600*time.Second
	})
	scenariotest.Breaks(t, fresh, run, "Shorter", func(b *box) bool { return b.d < time.Hour })
}

// fmt prints a duration by its String method, or as a number with %d.
func TestPrintingADuration(t *testing.T) {
	for name, run := range map[string]func(*box){
		"digits":            func(b *box) { b.ok = fmt.Sprintf("%d", 1500*time.Microsecond) == "1500000" },
		"padded":            func(b *box) { b.ok = fmt.Sprintf("%06d", time.Microsecond) == "001000" },
		"printed":           func(b *box) { b.ok = fmt.Sprint(b.d) == "10m0s" },
		"printed on a line": func(b *box) { b.ok = fmt.Sprintln(b.d) == "10m0s\n" },
		"text": func(b *box) {
			b.ok = fmt.Sprintf("after %v, %s and %q", b.d, b.config.timeout, time.Second) == `after 10m0s, 1m30s and "1s"`
		},
		"an error of parsing": func(b *box) {
			d, err := time.ParseDuration("soon")
			b.ok = err != nil && d == 0
		},
		"error": func(b *box) { b.err = fmt.Errorf("no answer in %s", b.d); b.ok = b.err.Error() == "no answer in 10m0s" },
	} {
		t.Run(name, func(t *testing.T) {
			if !scenariotest.Run(t, fresh, run).ok {
				t.Fatal("Go does not set ok")
			}
			scenariotest.Verify(t, fresh, run, "Agrees", observed)
			scenariotest.Breaks(t, fresh, run, "Opposite", opposite)
		})
	}
	for want, run := range map[string]func(*box){
		"reads the text of a time.Duration at":  func(b *box) { b.ok = fmt.Sprintf("%x", b.d) == "" },
		"reads the text of a *time.Duration at": func(b *box) { p := &b.d; b.ok = fmt.Sprintf("%v", p) == "" },
		"reads the text of a *wait at":          func(b *box) { p := &wait{b.d}; b.ok = fmt.Sprintf("%v", p) == "" },
		"reads the text of a float64 at":        func(b *box) { b.ok = fmt.Sprintf("%v", b.d.Hours()) == "" },
	} {
		scenariotest.UnfinishedBecause(t, scenariotest.One(fresh, run, "Any", observed), want)
	}
}

// Each rule here holds for every sample of an integer, a text or a duration,
// -1, 0 and 1 among them, and Go breaks it. None may pass.
func TestNoDurationIsSampled(t *testing.T) {
	for name, run := range map[string]func(*box){
		"a pointer's milliseconds": func(b *box) { d := 3 * time.Second; p := &d; b.ok = p.Milliseconds() < 3 },
		"rounded":                  func(b *box) { d := 3 * time.Second; b.ok = d.Round(time.Second) < time.Second },
		"embedded":                 func(b *box) { b.wait = wait{3 * time.Second}; b.ok = b.wait.Milliseconds() < 3 },
		"parsed":                   func(b *box) { d, _ := time.ParseDuration("1h"); b.ok = d < time.Second },
		"text":                     func(b *box) { b.ok = b.d.String() != "10m0s" },
	} {
		t.Run(name, func(t *testing.T) {
			if scenariotest.Run(t, fresh, run).ok {
				t.Fatal("Go keeps the rule, and the fixture is written to break it")
			}
			scenariotest.Breaks(t, fresh, run, "Sampled", observed)
		})
	}
	// The text of one microsecond takes four bytes, and no other text here does.
	short := func(b *box) { b.ok = len(fmt.Sprint(time.Microsecond+b.d-b.d)) == 4 }
	scenariotest.Verify(t, fresh, short, "Bytes", observed)
	scenariotest.Breaks(t, fresh, short, "NoBytes", opposite)
	// What else Sprint is given may write as it prints itself.
	writes := func(b *box) { _ = fmt.Sprint(b.d, noisy{&b.n}) }
	if err := scenariotest.One(fresh, writes, "Any", observed).Check(t.Context()); err == nil || !strings.Contains(err.Error(), "noisy") {
		t.Errorf("want the String method that writes refused, got %v", err)
	}
	for name, run := range map[string]func(*box){
		"several values":     func(b *box) { b.ok = fmt.Sprint(b.d, b.n) == "" },
		"an embedding type":  func(b *box) { b.wait = wait{b.d}; b.ok = fmt.Sprint(b.wait) == "" },
		"an interface":       func(b *box) { var held any = b.d; b.ok = fmt.Sprint(held) == "" },
		"a slice's elements": func(b *box) { all := []any{b.d}; b.ok = fmt.Sprint(all...) == "" },
	} {
		for _, rule := range []func(*box) bool{observed, opposite} {
			t.Run("Sprint of "+name, func(t *testing.T) {
				scenariotest.UnfinishedBecause(t, scenariotest.One(fresh, run, "Sampled", rule), "reads fmt.Sprint at")
			})
		}
	}
	through := func(b *box) { var s fmt.Stringer = b.d; b.ok = s.String() == "" }
	scenariotest.UnfinishedBecause(t, scenariotest.One(fresh, through, "Sampled", observed), "reads fmt.Stringer.String at")
	hours := func(b *box) { b.ok = b.d.Hours() != 3 }
	scenariotest.UnfinishedBecause(t, scenariotest.One(fresh, hours, "Sampled", observed), "compares")
	dropped := func(b *box) { var s fmt.Stringer = b.d; _ = s.String(); b.ok = true }
	scenariotest.Verify(t, fresh, dropped, "Dropped", observed)
	stored := func(b *box) { count := b.d.Milliseconds; b.ok = count() < 3 }
	scenariotest.UnfinishedBecause(t, scenariotest.One(fresh, stored, "Sampled", observed), "a method of another package")
}

// A number another package's call gives is a sample, and an exact count of a
// duration would never meet it. Go breaks each rule here, and none may pass.
// What a library gives holds no zero duration the check takes for exact: not in
// a later element of an array, nor under a key its map does not hold.
func TestNoZeroHidesInWhatALibraryGives(t *testing.T) {
	const missed = "under a key a map does not hold"
	tests := map[string]struct {
		run    func(*box)
		reason string
		stub   map[string]any
	}{
		"a later element":     {laterElement, "reads time.Duration.Milliseconds", map[string]any{"lib.Steps": steps}},
		"an array in a field": {laterField, "reads time.Duration.Milliseconds", map[string]any{"lib.Draw": plan}},
		"a missing key":       {missingKey, missed, map[string]any{"lib.Waits": waits}},
		"a map in a field":    {missingField, missed, map[string]any{"lib.Draw": plan}},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			inGo := fresh()
			if test.run(inGo); inGo.ok {
				t.Fatal("Go gives a duration that is not zero")
			}
			scenariotest.UnfinishedBecause(t, scenariotest.One(fresh, test.run, "Any", func(*box) bool { return true }), test.reason)
			check := scenariotest.One(fresh, test.run, "Zero", observed)
			check.Stubs = test.stub
			check.ExpectViolation(t, "Zero")
		})
	}
	// What stands beside a duration in a later element varies as before.
	one := func(b *box) { f := lib.Flags(b.d); b.ok = f[0].On == f[1].On }
	scenariotest.Breaks(t, fresh, one, "Alike", observed)
	// A key made in the lookup is made once.
	once := func(b *box) {
		m := map[*made]time.Duration{}
		m[&made{}] += time.Second
		for key := range m {
			key.found = true
		}
	}
	found := func(b *box) bool {
		for _, m := range go2tla.All[*made]() {
			if go2tla.Done("a") && !m.found {
				return false
			}
		}
		return true
	}
	scenariotest.Verify(t, fresh, once, "Found", found)
	// Two elements may differ, and each may be zero or not.
	differ := func(b *box) { s := lib.Steps(b.d); b.ok = s[1] == s[2] }
	scenariotest.Breaks(t, fresh, differ, "Same", observed)
	scenariotest.Breaks(t, fresh, differ, "Other", opposite)

	// A rule reads such a map too, and one of the package's own stays exact.
	keep := func(b *box) { b.waits = lib.Waits(b.d) }
	none := func(b *box) bool { return b.waits["last"] == 0 }
	const inRule = "a rule reads a time or a duration under a key a map does not hold"
	scenariotest.UnfinishedBecause(t, scenariotest.One(fresh, keep, "None", none), inRule)
	byName := func(b *box) { p := lib.Draw(b.d); b.legs = p.Named }
	copied := func(b *box) bool { leg := b.legs["last"]; return leg.Out == 0 }
	scenariotest.UnfinishedBecause(t, scenariotest.One(fresh, byName, "None", copied), inRule)
	own := func(b *box) { b.waits = map[string]time.Duration{"first": b.d} }
	scenariotest.Verify(t, fresh, own, "None", none)
	scenariotest.Breaks(t, fresh, own, "NoFirst", func(b *box) bool { return b.waits["first"] == 0 })
	asked := func(b *box) { d, ok := lib.Waits(b.d)["last"]; b.ok = ok || d == 0 }
	scenariotest.Verify(t, fresh, asked, "ZeroWhereMissing", observed)
}

type made struct{ found bool }

// A map the check does not hold is refused where a library gives it, too: the
// model has it only as nil, which would read as empty.
func TestAMapTheCheckDoesNotHoldIsNotEmpty(t *testing.T) {
	at := time.Unix(1000, 0)
	for name, run := range map[string]func(*box){
		"a key":     func(b *box) { b.ok = lib.At(0)[time.Unix(1000, 0)] == 0 },
		"its ok":    func(b *box) { _, ok := lib.At(0)[time.Unix(1000, 0)]; b.ok = !ok },
		"its count": func(b *box) { b.ok = len(lib.At(0)) == 0 },
		"an update": func(b *box) {
			defer func() { b.ok = recover() != nil }()
			lib.At(0)[time.Unix(1000, 0)] += 1
		},
		"a callback": func(b *box) {
			b.ok = true
			maps.DeleteFunc(lib.At(0), func(time.Time, int) bool {
				b.ok = false
				return false
			})
		},
	} {
		t.Run(name, func(t *testing.T) {
			inGo := fresh()
			if run(inGo); inGo.ok {
				t.Fatalf("Go finds an entry at %v", at)
			}
			scenariotest.Refused(t, scenariotest.One(fresh, run, "Empty", observed), "does not read a map keyed by time.Time")
		})
	}
	// One it holds is read in the same three ways.
	held := func(b *box) { _, ok := lib.Waits(b.d)["last"]; b.ok = !ok && len(lib.Waits(b.d)) < 2 }
	scenariotest.Breaks(t, fresh, held, "Read", observed)
	scenariotest.Breaks(t, fresh, func(b *box) { _, b.ok = lib.Waits(b.d)["last"] }, "Missed", observed)
	scenariotest.Breaks(t, fresh, func(b *box) { b.ok = len(lib.Waits(b.d)) == 0 }, "Empty", observed)
}

func laterElement(b *box) { b.ok = lib.Steps(b.d)[1].Milliseconds() == 0 }
func laterField(b *box)   { b.ok = lib.Draw(b.d).Legs[1].Back.Milliseconds() == 0 }
func missingKey(b *box)   { b.ok = lib.Waits(b.d)["last"] == 0 }
func missingField(b *box) { b.ok = lib.Draw(b.d).By["last"] == 0 }

func steps(time.Duration) [3]time.Duration { return [3]time.Duration{1, time.Minute, 1} }

func waits(time.Duration) map[string]time.Duration {
	return map[string]time.Duration{"last": time.Minute}
}

func plan(time.Duration) lib.Plan {
	return lib.Plan{Legs: [2]lib.Leg{{}, {Back: time.Minute}}, By: map[string]time.Duration{"last": time.Minute}}
}

func TestACountIsNotComparedWithASample(t *testing.T) {
	for name, run := range map[string]func(*box){
		"milliseconds":     func(b *box) { n, _ := strconv.Atoi(b.text); b.ok = b.d.Milliseconds() >= int64(n) },
		"a quotient":       func(b *box) { n, _ := strconv.Atoi(b.text); b.ok = int(b.d/time.Second) >= n },
		"seconds":          func(b *box) { n, _ := strconv.Atoi(b.text); b.ok = int(b.d.Seconds()) >= n },
		"nanoseconds":      func(b *box) { n, _ := strconv.Atoi(b.text); b.ok = int(b.d/600) >= n },
		"a text":           func(b *box) { b.ok = b.d.String() != strconv.Quote(b.text) },
		"a formatted text": func(b *box) { b.ok = fmt.Sprintf("in %v", b.d) != strconv.Quote(b.text) },
		"formatted digits": func(b *box) { b.ok = fmt.Sprintf("%d", b.d/600) != strconv.Quote(b.text) },
		"a printed text":   func(b *box) { b.ok = fmt.Sprint(b.d) != strconv.Quote(b.text) },
		"an embedded library type": func(b *box) {
			var l lener = struct{ *bytes.Reader }{bytes.NewReader(nil)}
			b.ok = int(b.d/time.Second) >= l.Len()
		},
		"an embedded library value": func(b *box) {
			var m fmt.Stringer = struct{ time.Month }{time.December}
			b.ok = b.d.String() != m.String()
		},
		"through a library": func(b *box) { var l lener = bytes.NewReader(nil); b.ok = int(b.d/time.Second) >= l.Len() },
	} {
		t.Run(name, func(t *testing.T) {
			for _, rule := range []func(*box) bool{observed, opposite} {
				scenariotest.UnfinishedBecause(t, scenariotest.One(fresh, run, "Any", rule), "beside numbers or texts it made up")
			}
		})
	}

	made := func(b *box) { n, _ := strconv.Atoi(b.text); b.ok = b.d > time.Duration(n)*time.Second }
	scenariotest.Breaks(t, fresh, made, "Any", observed)
	scenariotest.Breaks(t, fresh, made, "None", opposite)

	// With a stub for the call, the check finds what Go does.
	check := scenariotest.One(fresh, func(b *box) { n, _ := strconv.Atoi(b.text); b.ok = b.d.Milliseconds() >= int64(n) }, "Longer", observed)
	check.Stubs = map[string]any{"strconv.Atoi": func(string) (int, error) { return 600_001, nil }}
	check.ExpectViolation(t, "Longer")
	check.Stubs = map[string]any{"strconv.Atoi": func(string) (int, error) { return 600_000, nil }}
	check.Verify(t)

	// The message names every call to stub, also one the code reaches later.
	later := func(b *box) {
		n, _ := strconv.Atoi(b.text)
		b.ok = b.d.Milliseconds() >= int64(n)
		b.text = strconv.Quote(b.text)
	}
	scenariotest.UnfinishedBecause(t, scenariotest.One(fresh, later, "Any", observed), "(strconv.Atoi, strconv.Quote)")

	// A call through a variable is named by the function, which takes the stub.
	stored := func(b *box) { parse := strconv.Atoi; n, _ := parse(b.text); b.ok = b.d.Milliseconds() >= int64(n) }
	scenariotest.UnfinishedBecause(t, scenariotest.One(fresh, stored, "Any", observed), "(strconv.Atoi)")
	search := func(b *box) {
		index := strings.IndexFunc
		b.ok = b.d.Milliseconds() >= int64(index(b.text, func(r rune) bool { return r == 'x' }))
	}
	scenariotest.UnfinishedBecause(t, scenariotest.One(fresh, search, "Any", observed), "(strings.IndexFunc)")

	// What a library gives may hide a number or a text in a field. It may also
	// give none, and then nothing is compared.
	compared := func(b *box) bool { return b.n != 7 || b.ok }
	for name, test := range map[string]struct {
		run  func(*box)
		stub map[string]any
	}{
		"a number": {func(b *box) {
			if h := lib.Hold(600_001); h.G != nil {
				b.n, b.ok = 7, b.d.Milliseconds() >= h.G.N()
			}
		}, map[string]any{"lib.Hold": held}},
		"behind a pointer": {func(b *box) {
			if d := lib.Bury(600_001); d != nil && d.In.G != nil {
				b.n, b.ok = 7, b.d.Milliseconds() >= d.In.G.N()
			}
		}, map[string]any{"lib.Bury": buried}},
		"an error's text": {func(b *box) {
			if f := lib.Fail("10m0s"); f.Err != nil {
				b.n, b.ok = 7, b.d.String() != f.Err.Error()
			}
		}, map[string]any{"lib.Fail": failed}},
	} {
		t.Run(name, func(t *testing.T) {
			inGo := fresh()
			if test.run(inGo); inGo.n != 7 || inGo.ok {
				t.Fatal("Go finds the number too large, or the texts equal")
			}
			for _, rule := range []func(*box) bool{compared, func(b *box) bool { return b.n != 7 || !b.ok }} {
				scenariotest.UnfinishedBecause(t, scenariotest.One(fresh, test.run, "Any", rule), "beside numbers or texts it made up")
			}
			check := scenariotest.One(fresh, test.run, "Any", compared)
			check.Stubs = test.stub
			check.ExpectViolation(t, "Any")
		})
	}

	// A method of the package is no guess, also through an interface, and nor
	// is a count that only goes to a logger.
	own := func(b *box) {
		var c counter = sized{600}
		if n, err := c.Count(); err != nil || int(b.d/time.Second) != n {
			return
		}
		var l lener = sized{600}
		b.ok = int(b.d/time.Second) == l.Len() && b.d == time.Duration(l.Len())*time.Second
	}
	scenariotest.Verify(t, fresh, own, "Agrees", observed)
	scenariotest.Breaks(t, fresh, own, "Opposite", opposite)
	logged := func(b *box) {
		n, _ := strconv.Atoi(b.text)
		slog.Info("polled", "took", b.d.Milliseconds(), "for", b.d.String())
		b.ok = n > 0
	}
	// Go drops these or only logs them, so a count past 32 bits is no trouble.
	unread := func(b *box) {
		var s fmt.Stringer = b.d
		slog.Info("polled", "ns", b.d.Nanoseconds(), "took", s.String())
		_ = b.d.Nanoseconds()
		_ = s.String()
		b.ok = b.d == 10*time.Minute
	}
	scenariotest.Verify(t, fresh, unread, "Agrees", observed)
	scenariotest.Breaks(t, fresh, unread, "Opposite", opposite)
	scenariotest.Breaks(t, fresh, logged, "Always", observed)
	scenariotest.Breaks(t, fresh, logged, "Never", opposite)
}

type lener interface{ Len() int }

type sized struct{ n int }

func (s sized) Len() int { return s.n }

type counter interface{ Count() (int, error) }

func (s sized) Count() (int, error) { return s.n, nil }

// noisy counts how often fmt prints it.
type noisy struct{ n *int }

func (n noisy) String() string { *n.n++; return "" }

// Go wraps a duration past 292 years around, and converts a long one to a
// number the checker does not hold. Neither may pass.
func TestADurationTheModelCannotHoldEndsTheCheck(t *testing.T) {
	for name, tc := range map[string]struct {
		run  func(*box)
		want string
	}{
		"a sum past the range":         {func(b *box) { b.d += math.MaxInt64 }, "left the range of its type"},
		"a difference past the range":  {func(b *box) { b.d = math.MinInt64; b.d -= limit }, "left the range of its type"},
		"a product past the range":     {func(b *box) { b.d *= time.Duration(b.n) * time.Hour }, "left the range of its type"},
		"a product that wraps to zero": {func(b *box) { b.d = 1 << 62; b.d *= -4 }, "left the range of its type"},
		"seconds a float64 rounds up":  {func(b *box) { b.d = 200*24*time.Hour - 1; b.n = int(b.d.Seconds()) }, "round up"},
		"a shift past the range":       {func(b *box) { b.d <<= 40 }, "left the range of its type"},
		"the least value negated":      {func(b *box) { b.d = math.MinInt64; b.d = -b.d }, "left the range of its type"},
		"ten minutes in nanoseconds":   {func(b *box) { b.ok = int(b.d) > 5 }, "reads an integer of a time.Duration at"},
		"a month in milliseconds":      {func(b *box) { b.ok = (b.d * 4320).Milliseconds() > 5 }, "reads time.Duration.Milliseconds at"},
	} {
		t.Run(name, func(t *testing.T) {
			scenariotest.Run(t, fresh, tc.run)
			for _, rule := range []func(*box) bool{observed, opposite} {
				scenariotest.UnfinishedBecause(t, scenariotest.One(fresh, tc.run, "Any", rule), tc.want)
			}
		})
	}
	scenariotest.PanicWithPrefix(t, scenariotest.One(fresh, func(b *box) { b.d /= time.Duration(b.n - 3) }, "Any", observed), "panic: runtime error: integer divide by zero")
}

// A duration a library call gives compares either way, however long.
func TestALibrarysDurationComparesEitherWay(t *testing.T) {
	for name, run := range map[string]func(*box){
		"long":     func(b *box) { b.ok = rand.N(100*time.Hour) > 24*time.Hour },
		"doubled":  func(b *box) { b.ok = rand.N(time.Hour)*2 < time.Minute },
		"negative": func(b *box) { b.ok = rand.N(time.Hour)-time.Minute < 0 },
		"zero":     func(b *box) { b.ok = rand.N(time.Hour) == 0 },
		"promoted": func(b *box) { p := paced{timeout: rand.N(time.Hour), n: 1}; b.ok = p.timeout == 0 },
	} {
		scenariotest.Breaks(t, fresh, run, "Always_"+name, observed)
		scenariotest.Breaks(t, fresh, run, "Never_"+name, opposite)
	}
}
