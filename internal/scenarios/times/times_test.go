// Package times holds the model's time.Time and its clock to Go's.
package times

import (
	"bytes"
	"cmp"
	"context"
	"database/sql"
	"encoding"
	"encoding/gob"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"math/bits"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"uuid"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenarios/clockmix/lib"
	"go.kenn.io/go2tla/internal/scenariotest"
)

type box struct {
	mu        sync.Mutex
	ok, other bool
	n         int
	at        time.Time
	when      *time.Time
	d         time.Duration
	limits    map[time.Duration]int
	now       func() time.Time
	stamp     stamp
	zone      *time.Location
	err       error
	text      string
	rows      []any
	unix      int64
	other64   int64
	config    config
	quota     quota
}

// stamp gets the methods of a time from the one it embeds.
type stamp struct{ time.Time }

// printed counts how often fmt prints it.
type printed struct {
	n *int
	time.Time
}

func (p printed) Format(fmt.State, rune) { *p.n++ }

const day = 24 * time.Hour

func fresh() *box {
	return &box{n: 3, at: time.Unix(1_000_000_000, 5), now: func() time.Time { return time.Unix(1_700_000_000, 0) }}
}

func unix(at time.Time) int64 { return at.UTC().Add(time.Hour).UnixNano() }

type ratio struct {
	n     int
	share float64
}

func observed(b *box) bool { return !modelcheck.Done("a") || b.ok }
func opposite(b *box) bool { return !modelcheck.Done("a") || !b.ok }

// agrees runs the actor in Go, where it must set ok, and holds the model to
// it: the rule passes and its opposite fails. The second check follows a
// library call too, which it refuses beside anything approximate, so a pass
// says the model computed each time exactly.
func agrees(t *testing.T, run func(*box)) {
	t.Helper()
	if !scenariotest.Run(t, fresh, run).ok {
		t.Fatal("Go does not set ok")
	}
	check := scenariotest.One(fresh, run, "Agrees", observed)
	check.Verify(t, "")
	check.Rules["Agrees"] = opposite
	check.ExpectViolation(t, "", "Agrees")

	check.FollowLibrarySource = true
	check.Actors["b"] = func(b *box) { b.other = uuid.Nil() == uuid.UUID{} }
	check.Rules["Agrees"] = observed
	check.Verify(t, "")
}

func TestTimesAgreeWithGo(t *testing.T) {
	for name, run := range map[string]func(*box){
		"ordered": func(b *box) {
			later := b.at.Add(10 * time.Minute)
			b.ok = b.at.Before(later) && !later.Before(b.at) && later.After(b.at) && !b.at.After(b.at) && !b.at.Before(b.at) &&
				b.at.Compare(later) == -1 && later.Compare(b.at) == 1 && b.at.Compare(b.at) == 0 && !b.at.Equal(later) && b.at.Equal(later.Add(-600*time.Second))
		},
		"minutes to days": func(b *box) {
			later := b.at.Add(30*day + time.Nanosecond)
			b.ok = later.Sub(b.at) == 720*time.Hour+1 && b.at.Sub(later) == -30*day-1 && later.Add(-30*day).Sub(b.at) == 1
		},
		"before an earlier time": func(b *box) {
			b.ok = b.at.Add(-40*365*day).Before(time.Unix(0, 0)) && time.Unix(-1, 0).Before(time.Unix(0, 0)) && time.Unix(0, -1).Equal(time.Unix(-1, 999_999_999))
		},
		"zero": func(b *box) {
			var zero time.Time
			b.ok = zero.IsZero() && time.Time{}.IsZero() && !b.at.IsZero() && !time.Unix(0, 0).IsZero() && zero.Before(b.at) && zero.Equal(time.Time{}) &&
				zero.Add(1).Add(-1).IsZero() && !zero.Add(1).IsZero() && time.Unix(-62135596800, 0).IsZero()
		},
		"a difference past 292 years": func(b *box) {
			var zero time.Time
			b.ok = b.at.Sub(zero) == math.MaxInt64 && zero.Sub(b.at) == math.MinInt64 && zero.Sub(zero) == 0 &&
				zero.Add(math.MaxInt64).Sub(zero) == math.MaxInt64 && zero.Add(math.MaxInt64).Add(1).Sub(zero) == math.MaxInt64
		},
		"units of the epoch": func(b *box) {
			b.ok = time.UnixMilli(1_700_000_000_123).Equal(time.Unix(1_700_000_000, 123_000_000)) && time.UnixMicro(-1).Equal(time.Unix(0, -1000)) &&
				b.at.Unix() == 1_000_000_000 && time.Unix(5, 7_000_000_001).Equal(time.Unix(12, 1)) && time.Unix(-86401, 0).Unix() == -86401
		},
		"seconds the scenario holds": func(b *box) {
			seconds, nanos := int64(-1), int64(b.n)*-500_000_001
			ms, us := int64(-b.n), int64(1_700_000_000_000_123)
			b.ok = time.Unix(seconds, nanos).Equal(time.Unix(-3, 499_999_997)) && time.Unix(int64(b.n)*28_800-1, 1_000_000_000).Equal(time.Unix(86_400, 0)) &&
				time.UnixMilli(ms).Equal(time.Unix(-1, 997_000_000)) && time.UnixMicro(us).Equal(time.Unix(1_700_000_000, 123_000)) && time.UnixMicro(ms).Sub(time.Unix(0, 0)) == -3*time.Microsecond
		},
		"the ends of 32 bits": func(b *box) {
			b.ok = time.Unix(math.MaxInt32, 0).Unix() == math.MaxInt32 && time.Unix(math.MinInt32, 0).Unix() == math.MinInt32 && time.Unix(-1, 5).Unix() == -1
		},
		"no calendar shift": func(b *box) {
			b.ok = b.at.UTC().AddDate(0, 0, 0).Equal(b.at)
		},
		"a difference in an interface": func(b *box) {
			var held any = time.Unix(1, 0).Sub(time.Unix(0, 0))
			b.ok = held == any(time.Second)
		},
		"a date in UTC": func(b *box) {
			b.ok = time.Date(2001, time.September, 9, 1, 46, 40, 5, time.UTC).Equal(b.at) && time.Date(1, 1, 1, 0, 0, 0, 0, time.UTC).IsZero()
		},
		"rounded": func(b *box) {
			t := time.Unix(1_000_000_030, 500_000_000)
			b.ok = t.Truncate(time.Minute).Equal(time.Unix(1_000_000_020, 0)) && t.Round(time.Second).Equal(time.Unix(1_000_000_031, 0)) &&
				t.Round(0).Equal(t) && t.Truncate(-1).Equal(t) && t.Round(time.Hour).Equal(time.Unix(999_997_200, 0).Add(time.Hour)) && t.Truncate(day).Sub(time.Unix(0, 0))%day == 0
		},
		"in another place": func(b *box) {
			b.ok = b.at.UTC().Equal(b.at) && b.at.Local().Equal(b.at) && b.at.In(time.UTC).Sub(b.at) == 0
		},
		"through a pointer": func(b *box) {
			b.when = &b.at
			b.ok = b.when.Before(b.when.Add(1)) && !b.when.IsZero() && b.when.Equal(b.at)
		},
		"embedded": func(b *box) {
			b.stamp = stamp{b.at}
			b.ok = b.stamp.Before(b.stamp.Add(1)) && !b.stamp.IsZero() && b.stamp.Unix() == 1_000_000_000
		},
		"units since the epoch": func(b *box) {
			at := time.Unix(100, 7_000_000)
			b.ok = at.UnixMilli() == 100_007 && at.UnixMicro() == 100_007_000 && time.Unix(1, 5).UnixNano() == 1_000_000_005 && b.at.Nanosecond() == 5 &&
				time.Unix(-100, 7_000_000).UnixMilli() == -99_993 && time.Unix(0, -1).UnixMilli() == -1 && time.Unix(0, -1500).UnixMicro() == -2 && time.Unix(-2, 1).UnixNano() == -1_999_999_999 && time.Unix(-3, 900_000_000).UnixNano() == -2_100_000_000 &&
				time.Unix(math.MinInt32, 0).Unix() == math.MinInt32 && time.UnixMilli(math.MinInt32).UnixMilli() == math.MinInt32 && time.UnixMicro(math.MinInt32).UnixMicro() == math.MinInt32
		},
		"a clock of the scenario's": func(b *box) {
			expires := b.now().Add(15 * time.Minute)
			b.ok = b.now().Before(expires) && expires.Sub(b.now()) == 15*time.Minute && !b.now().Add(15*time.Minute).Before(expires)
		},
	} {
		t.Run(name, func(t *testing.T) { agrees(t, run) })
	}
}

// Times past the range the model computes end the check.
func TestATimeTheModelCannotHoldEndsTheCheck(t *testing.T) {
	for name, tc := range map[string]struct {
		run  func(*box)
		want string
	}{
		"seconds past 2038":    {func(b *box) { b.ok = time.Unix(2_000_000_000, 0).Add(3650*day).Unix() > 5 }, "time.Time.Unix"},
		"millions of years on": {func(b *box) { b.at = time.Unix(1<<60, 0); b.ok = b.at.Add(290 * 365 * day).IsZero() }, "32 bits"},
	} {
		t.Run(name, func(t *testing.T) {
			scenariotest.Run(t, fresh, tc.run)
			for _, rule := range []func(*box) bool{observed, opposite} {
				scenariotest.UnfinishedBecause(t, scenariotest.One(fresh, tc.run, "Any", rule), "", tc.want)
			}
		})
	}
}

// A loop's reading is after 1970 as any other is.
func TestAReadingOfALoopIsAfter1970(t *testing.T) {
	always(t, func(b *box) {
		b.ok = true
		for range b.n {
			b.ok = b.ok && !time.Now().Before(time.Unix(0, 0)) && !time.Now().IsZero()
		}
	})
}

// always and either say what the model must find of a run that reads the
// clock: that ok always ends true, or that it can end either way.
func always(t *testing.T, run func(*box)) {
	t.Helper()
	if !scenariotest.Run(t, fresh, run).ok {
		t.Fatal("Go does not set ok")
	}
	scenariotest.Verify(t, fresh, run, "Always", observed)
	scenariotest.Breaks(t, fresh, run, "Never", opposite)
}

func either(t *testing.T, run func(*box)) {
	t.Helper()
	scenariotest.Breaks(t, fresh, run, "Always", observed)
	scenariotest.Breaks(t, fresh, run, "Never", opposite)
}

