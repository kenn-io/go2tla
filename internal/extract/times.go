package extract

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.kenn.io/go2tla/internal/tla"
)

// A time.Time is [at |-> span, by |-> origin]: a span (see spans.go) after an
// origin. The origin of a time the program computes, as time.Unix(10, 0) or
// time.Time{}, is Go's zero time, the start of year 1, so the model knows
// such a time exactly.
//
// time.Now reads a clock the model does not know. Its origin is the reading
// itself, <<caller, pc, clock>>, where pc is the instruction that read it.
// Two times of one origin compare exactly, whatever the clock said. For two
// readings the model keeps what is known of their distance in one object of
// the heap, goClock: for each pair, the most the first can be after the
// second. A comparison the bounds decide has one answer. Any other has both,
// and each is kept as a bound, so later answers agree with it. The answers
// one run gives are then the answers some clock gives, and every clock's
// answers are those of some run.
//
// Go keeps two clocks in a reading. The monotonic one never goes back, and
// compares two readings that both still have it. The wall clock compares any
// other two times, and may be set back at any moment. So a reading has an
// origin on each, "mono" and "wall", and nothing known on one says anything
// of the other. start.Add(now.Sub(start)) is now by the monotonic clock
// alone: Add moves both clocks of start by what passed on the monotonic one.
// Its origin is now's on the clock "added", which compares as "mono", and
// whose wall clock the model does not know.
const (
	clockObject = `"goClock"`
	clockRead   = "s.h[" + clockObject + "]"
	timeZero    = "GoZeroTime"
	// timeMade is a time a call outside the package made up. It is not
	// zero, and compares either way with any time. timeAny may be zero too.
	timeMade = "GoMadeTime"
	timeAny  = "GoAnyTime"
	// readUnknown is the origin of a reading the bounds do not cover: one
	// in a loop, which one instruction takes many times.
	readUnknown = `<<"?", 0, "mono">>`
	// unixDays is the days from the zero time to 1970.
	unixDays = 719162
)

