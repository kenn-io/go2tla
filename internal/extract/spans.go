package extract

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"strings"
)

// A time.Duration is an int64 of nanoseconds, and the checker computes in 32
// bits, which end at 2.1 seconds. So the model holds a duration as a span,
// <<days, seconds, nanoseconds>>, with 0 <= seconds < 86400 and
// 0 <= nanoseconds < 1000000000. A negative one has negative days: -1ns is
// <<-1, 86399, 999999999>>. Every duration has one span, so = compares two,
// and no part of one leaves the 32 bits.
//
// The operators below add, multiply and divide spans exactly. A result
// outside int64, where Go wraps around, ends the check.

// isDuration reports time.Duration. A type defined from it is an integer.
func isDuration(t types.Type) bool {
	return isNamed(t, "time", "Duration")
}

const (
	nanosPerSecond = 1_000_000_000
	secondsPerDay  = 86_400

	spanZero = "<<0, 0, 0>>"
	spanOne  = "<<0, 0, 1>>"
)

// spanText writes a constant number of nanoseconds as a span.
func spanText(n int64) string {
	seconds, nanos := floorDiv(n, nanosPerSecond)
	days, seconds := floorDiv(seconds, secondsPerDay)
	return fmt.Sprintf("<<%d, %d, %d>>", days, seconds, nanos)
}

// floorDiv divides toward minus infinity, so the rest is never negative.
func floorDiv(a, b int64) (quotient, rest int64) {
	quotient, rest = a/b, a%b
	if rest < 0 {
		return quotient - 1, rest + b
	}
	return quotient, rest
}