// These hold whatever the clock says and however long a step takes.
func TestWhatEveryClockGives(t *testing.T) {
	for name, run := range map[string]func(*box){
		"differences kept in collections": func(b *box) {
			hour := b.at.Add(time.Hour).Sub(b.at)
			all := []time.Duration{hour, 0, time.Minute}
			slices.SortFunc(all, func(a, b time.Duration) int { return cmp.Compare(a, b) })
			seen := map[time.Duration]int{hour: 1}
			b.ok = all[2] == time.Hour && all[0] == 0 && slices.Contains(all, hour) && slices.Index(all, time.Minute) == 1 && seen[time.Hour] == 1 && [1]time.Duration{hour} == [1]time.Duration{time.Hour}
		},
		"a shifted time is not zero": func(b *box) {
			b.ok = !b.at.AddDate(1, 0, 0).IsZero()
		},
		"after a pause": func(b *box) {
			start := time.Now()
			time.Sleep(2 * time.Millisecond)
			b.ok = time.Since(start) >= 2*time.Millisecond && time.Now().After(start)
		},
		"one reading": func(b *box) {
			now := time.Now()
			b.ok = now.Before(now.Add(1)) && now.Equal(now) && now.Add(time.Hour).Sub(now) == time.Hour && !now.IsZero() && now.UTC().Equal(now) && now.Round(0).Add(-1).Before(now)
		},
		"a later reading is no earlier": func(b *box) {
			start := time.Now()
			now := time.Now()
			b.ok = !now.Before(start) && start.Compare(now) <= 0 && now.Sub(start) >= 0 && time.Since(start) >= 0 && time.Until(start) <= 0
		},
		"after 1970": func(b *box) {
			now := time.Now()
			var zero time.Time
			b.ok = zero.Before(now) && !now.Before(time.Unix(0, 0)) && now.Sub(zero) == math.MaxInt64 && now.UTC().Sub(zero) >= time.Minute && zero.Add(time.Minute).Sub(now) < 0
		},
		"what passed since one reading, and until one": func(b *box) {
			start := time.Now()
			first := time.Since(start)
			second := time.Since(start)
			end := time.Now()
			b.ok = first <= second && end.Sub(start) >= second && end.Sub(start.Add(time.Second)) < end.Sub(start) && time.Until(start) <= -second
		},
		"answers agree": func(b *box) {
			expires := time.Now().Add(time.Minute)
			now := time.Now()
			first := now.Before(expires)
			b.ok = first == !now.After(expires) || now.Equal(expires)
			b.ok = b.ok && first == (expires.Sub(now) > 0) && first == now.Before(expires)
		},
		"an earlier deadline passes first": func(b *box) {
			start := time.Now()
			now := time.Now()
			b.ok = now.Before(start.Add(time.Minute)) || !now.Before(start.Add(time.Second))
		},
		"a third reading": func(b *box) {
			start := time.Now()
			middle := time.Now()
			end := time.Now()
			b.ok = middle.Sub(start) < time.Hour || end.Sub(start) >= time.Hour
		},
		"adding what passed": func(b *box) {
			start := time.Now()
			now := time.Now()
			b.ok = start.Add(now.Sub(start)).Equal(now)
		},
	} {
		t.Run(name, func(t *testing.T) { always(t, run) })
	}
}

// Go allows both answers here, so a rule that needs one of them must fail.
func TestWhatDependsOnTheClock(t *testing.T) {
	for name, run := range map[string]func(*box){
		"a deadline passes": func(b *box) {
			expires := time.Now().Add(15 * time.Minute)
			b.ok = time.Now().Before(expires)
		},
		"a limit is reached": func(b *box) {
			start := time.Now()
			b.ok = time.Now().Sub(start) >= time.Minute
		},
		"time since": func(b *box) {
			start := time.Now()
			b.ok = time.Since(start) > 30*day
		},
		"two readings are equal": func(b *box) {
			start := time.Now()
			b.ok = time.Now().Equal(start)
		},
		"exactly on the deadline": func(b *box) {
			expires := time.Now().Add(time.Minute)
			now := time.Now()
			b.ok = !now.Before(expires) && !now.After(expires)
		},
		"what is left": func(b *box) {
			expires := time.Now().Add(time.Hour)
			left := expires.Sub(time.Now())
			b.ok = left-time.Minute > 0 && left < 50*time.Minute
		},
		"longer than a pause": func(b *box) {
			start := time.Now()
			time.Sleep(time.Millisecond)
			b.ok = time.Since(start) > time.Hour
		},
		"a calendar date": func(b *box) {
			b.ok = time.Now().After(time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC))
		},
		// Without the monotonic reading the wall clock compares them, and
		// it may be set back between the two.
		"UTC drops the monotonic reading": func(b *box) {
			start := time.Now().UTC()
			b.ok = time.Now().UTC().Before(start)
		},
		"Round drops the monotonic reading": func(b *box) {
			start := time.Now()
			b.ok = time.Now().Round(0).Before(start)
		},
		"a time cut to the minute": func(b *box) {
			start := time.Now()
			b.ok = start.Truncate(time.Minute).Before(start)
		},
		"a calendar shift": func(b *box) {
			b.ok = b.at.AddDate(0, 1, 0).Before(b.at.AddDate(0, 0, 40))
		},
		"half of what passed": func(b *box) {
			start := time.Now()
			b.ok = time.Now().Sub(start)/2 > time.Second
		},
		"the shorter of what is left and a limit": func(b *box) {
			expires := time.Now().Add(time.Hour)
			b.ok = min(time.Until(expires)/2, time.Minute) < time.Minute
		},
		"a time set from what is left": func(b *box) {
			expires := time.Now().Add(time.Hour)
			now := time.Now()
			b.ok = now.Add(expires.Sub(now) / 2).Before(expires)
		},
		"an exact time and what passed": func(b *box) {
			start := time.Now()
			b.ok = b.at.Add(time.Since(start)).Equal(b.at)
		},
		"what passed since a fixed time": func(b *box) {
			elapsed := time.Since(time.Unix(1_700_000_000, 0))
			b.ok = time.Minute-elapsed < 0
		},
		"a reading of a loop and itself": func(b *box) {
			b.ok = true
			for range b.n {
				now := time.Now()
				b.ok = b.ok && now.Equal(now)
			}
		},
		"each reading of a loop": func(b *box) {
			deadline := time.Now().Add(time.Minute)
			for range b.n {
				if time.Now().After(deadline) {
					b.ok = true
				}
			}
		},
	} {
		t.Run(name, func(t *testing.T) { either(t, run) })
	}
}

// shared is a deadline two callers read under a lock.
type shared struct {
	mu            sync.Mutex
	expires       time.Time
	first, second time.Time
	expired, live bool
	back          bool
}

func pair(a, b func(*shared), name string, rule func(*shared) bool) modelcheck.Scenario[*shared] {
	return modelcheck.Scenario[*shared]{
		Setup:  func() *shared { return &shared{expires: time.Now().Add(time.Minute)} },
		Actors: map[string]func(*shared){"first": a, "second": b},
		Rules:  map[string]func(*shared) bool{name: rule},
	}
}

// Two callers read one clock. A caller that finds the deadline passed is
// never followed by one that finds it ahead, when a lock orders them.
func TestTwoCallersShareAClock(t *testing.T) {
	see := func(s *shared) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if time.Now().Before(s.expires) {
			s.back = s.back || s.expired
			s.live = true
		} else {
			s.expired = true
		}
	}
	pair(see, see, "NeverBack", func(s *shared) bool { return !s.back }).Verify(t, "")
	pair(see, see, "NeverBoth", func(s *shared) bool { return !s.expired || !s.live }).ExpectViolation(t, "", "NeverBoth")

	// The control reads the wall clock, which may be set back.
	wall := func(s *shared) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if time.Now().UTC().Before(s.expires.UTC()) {
			s.back = s.back || s.expired
		} else {
			s.expired = true
		}
	}
	pair(wall, wall, "NeverBack", func(s *shared) bool { return !s.back }).ExpectViolation(t, "", "NeverBack")
}

// A reading taken before a lock is not ordered by it: the caller that takes
// the lock first may have read the clock last. The model runs the code
// before a lock and the lock's own step as one, and must not take the order
// of the steps for the order of the readings.
func TestAReadingBeforeTheLockIsNotOrderedByIt(t *testing.T) {
	first := func(s *shared) {
		s.mu.Lock()
		s.expired = true
		s.mu.Unlock()
		now := time.Now()
		s.mu.Lock()
		s.first = now
		s.back = !s.second.IsZero() && s.second.Before(s.first)
		s.mu.Unlock()
	}
	second := func(s *shared) {
		s.mu.Lock()
		seen := s.expired
		now := time.Now()
		s.mu.Unlock()
		if !seen {
			return
		}
		s.mu.Lock()
		s.second = now
		s.back = s.back || !s.first.IsZero() && s.second.Before(s.first)
		s.mu.Unlock()
	}
	// The first caller unlocks, the second locks and reads the clock, and
	// only then does the first read it.
	pair(first, second, "InLockOrder", func(s *shared) bool { return !s.back }).ExpectViolation(t, "", "InLockOrder")
}

func (s *shared) keep(at time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.first = at
}

// Starting a goroutine orders what its caller read before what the goroutine
// reads, and nothing else: two callers that did not synchronize may have read
// the clock in either order.
func TestStartingAGoroutineOrdersNoOtherCaller(t *testing.T) {
	inOrder := func(s *shared) bool { return !s.back }
	second := func(s *shared) {
		now := time.Now()
		s.mu.Lock()
		defer s.mu.Unlock()
		s.second = now
		s.back = !s.first.IsZero() && s.second.Before(s.first)
	}
	for name, first := range map[string]func(*shared){
		"nothing started": func(s *shared) { now := time.Now(); s.keep(now) },
		"go":              func(s *shared) { now := time.Now(); go func() {}(); s.keep(now) },
		"AfterFunc":       func(s *shared) { now := time.Now(); time.AfterFunc(time.Hour, func() {}); s.keep(now) },
		"WaitGroup.Go": func(s *shared) {
			now := time.Now()
			var group sync.WaitGroup
			group.Go(func() {})
			s.keep(now)
		},
		"a goroutine that starts one": func(s *shared) {
			go func() { now := time.Now(); go func() {}(); s.keep(now) }()
		},
	} {
		t.Run(name, func(t *testing.T) {
			pair(first, second, "InStartOrder", inOrder).ExpectViolation(t, "", "InStartOrder")
		})
	}

	// The goroutine hands on what it was started after: a caller that locks
	// after it reads the clock later than the go statement ran.
	starts := func(s *shared) {
		now := time.Now()
		s.first = now
		go func() {
			s.mu.Lock()
			defer s.mu.Unlock()
			s.expired = true
		}()
	}
	follows := func(s *shared) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.expired {
			s.back = time.Now().Before(s.first)
		}
	}
	pair(starts, follows, "InStartOrder", inOrder).Verify(t, "")
	// The control reads the clock before the lock.
	early := func(s *shared) {
		now := time.Now()
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.expired {
			s.back = now.Before(s.first)
		}
	}
	pair(starts, early, "InStartOrder", inOrder).ExpectViolation(t, "", "InStartOrder")
}