// Times holds the operators the model computes times with. GoClockAsk says
// whether u - v can be below d, and whether it can be at least d, with the
// bounds that hold after each answer.
//
// A wall clock reads a time from 1970 to 2243, 100,000 days later, and two
// readings are at most as far apart. So a reading less the zero time is always
// the longest duration, as in Go.
//
// Go has room for a monotonic reading beside the years 1885 to 2157 only, and
// Add drops it for a time outside them. The model does not know the year the
// machine's clock is at, so a time compares either way after a shift that may
// leave them: 31,045 days back, from 1970, or 20,893 days ahead, from 2100. What
// passes between two readings is part of the shift where it is added to one.
// Of those days GoTimeKept leaves 3,652 to what passes, and GoClockBroken ends
// the check where a program sleeps more than 365.
const Times = `GoYearOne == <<"", 0, "wall">>
GoNoLength == <<"", 0, "made">>
GoZeroTime == [at |-> <<0, 0, 0>>, by |-> GoYearOne]
GoMadeTime == [at |-> <<0, 0, 0>>, by |-> <<"*", 0, "wall">>]
GoAnyTime == [at |-> <<0, 0, 0>>, by |-> <<"*", 1, "wall">>]
GoTimeWall(t) == IF t.by[3] = "added" THEN GoMadeTime ELSE [t EXCEPT !.by[3] = "wall"]
GoTimeKept(t) == IF t.by[3] # "wall" /\ (t.at[1] < -27393 \/ t.at[1] >= 17241) THEN GoMadeTime ELSE t
GoTimeAdd(t, d) == IF t.by[1] = "*" /\ d # <<0, 0, 0>> THEN GoAnyTime ELSE GoTimeKept([t EXCEPT !.at = GoSpanAdd(t.at, d)])
GoTimeUnix(s, n) == [at |-> GoSpanAdd(<<719162, 0, 0>>, GoSpanAdd(<<s \div 86400, s % 86400, 0>>, GoSpanOf(n))), by |-> GoYearOne]
GoTimeUnixMilli(n) == [at |-> GoSpanAdd(<<719162, 0, 0>>, <<n \div 86400000, (n \div 1000) % 86400, (n % 1000) * 1000000>>), by |-> GoYearOne]
GoTimeUnixMicro(n) == [at |-> GoSpanAdd(<<719162, 0, 0>>, <<IF n < 0 THEN -1 ELSE 0, (n \div 1000000) % 86400, (n % 1000000) * 1000>>), by |-> GoYearOne]
GoTimeCount(t, perDay, perSecond, nanos) == LET a == GoSpanSub(t.at, <<719162, 0, 0>>) IN
  IF a[1] < 0 THEN (a[1] + 1) * perDay + (a[2] - 86399) * perSecond - (perSecond - a[3] \div nanos) ELSE a[1] * perDay + a[2] * perSecond + a[3] \div nanos
GoTimeRest(t, d) == LET r == GoSpanRem(t.at, d) IN IF r[1] < 0 THEN GoSpanAdd(r, d) ELSE r
GoTimeTruncate(t, d) == IF ~GoSpanLess(<<0, 0, 0>>, d) THEN GoTimeWall(t)
  ELSE IF t.by[1] = "*" THEN GoAnyTime
  ELSE IF t.by # GoYearOne THEN GoMadeTime
  ELSE [t EXCEPT !.at = GoSpanSub(t.at, GoTimeRest(t, d))]
GoTimeRound(t, d) == IF ~GoSpanLess(<<0, 0, 0>>, d) \/ t.by # GoYearOne THEN GoTimeTruncate(t, d)
  ELSE LET r == GoTimeRest(t, d) IN [t EXCEPT !.at = IF GoSpanLess(GoSpanAdd(r, r), d) THEN GoSpanSub(t.at, r) ELSE GoSpanAdd(t.at, GoSpanSub(d, r))]
GoClockLeast(spans) == CHOOSE x \in spans : \A y \in spans : ~GoSpanLess(y, x)
GoClockNodes(c, clock) == {x \in {p[1] : p \in DOMAIN c} : x[3] = clock}
GoClockFirst(u, v) == IF u = v THEN <<0, 0, 0>>
  ELSE IF u[3] = "made" THEN (IF v = GoNoLength THEN GoSpanMax ELSE IF u = GoNoLength THEN GoSpanNeg(GoSpanMin) ELSE <<213504, 0, 0>>)
  ELSE IF u = GoYearOne THEN <<-719162, 0, 0>> ELSE IF v = GoYearOne THEN <<819162, 0, 0>> ELSE <<100000, 0, 0>>
GoClockJoin(c, u) == LET known == GoClockNodes(c, u[3]) IN
  IF u \in known THEN c
  ELSE [p \in ({u} \X (known \cup {u})) \cup (known \X {u}) |->
    IF p[1] = p[2] THEN <<0, 0, 0>>
    ELSE IF p[1] = u THEN GoClockLeast({GoClockFirst(u, p[2])} \cup {GoSpanAdd(GoClockFirst(u, y), c[<<y, p[2]>>]) : y \in known \ {p[2]}})
    ELSE GoClockLeast({GoClockFirst(p[1], u)} \cup {GoSpanAdd(c[<<p[1], y>>], GoClockFirst(y, u)) : y \in known \ {p[1]}})] @@ c
GoClockKnow(c, us, v, d) == [p \in DOMAIN c |-> IF p[1][3] # v[3] THEN c[p]
  ELSE GoClockLeast({c[p]} \cup {GoSpanAdd(GoSpanAdd(c[<<p[1], u>>], d), c[<<v, p[2]>>]) : u \in us})]
GoClockAfter(c, u, before) == GoClockKnow(GoClockJoin(c, u), before, u, <<0, 0, 0>>)
GoClockAsk(c, a, b, d) ==
  IF "*" \in {a[1], b[1]} THEN [yes |-> TRUE, no |-> TRUE, less |-> c, more |-> c]
  ELSE IF a = b /\ a[1] # "?" THEN LET less == GoSpanLess(<<0, 0, 0>>, d) IN [yes |-> less, no |-> ~less, less |-> c, more |-> c]
  ELSE LET u == IF a[1] = "?" THEN [a EXCEPT ![2] = 1] ELSE a
           v == IF b[1] = "?" THEN [b EXCEPT ![2] = 2] ELSE b
           e == GoClockJoin(GoClockJoin(IF u[3] = "wall" THEN GoClockJoin(c, GoYearOne) ELSE c, u), v)
           yes == GoSpanLess(<<0, 0, 0>>, GoSpanAdd(d, e[<<v, u>>]))
           no == ~GoSpanLess(e[<<u, v>>], d)
           keep == yes /\ no /\ "?" \notin {a[1], b[1]} IN
    [yes |-> yes, no |-> no,
     less |-> IF keep THEN GoClockKnow(e, {u}, v, GoSpanSub(d, <<0, 0, 1>>)) ELSE c,
     more |-> IF keep THEN GoClockKnow(e, {v}, u, GoSpanNeg(d)) ELSE c]
GoClockLess(c, a, b, d) == LET q == GoClockAsk(c, a, b, d) IN
  (IF q.yes THEN {[c |-> q.less, v |-> TRUE]} ELSE {}) \cup (IF q.no THEN {[c |-> q.more, v |-> FALSE]} ELSE {})
GoClockSign(c, a, b, d) == UNION {IF q.v THEN {[c |-> q.c, v |-> -1]}
  ELSE {[c |-> r.c, v |-> IF r.v THEN 1 ELSE 0] : r \in GoClockLess(q.c, b, a, GoSpanNeg(d))} : q \in GoClockLess(c, a, b, d)}
GoTimeBy(a, b) == IF a.by[3] # "wall" /\ b.by[3] # "wall" THEN [a.by EXCEPT ![3] = "mono"]
  ELSE IF a.by[3] = "added" THEN GoMadeTime.by
  ELSE [a.by EXCEPT ![3] = "wall"]
GoTimeLess(c, a, b) == GoClockLess(c, GoTimeBy(a, b), GoTimeBy(b, a), GoSpanSub(b.at, a.at))
GoTimeSign(c, a, b) == GoClockSign(c, GoTimeBy(a, b), GoTimeBy(b, a), GoSpanSub(b.at, a.at))
GoTimeSub(c, a, b) == LET u == GoTimeBy(a, b) v == GoTimeBy(b, a) d == GoSpanSub(a.at, b.at)
      above == GoClockAsk(c, v, u, GoSpanSub(d, GoSpanMax)) below == GoClockAsk(c, u, v, GoSpanSub(GoSpanMin, d)) IN
  IF "*" \in {u[1], v[1]} THEN <<0, 0, 0, u, v>>
  ELSE IF ~above.no THEN GoSpanMax
  ELSE IF ~below.no THEN GoSpanMin
  ELSE IF above.yes \/ below.yes THEN <<>>
  ELSE IF u = v /\ u[1] # "?" THEN d
  ELSE d \o <<u, v>>
`