// Spans holds the operators the model computes durations with.
//
// GoSpanOf reads an integer the checker holds. That is less than a day of
// nanoseconds, so the days are 0, or -1 for a negative one. GoSpanNumber gives the
// integer back, for one that GoSpanSmall says fits. GoSpanDivide is long
// division of a span that is not negative by one above zero, and gives the
// quotient, as a span, and the rest. GoSpanTimes stops at the first partial
// result outside int64, with a span that is outside it on both sides of zero,
// since GoSpanScale may turn the sign. GoSpanFits then refuses it, as it does
// the result GoSpanShl stops at.
const Spans = `GoSpanMake(d, s, n) == LET t == s + n \div 1000000000 IN <<d + t \div 86400, t % 86400, n % 1000000000>>
GoSpanOf(n) == <<IF n < 0 THEN -1 ELSE 0, (n \div 1000000000) % 86400, n % 1000000000>>
GoSpanAdd(a, b) == GoSpanMake(a[1] + b[1], a[2] + b[2], a[3] + b[3])
GoSpanSub(a, b) == GoSpanMake(a[1] - b[1], a[2] - b[2], a[3] - b[3])
GoSpanNeg(a) == GoSpanMake(0 - a[1], 0 - a[2], 0 - a[3])
GoSpanLess(a, b) == a[1] < b[1] \/ (a[1] = b[1] /\ (a[2] < b[2] \/ (a[2] = b[2] /\ a[3] < b[3])))
GoSpanMax == <<106751, 85636, 854775807>>
GoSpanMin == <<-106752, 763, 145224192>>
GoSpanFits(a) == ~GoSpanLess(a, GoSpanMin) /\ ~GoSpanLess(GoSpanMax, a)
GoSpanSize(a) == IF a[1] < 0 THEN GoSpanNeg(a) ELSE a
GoSpanSmall(a) == ~GoSpanLess(<<0, 2, 147483647>>, GoSpanSize(a))
GoSpanNumber(a) == LET m == GoSpanSize(a) n == m[2] * 1000000000 + m[3] IN IF a[1] < 0 THEN 0 - n ELSE n
RECURSIVE GoSpanTimes(_, _)
GoSpanTimes(a, n) == IF n = 0 THEN <<0, 0, 0>>
  ELSE LET h == GoSpanTimes(a, n \div 2) IN
    IF ~GoSpanFits(h) THEN <<1000000, 0, 0>>
    ELSE IF n % 2 = 0 THEN GoSpanAdd(h, h) ELSE GoSpanAdd(GoSpanAdd(h, h), a)
GoSpanScale(a, n) == IF n < 0 THEN GoSpanNeg(GoSpanTimes(a, 0 - n)) ELSE GoSpanTimes(a, n)
GoSpanMul(a, b) == IF GoSpanSmall(a) THEN GoSpanScale(b, GoSpanNumber(a))
  ELSE IF GoSpanSmall(b) THEN GoSpanScale(a, GoSpanNumber(b))
  ELSE <<1000000, 0, 0>>
RECURSIVE GoSpanDivide(_, _)
GoSpanDivide(a, b) == IF GoSpanLess(a, b) THEN <<<<0, 0, 0>>, a>>
  ELSE LET h == GoSpanDivide(a, GoSpanAdd(b, b)) q == GoSpanAdd(h[1], h[1]) IN
    IF GoSpanLess(h[2], b) THEN <<q, h[2]>> ELSE <<GoSpanAdd(q, <<0, 0, 1>>), GoSpanSub(h[2], b)>>
GoSpanQuo(a, b) == LET q == GoSpanDivide(GoSpanSize(a), GoSpanSize(b))[1] IN IF (a[1] < 0) = (b[1] < 0) THEN q ELSE GoSpanNeg(q)
GoSpanRem(a, b) == LET r == GoSpanDivide(GoSpanSize(a), GoSpanSize(b))[2] IN IF a[1] < 0 THEN GoSpanNeg(r) ELSE r
RECURSIVE GoSpanShl(_, _)
GoSpanShl(a, n) == IF n = 0 \/ a = <<0, 0, 0>> \/ ~GoSpanFits(a) THEN a ELSE GoSpanShl(GoSpanAdd(a, a), n - 1)
RECURSIVE GoSpanShr(_, _)
GoSpanShr(a, n) == IF n = 0 \/ a \in {<<0, 0, 0>>, <<-1, 86399, 999999999>>} THEN a
  ELSE LET s == (a[1] % 2) * 86400 + a[2] IN
    GoSpanShr(<<a[1] \div 2, s \div 2, ((s % 2) * 1000000000 + a[3]) \div 2>>, n - 1)
GoSpanTruncate(a, m) == IF ~GoSpanLess(<<0, 0, 0>>, m) THEN a ELSE GoSpanSub(a, GoSpanRem(a, m))
GoSpanRound(a, m) == IF ~GoSpanLess(<<0, 0, 0>>, m) THEN a
  ELSE LET size == GoSpanSize(a) r == GoSpanRem(size, m)
           near == IF GoSpanLess(GoSpanAdd(r, r), m) THEN GoSpanSub(size, r) ELSE GoSpanAdd(size, GoSpanSub(m, r))
           signed == IF a[1] < 0 THEN GoSpanNeg(near) ELSE near IN
    IF GoSpanFits(signed) THEN signed ELSE IF a[1] < 0 THEN GoSpanMin ELSE GoSpanMax
RECURSIVE GoSpanTrim(_)
GoSpanTrim(s) == IF s # "" /\ SubSeq(s, Len(s), Len(s)) = "0" THEN GoSpanTrim(SubSeq(s, 1, Len(s) - 1)) ELSE s
GoSpanPart(n, width) == LET digits == ToString(n) part == GoSpanTrim(SubSeq("000000000", 1, width - Len(digits)) \o digits) IN IF part = "" THEN "" ELSE "." \o part
GoSpanText(a) == LET m == GoSpanSize(a) n == m[3] minutes == m[1] * 1440 + m[2] \div 60 IN
  IF a = <<0, 0, 0>> THEN "0s"
  ELSE (IF a[1] < 0 THEN "-" ELSE "") \o
    (IF m[1] = 0 /\ m[2] = 0 THEN
      IF n < 1000 THEN ToString(n) \o "ns"
      ELSE IF n < 1000000 THEN ToString(n \div 1000) \o GoSpanPart(n % 1000, 3) \o "µs"
      ELSE ToString(n \div 1000000) \o GoSpanPart(n % 1000000, 6) \o "ms"
    ELSE (IF minutes >= 60 THEN ToString(minutes \div 60) \o "h" ELSE "") \o
      (IF minutes > 0 THEN ToString(minutes % 60) \o "m" ELSE "") \o
      ToString(m[2] % 60) \o GoSpanPart(n, 9) \o "s")
GoSpanCount(a, perDay, perSecond, nanos) == LET m == GoSpanSize(a) n == m[1] * perDay + m[2] * perSecond + m[3] \div nanos IN IF a[1] < 0 THEN 0 - n ELSE n
`

// usesSpans reports a module body that uses the operators of Spans. A span
// written as a literal needs none.
func usesSpans(body string) bool { return strings.Contains(body, "GoSpan") }

// spanArithmetic reads a op b for two durations, with what Go does at the
// edges, as arithmetic does for integers.
func (l *lowerer) spanArithmetic(pos token.Pos, op token.Token, a, b string, divisor ast.Expr) string {
	switch op {
	case token.ADD, token.SUB:
		name := "Add"
		if op == token.SUB {
			name = "Sub"
		}
		if l.elapses() {
			return l.spanWithin(pos, "GoGap"+name+"("+a+", "+b+")")
		}
		return l.spanWithin(pos, "GoSpan"+name+"("+a+", "+b+")")
	case token.MUL:
		return l.spanWithin(pos, l.ifKnown("GoSpanMul("+a+", "+b+")", a, b))
	}
	l.panics(divisor.Pos(), l.knownSpan(divisor.Pos(), b)+" = "+spanZero, "panic: runtime error: integer divide by zero")
	if op == token.REM {
		return l.ifKnown("GoSpanRem("+a+", "+b+")", a)
	}
	// Only the smallest duration divided by -1 leaves the range.
	return l.spanWithin(pos, l.ifKnown("GoSpanQuo("+a+", "+b+")", a))
}