// What a caller read before a go statement comes before all the goroutine
// reads.
func TestAGoroutineReadsTheClockAfterItsCaller(t *testing.T) {
	run := func(s *shared) {
		start := time.Now()
		done := make(chan struct{})
		go func() {
			s.back = time.Now().Before(start)
			s.expired = time.Since(start) > time.Hour
			close(done)
		}()
		<-done
	}
	idle := func(s *shared) {}
	pair(run, idle, "NoEarlier", func(s *shared) bool { return !s.back }).Verify(t, "")
	pair(run, idle, "Quick", func(s *shared) bool { return !s.expired }).ExpectViolation(t, "", "Quick")

	// Setup goes on beside a goroutine it starts, so what it reads after the
	// go statement may come after or before.
	start := func(early bool) modelcheck.Scenario[*shared] {
		check := pair(idle, idle, "NoEarlier", func(s *shared) bool { return !s.back })
		check.Setup = func() *shared {
			s := &shared{}
			go func() {
				s.mu.Lock()
				defer s.mu.Unlock()
				s.second = time.Now()
			}()
			s.mu.Lock()
			defer s.mu.Unlock()
			s.first = time.Now()
			return s
		}
		if early {
			check.Setup = func() *shared {
				s := &shared{first: time.Now()}
				go func() {
					s.mu.Lock()
					defer s.mu.Unlock()
					s.second = time.Now()
				}()
				return s
			}
		}
		check.Actors["first"] = func(s *shared) {
			s.mu.Lock()
			defer s.mu.Unlock()
			s.back = !s.second.IsZero() && s.second.Before(s.first)
		}
		return check
	}
	start(true).Verify(t, "")
	start(false).ExpectViolation(t, "", "NoEarlier")

	timer := func(s *shared) {
		start := time.Now()
		time.AfterFunc(time.Minute, func() { s.back = time.Now().Before(start) })
	}
	pair(timer, idle, "NoEarlier", func(s *shared) bool { return !s.back }).Verify(t, "")
	// The control reads the wall clock.
	set := func(s *shared) {
		start := time.Now().UTC()
		time.AfterFunc(time.Minute, func() { s.back = time.Now().UTC().Before(start) })
	}
	pair(set, idle, "NoEarlier", func(s *shared) bool { return !s.back }).ExpectViolation(t, "", "NoEarlier")
}

// limiter admits one request in each window.
type limiter struct {
	mu            sync.Mutex
	now           func() time.Time
	started       time.Time
	used          bool
	first, second bool
}

func (l *limiter) allow() bool {
	now := l.now()
	l.mu.Lock()
	defer l.mu.Unlock()
	if now.Sub(l.started) >= time.Minute {
		l.started, l.used = now, false
	}
	if l.used {
		return false
	}
	l.used = true
	return true
}

func limited(setup func() *limiter) modelcheck.Scenario[*limiter] {
	return modelcheck.Scenario[*limiter]{
		Setup: setup,
		Actors: map[string]func(*limiter){
			"first":  func(l *limiter) { l.first = l.allow() },
			"second": func(l *limiter) { l.second = l.allow() },
		},
		Rules: map[string]func(*limiter) bool{"OneAdmitted": func(l *limiter) bool { return !l.first || !l.second }},
	}
}

// A scenario says how its clock runs. With the machine's, a window may end
// between two requests, and both are admitted.
func TestAScenarioSuppliesItsClock(t *testing.T) {
	machine := func() *limiter { return &limiter{now: time.Now, started: time.Now()} }
	limited(machine).ExpectViolation(t, "", "OneAdmitted")

	stopped := limited(func() *limiter {
		return &limiter{now: func() time.Time { return time.Unix(1_000, 0) }, started: time.Unix(990, 0)}
	})
	stopped.Verify(t, "")

	// A stub stands in for time.Now wherever the code reads it.
	stubbed := limited(machine)
	stubbed.Stubs = map[string]any{"time.Now": func() time.Time { return time.Unix(1_000, 0) }}
	stubbed.Verify(t, "")

	// The control forgets the last request.
	stubbed.Actors["second"] = func(l *limiter) {
		l.mu.Lock()
		l.used = false
		l.mu.Unlock()
		l.second = l.allow()
	}
	stubbed.ExpectViolation(t, "", "OneAdmitted")
}

// clock is one the scenario moves on, as a test's fake clock is.
type clock struct {
	mu      sync.Mutex
	at      time.Time
	granted time.Time
	held    bool
	stale   bool
}

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.at
}

func (c *clock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.at = c.at.Add(d)
}

func (c *clock) use(lease time.Duration) {
	c.held = c.now().Sub(c.granted) < lease
	c.stale = c.held && c.now().Sub(c.granted) >= lease
}

func TestAScenarioMovesItsClock(t *testing.T) {
	check := modelcheck.Scenario[*clock]{
		Setup: func() *clock { return &clock{at: time.Unix(1_000, 0), granted: time.Unix(1_000, 0)} },
		Actors: map[string]func(*clock){
			"Clock": func(c *clock) { c.advance(10 * time.Minute) },
			"Use":   func(c *clock) { c.use(time.Hour) },
		},
		Rules: map[string]func(*clock) bool{"Fresh": func(c *clock) bool { return !c.stale }},
	}
	check.Verify(t, "")
	check.Actors["Use"] = func(c *clock) { c.use(5 * time.Minute) }
	check.ExpectViolation(t, "", "Fresh")
}

// time.Since and time.Until read the clock a stub for time.Now gives, or
// they would disagree with the times the code reads itself.
func TestSinceReadsTheStubbedClock(t *testing.T) {
	run := func(b *box) {
		start := time.Now().Add(-90 * time.Second)
		b.ok = time.Since(start) == 90*time.Second && time.Until(start) == -90*time.Second
	}
	check := scenariotest.One(fresh, run, "Agrees", observed)
	check.Stubs = map[string]any{"time.Now": func() time.Time { return time.Unix(1_000, 0) }}
	check.Verify(t, "")
	check.Rules["Agrees"] = opposite
	check.ExpectViolation(t, "", "Agrees")
	check.FollowLibrarySource = true
	check.Actors["b"] = func(b *box) { b.other = uuid.Nil() == uuid.UUID{} }
	check.Rules["Agrees"] = observed
	check.Verify(t, "")
	// The machine's clock is a guess, which no followed value may meet.
	check.Stubs = nil
	if err := check.Check(t.Context(), ""); err == nil || !strings.Contains(err.Error(), "cannot combine a followed value") {
		t.Errorf("want the check refused, got %v", err)
	}
}

// A use that needs the length of an unknown time ends the check, and so does
// a rule that reads one.
func TestAnUnknownLengthEndsTheCheck(t *testing.T) {
	const want = "how much time passes between two readings of the clock"
	for name, run := range map[string]func(*box){
		"a number":     func(b *box) { start := time.Now(); b.ok = int(time.Since(start)) > 5 },
		"a divisor":    func(b *box) { start := time.Now(); b.d = time.Hour / time.Since(start) },
		"a key":        func(b *box) { start := time.Now(); b.n = map[time.Duration]int{0: 1}[time.Since(start)] },
		"a stored key": func(b *box) { start := time.Now(); b.n = len(map[time.Duration]int{time.Since(start): 1}) },
		"an array":     func(b *box) { start := time.Now(); b.ok = [1]time.Duration{time.Since(start)} == [1]time.Duration{} },
		"an interface": func(b *box) { start := time.Now(); var d any = time.Since(start); b.ok = d == any(time.Duration(0)) },
		"a search":     func(b *box) { start := time.Now(); b.ok = slices.Contains([]time.Duration{time.Since(start)}, 0) },
		"a sort": func(b *box) {
			start := time.Now()
			all := []time.Duration{time.Since(start), 0}
			slices.Sort(all)
			b.ok = all[0] == 0
		},
		"near 292 years": func(b *box) { b.d = time.Now().Sub(time.Date(1700, 1, 1, 0, 0, 0, 0, time.UTC)) },
	} {
		t.Run(name, func(t *testing.T) {
			reason := want
			switch name {
			case "near 292 years":
				reason = "292 years"
			case "an interface":
				reason = "compares structs in interfaces"
			case "a number":
				reason = "reads an integer of a time.Duration at"
			}
			for _, rule := range []func(*box) bool{observed, opposite} {
				scenariotest.UnfinishedBecause(t, scenariotest.One(fresh, run, "Any", rule), "", reason)
			}
		})
	}
	// A library may fill a map with such keys, which no lookup would find.
	decoded := func(b *box) {
		var limits map[time.Duration]int
		_ = json.Unmarshal(b.config.raw, &limits)
		b.ok = limits[time.Second] == 1
	}
	for _, rule := range []func(*box) bool{observed, opposite} {
		scenariotest.UnfinishedBecause(t, scenariotest.One(fresh, decoded, "Any", rule), "", "json.Unmarshal may give a map whose keys hold a time.Duration")
	}
	keyed := func() *box { b := fresh(); b.limits = map[time.Duration]int{0: 1, time.Second: 2}; return b }
	looks := func(b *box) { start := time.Now(); b.d = time.Since(start) / time.Second }
	misses := func(b *box) bool { return !modelcheck.Done("a") || b.limits[b.d] == 0 }
	scenariotest.UnfinishedBecause(t, scenariotest.One(keyed, looks, "Misses", misses), "", "a rule reads")
	// The control looks up a duration the model knows.
	scenariotest.Breaks(t, keyed, func(b *box) { b.d = b.at.Add(time.Second).Sub(b.at) }, "Misses", misses)
	reads := func(b *box) { start := time.Now(); b.d = time.Since(start) }
	scenariotest.UnfinishedBecause(t, scenariotest.One(fresh, reads, "Quick", func(b *box) bool { return b.d < time.Hour }), "", "a rule reads")
}