// Gaps holds the operators for durations that may be the distance between two
// clock readings, which the model does not know. Such a duration is a span
// with the two origins after it, <<days, seconds, nanoseconds, u, v>>: the
// span and u less v. It can be compared, negated, shifted by a span and
// added to the reading v. Any other arithmetic gives GoGapAny, and a time it
// is added to GoMadeTime, which compare either way.
//
// A duration another package's call gives is one of these too, GoGapMade: the
// distance from GoNoLength, on a clock of its own that holds nothing else, to
// an origin the call has to itself. The bounds then keep what the code has
// learned of it, so after cfg.TTL <= 0 was false, cfg.TTL > 0 is true. It may
// be as long as a duration can be, so arithmetic on it may wrap in Go, and
// gives GoGapAny.
const Gaps = `GoGapMade(me, n) == <<0, 0, 0, <<me, n, "made">>, GoNoLength>>
GoGapMoves(a) == Len(a) = 3 \/ a[4][3] # "made"
GoGapAny == <<0, 0, 0, <<"*", 0, "wall">>, <<"*", 0, "wall">>>>
GoGapKnown(a) == Len(a) = 3
GoGapMost(u, v) == IF u[1] = "?" /\ v[1] = "?" THEN <<100000, 0, 0>> ELSE GoClockFirst(u, v)
GoGapFits(a) == IF GoGapKnown(a) THEN GoSpanFits(a)
  ELSE ~GoGapMoves(a) \/ "*" \in {a[4][1], a[5][1]} \/ (~GoSpanLess(GoSpanMax, GoSpanAdd(a, GoGapMost(a[4], a[5]))) /\ ~GoSpanLess(GoSpanSub(a, GoGapMost(a[5], a[4])), GoSpanMin))
GoGapNeg(a) == IF GoGapKnown(a) THEN GoSpanNeg(a) ELSE IF ~GoGapMoves(a) THEN GoGapAny ELSE GoSpanNeg(a) \o <<a[5], a[4]>>
GoGapAdd(a, b) == IF GoGapKnown(a) /\ GoGapKnown(b) THEN GoSpanAdd(a, b)
  ELSE IF ~GoGapMoves(a) \/ ~GoGapMoves(b) THEN GoGapAny
  ELSE IF GoGapKnown(b) THEN GoSpanAdd(a, b) \o <<a[4], a[5]>>
  ELSE IF GoGapKnown(a) THEN GoSpanAdd(a, b) \o <<b[4], b[5]>>
  ELSE GoGapAny
GoGapSub(a, b) == IF GoGapKnown(a) /\ GoGapKnown(b) THEN GoSpanSub(a, b) ELSE GoGapAdd(a, GoGapNeg(b))
GoGapEnds(a) == IF GoGapKnown(a) THEN <<GoYearOne, GoYearOne>> ELSE <<a[4], a[5]>>
GoGapPair(a, b) == IF GoGapKnown(b) THEN GoGapEnds(a)
  ELSE IF GoGapKnown(a) THEN <<b[5], b[4]>>
  ELSE IF a[5] = b[5] /\ a[5][1] \notin {"?", "*"} THEN <<a[4], b[4]>>
  ELSE IF a[4] = b[4] /\ a[4][1] \notin {"?", "*"} THEN <<b[5], a[5]>>
  ELSE GoGapEnds(GoGapAny)
GoGapLength(a) == IF GoGapKnown(a) THEN a ELSE Assert(FALSE, "` + unknownInRule + `")
GoGapShift(t, d) == IF GoGapKnown(d) THEN GoTimeAdd(t, d)
  ELSE IF t.by[1] = "*" \/ (t.by = GoYearOne /\ t.at[1] < 106753) THEN GoAnyTime
  ELSE IF {d[4][1], d[5][1]} \cap {"?", "*"} = {} /\ d[5] = (IF t.by[3] = "wall" THEN t.by ELSE [t.by EXCEPT ![3] = "mono"])
    THEN GoTimeKept([at |-> GoSpanAdd(t.at, d), by |-> IF d[4][3] = "mono" THEN [d[4] EXCEPT ![3] = "added"] ELSE d[4]])
  ELSE GoMadeTime
GoGapLess(c, a, b) == LET p == GoGapPair(a, b) IN GoClockLess(c, p[1], p[2], GoSpanSub(b, a))
GoGapSign(c, a, b) == LET p == GoGapPair(a, b) IN GoClockSign(c, p[1], p[2], GoSpanSub(b, a))
`