// ifKnown gives value, computed from the durations given, or a duration that
// compares either way where one of them is an unknown distance between two
// clock readings (see Gaps).
func (l *lowerer) ifKnown(value string, given ...string) string {
	if !l.elapses() {
		return value
	}
	known := make([]string, len(given))
	for i, d := range given {
		known[i] = "GoGapKnown(" + d + ")"
	}
	return "(IF " + strings.Join(known, " /\\ ") + " THEN " + value + " ELSE GoGapAny)"
}

// whereKnown limits a test of the length of the duration d to one the model
// knows.
func (l *lowerer) whereKnown(d string) string {
	if !l.elapses() {
		return ""
	}
	return "GoGapKnown(" + d + ") /\\ "
}

// spanWithin ends the check where a duration leaves the range of int64.
func (l *lowerer) spanWithin(pos token.Pos, value string) string {
	fits := "GoSpanFits"
	if l.elapses() {
		fits = "GoGapFits"
	}
	l.halts(pos, "~"+fits+"("+value+")", "a time.Duration left the range of its type, about 292 years, where Go wraps around and the model does not follow")
	return value
}

// spanNumber reads a duration as an integer of nanoseconds. The checker
// cannot make a number past 32 bits, so the check does not know one of a
// longer duration.
func (l *lowerer) spanNumber(pos token.Pos, value string) string {
	if l.wides() {
		return l.takenFrom(pos, "an integer of a time.Duration", l.ifLength(pos, "an integer of a time.Duration", value, "GoIntOf("+value+")"))
	}
	return l.counted(pos, "an integer of a time.Duration", value, "GoSpanSmall("+value+")", "GoSpanNumber("+value+")")
}

// spanUnit is a unit a duration is counted in, toward zero.
type spanUnit struct {
	// limit is the shortest duration whose count may pass 32 bits.
	limit                    int64
	perDay, perSecond, nanos string
}

// spanUnits holds the methods of time.Duration that count whole units.
var spanUnits = map[string]spanUnit{
	"Nanoseconds":  {},
	"Microseconds": {limit: 1000 << 31, perDay: "0", perSecond: "1000000", nanos: "1000"},
	"Milliseconds": {limit: 1_000_000 << 31, perDay: "86400000", perSecond: "1000", nanos: "1000000"},
	"Seconds":      {limit: nanosPerSecond << 31, perDay: "86400", perSecond: "1", nanos: "1000000000"},
}

// wholeUnits counts the whole units in a duration. The check does not know a
// count past the 32 bits the checker computes in.
func (l *lowerer) wholeUnits(pos token.Pos, method, value string) string {
	u, what := spanUnits[method], "time.Duration."+method
	if u.nanos == "" {
		return l.counted(pos, what, value, "GoSpanSmall("+value+")", "GoSpanNumber("+value+")")
	}
	return l.counted(pos, what, value, "GoSpanLess(GoSpanSize("+value+"), "+spanText(u.limit)+")",
		"GoSpanCount("+value+", "+u.perDay+", "+u.perSecond+", "+u.nanos+")")
}

// shiftSpan reads a << b and a >> b of a duration a.
func (l *lowerer) shiftSpan(pos token.Pos, op token.Token, a, b string, count ast.Expr) string {
	l.checkShift(b, count)
	if l.guessed(count) {
		l.gap()
		return "GoGapAny"
	}
	if op == token.SHR {
		return l.ifKnown("GoSpanShr("+a+", "+b+")", a)
	}
	return l.spanWithin(pos, l.ifKnown("(IF "+b+" >= 64 THEN "+spanZero+" ELSE GoSpanShl("+a+", "+b+"))", a))
}

// spanOf makes a duration of the integer the expression e gives, value. One
// the check does not know, or that the outside call policy may have made up,
// gives a duration that compares either way.
func (l *lowerer) spanOf(e ast.Expr, value string) string {
	switch {
	case l.guessed(e):
		l.gap()
		return "GoGapAny"
	case l.wides():
		if !l.receivers.unknowns {
			return "GoIntSpan(" + value + ")"
		}
		l.gap()
		return "(IF GoLost(" + value + ") THEN GoGapAny ELSE GoIntSpan(" + value + "))"
	case l.unknowns() && !literal(value):
		l.gap()
		return "(IF GoUnknown(" + value + ") THEN GoGapAny ELSE GoSpanOf(" + value + "))"
	}
	return "GoSpanOf(" + value + ")"
}