func zoned() (string, string, *time.Location) { return "2006", "2020", time.UTC }

// Go passes all results of one call as the arguments of another. The check does
// not read that here, and says so.
func TestResultsPassedAsArgumentsAreRefused(t *testing.T) {
	spread := func(b *box) { _, err := time.ParseInLocation(zoned()); b.ok = err == nil }
	scenariotest.Refused(t, scenariotest.One(fresh, spread, "Any", observed), "time.ParseInLocation gets what one call returns as its arguments")
	either(t, func(b *box) {
		layout, text, zone := zoned()
		_, err := time.ParseInLocation(layout, text, zone)
		b.ok = err == nil
	})
}

type store struct {
	db     *sql.DB
	saved  bool
	failed bool
	wait   time.Duration
	millis int64
}

func (s *store) save() {
	res, err := s.db.ExecContext(context.Background(), "INSERT", time.Now().Unix(), time.Now().Format(time.RFC3339))
	if err == nil {
		_, err = res.RowsAffected()
	}
	s.failed, s.saved = err != nil, err == nil
}

// An error the code only checks for nil gives no text, so what the code takes
// from its own durations beside it stays exact. Its text may be any.
func TestAnErrorIsJudgedWhereItsTextIsRead(t *testing.T) {
	open := func() *store { return &store{db: &sql.DB{}, wait: 90 * time.Second} }
	exact := func(s *store) bool { return !modelcheck.Done("a") || s.millis == 90_000 }
	scenariotest.Verify(t, open, (*store).record, "Exact", exact)
	scenariotest.Breaks(t, open, (*store).record, "Other", func(s *store) bool { return !modelcheck.Done("a") || s.millis != 90_000 })
	check := scenariotest.One(open, (*store).explain, "Differs", func(s *store) bool { return !s.failed || s.saved })
	scenariotest.UnfinishedBecause(t, check, "", "(error.Error)")
	check.Stubs = map[string]any{"store.insert": func(*store) error { return errors.New("1m30s") }}
	check.ExpectViolation(t, "", "Differs")
}

func (s *store) insert() error {
	_, err := s.db.ExecContext(context.Background(), "INSERT", int64(s.wait/time.Second))
	return err
}

func (s *store) record() {
	s.failed = s.insert() != nil
	s.millis = s.wait.Milliseconds()
}

func (s *store) explain() {
	if err := s.insert(); err != nil {
		s.saved = s.wait.String() != err.Error()
		s.failed = true
	}
}

// The model holds a context of a library as empty, and gives nothing for a key
// Go finds in it. So a scenario that gets one has a made-up value, wherever the
// context lies. What the code itself puts in a context is exact.
func TestAContextOfALibraryMayHoldAnyValue(t *testing.T) {
	open := func() *visit { return &visit{wait: 90 * time.Second} }
	differs := func(v *visit) bool { return !v.same }
	for name, run := range map[string]func(*visit){
		"a number":             (*visit).number,
		"a text":               (*visit).text,
		"a field of a result":  (*visit).field,
		"a context made of it": (*visit).derived,
		"behind an any":        (*visit).asserted,
	} {
		t.Run(name, func(t *testing.T) {
			if !scenariotest.Run(t, open, run).same {
				t.Fatal("Go keeps the rule")
			}
			scenariotest.Unfinished(t, scenariotest.One(open, run, "Differs", differs), "")
		})
	}
	scenariotest.Breaks(t, open, (*visit).inline, "Differs", differs)
	scenariotest.Verify(t, open, (*visit).inline, "Same", func(v *visit) bool { return !modelcheck.Done("a") || v.same })
}

type visit struct {
	wait time.Duration
	same bool
}

func (v *visit) reads(ctx context.Context) {
	n, _ := ctx.Value(lib.Number{}).(int64)
	v.same = v.wait.Milliseconds() == n
}

func (v *visit) number() { v.reads(lib.With(90_000, "")) }

func (v *visit) text() {
	note, _ := lib.With(0, "1m30s").Value(lib.Note{}).(string)
	v.same = v.wait.String() == note
}

func (v *visit) field() {
	if r := lib.NewRequest(90_000, ""); r != nil {
		v.reads(r.Ctx)
	}
}

func (v *visit) derived() {
	v.reads(context.WithValue(lib.With(90_000, ""), lib.Note{}, ""))
}

func (v *visit) asserted() {
	var held any = lib.With(90_000, "")
	if ctx, ok := held.(context.Context); ok {
		v.reads(ctx)
	}
}

func (v *visit) inline() {
	v.reads(context.WithValue(context.Background(), lib.Number{}, int64(90_000)))
}

// A method of a library's value may give back part of any memory it can reach,
// and the check does not work out how much that is. So a call of one ends the
// check beside a timeout of any length, until the call has a stub.
func TestAStubStandsForACallBesideATimeout(t *testing.T) {
	open := func() *service { return &service{db: &sql.DB{}, raw: []byte{1}} }
	found := func(s *service) bool { return !modelcheck.Done("a") || s.found || s.failed }
	loaded := func(s *service) bool { return !modelcheck.Done("a") || s.loaded }
	scenariotest.UnfinishedBecause(t, scenariotest.One(open, (*service).update, "Loaded", loaded), "", "a duration another package gives")
	check := scenariotest.One(open, (*service).update, "Found", found)
	check.Stubs = map[string]any{"sql.Result.RowsAffected": func(sql.Result) (int64, error) { return 1, nil }}
	check.Verify(t, "")
	check.Stubs = map[string]any{"sql.Result.RowsAffected": func(sql.Result) (int64, error) { return 0, nil }}
	check.ExpectViolation(t, "", "Found")
}

type service struct {
	db            *sql.DB
	raw           []byte
	config        struct{ Timeout time.Duration }
	loaded        bool
	found, failed bool
}

func (s *service) update() {
	_ = json.Unmarshal(s.raw, &s.config)
	s.loaded = true
	res, err := s.db.ExecContext(context.Background(), "UPDATE")
	if err != nil {
		s.failed = true
		return
	}
	n, err := res.RowsAffected()
	s.found, s.failed = n > 0, err != nil
}

// A database call takes an unknown number or text, and its error is read.
func TestAnUnknownNumberIsStored(t *testing.T) {
	open := func() *store { return &store{db: &sql.DB{}} }
	scenariotest.Verify(t, open, (*store).save, "Either", func(s *store) bool { return !modelcheck.Done("a") || s.saved != s.failed })
	scenariotest.Breaks(t, open, (*store).save, "Saved", func(s *store) bool { return !modelcheck.Done("a") || s.saved })
}

type leg struct{ D time.Duration }

func gobMap[M any](raw []byte) M {
	var m M
	_ = gob.NewDecoder(bytes.NewReader(raw)).Decode(&m)
	return m
}

func pairs(raw []byte) map[[2]time.Duration]int { return gobMap[map[[2]time.Duration]int](raw) }
func legs(raw []byte) map[[1]leg]int            { return gobMap[map[[1]leg]int](raw) }
func counts(raw []byte) map[[1]string]int       { return gobMap[map[[1]string]int](raw) }

// A map a library makes may hold a duration anywhere in its keys.
func TestAMapALibraryMakesHidesTheDurationsInItsKeys(t *testing.T) {
	pair := func(b *box) { b.ok = pairs(b.config.raw)[[2]time.Duration{-1, 0}] == 0 }
	var raw bytes.Buffer
	if err := gob.NewEncoder(&raw).Encode(map[[2]time.Duration]int{{-1, 0}: 2}); err != nil {
		t.Fatal(err)
	}
	inGo := fresh()
	inGo.config.raw = raw.Bytes()
	if pair(inGo); inGo.ok {
		t.Fatal("Go finds the pair")
	}
	for name, run := range map[string]func(*box){
		"an array":   pair,
		"in structs": func(b *box) { b.ok = legs(b.config.raw)[[1]leg{{time.Second}}] == 0 },
	} {
		t.Run(name, func(t *testing.T) {
			for _, rule := range []func(*box) bool{observed, opposite} {
				scenariotest.UnfinishedBecause(t, scenariotest.One(fresh, run, "Any", rule), "", "Decode may give a map whose keys hold a time.Duration")
			}
		})
	}
	// With a stub for the call the check finds what Go does, and a map with
	// other keys is read as before.
	check := scenariotest.One(fresh, pair, "Missing", observed)
	check.Stubs = map[string]any{"pairs": func([]byte) map[[2]time.Duration]int { return map[[2]time.Duration]int{{-1, 0}: 2} }}
	check.ExpectViolation(t, "", "Missing")
	either(t, func(b *box) { b.ok = len(counts(b.config.raw)) == 0 })
}

// Adding what passed on the monotonic clock moves the wall clock of start by
// as much, and not to what now's wall clock read.
func TestWhatPassedMovesOnlyTheMonotonicClock(t *testing.T) {
	either(t, func(b *box) {
		start, now := time.Now(), time.Now()
		b.ok = start.Add(now.Sub(start)).UTC().Equal(now.UTC())
	})
	either(t, func(b *box) {
		start, now := time.Now(), time.Now()
		b.ok = start.Add(now.Sub(start)).Round(0).Before(now)
	})
	// Without the monotonic readings all three use the wall clock.
	always(t, func(b *box) {
		start, now := time.Now().UTC(), time.Now().UTC()
		b.ok = start.Add(now.Sub(start)).Equal(now)
	})
}

// The two clocks of a reading go their own ways: a later one may show an
// earlier time once UTC drops the monotonic clock. A reading used on both
// must keep both, or the model could not give the two answers at once.
func TestTheTwoClocksOfAReadingDisagree(t *testing.T) {
	for name, run := range map[string]func(*box){
		"in one function": func(b *box) {
			start, end := time.Now(), time.Now()
			b.ok = start.Before(end) && start.UTC().After(end.UTC())
		},
		"wall clock first": func(b *box) {
			start, end := time.Now(), time.Now()
			back := start.UTC().After(end.UTC())
			b.ok = back && start.Before(end)
		},
		"through a copy": func(b *box) {
			start, end := time.Now(), time.Now()
			first, last := start, end
			back := first.UTC().After(last.UTC())
			b.ok = back && end.Sub(start) > 0
		},
		"one of two uses at once": func(b *box) {
			start := time.Now()
			back := time.Now().UTC().Before(start.UTC())
			end := time.Now()
			b.ok = back && start.Before(end)
		},
		"through a call": func(b *box) {
			start, end := time.Now(), time.Now()
			b.ok = setBack(start, end) && start.Before(end)
		},
		"in a deferred call": func(b *box) {
			start, end := time.Now(), time.Now()
			defer func() { b.ok = b.ok && start.Before(end) }()
			b.ok = start.UTC().After(end.UTC())
		},
		"through a field": func(b *box) {
			b.at = time.Now()
			end := time.Now()
			b.ok = b.at.UTC().After(end.UTC()) && b.at.Before(end)
		},
	} {
		t.Run(name, func(t *testing.T) { either(t, run) })
	}
}