// unknownInRule is what the checker says where a rule reads an unknown
// duration.
const unknownInRule = "GoGapLength: a rule reads a duration between two clock readings"

// UnknownEntry is what the checker says where a rule reads a time or a duration
// under a key a library's map may hold (see knownEntry).
const UnknownEntry = "GoMapEntry: a rule misses in a map a library gave"

// UnknownDuration starts the checker's message for a rule that reads a
// duration the model does not know.
const UnknownDuration = "GoGapLength:"

// usesTimes reports a module body that uses the operators of Times.
func usesTimes(body string) bool {
	for _, name := range []string{"GoTime", timeZero, timeMade, timeAny, "GoYearOne", "GoClock"} {
		if strings.Contains(body, name) {
			return true
		}
	}
	return false
}

// Unknowns holds the test for a number or a text the check does not know. The
// checker has no test for a record that does not stop at a number, so this
// reads how it prints the value: a text prints in quotes. GoLength counts the
// characters of a text. Len counts one past 16 bits, as an emoji, twice, and
// SubSeq stops the checker past the last character. At least half of what Len
// counts after the first n characters are characters.
//
// SubSeq of a text takes time in proportion to the whole text, so a search
// that cuts it at each character takes the square of its length: minutes, over
// the states of a large program. GoPiece is the part of a text of n characters
// that a match that starts at one of 64 of them can reach, and the searches
// cut that part instead.
const Unknowns = `RECURSIVE GoLengthFrom(_, _)
GoLengthFrom(s, n) == LET rest == Len(s) - Len(SubSeq(s, 1, n)) IN IF rest = 0 THEN n ELSE GoLengthFrom(s, n + (rest + 1) \div 2)
GoLength(s) == GoLengthFrom(s, 0)
GoUnknown(v) == SubSeq(ToString(v), 1, 1) = "["
GoPiece(s, n, k) == SubSeq(s, 64 * k + 1, IF n < 64 * k + 77 THEN n ELSE 64 * k + 77)
GoHoldsUnknown(v) == LET s == ToString(v) n == GoLength(s) IN \E k \in 0..((n - 9) \div 64) :
  LET p == GoPiece(s, n, k) m == IF n < 64 * k + 77 THEN n - 64 * k ELSE 77 IN \E i \in 1..(IF m < 77 THEN m - 8 ELSE 64) :
    LET t == SubSeq(p, i, i + 8) IN
    (t = "[unknown " /\ (i + 13 > m \/ SubSeq(p, i + 13, i + 13) # "<")) \/ t \in {"<unknown>", "\"mono\">>>", "\"wall\">>>", "\"made\">>>"}
GoKnownValue(v) == IF GoUnknown(v) THEN Assert(FALSE, v) ELSE v
`

// KnownState is the invariant that ends the check of a contract at a state
// that holds a number or a text the check does not know. A Go rule tests each
// value it reads (see rules.go), and a contract would find two that one call
// gave equal.
const KnownState = "GoKnownState"

const knownState = KnownState + ` == LET s == ToString(<<goHeap, goRoot, goLocals>>) n == GoLength(s) IN
  \A k \in 0..((n - 13) \div 64) : LET p == GoPiece(s, n, k) m == IF n < 64 * k + 77 THEN n - 64 * k ELSE 77 IN
    \A i \in 1..(IF m < 77 THEN m - 12 ELSE 64) : SubSeq(p, i, i + 11) # "[unknown |->"
      \/ LET at == 64 * k + i IN Assert(FALSE, SubSeq(s, at, IF at + 400 < n THEN at + 400 ELSE n))
`

// Unknowns reports a program in which a number or a text may be unknown.
func (p *Program) Unknowns() bool { return p.unknowns }

// clockUse is what one program does with the clock.
type clockUse struct {
	// reads are the instructions that call time.Now, by the routine they
	// are in, and asks is set once one compares times or durations.
	reads []clockReading
	asks  bool
	// made counts the durations the policy made up.
	made int
	// launches are the go statements, by the routines they are in and
	// start.
	launches []clockLaunch
}

type clockLaunch struct{ from, to int }

type clockReading struct {
	r  *routine
	pc int
	in *instr
	// call is the expression whose value the reading is.
	call *ast.CallExpr
	// wall is set where the code keeps no more than the wall clock of the
	// reading (see dropsClock).
	wall bool
	// slept is the duration of a time.Sleep, whose end is a reading of the
	// clock nothing keeps. It is "" for a reading the code takes.
	slept string
}

// origin is the reading's name in the state s of the caller that takes it.
func (r clockReading) origin() string { return "<<s.me, " + strconv.Itoa(r.pc) + `, "mono">>` }

func (r clockReading) write() string {
	if r.slept != "" {
		return "!.h[" + clockObject + "] = GoClockSleep(" + clockRead + ", " + r.origin() + ", " + r.slept + ")"
	}
	return "!.h[" + clockObject + "] = GoClockTake(" + clockRead + ", " + r.origin() + ")"
}

// broken holds where the code slept longer than the model holds between two
// readings (see GoTimeKept).
func (r clockReading) broken() string {
	return "GoClockBroken(GoClockSleep(" + clockRead + ", " + r.origin() + ", " + r.slept + "))"
}