// Setup may return a reading, which its callers use on both clocks.
func TestAReadingSetupReturnsKeepsBothClocks(t *testing.T) {
	disagree := func(at time.Time) {
		now := time.Now()
		if at.Before(now) && at.UTC().After(now.UTC()) {
			panic("set back")
		}
	}
	check := modelcheck.Scenario[time.Time]{
		Setup:  func() time.Time { return time.Now() },
		Actors: map[string]func(time.Time){"a": disagree},
		Rules:  map[string]func(time.Time) bool{"Any": func(time.Time) bool { return true }},
	}
	scenariotest.PanicWithPrefix(t, check, "", "panic: set back")
	check.Setup = func() time.Time { return time.Now().UTC() }
	check.Verify(t, "")
}

// Setup may read the clock on both sides of a go statement.
func TestSetupReadsTheClockAroundAGoStatement(t *testing.T) {
	setup := func() *shared {
		s := &shared{first: time.Now()}
		go func() {
			s.mu.Lock()
			defer s.mu.Unlock()
			s.expired = true
		}()
		s.second = time.Now()
		s.back = s.second.Before(s.first)
		return s
	}
	compare := func(s *shared) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.back = s.back || s.second.Before(s.first)
		s.live = s.second.Sub(s.first) < time.Hour
	}
	idle := func(*shared) {}
	check := pair(compare, idle, "InOrder", func(s *shared) bool { return !s.back })
	check.Setup = setup
	check.Verify(t, "")
	check = pair(compare, idle, "Quick", func(s *shared) bool { return !modelcheck.Done("first") || s.live })
	check.Setup = setup
	check.ExpectViolation(t, "", "Quick")
}

func setBack(start, end time.Time) bool { return start.UTC().After(end.UTC()) }

func failed() error { return errors.New("at " + time.Now().Format("2006")) }

// Each rule here holds for every sample of an integer or a text, and Go
// breaks it. None may pass: the check ends, and names the operation.
func TestNoTimeIsSampled(t *testing.T) {
	// fmt calls Format in place of the String a type gets from its time, and
	// the check does not run it.
	scenariotest.Refusals(t, fresh, "Any", observed, []scenariotest.Refusal[*box]{
		{func(b *box) { b.text = fmt.Sprintf("%v", printed{&b.n, b.at}) }, "whose Format method fmt calls and the check does not run"},
	})
	for name, tc := range map[string]struct {
		run  func(*box)
		want string
	}{
		"milliseconds":            {func(b *box) { start := time.Now(); b.ok = time.Since(start.Add(-10*time.Second)).Milliseconds() < 3 }, "reads time.Duration.Milliseconds at"},
		"seconds":                 {func(b *box) { start := time.Now(); b.ok = int(time.Since(start.Add(-10*time.Second)).Seconds()) < 3 }, "reads time.Duration.Seconds at"},
		"text of what passed":     {func(b *box) { start := time.Now(); b.ok = time.Since(start.Add(-10*time.Second)).String() == "" }, "reads time.Duration.String at"},
		"seconds since 1970":      {func(b *box) { b.ok = time.Now().Unix() < 1000 }, "reads time.Time.Unix at"},
		"nanoseconds since 1970":  {func(b *box) { b.ok = time.Now().UnixNano() < 1000 }, "reads time.Time.UnixNano at"},
		"past 32 bits":            {func(b *box) { b.ok = b.at.UnixMilli() < 1000 }, "reads time.Time.UnixMilli at"},
		"a year":                  {func(b *box) { b.ok = b.at.Year() < 1000 }, "reads time.Time.Year at"},
		"a text":                  {func(b *box) { b.ok = b.at.Format("2006") == "" }, "reads time.Time.Format at"},
		"a printed time":          {func(b *box) { b.text = fmt.Sprintf("%v", b.at); b.ok = b.text == "" }, "reads the text of a time.Time at"},
		"an error's text":         {func(b *box) { b.err = fmt.Errorf("late at %s", b.at); b.ok = b.err.Error() == "late at " }, "the text of this error"},
		"through an interface":    {func(b *box) { var s fmt.Stringer = b.at; b.ok = s.String() == "" }, "reads fmt.Stringer.String at"},
		"an embedded time's text": {func(b *box) { b.stamp = stamp{b.at}; b.ok = fmt.Sprintf("%v", b.stamp) == "" }, "reads the text of a stamp at"},
	} {
		t.Run(name, func(t *testing.T) {
			if scenariotest.Run(t, fresh, tc.run).ok {
				t.Fatal("Go keeps the rule, and the fixture is written to break it")
			}
			scenariotest.UnfinishedBecause(t, scenariotest.One(fresh, tc.run, "Sampled", observed), "", tc.want)
		})
	}
	// With a clock of its own, the check finds what Go does.
	run := func(b *box) {
		start := time.Now()
		b.ok = time.Now().Unix() < 1000 || time.Since(start.Add(-10*time.Second)).Milliseconds() < 3
	}
	check := scenariotest.One(fresh, run, "Sampled", observed)
	check.Stubs = map[string]any{"time.Now": func() time.Time { return time.Unix(5000, 0) }}
	check.ExpectViolation(t, "", "Sampled")
}

// A shift by the calendar may reach the zero time, and may not.
func TestAShiftedTimeMayBeZero(t *testing.T) {
	either(t, func(b *box) { b.ok = time.Date(2, 1, 1, 0, 0, 0, 0, time.UTC).AddDate(-1, 0, 0).IsZero() })
	either(t, func(b *box) { start := time.Now(); b.ok = time.Time{}.Add(time.Since(start)).IsZero() })
	either(t, func(b *box) { b.ok = time.Date(b.n, 1, 1, 0, 0, 0, 0, time.UTC).IsZero() })
	always(t, func(b *box) { b.ok = !time.Now().AddDate(-1, 0, 0).IsZero() })
	// Where the clocks go back, a time of the calendar happens twice, and Go may
	// give the other one.
	either(t, func(b *box) { b.ok = b.at.AddDate(0, 0, 0).Equal(b.at) })
	// The zero time is so many seconds before 1970 that the check does not
	// know the number.
	either(t, func(b *box) { b.ok = time.Unix(b.stamp.Unix(), 0).IsZero() })
	either(t, func(b *box) {
		at, _ := time.Parse(time.RFC3339, "0001-01-01T01:00:00Z")
		b.ok = at.Add(-time.Hour).IsZero()
	})
}

// A function of the package kept as a value runs as a call of it does.
func TestAStoredTimeFunction(t *testing.T) {
	always(t, func(b *box) {
		now, since, unix := time.Now, time.Since, time.Unix
		start := now()
		b.ok = since(start) >= 0 && unix(5, 0).Equal(time.Unix(5, 0)) && time.Time.Unix(unix(5, 0)) == 5
	})
	either(t, func(b *box) {
		parse := time.ParseDuration
		d, err := parse(b.text)
		b.ok = err == nil && d > time.Hour
	})
	scenariotest.PanicWithPrefix(t, scenariotest.One(fresh, func(b *box) {
		date := time.Date
		b.ok = date(b.n, 1, 1, 0, 0, 0, 0, b.zone).IsZero()
	}, "Any", observed), "", "panic: time: missing Location in call to Date")
}

// AppendFormat writes into the array it is given, also where Go drops what
// it returns. In stops on a nil location through an interface too.
func TestATimeMethodThatDoesMoreThanItReturns(t *testing.T) {
	writes := func(b *box) {
		text := []byte("xxxx")
		_ = b.at.AppendFormat(text[:0], "2006")
		b.ok = text[0] == 'x'
	}
	if scenariotest.Run(t, fresh, writes).ok {
		t.Fatal("Go leaves the text as it was")
	}
	check := scenariotest.One(fresh, writes, "Unchanged", observed)
	if err := check.Check(t.Context(), ""); err == nil || !strings.Contains(err.Error(), "AppendFormat") {
		t.Errorf("want the check to stop at AppendFormat, got %v", err)
	}
	placed := func(b *box) {
		var held interface {
			In(*time.Location) time.Time
		} = b.at
		held.In(b.zone)
		b.ok = true
	}
	scenariotest.UnfinishedBecause(t, scenariotest.One(fresh, placed, "Any", observed), "", "the interface holds a time.Time, whose In")
}

// Go stops on a location that is nil, as one a caller got beside an error.
func TestANilLocationStops(t *testing.T) {
	for want, run := range map[string]func(*box){
		"panic: time: missing Location in call to Time.In": func(b *box) { b.ok = b.at.In(b.zone).Equal(b.at) },
		"panic: time: missing Location in call to Date":    func(b *box) { b.ok = time.Date(b.n, 1, 1, 0, 0, 0, 0, b.zone).Equal(b.at) },
	} {
		func() {
			defer func() {
				if got := recover(); "panic: "+fmt.Sprint(got) != want {
					t.Errorf("Go stops with %v, want %q", got, want)
				}
			}()
			run(fresh())
		}()
		scenariotest.PanicWithPrefix(t, scenariotest.One(fresh, run, "Any", observed), "", want)
	}
	always(t, func(b *box) { b.ok = b.at.In(time.Local).Equal(b.at) })
}

// row is what a database call is given.
type row struct {
	created string
	seconds int64
	took    int64
}