// replace gives the reading another origin, one no order is kept for.
func (r clockReading) replace(origin string) {
	r.in.body = strings.Replace(r.in.body, r.broken(), "FALSE", 1)
	r.in.body = strings.Replace(r.in.body, r.write()+", ", "", 1)
	r.in.body = strings.Replace(r.in.body, r.origin(), origin, 1)
}

// dropsClock marks the reading a call of UTC, Local or In is made on, where that
// is itself a call that reads the clock, as time.Now().UTC(), or e.now().UTC()
// where e.now is time.Now. The expression says that nothing else holds the
// reading, so its monotonic clock orders nothing.
func (l *lowerer) dropsClock(call *ast.CallExpr) {
	fun, _ := ast.Unparen(call.Fun).(*ast.SelectorExpr)
	if fun == nil {
		return
	}
	now, _ := ast.Unparen(fun.X).(*ast.CallExpr)
	for i, r := range l.p.clock.reads {
		if now != nil && r.call == now && r.r == l.r {
			l.p.clock.reads[i].wall = true
		}
	}
}

// readClock lowers a call of time.Now.
func (l *lowerer) readClock(call *ast.CallExpr, t types.Type) string {
	reading := clockReading{r: l.r, pc: len(l.r.instrs) + 1, call: call}
	key := l.local("now", t)
	l.update(call.Pos(), reading.write(), write(key)+" = [at |-> "+spanZero+", by |-> "+reading.origin()+"]")
	reading.in = l.r.instrs[len(l.r.instrs)-1]
	l.p.clock.reads = append(l.p.clock.reads, reading)
	return key
}

// sleep lowers time.Sleep: the caller's next reading is at least d after
// those before the call. Nothing another caller can see changes.
func (l *lowerer) sleep(call *ast.CallExpr, d string) {
	l.timeouts(func(u *timeoutUse) { u.slept = true })
	reading := clockReading{r: l.r, pc: len(l.r.instrs) + 1, slept: d}
	l.halts(call.Pos(), reading.broken(), "the code sleeps longer than the year the model holds between two readings of the clock,")
	l.update(call.Pos(), reading.write())
	reading.in = l.r.instrs[len(l.r.instrs)-1]
	l.p.clock.reads = append(l.p.clock.reads, reading)
	l.setResults(call)
}

// clockFork keeps, where a go statement starts the goroutine id, that what
// its caller read before comes before all the goroutine reads.
const clockFork = "!.h[" + clockObject + "] = GoClockFork(" + clockRead + ", s.me, id)"

// answered adds an instruction that asks the clock, and keeps the answer in
// the slot key. answers gives the set of answers, each with the bounds after
// it, and value reads one named o.
func (l *lowerer) answered(pos token.Pos, key, answers, value string) {
	l.p.clock.asks = true
	writes := append(l.settled(), "!.h["+clockObject+"] = o.c", write(key)+" = "+value)
	l.emit(pos, tla.Choices(l.next(), "o", answers, writes...))
}

// settleClock writes the readings the bounds follow, once the whole program
// is lowered. An instruction in a loop reads the clock more than once, and one
// name cannot stand for two readings. A program that never compares times needs no readings told apart,
// so each is one constant and the clock adds no state.
func (p *Program) settleClock() {
	kept, wall := p.clock.reads[:0], false
	for _, read := range p.clock.reads {
		// An attempt to read a method that was given up took its
		// instructions with it.
		if read.pc > len(read.r.instrs) || read.r.instrs[read.pc-1] != read.in {
			continue
		}
		cyclic := tla.Cycles(len(read.r.instrs), func(pc int) string { return read.r.instrs[pc-1].body })
		if p.clock.asks && read.in.loop == 0 && !cyclic[read.pc] {
			if read.wall {
				read.replace(strings.Replace(read.origin(), "mono", "wall", 1))
				wall = true
			} else {
				kept = append(kept, read)
			}
			continue
		}
		read.replace(readUnknown)
	}
	// Sleeping matters only between two readings.
	if !slices.ContainsFunc(kept, func(r clockReading) bool { return r.slept == "" }) {
		for _, read := range kept {
			read.replace(readUnknown)
		}
		kept = nil
	}
	p.clock.reads = kept
	made := p.settleMade()
	if len(kept) > 0 || wall || made {
		if p.globals == nil {
			p.globals = map[string]string{}
		}
		p.globals[clockObject] = "<<>>"
		return
	}
	for _, r := range p.routines {
		for _, in := range r.instrs {
			if !strings.Contains(in.body, clockObject) {
				continue
			}
			in.body = strings.ReplaceAll(in.body, clockFork+", ", "")
			in.body = strings.ReplaceAll(in.body, "!.h["+clockObject+"] = o.c, ", "")
			in.body = strings.ReplaceAll(in.body, clockRead, "<<>>")
		}
	}
}

// madeLength is a duration a call made up, with an origin of its own.
var madeLength = regexp.MustCompile(`GoGapMade\(s\.me, \d+\)`)

// ownLengths gives each duration in the value v, which the policy makes up, an
// origin of its own.
func (l *lowerer) ownLengths(v string) string {
	for strings.Contains(v, "GoGapAny") {
		l.p.clock.made++
		v = strings.Replace(v, "GoGapAny", "GoGapMade(s.me, "+strconv.Itoa(l.p.clock.made)+")", 1)
	}
	return v
}