// The code can keep a number or a text the check does not know, print it,
// log it and pass it on. Only what reads it ends the check.
func TestWhatNothingReadsEndsNothing(t *testing.T) {
	always(t, func(b *box) {
		start := time.Now()
		took := start.Add(time.Minute).Sub(start)
		b.text = fmt.Sprintf("%012d %d", took, took)
		slog.Debug("done", "at", start.Format(time.RFC3339), "took", time.Since(start).String(), "unix", start.Unix())
		b.err = fmt.Errorf("late by %v at %v", time.Since(start), start)
		b.text = "at " + start.UTC().Format(time.RFC3339Nano) + fmt.Sprintf(" (%d)", start.Unix())
		b.rows = append(b.rows, any(row{start.Format(time.RFC3339), start.Unix(), time.Since(start).Milliseconds()}))
		b.ok = b.err != nil && len(b.rows) == 1
	})
	// An error keeps such a text, however many wrap it.
	for name, run := range map[string]func(*box){
		"wrapped": func(b *box) { b.err = fmt.Errorf("late: %w", failed()); b.ok = errors.Unwrap(b.err) != nil },
		"joined":  func(b *box) { b.err = errors.Join(failed(), errors.New("twice")); b.ok = b.err != nil },
		"printed": func(b *box) { b.err = fmt.Errorf("late: %v, %s", failed(), failed()); b.ok = b.err != nil },
		"twice":   func(b *box) { b.err = fmt.Errorf("again: %w", fmt.Errorf("late: %w", failed())); b.ok = b.err != nil },
	} {
		t.Run(name, func(t *testing.T) { always(t, run) })
	}
	reads := func(b *box) { b.err = fmt.Errorf("late: %w", failed()); b.ok = b.err.Error() == "late: at 1970" }
	for _, rule := range []func(*box) bool{observed, opposite} {
		scenariotest.UnfinishedBecause(t, scenariotest.One(fresh, reads, "Any", rule), "", "the text of this error")
		scenariotest.UnfinishedBecause(t, scenariotest.One(fresh, func(b *box) { b.ok = failed().Error() == "at 1970" }, "Any", rule), "", "reads time.Time.Format at")
	}
	const want = "which the check does not know: give time.Now a stub"
	for name, run := range map[string]func(*box){
		"two compared":     func(b *box) { now := time.Now().Unix(); b.ok = now == now+0 || now == time.Now().Unix() },
		"itself":           func(b *box) { now := time.Now().Unix(); same := now; b.ok = now == same },
		"a key":            func(b *box) { b.ok = map[int64]bool{time.Now().Unix(): true}[0] },
		"a sum":            func(b *box) { b.n = int(time.Now().Unix()) + 1 },
		"an order":         func(b *box) { b.ok = time.Now().Unix() > 5 },
		"a text's length":  func(b *box) { b.n = len(time.Now().Format("2006")) },
		"a text's order":   func(b *box) { b.ok = time.Now().Format("2006") < "3" },
		"a joined text":    func(b *box) { b.ok = "at "+time.Now().Format("2006") == "at 1970" },
		"a printed number": func(b *box) { b.ok = strconv.Itoa(int(time.Now().Unix())) == "7" },
		"a padded number":  func(b *box) { b.ok = fmt.Sprintf("%012d", time.Since(b.at)) == "000000000007" },
		"a switch": func(b *box) {
			switch time.Now().Year() {
			case 1970:
				b.ok = true
			}
		},
		"in a struct": func(b *box) { b.ok = row{seconds: time.Now().Unix()} == row{seconds: 5} },
		"in an array": func(b *box) { b.ok = [1]int64{time.Now().Unix()} == [1]int64{5} },
		"in an interface": func(b *box) {
			var held any = time.Now().Unix()
			b.ok = held == any(int64(5))
		},
		// Each of these compares two that one call gave.
		"two in structs":    func(b *box) { b.ok = row{seconds: unix(b.at)} == row{seconds: unix(time.Now())} },
		"two in interfaces": func(b *box) { b.ok = any(unix(b.at)) == any(unix(time.Now())) },
		"an atomic swap": func(b *box) {
			var held atomic.Int64
			held.Store(unix(b.at))
			b.ok = held.CompareAndSwap(unix(time.Now()), 1)
		},
		"a search": func(b *box) { b.ok = slices.Contains([]int64{time.Now().Unix()}, 5) },
	} {
		t.Run(name, func(t *testing.T) {
			for _, rule := range []func(*box) bool{observed, opposite} {
				stopped := scenariotest.Unfinished(t, scenariotest.One(fresh, run, "Any", rule), "")
				if !strings.Contains(stopped.Reason, want) && !strings.Contains(stopped.Reason, "unknown identity") && !strings.Contains(stopped.Reason, "this depends on") && !strings.Contains(stopped.Reason, "what the check does not know") {
					t.Errorf("want the check to say it stopped at an unknown value, got %q", stopped.Reason)
				}
			}
		})
	}
	// A float another package gives stays one the check does not know beside
	// such a number.
	float := func(b *box) {
		b.unix = time.Now().Unix()
		b.ok = ratio{b.n, rand.Float64()} == ratio{3, 0.5}
	}
	scenariotest.UnfinishedBecause(t, scenariotest.One(fresh, float, "Never", opposite), "", "what the check does not know")
	stored := func(b *box) { b.unix = time.Now().Unix() }
	for name, rule := range map[string]func(*box) bool{
		"Equal":  func(b *box) bool { return b.unix != 5 },
		"Itself": func(b *box) bool { return b.unix == b.unix },
		"Order":  func(b *box) bool { return b.unix < 5 },
	} {
		scenariotest.UnfinishedBecause(t, scenariotest.One(fresh, stored, name, rule), "", "a rule reads time.Time.Unix at times_test.go")
	}
}

// config is what a library fills or a call of one gives.
type config struct {
	TTL     time.Duration
	Wait    time.Duration
	Seconds int
	Exp     int64
	raw     []byte
}

// A guess at a number or a duration goes into a time or a duration that
// compares either way. Main guessed -1, 0 or 1, so a lifetime of a day never
// came about.
func TestAGuessGoesIntoATimeThatComparesEitherWay(t *testing.T) {
	for name, run := range map[string]func(*box){
		"a library's duration": func(b *box) { b.ok = b.at.Add(rand.N(100 * time.Hour)).After(b.at.Add(24 * time.Hour)) },
		"a decoded duration": func(b *box) {
			_ = json.Unmarshal(b.config.raw, &b.config)
			b.ok = b.at.Add(b.config.TTL).After(b.at.Add(24 * time.Hour))
		},
		"decoded seconds": func(b *box) {
			_ = json.Unmarshal(b.config.raw, &b.config)
			ttl := time.Duration(b.config.Seconds) * time.Second
			b.ok = b.at.Add(ttl).After(b.at.Add(24 * time.Hour))
		},
		"a decoded expiry": func(b *box) {
			_ = json.Unmarshal(b.config.raw, &b.config)
			b.ok = time.Unix(b.config.Exp, 0).After(b.at)
		},
		"through a helper": func(b *box) {
			_ = json.Unmarshal(b.config.raw, &b.config)
			b.ok = seconds(b.config.Seconds*60) > time.Hour
		},
		"a parsed number": func(b *box) {
			n, _ := strconv.Atoi(b.text)
			b.ok = time.Duration(n)*time.Minute > time.Hour
		},
		"jitter": func(b *box) { b.ok = time.Duration(rand.Int64N(int64(time.Second)))+time.Second > time.Minute },
		"a shift": func(b *box) {
			n, _ := strconv.Atoi(b.text)
			b.ok = time.Second<<max(n, 0) > time.Hour
		},
		"its own expiry": func(b *box) {
			exp := time.Now().Add(time.Hour).Unix()
			b.ok = time.Unix(exp, 0).After(time.Now().Add(30 * time.Minute))
		},
		"its own milliseconds": func(b *box) {
			b.ok = time.UnixMilli(time.Now().UnixMilli()).After(time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC))
		},
	} {
		t.Run(name, func(t *testing.T) { either(t, run) })
	}
}

func seconds(n int) time.Duration { return time.Duration(n) * time.Second }

type wait int

func (w wait) hours() time.Duration { return time.Duration(w) * time.Hour }

func identity(n int) int { return n }

func parsedLate(b *box) (n int) {
	defer func() { n, _ = strconv.Atoi(b.text) }()
	return 0
}

// A made-up number goes wherever the code takes it, so once there is one, no
// number that is not a constant counts as known.
func TestAGuessIsNotLostOnItsWay(t *testing.T) {
	for name, run := range map[string]func(*box){
		"a receiver":     func(b *box) { n, _ := strconv.Atoi(b.text); b.ok = wait(n).hours() < 24*time.Hour },
		"a method value": func(b *box) { n, _ := strconv.Atoi(b.text); b.ok = wait.hours(wait(n)) < 24*time.Hour },
		"a new cell": func(b *box) {
			n, _ := strconv.Atoi(b.text)
			p := new(n)
			b.ok = time.Duration(*p)*time.Hour < 24*time.Hour
		},
		"a stub": func(b *box) { n, _ := strconv.Atoi(b.text); b.ok = time.Duration(identity(n))*time.Hour < 24*time.Hour },
		"a slice's alias": func(b *box) {
			n, _ := strconv.Atoi(b.text)
			all := []int{0}
			alias := all
			alias[0] = n
			b.ok = time.Duration(all[0])*time.Hour < 24*time.Hour
		},
		"a map's key": func(b *box) {
			n, _ := strconv.Atoi(b.text)
			all := map[int]bool{}
			all[n] = true
			for key := range all {
				b.ok = time.Duration(key)*time.Hour < 24*time.Hour
			}
		},
		// No number the guess went into is used here: it only says how often
		// the loop runs.
		"a loop's count": func(b *box) {
			n, _ := strconv.Atoi(b.text)
			turns := 0
			for range n {
				turns++
			}
			b.ok = time.Duration(turns)*time.Hour < 24*time.Hour
		},
		"a deferred call": func(b *box) {
			b.ok = time.Duration(parsedLate(b))*time.Hour < 24*time.Hour
		},
		"a length the policy leaves out": func(b *box) {
			var got struct{ Delays []*int }
			_ = json.Unmarshal(b.config.raw, &got)
			b.ok = time.Duration(len(got.Delays))*time.Hour < 24*time.Hour
		},
		"a length": func(b *box) { b.ok = time.Duration(len(strings.Fields(b.text)))*time.Hour < 24*time.Hour },
	} {
		t.Run(name, func(t *testing.T) {
			check := scenariotest.One(fresh, run, "Short", observed)
			if name == "a stub" {
				check.Stubs = map[string]any{"identity": same}
			}
			check.ExpectViolation(t, "", "Short")
			scenariotest.Breaks(t, fresh, run, "Long", opposite)
		})
	}
}

func same(n int) int { return n }