// settleMade takes the origin from a duration that has no use for one, as no
// code compares any, and from one an instruction in a loop makes: its name
// cannot stand for two durations. It reports whether any keeps its own.
func (p *Program) settleMade() bool {
	made := false
	for _, r := range p.routines {
		var cyclic []bool
		for i, in := range r.instrs {
			if !strings.Contains(in.body, "GoGapMade(") {
				continue
			}
			if cyclic == nil {
				cyclic = tla.Cycles(len(r.instrs), func(pc int) string { return r.instrs[pc-1].body })
			}
			if p.clock.asks && in.loop == 0 && !cyclic[i+1] {
				made = true
				continue
			}
			in.body = madeLength.ReplaceAllString(in.body, "GoGapAny")
		}
	}
	return made
}

// clockOrder writes the operators that take a reading. The code between two
// synchronization points is one step of the model, and Go may run it at the
// same time as another caller's, so the order of the steps does not order the
// readings in them. GoClockBefore is the one rule that does. A reading comes
// after those of its own caller, after those Setup took before it ended, and
// after another caller's once that caller has gone past the synchronization
// point after it. GoClockNear gives, for each reading, the program counters
// at which its caller has not: those a step that takes it may start or end
// at. A go statement is kept as a reading its goroutine takes before its first,
// <<goroutine, 0, "mono">>, and the point after it is the goroutine's start:
// the goroutine has not gone past it at -1, in the step that starts it, nor at
// 1, where it waits to run. Setup runs whole in the initial state, before any
// goroutine it started, so only its own readings come before one of Setup's:
// goPC has no value there yet.
func (p *Program) clockOrder() string {
	if p.globals[clockObject] == "" {
		return ""
	}
	var near []string
	for _, read := range p.clock.reads {
		stops := strings.Join(read.near(), ", ")
		for _, runner := range read.r.runners() {
			near = append(near, "<<"+quote(runner)+", "+strconv.Itoa(read.pc)+">> :> {"+stops+"}")
		}
	}
	launched := map[int]bool{}
	for _, launch := range p.clock.launches {
		launched[launch.to] = true
	}
	for _, r := range p.routines {
		if !launched[r.index] {
			continue
		}
		for _, runner := range r.runners() {
			near = append(near, "<<"+quote(runner)+", 0>> :> {-1, 1}")
		}
	}
	return `\* Where a caller is while a reading it took is not yet behind it.
GoClockNear == ` + function(near) + `
\* The goroutines Setup starts, which run beside the rest of Setup.
GoClockEarly == {` + p.clockEarly() + `}
GoClockBefore(c, me) == {x \in GoClockNodes(c, "mono") : x[1] = me \/ (me # "" /\ IF x[1] = "" THEN me \notin GoClockEarly ELSE goPC[x[1]] \notin GoClockNear[<<x[1], x[2]>>])}
GoClockTake(c, u) == GoClockAfter(c, u, GoClockBefore(c, u[1]))
GoClockFork(c, me, id) == LET before == GoClockBefore(c, me) IN
  IF before = {} \/ (id \notin GoClockEarly /\ \A x \in before : x[1] = "") THEN c ELSE GoClockAfter(c, <<id, 0, "mono">>, before)
GoClockSleep(c, u, d) == LET before == GoClockBefore(c, u[1]) IN
  IF before = {} \/ Len(d) # 3 \/ ~GoSpanLess(<<0, 0, 0>>, d) THEN c ELSE GoClockKnow(GoClockJoin(c, u), before, u, GoSpanNeg(d))
GoClockBroken(c) == \E p \in DOMAIN c : IF p[1] = p[2] THEN c[p][1] < 0 ELSE p[1][3] = "mono" /\ c[p][1] < -365
`
}

// clockEarly names the goroutines Setup may start, itself or through one it
// started. Setup goes on beside them, so only what it read before the go
// statement comes before what they read.
func (p *Program) clockEarly() string {
	early := map[int]bool{0: true}
	for grown := true; grown; {
		grown = false
		for _, launch := range p.clock.launches {
			if early[launch.from] && !early[launch.to] {
				early[launch.to], grown = true, true
			}
		}
	}
	var names []string
	for _, r := range p.routines {
		if r.index != 0 && early[r.index] {
			for _, name := range r.runners() {
				names = append(names, quote(name))
			}
		}
	}
	return strings.Join(names, ", ")
}

// near lists the program counters of the synchronization points a step that
// takes the reading starts at, and those it can end at, with 0 for a return.
func (at clockReading) near() []string {
	instrs := at.r.instrs
	next := make([][]int, len(instrs)+1)
	before := make([][]int, len(instrs)+1)
	for pc := 1; pc <= len(instrs); pc++ {
		// The reading is in no cycle, so every jump could be read.
		next[pc], _ = tla.AppendSuccessors(nil, instrs[pc-1].body)
		for _, to := range next[pc] {
			if to >= 1 && to <= len(instrs) {
				before[to] = append(before[to], pc)
			}
		}
	}
	// reach walks from the instructions given along edges, up to those past
	// says to stop at, and gives every one it met.
	reach := func(from []int, edges [][]int, past func(pc int) bool) map[int]bool {
		seen := map[int]bool{}
		for todo := slices.Clone(from); len(todo) > 0; {
			pc := todo[len(todo)-1]
			todo = todo[:len(todo)-1]
			if seen[pc] || pc < 0 || pc > len(instrs) {
				continue
			}
			seen[pc] = true
			if !past(pc) {
				todo = append(todo, edges[pc]...)
			}
		}
		return seen
	}
	// A deferred call runs where its defer statement did. One no way through
	// the reading leaves out always runs, as the Unlock of a lock taken
	// before it.
	for _, f := range at.r.frames {
		for _, d := range f.deferrals {
			arms := func(pc int) bool { return pc == 0 || instrs[pc-1] == d.at.arms }
			left := reach([]int{1}, next, arms)[at.pc]
			after := reach(next[at.pc], next, arms)
			for pc := 1; pc <= len(instrs); pc++ {
				if instrs[pc-1] == d.at.asks && !(left && after[pc]) {
					next[pc] = next[pc][:1]
				}
			}
		}
	}
	stops := func(pc int) bool { return pc == 0 || instrs[pc-1].stop != nil }
	ends := reach(next[at.pc], next, stops)
	starts := reach([]int{at.pc}, before, stops)
	var texts []string
	for pc := range len(instrs) + 1 {
		if stops(pc) && (starts[pc] || ends[pc]) {
			texts = append(texts, strconv.Itoa(pc))
		}
	}
	return texts
}

// gap records that a duration may be of unknown length: one another package
// gives, or the time between two readings of the machine's clock.
func (l *lowerer) gap() {
	if !l.receivers.gaps {
		l.receivers.gaps, l.retryDispatch = true, true
	}
}

// elapses reports a scenario in which a duration may be of unknown length.
func (l *lowerer) elapses() bool {
	return l.receivers != nil && l.receivers.gaps || l.receivers == nil && l.p != nil && l.p.gaps
}

// knownSpan ends the check where a duration is the unknown distance between
// two clock readings, for a use that needs its length.
func (l *lowerer) knownSpan(pos token.Pos, value string) string {
	if l.elapses() {
		l.haltsLength(pos, "~GoGapKnown("+value+")")
	}
	return value
}

// unknownIn gives a condition that holds where the value v of the type t is,
// or holds in a field or an element, a duration of unknown length or a number
// or a text the check does not know. It gives "" where none can be. Every use
// of a stored value the checker would not stop at tests it.
func (l *lowerer) unknownIn(t types.Type, v string) string {
	switch k, _ := l.kindOf(t); {
	case k == duration && l.elapses():
		return "~GoGapKnown(" + v + ")"
	case k == integer && l.wides():
		if !l.receivers.unknowns || literal(v) {
			return ""
		}
		return "GoLost(" + v + ")"
	case (k == integer || k == text) && l.unknowns() && !literal(v):
		return "GoUnknown(" + v + ")"
	case k == record:
		var each []string
		for field := range t.Underlying().(*types.Struct).Fields() {
			if field.Name() == "_" {
				continue
			}
			if c := l.unknownIn(field.Type(), "("+v+")["+quote(field.Name())+"]"); c != "" {
				each = append(each, c)
			}
		}
		if len(each) > 0 {
			return "(" + strings.Join(each, ` \/ `) + ")"
		}
	case l.heldArray(t) != nil:
		if c := l.unknownIn(l.heldArray(t).Elem(), "("+v+")[i]"); c != "" {
			return "(\\E i \\in DOMAIN (" + v + ") : " + c + ")"
		}
	}
	return ""
}

// knownSpans ends the check where a value of the type t holds what the check
// does not know, and names what gave a number or a text.
func (l *lowerer) knownSpans(pos token.Pos, t types.Type, value string) {
	unknown := l.unknownIn(t, value)
	if unknown == "" {
		return
	}
	if k, _ := l.kindOf(t); k == integer || k == text {
		l.haltsRead(pos, unknown, value)
		return
	}
	l.haltsLength(pos, unknown)
}

// readable ends the check where an integer is not a number the checker holds.
func (l *lowerer) readable(pos token.Pos, value string) {
	if !literal(value) {
		l.haltsRead(pos, "GoUnknown("+value+")", value)
	}
}

// haltsRead ends the check where cond holds, for a use of a number or a text
// the check does not know, and names what gave it.
func (l *lowerer) haltsRead(pos token.Pos, cond, value string) {
	read := "(" + value + ").unknown \\o " + readReason
	if l.wides() {
		read = "GoReadText(" + value + ")"
	}
	l.check(cond, "GoHalt(s, "+quote("this reads ")+" \\o "+read+" \\o "+quote(", at "+l.position(pos).String())+")")
}

// knownElements is knownSpans for the elements of a slice.
func (l *lowerer) knownElements(pos token.Pos, elem types.Type, slice string) {
	if unknown := l.unknownIn(elem, elementAt(slice, "i").read()); unknown != "" {
		l.haltsLength(pos, "\\E i \\in 0..("+slice+".n - 1) : "+unknown)
	}
}