// The message of a check that stops there names the calls to stub.
func TestAStoppedCheckNamesTheCallsThatMadeNumbersUp(t *testing.T) {
	run := func(b *box) {
		_, rest := bits.Mul64(7, 9)
		b.ok = rest > 0
		b.d = time.Hour / time.Duration(b.n)
	}
	check := scenariotest.One(fresh, run, "Any", func(b *box) bool { return true })
	scenariotest.UnfinishedBecause(t, check, "", "makes up what a call outside the package gives (bits.Mul64): add a stub for each of those calls")
	scenariotest.UnfinishedBecause(t, scenariotest.One(fresh, func(b *box) { b.d = time.Hour / time.Duration(b.n*lowBits(7, 9)) }, "Any", observed), "", "(bits.Mul64 in lowBits): add a stub for each of those calls, or for the function it is in")
	check.Stubs = map[string]any{"bits.Mul64": func(a, b uint64) (uint64, uint64) { return 0, 63 }}
	decoded := func(b *box) {
		_ = json.Unmarshal(b.config.raw, &b.config)
		b.d = time.Hour / time.Duration(b.config.Seconds)
	}
	scenariotest.UnfinishedBecause(t, scenariotest.One(fresh, decoded, "Any", observed), "", "(json.Unmarshal)")
	printed := func(b *box) {
		b.text = fmt.Sprintf("%x", [2]byte{1, 2})
		b.d = time.Hour / time.Duration(b.n)
	}
	scenariotest.UnfinishedBecause(t, scenariotest.One(fresh, printed, "Any", observed), "", "(the text fmt prints for ")
	check.Rules = map[string]func(*box) bool{"Third": func(b *box) bool { return !modelcheck.Done("a") || b.d == 20*time.Minute }}
	check.Verify(t, "")
	check.Rules = map[string]func(*box) bool{"Half": func(b *box) bool { return !modelcheck.Done("a") || b.d == 30*time.Minute }}
	check.ExpectViolation(t, "", "Half")
}

func lowBits(a, b uint64) int {
	_, low := bits.Mul64(a, b)
	return int(low)
}

type counter interface{ Count() int }

type counted struct {
	c  counter
	ok bool
}

// The reference shows this gap, and what closes it.
func TestADecodedStructIsAllSetOrAllUnset(t *testing.T) {
	inGo := &schedule{raw: []byte(`{"Start": "2024-01-02T00:00:00Z"}`)}
	if inGo.load(); !inGo.endless {
		t.Fatal("Go reads a window with a start and no end")
	}
	setup := func() *schedule { return &schedule{raw: []byte{1}} }
	bounded := func(s *schedule) bool { return !s.endless }
	scenariotest.Verify(t, setup, (*schedule).load, "Bounded", bounded)
	scenariotest.Verify(t, setup, (*schedule).load, "NoGrace", func(s *schedule) bool { return !s.grace })
	check := scenariotest.One(setup, (*schedule).load, "Bounded", bounded)
	check.Stubs = map[string]any{"decode": func([]byte) (window, error) {
		return window{Start: time.Unix(1000, 0)}, nil
	}}
	check.ExpectViolation(t, "", "Bounded")
	set := func() *schedule { return &schedule{window: window{Start: time.Unix(1000, 0)}} }
	scenariotest.Breaks(t, set, (*schedule).read, "Bounded", bounded)
}

type window struct {
	Start, End time.Time
	Grace      *time.Duration
}

type schedule struct {
	raw            []byte
	window         window
	endless, grace bool
}

func decode(raw []byte) (window, error) {
	var w window
	err := json.Unmarshal(raw, &w)
	return w, err
}

func (s *schedule) load() {
	w, err := decode(s.raw)
	s.endless = err == nil && !w.Start.IsZero() && w.End.IsZero()
	s.grace = err == nil && w.Grace != nil
}

func (s *schedule) read() { s.endless = !s.window.Start.IsZero() && s.window.End.IsZero() }

// A time that decodes itself takes what the bytes hold, as one a decoder is
// given does.
func TestATimeDecodesItself(t *testing.T) {
	for name, run := range map[string]func(*box){
		"a text":            func(b *box) { _ = b.at.UnmarshalText(b.config.raw); b.ok = b.at.After(long()) },
		"JSON":              func(b *box) { _ = b.at.UnmarshalJSON(b.config.raw); b.ok = b.at.After(long()) },
		"bytes":             func(b *box) { _ = b.at.UnmarshalBinary(b.config.raw); b.ok = b.at.After(long()) },
		"gob":               func(b *box) { _ = b.at.GobDecode(b.config.raw); b.ok = b.at.After(long()) },
		"through a pointer": func(b *box) { p := &b.at; _ = p.UnmarshalText(b.config.raw); b.ok = b.at.After(long()) },
		"a zero time":       func(b *box) { _ = b.at.UnmarshalText(b.config.raw); b.ok = b.at.IsZero() },
		"an error":          func(b *box) { b.ok = b.at.UnmarshalText(b.config.raw) == nil },
	} {
		t.Run(name, func(t *testing.T) { either(t, run) })
	}
	for name, tc := range map[string]struct {
		run  func(*box)
		want string
	}{
		"an embedded time": {func(b *box) { b.err = b.stamp.UnmarshalText(b.config.raw); b.ok = b.stamp.After(long()) }, "b.stamp.UnmarshalText writes a time the check does not follow"},
		"through an interface": {func(b *box) {
			var d encoding.TextUnmarshaler = &b.at
			b.err = d.UnmarshalText(b.config.raw)
			b.ok = b.at.After(long())
		}, "the interface holds a *time.Time, whose UnmarshalText"},
		"a method value":  {func(b *box) { decode := b.at.UnmarshalText; b.err = decode(b.config.raw); b.ok = b.at.After(long()) }, "b.at.UnmarshalText is a method value that takes the address"},
		"a deferred call": {func(b *box) { defer b.at.UnmarshalText(b.config.raw); b.ok = true }, "b.at.UnmarshalText calls a method with a pointer receiver on a value"},
	} {
		t.Run(name, func(t *testing.T) {
			for _, rule := range []func(*box) bool{observed, opposite} {
				err := scenariotest.One(fresh, tc.run, "Any", rule).Check(t.Context(), "")
				if err == nil || errors.As(err, new(*modelcheck.Violation)) || !strings.Contains(err.Error(), tc.want) {
					t.Errorf("want the check to end or refuse the call with %q, got %v", tc.want, err)
				}
			}
		})
	}
	sized := func(b *box) { n := b.n - 4; b.err = b.at.UnmarshalText(make([]byte, n)) }
	scenariotest.PanicWithPrefix(t, scenariotest.One(fresh, sized, "Any", observed), "", "panic: runtime error: makeslice: len out of range")
	scenariotest.PanicWithPrefix(t, scenariotest.One(fresh, func(b *box) { b.err = b.when.UnmarshalText(b.config.raw) }, "Any", observed), "", "panic: runtime error: invalid memory address")
}

// The model never ends a context, so where the code may sleep past a timeout,
// asking for it ends the check.
func TestATimeoutIsNotAskedForAfterASleep(t *testing.T) {
	for name, ask := range map[string]func(context.Context) bool{
		"Err":      func(ctx context.Context) bool { return ctx.Err() == nil },
		"Cause":    func(ctx context.Context) bool { return context.Cause(ctx) == nil },
		"Deadline": func(ctx context.Context) bool { _, ok := ctx.Deadline(); return !ok },
		"Done": func(ctx context.Context) bool {
			select {
			case <-ctx.Done():
				return false
			default:
				return true
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			check := scenariotest.One(fresh, sleepsPast, "NotDone", observed)
			check.Stubs = map[string]any{"asks": ask}
			scenariotest.UnfinishedBecause(t, check, "", "a context made with a timeout may be done here")
			// Without the sleep nothing says that the time passed.
			check.Stubs["time.Sleep"] = func(time.Duration) {}
			check.Verify(t, "")
			check.Rules = map[string]func(*box) bool{"Done": opposite}
			check.ExpectViolation(t, "", "Done")
		})
	}
	// A context without a timeout is not done by a sleep.
	always(t, func(b *box) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		time.Sleep(time.Nanosecond)
		b.ok = ctx.Err() == nil
	})
}

func sleepsPast(b *box) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	time.Sleep(2 * time.Minute)
	b.ok = asks(ctx)
}

func asks(ctx context.Context) bool { return ctx.Err() == nil }

func long() time.Time { return time.Unix(1_000_000_000, 5) }

// What the code learned of a duration a call made up stays true of it.
func TestAMadeUpDurationKeepsItsAnswers(t *testing.T) {
	for name, run := range map[string]func(*box){
		"checked": func(b *box) {
			_ = json.Unmarshal(b.config.raw, &b.config)
			b.ok = b.config.TTL <= 0 || b.config.TTL > 0
		},
		"checked, then returned": func(b *box) {
			_ = json.Unmarshal(b.config.raw, &b.config)
			if b.config.TTL <= 0 {
				b.ok = true
				return
			}
			b.ok = b.config.TTL > 0 && b.config.TTL != 0 && b.config.TTL >= 1
		},
		"a default": func(b *box) {
			_ = json.Unmarshal(b.config.raw, &b.config)
			if b.config.TTL <= 0 {
				b.config.TTL = time.Hour
			}
			b.ok = b.config.TTL > 0
		},
		"a limit": func(b *box) {
			d, err := time.ParseDuration(b.text)
			if err != nil || d > time.Hour {
				d = time.Hour
			}
			b.ok = d <= time.Hour && d < 2*time.Hour
		},
		"in order": func(b *box) {
			low, high := rand.N(time.Hour), rand.N(time.Hour)
			if low > high {
				low, high = high, low
			}
			b.ok = low <= high && !(high < low)
		},
		"in a slice, an array and behind a pointer": func(b *box) {
			var got struct {
				Array [1]time.Duration
			}
			_ = json.Unmarshal(b.config.raw, &got)
			var all []time.Duration
			_ = json.Unmarshal(b.config.raw, &all)
			if len(all) == 0 || all[0] <= 0 || got.Array[0] <= 0 {
				b.ok = true
				return
			}
			b.ok = all[0] > 0 && got.Array[0] > 0
		},
		"through a copy": func(b *box) {
			d := rand.N(time.Hour)
			kept := []time.Duration{d}
			b.ok = d == kept[0] && (d < time.Minute) == (kept[0] < time.Minute)
		},
		"the longest": func(b *box) {
			d := rand.N(time.Hour)
			b.ok = d <= math.MaxInt64 && d >= math.MinInt64
		},
	} {
		t.Run(name, func(t *testing.T) { always(t, run) })
	}
	for name, run := range map[string]func(*box){
		"no limit set":     func(b *box) { d := rand.N(time.Hour); b.ok = d == math.MaxInt64 },
		"the shortest":     func(b *box) { d := rand.N(time.Hour); b.ok = d == math.MinInt64 },
		"two calls":        func(b *box) { b.ok = rand.N(time.Hour) == rand.N(time.Hour) },
		"two fields":       func(b *box) { _ = json.Unmarshal(b.config.raw, &b.config); b.ok = b.config.TTL < b.config.Wait },
		"after its double": func(b *box) { d := rand.N(time.Hour); b.ok = d > 0 && d*2 < 0 },
		"shifted":          func(b *box) { d := rand.N(time.Hour); b.ok = d > 0 && d+time.Hour < d },
		"negated":          func(b *box) { d := rand.N(time.Hour); b.ok = d < 0 && -d < 0 },
		"in a loop": func(b *box) {
			var last time.Duration
			for range 3 {
				d := rand.N(time.Hour)
				b.ok = d < last
				last = d
			}
		},
		"by two callers' code": func(b *box) { b.ok = jitter() < jitter() },
	} {
		t.Run(name, func(t *testing.T) { either(t, run) })
	}
}