// asksGap reports a comparison of two durations that may ask the clock, and
// so is a step of its own among the calls of its statement.
func (l *lowerer) asksGap(x *ast.BinaryExpr) bool {
	switch x.Op {
	case token.EQL, token.NEQ, token.LSS, token.LEQ, token.GTR, token.GEQ:
		return isDuration(l.info.TypeOf(x.X)) && isDuration(l.info.TypeOf(x.Y)) && l.elapses()
	}
	return false
}

// compareGap lowers such a comparison, and keeps its answer in the slot key.
func (l *lowerer) compareGap(x *ast.BinaryExpr, key string) {
	a, b := l.carry(x.X), l.carry(x.Y)
	operator, value := "GoGapLess", "o.v"
	switch x.Op {
	case token.EQL, token.NEQ:
		operator, value = "GoGapSign", "(o.v = 0)"
		if x.Op == token.NEQ {
			value = "(o.v # 0)"
		}
	case token.GTR, token.LEQ:
		a, b = b, a
	}
	if x.Op == token.LEQ || x.Op == token.GEQ {
		value = "(~o.v)"
	}
	l.answered(x.Pos(), key, operator+"("+clockRead+", "+a+", "+b+")", value)
	l.saveTemp(x, key)
}

// now reads the clock for time.Since and time.Until: what the stub for
// time.Now gives where the scenario has one, so that all three agree.
func (l *lowerer) now(call *ast.CallExpr, fn *types.Func) (string, bool) {
	clock, _ := fn.Pkg().Scope().Lookup("Now").(*types.Func)
	t := clock.Signature().Results().At(0).Type()
	stub := l.stubFor(clock)
	if stub == nil {
		return read(l.readClock(call, t)), true
	}
	inner := &ast.CallExpr{Fun: &ast.Ident{NamePos: call.Pos(), Name: "Now"}, Lparen: call.Lparen, Rparen: call.Rparen}
	l.stubbed(inner, clock, stub, "")
	keys := l.results[inner]
	delete(l.results, inner)
	if len(keys) != 1 {
		return "", false
	}
	return read(keys[0]), true
}

// constantTime gives the time a function of package time makes from
// constants: time.Unix, or time.Date in time.UTC, which needs no time zone.
func (l *lowerer) constantTime(call *ast.CallExpr, name string) (time.Time, bool) {
	args := call.Args
	if name == "Date" {
		last := len(args) - 1
		if last < 0 || !l.isUTC(args[last]) {
			return time.Time{}, false
		}
		args = args[:last]
	}
	parts := make([]int64, len(args))
	for i, arg := range args {
		v := l.info.value(arg).Value
		if v == nil {
			return time.Time{}, false
		}
		// Past this, Go's own sums of seconds could wrap around.
		var exact bool
		if parts[i], exact = constant.Int64Val(constant.ToInt(v)); !exact || name == "Date" && int64(int32(parts[i])) != parts[i] {
			return time.Time{}, false
		}
	}
	var at time.Time
	switch {
	case name == "Unix" && len(parts) == 2:
		at = time.Unix(parts[0], parts[1])
	case name == "UnixMilli" && len(parts) == 1:
		at = time.UnixMilli(parts[0])
	case name == "UnixMicro" && len(parts) == 1:
		at = time.UnixMicro(parts[0])
	case name == "Date" && len(parts) == 7:
		n := make([]int, len(parts))
		for i, part := range parts {
			n[i] = int(part)
		}
		at = time.Date(n[0], time.Month(n[1]), n[2], n[3], n[4], n[5], n[6], time.UTC)
	default:
		return time.Time{}, false
	}
	return at, at.Year() > -1_000_000 && at.Year() < 1_000_000
}

// isUTC reports the variable time.UTC.
func (l *lowerer) isUTC(e ast.Expr) bool {
	sel, ok := ast.Unparen(e).(*ast.SelectorExpr)
	if !ok {
		return false
	}
	v, ok := l.info.use(sel.Sel).(*types.Var)
	return ok && packagePath(v.Pkg()) == "time" && v.Name() == "UTC"
}

// timeText writes a time the program computes.
func timeText(at time.Time) string {
	days, seconds := floorDiv(at.Unix(), secondsPerDay)
	return fmt.Sprintf("[at |-> <<%d, %d, %d>>, by |-> GoYearOne]", unixDays+days, seconds, at.Nanosecond())
}

// subtract gives a call a less b, for two times.
func (l *lowerer) subtract(call *ast.CallExpr, a, b string) {
	l.gap()
	l.p.clock.asks = true
	value := "GoTimeSub(" + clockRead + ", " + a + ", " + b + ")"
	l.halts(call.Pos(), value+" = <<>>", "this subtracts a reading of the clock from a time about 292 years from it, where Go gives the longest duration or a shorter one,")
	l.give(call, l.resultType(call, 0), value)
}

// noShift reports AddDate(0, 0, 0), which needs no calendar.
func (l *lowerer) noShift(call *ast.CallExpr) bool {
	return !slices.ContainsFunc(call.Args, func(e ast.Expr) bool {
		v := l.info.value(e).Value
		return v == nil || constant.Sign(v) != 0
	})
}