func jitter() time.Duration { return rand.N(time.Hour) }

// The other way around: a count of an exact clock is no match for a number a
// call made up.
func TestAnExpiryInSecondsIsNotComparedWithASample(t *testing.T) {
	for name, run := range map[string]func(*box){
		"seconds":      func(b *box) { b.ok = b.at.Unix() > expiry(b) },
		"milliseconds": func(b *box) { b.ok = b.at.UnixMilli() > expiry(b)*1000 },
		"by its clock": func(b *box) { b.ok = b.now().Unix() > expiry(b) },
		"nanoseconds":  func(b *box) { b.ok = int64(b.at.Nanosecond()) > expiry(b) },
	} {
		t.Run(name, func(t *testing.T) {
			for _, rule := range []func(*box) bool{observed, opposite} {
				scenariotest.UnfinishedBecause(t, scenariotest.One(fresh, run, "Any", rule), "", "beside numbers or texts it made up, since it makes up what a call outside the package gives (json.Unmarshal in expiry)")
			}
		})
	}
	either(t, func(b *box) { b.ok = b.at.After(time.Unix(expiry(b), 0)) })
	// The stub the message asks for makes both exact.
	check := scenariotest.One(fresh, func(b *box) { b.ok = b.at.Unix() > expiry(b) }, "Expired", observed)
	check.Stubs = map[string]any{"expiry": func(*box) int64 { return 1_000_000_000 }}
	check.ExpectViolation(t, "", "Expired")
	check.Stubs = map[string]any{"expiry": func(*box) int64 { return 999_999_999 }}
	check.Verify(t, "")
}

func expiry(b *box) int64 {
	var claims struct{ Exp int64 }
	_ = json.Unmarshal(b.config.raw, &claims)
	return claims.Exp
}

// Where nothing makes a number up, one the code computes is exact. A call a
// stub stands in for makes none up, and nor does a result Go drops.
func TestAKnownNumberIsNoGuess(t *testing.T) {
	setup := func() *counted { return &counted{c: hidden()} }
	check := scenariotest.One(setup, func(b *counted) {
		_, _ = strconv.Atoi("5")
		b.ok = time.Duration(b.c.Count())*time.Second == 5*time.Second
	}, "Five", countedFive)
	check.Stubs = map[string]any{
		"counter.Count": func(counter) int { return 5 },
		"hidden":        func() counter { return five{} },
	}
	check.Verify(t, "")
	// A decoded boolean takes both its values, so nothing is left out.
	flag := func(b *box) {
		_ = json.Unmarshal(b.config.raw, &b.other)
		b.d = time.Hour / time.Duration(b.n)
	}
	scenariotest.Verify(t, fresh, flag, "Third", func(b *box) bool { return !modelcheck.Done("a") || b.d == 20*time.Minute })
	scenariotest.Breaks(t, fresh, flag, "Unset", func(b *box) bool { return !b.other })
	always(t, func(b *box) {
		attempt := 0
		for range 3 {
			attempt++
		}
		b.d = time.Duration(attempt) * time.Second
		b.ok = b.d == 3*time.Second && backoff(2) == 4*time.Second && b.quota.wait() == 0
	})
}

func backoff(attempt int) time.Duration { return time.Second << attempt }

type quota struct{ seconds int }

func (l *quota) wait() time.Duration { return time.Duration(l.seconds) * time.Second }

func parse(b *box) (time.Duration, error) { return time.ParseDuration(b.text) }

// A text the check does not know may be a duration of any length, or none.
func TestParsingAnUnknownDuration(t *testing.T) {
	for name, rule := range map[string]func(*box){
		"long":    func(b *box) { d, err := parse(b); b.ok = err != nil || d < time.Hour },
		"short":   func(b *box) { d, err := parse(b); b.ok = err != nil || d >= time.Hour },
		"fails":   func(b *box) { _, err := parse(b); b.ok = err == nil },
		"succeed": func(b *box) { _, err := parse(b); b.ok = err != nil },
	} {
		t.Run(name, func(t *testing.T) { scenariotest.Breaks(t, fresh, rule, "Always", observed) })
	}
	scenariotest.Verify(t, fresh, func(b *box) { d, err := parse(b); b.ok = err == nil || d == 0 }, "ZeroBesideAnError", observed)
}

// A contract compares what the state holds as it likes, and two unknown
// numbers of one call would be equal. So a state that holds one ends it.
func TestAContractReadsNoUnknownNumber(t *testing.T) {
	contract := scenariotest.Contract(t, "Same", "EXTENDS GoData\nSame == GoDone(\"A\") => goHeap[goRoot][\"unix\"] = goHeap[goRoot][\"other64\"]\n", "INVARIANT Same")
	run := func(b *box) { b.unix, b.other64 = unix(b.at), unix(time.Now()) }
	scenariotest.UnfinishedBecause(t, scenariotest.Actor(fresh, run), contract, "which the check does not know")
	known := func(b *box) {
		b.unix, b.other64, b.text = b.at.Unix(), b.at.Unix()+1, "[unknown user]"
		late(b)
	}
	scenariotest.Actor(fresh, known).ExpectViolation(t, contract, "Same")
	scenariotest.Actor(fresh, func(b *box) { b.unix, b.other64, b.text = b.at.Unix(), b.at.Unix(), "[unknown user]"; late(b) }).Verify(t, contract)

	// Setup may give a value the heap does not hold.
	pair := scenariotest.Contract(t, "Pair", "EXTENDS GoData\nPair == goRoot[1] = goRoot[2]\n", "INVARIANT Pair")
	array := modelcheck.Scenario[[2]int64]{Setup: twoTimes, Actors: map[string]func([2]int64){"A": func([2]int64) {}}}
	scenariotest.UnfinishedBecause(t, array, pair, "which the check does not know")
	locals := scenariotest.Contract(t, "Locals", "EXTENDS GoData\nLocals == goLocals[\"A\"] = goLocals[\"A\"]\n", "INVARIANT Locals")
	scenariotest.UnfinishedBecause(t, scenariotest.Actor(fresh, func(b *box) { at := unix(b.at); b.mu.Lock(); b.unix = at; b.mu.Unlock() }), locals, "which the check does not know")
}

// late reads the clock where no scenario here does.
func late(b *box) {
	if b.n == 0 {
		b.unix = time.Now().Unix()
	}
}

func twoTimes() [2]int64 {
	return [2]int64{unix(time.Unix(1000, 0)), unix(time.Unix(2000, 0))}
}

// A contract tells a duration of unknown length by GoDurationKnown.
func TestAContractTellsAnUnknownDuration(t *testing.T) {
	contract := func(name, predicate string) string {
		return scenariotest.Contract(t, name, "EXTENDS GoData\n"+name+" == GoDone(\"A\") => "+predicate+"\n", "INVARIANT "+name)
	}
	passed := scenariotest.Actor(fresh, func(b *box) { start := time.Now(); b.d = time.Since(start) })
	exact := scenariotest.Actor(fresh, func(b *box) { b.d = b.at.Add(time.Hour).Sub(b.at) })
	const known = `GoDurationKnown(goHeap[goRoot]["d"])`
	passed.Verify(t, contract("Unknown", "~"+known))
	passed.ExpectViolation(t, contract("Known", known), "Known")
	exact.Verify(t, contract("Known", known+` /\ goHeap[goRoot]["d"] = <<0, 3600, 0>>`))
	exact.ExpectViolation(t, contract("Unknown", "~"+known), "Unknown")
}

// A time another package makes up compares either way, and is not zero where
// the policy says it is not.
func TestAMadeUpTimeComparesEitherWay(t *testing.T) {
	either(t, func(b *box) {
		at, _ := time.Parse(time.RFC3339, "2026-01-01T00:00:00Z")
		b.ok = at.Before(b.at)
	})
	either(t, func(b *box) {
		at, _ := time.Parse(time.RFC3339, "2026-01-01T00:00:00Z")
		b.ok = at.IsZero()
	})
}

// A counterexample shows times as people write them.
func TestACounterexampleShowsTimes(t *testing.T) {
	late := func(b *box) {
		b.at = time.Now().Add(-90 * time.Second)
		b.ok = b.at.Before(time.Unix(2_000_000_000, 0))
	}
	failure := scenariotest.One(fresh, late, "Early", observed).ExpectViolation(t, "", "Early")
	before, after := failure.Steps[len(failure.Steps)-1], failure.State["goHeap"]
	if want := "at |-> 2001-09-09T01:46:40.000000005Z"; !strings.Contains(before, want) {
		t.Errorf("the last step does not show %q: %s", want, before)
	}
	if want := "<the clock reading of a at times_test.go:"; !strings.Contains(after, want) || !strings.Contains(after, " -1m30s>") {
		t.Errorf("the final state does not show %q: %s", want, after)
	}
	if strings.Contains(before+after, "goClock") {
		t.Errorf("the counterexample shows what the model keeps of the clock: %s %s", before, after)
	}
}

func countedFive(b *counted) bool { return !modelcheck.Done("a") || b.ok }

type five struct{}

func (five) Count() int { return 5 }

func hidden() counter { return nil }
