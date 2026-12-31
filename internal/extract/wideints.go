package extract

import (
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"math"
	"runtime"
	"strconv"
	"strings"
)

// The checker computes in 32 bits, and refuses a number past them. A
// program that holds one, as math.MaxInt64 or a time in milliseconds, has it
// as [unknown |-> span], where span is the integer counted as the nanoseconds
// of a duration (see spans.go). A span is exact in all of int64, and beyond.
//
// The field is the one a number the check does not know has, with a text in it
// (see Unknowns). So the gate that ends the check at a use of one of those,
// lowerer.expr, ends it at a use of one of these too, and no use can take it
// for another number. The operators of Wides compute with them. A use that
// goes to them reads its operands with numeric.
//
// Only a scenario that names such a constant, in its code or in a rule, pays for
// this. In any other, every integer is a number, and one that leaves 32 bits
// stops the checker. Where one is named, any integer may be past 32 bits, also
// one only compared with it: blocks * 4096 >= 1<<32 has its answer only once
// the product is computed. So no place decides from a constant alone.

// Wides holds the operators for integers of which some are past 32 bits. A
// result inside them is a number again, so an integer has one form: a key of a
// map and a state of the search depend on it. GoSpanSmall leaves the least
// number out. GoLost tells a number the check does
// not know, and GoIntSpan stops the check at one. Two small numbers, which most
// are, are computed with as such: their sum is inside 32 bits.
const Wides = `GoWide(v) == GoUnknown(v) /\ SubSeq(ToString(v.unknown), 1, 1) = "<"
GoLost(v) == GoUnknown(v) /\ ~GoWide(v)
GoIntSpan(v) == IF ~GoUnknown(v) THEN GoSpanOf(v) ELSE IF GoWide(v) THEN v.unknown ELSE GoKnownValue(v)
GoIntSmall(v) == ~GoUnknown(v) /\ v < 1073741824 /\ v >= -1073741824
GoIntHeld(v) == ~GoWide(v) /\ GoKnownValue(v) = v
GoIntOf(a) == IF GoSpanSmall(a) THEN GoSpanNumber(a) ELSE IF a = <<-1, 86397, 852516352>> THEN -2147483647 - 1 ELSE [unknown |-> a]
GoIntSame(a, b) == IF GoUnknown(a) \/ GoUnknown(b) THEN GoIntSpan(a) = GoIntSpan(b) ELSE a = b
GoIntLess(a, b) == IF GoUnknown(a) \/ GoUnknown(b) THEN GoSpanLess(GoIntSpan(a), GoIntSpan(b)) ELSE a < b
GoIntAdd(a, b) == IF GoIntSmall(a) /\ GoIntSmall(b) THEN a + b ELSE GoIntOf(GoSpanAdd(GoIntSpan(a), GoIntSpan(b)))
GoIntSub(a, b) == IF GoIntSmall(a) /\ GoIntSmall(b) THEN a - b ELSE GoIntOf(GoSpanSub(GoIntSpan(a), GoIntSpan(b)))
RECURSIVE GoIntTimes(_, _)
GoIntTimes(a, m) == IF m = <<0, 0, 0>> THEN m
  ELSE LET h == GoIntTimes(a, GoSpanShr(m, 1)) IN
    IF ~GoSpanFits(h) THEN <<1000000, 0, 0>> ELSE IF m[3] % 2 = 0 THEN GoSpanAdd(h, h) ELSE GoSpanAdd(GoSpanAdd(h, h), a)
GoIntMul(a, b) == LET x == GoIntSpan(a) y == GoIntSpan(b) IN
  GoIntOf(IF GoSpanSmall(x) \/ GoSpanSmall(y) THEN GoSpanMul(x, y) ELSE IF y[1] < 0 THEN GoSpanNeg(GoIntTimes(x, GoSpanSize(y))) ELSE GoIntTimes(x, y))
GoIntQuo(a, b) == GoIntOf(GoSpanQuo(GoIntSpan(a), GoIntSpan(b)))
GoIntRem(a, b) == GoIntOf(GoSpanRem(GoIntSpan(a), GoIntSpan(b)))
GoIntShl(a, n) == GoIntOf(GoSpanShl(GoIntSpan(a), n))
GoIntShr(a, n) == GoIntOf(GoSpanShr(GoIntSpan(a), n))
GoIntOnes == <<-1, 86399, 999999999>>
RECURSIVE GoIntJoin(_, _, _)
GoIntJoin(op, a, b) == LET bit == GoBit(op, a[3] % 2, b[3] % 2) IN
  IF a \in {<<0, 0, 0>>, GoIntOnes} /\ b \in {<<0, 0, 0>>, GoIntOnes} THEN (IF bit = 1 THEN GoIntOnes ELSE <<0, 0, 0>>)
  ELSE LET h == GoIntJoin(op, GoSpanShr(a, 1), GoSpanShr(b, 1)) IN GoSpanAdd(GoSpanAdd(h, h), <<0, 0, bit>>)
GoIntBits(op, a, b) == GoIntOf(GoIntJoin(op, GoIntSpan(a), GoIntSpan(b)))
GoIntWrap(v) == IF ~GoUnknown(v) THEN v ELSE LET a == GoIntSpan(v) IN
  IF GoSpanLess(GoSpanMax, a) THEN GoIntOf(GoSpanSub(a, <<213503, 84873, 709551616>>))
  ELSE IF GoSpanLess(a, GoSpanMin) THEN GoIntOf(GoSpanAdd(a, <<213503, 84873, 709551616>>)) ELSE v
RECURSIVE GoIntTrim(_)
GoIntTrim(s) == IF SubSeq(s, 1, 1) = "0" THEN GoIntTrim(SubSeq(s, 2, Len(s))) ELSE s
GoIntPad(n, width) == LET digits == ToString(n) IN SubSeq("000000000", 1, width - Len(digits)) \o digits
GoIntText(v) == IF ~GoWide(v) THEN ToString(v)
  ELSE LET m == GoSpanSize(v.unknown) IN (IF v.unknown[1] < 0 THEN "-" ELSE "") \o
    GoIntTrim(ToString(m[1] * 864 + m[2] \div 100) \o GoIntPad(m[2] % 100, 2) \o GoIntPad(m[3], 9))
GoReadText(v) == IF GoWide(v) THEN ToString(v) \o "` + WideRead + `" ELSE v.unknown \o ` + readReason + `
`

// WideTimes makes a time from a count of units since 1970.
// It counts the days first: the nanoseconds of a time in the year 9999 are past
// int64. perDay is the units in a day, and unit the nanoseconds in one.
const WideTimes = `GoTimeOfDay(n, perDay) == LET r == GoSpanRem(GoIntSpan(n), perDay) IN IF r[1] < 0 THEN GoSpanAdd(r, perDay) ELSE r
GoTimeDays(n, perDay) == GoSpanQuo(GoSpanSub(GoIntSpan(n), GoTimeOfDay(n, perDay)), perDay)
GoTimeCounted(n, perDay, unit) == [at |-> GoSpanAdd(<<719162 + GoSpanNumber(GoTimeDays(n, perDay)), 0, 0>>, GoSpanMul(GoTimeOfDay(n, perDay), unit)), by |-> GoYearOne]
`

// WideRead ends the message of a check that stops where the code uses an
// integer past 32 bits in a way the operators of Wides do not cover.
const WideRead = ", an integer past the 32 bits the checker holds, which the check moves, compares and computes with, and does not read here"

// pastChecker reports an integer constant outside the 32 bits the checker
// computes in.
func pastChecker(v constant.Value) bool {
	if v == nil || v.Kind() != constant.Int {
		return false
	}
	n, exact := constant.Int64Val(v)
	return !exact || n < math.MinInt32 || n > math.MaxInt32
}

// wideText writes an integer past 32 bits as the model holds it. It may be
// past int64 too, where a rule compares with one.
func wideText(v constant.Value) string {
	quo := func(a constant.Value, by int64) (quotient, rest constant.Value) {
		b := constant.MakeInt64(by)
		quotient, rest = constant.BinaryOp(a, token.QUO_ASSIGN, b), constant.BinaryOp(a, token.REM, b)
		if constant.Sign(rest) < 0 {
			quotient, rest = constant.BinaryOp(quotient, token.SUB, constant.MakeInt64(1)), constant.BinaryOp(rest, token.ADD, b)
		}
		return quotient, rest
	}
	seconds, nanos := quo(v, nanosPerSecond)
	days, seconds := quo(seconds, secondsPerDay)
	return "[unknown |-> <<" + days.ExactString() + ", " + seconds.ExactString() + ", " + nanos.ExactString() + ">>]"
}

// wides reports a scenario in which an integer may be past 32 bits.
func (l *lowerer) wides() bool {
	return l.receivers != nil && l.receivers.wides || l.receivers == nil && l.p != nil && l.p.wides
}

// Integer writes the integer n as the model holds it.
func Integer(n int64) string {
	if v := constant.MakeInt64(n); pastChecker(v) {
		return wideText(v)
	}
	return number(n)
}

// integer writes the integer n. The first one past 32 bits has the scenario
// read again, with the operators that can meet it.
func (l *lowerer) integer(n int64) string {
	if pastChecker(constant.MakeInt64(n)) {
		l.widen()
	}
	return Integer(n)
}

func (l *lowerer) widen() {
	if !l.receivers.wides {
		l.receivers.wides, l.retryDispatch = true, true
	}
}

// namesLarge reports code with an integer constant past 32 bits.
func namesLarge(info *types.Info, code ast.Node) bool {
	found := false
	ast.Inspect(code, func(n ast.Node) bool {
		if e, ok := n.(ast.Expr); ok {
			tv := info.Types[e]
			found = found || tv.Type != nil && !isDuration(tv.Type) && pastChecker(tv.Value)
		}
		return !found
	})
	return found
}

// isPast reports a constant integer expression past 32 bits, as the model
// holds it.
func (l *lowerer) isPast(e ast.Expr) bool {
	k, _ := l.kindOf(l.info.TypeOf(e))
	return k == integer && pastChecker(l.info.value(e).Value)
}

// numeric reads an expression as expr does, for a use that computes with an
// integer past 32 bits, or only moves it.
func (l *lowerer) numeric(e ast.Expr) string {
	t := l.info.TypeOf(e)
	if k, _ := l.kindOf(t); k != integer || !l.wides() {
		return l.expr(e)
	}
	value := l.carry(e)
	if l.mayCarry(e) {
		l.knownSpans(e.Pos(), t, value)
	}
	return value
}

// numericAs is value for such a use.
func (l *lowerer) numericAs(e ast.Expr, to types.Type) string { return l.valueBy(l.numeric, e, to) }

// before gives the condition that a, of type t, orders before b.
func (l *lowerer) before(t types.Type, a, b string) string {
	if k, _ := l.kindOf(t); k == integer && l.wides() {
		return "GoIntLess(" + a + ", " + b + ")"
	}
	return orderedBefore(t, a, b)
}

// same gives the condition that a and b, simple values of type t, are equal.
func (l *lowerer) same(t types.Type, a, b string) string {
	if k, _ := l.kindOf(t); k == integer && l.wides() {
		return "GoIntSame(" + a + ", " + b + ")"
	}
	return a + " = " + b
}

// digits writes an integer in decimal.
func (l *lowerer) digits(value string) string {
	switch {
	case !l.wides():
		return l.ifKnownScalar("ToString("+value+")", value)
	case l.receivers.unknowns:
		return "(IF GoLost(" + value + ") THEN " + value + " ELSE GoIntText(" + value + "))"
	}
	return "GoIntText(" + value + ")"
}

// wideArithmetic reads a op b for integers of type t in a scenario that has one
// past 32 bits. A signed 64-bit result wraps around as in Go.
func (l *lowerer) wideArithmetic(op token.Token, t types.Type, a, b string) string {
	name := map[token.Token]string{token.ADD: "Add", token.SUB: "Sub", token.MUL: "Mul", token.QUO: "Quo", token.REM: "Rem"}[op]
	value := "GoInt" + name + "(" + a + ", " + b + ")"
	if bits, unsigned := integerSize(t); bits == 64 && !unsigned && op != token.MUL {
		return "GoIntWrap(" + value + ")"
	}
	return value
}

// integerSize gives the bits of an integer type, and whether it has no sign.
func integerSize(t types.Type) (bits int64, unsigned bool) {
	basic, ok := t.Underlying().(*types.Basic)
	if !ok {
		return 64, false
	}
	return 8 * types.SizesFor("gc", runtime.GOARCH).Sizeof(basic), basic.Info()&types.IsUnsigned != 0
}

// outside is the condition that an integer is not one of type t the model
// follows, in such a scenario.
func outside(t types.Type, value string) string {
	bits, unsigned := integerSize(t)
	least, most := constant.MakeInt64(math.MinInt64>>(64-bits)), constant.MakeInt64(math.MaxInt64>>(64-bits))
	if unsigned {
		least = constant.MakeInt64(0)
		if bits < 64 {
			most = constant.MakeInt64(1<<bits - 1)
		}
	}
	span := func(v constant.Value) string {
		n, _ := constant.Int64Val(v)
		return spanText(n)
	}
	past := "GoSpanLess(GoIntSpan(" + value + "), " + span(least) + ") \\/ GoSpanLess(" + span(most) + ", GoIntSpan(" + value + "))"
	if bits >= 32 && !unsigned {
		// Every number the checker holds is one of the type.
		return "GoUnknown(" + value + ") /\\ (" + past + ")"
	}
	return past
}

// timeUnits are the nanoseconds in what the functions of package time that
// make a time from a count are given.
var timeUnits = map[string]int64{"Unix": nanosPerSecond, "UnixMilli": 1_000_000, "UnixMicro": 1000}

// wideTime reads time.Unix, time.UnixMilli or time.UnixMicro in such a
// scenario.
func (l *lowerer) wideTime(call *ast.CallExpr, name string, args []string) string {
	unit := timeUnits[name]
	count := args[0] + ", " + spanText(secondsPerDay*nanosPerSecond/unit)
	lost := ""
	if l.receivers.unknowns {
		lost = "~GoLost(" + args[0] + ") /\\ "
	}
	l.halts(call.Args[0].Pos(), lost+"GoSpanLess(<<0, 1, 0>>, GoSpanSize(GoTimeDays("+count+")))",
		"time."+name+" gives a time more than a billion days from 1970, which the model does not hold,")
	at := "GoTimeCounted(" + count + ", " + spanText(unit) + ")"
	if len(args) == 2 {
		at = "GoTimeAdd(" + at + ", GoIntSpan(" + args[1] + "))"
	}
	return at
}

// WideNumber gives the decimal digits of an integer past 32 bits from the
// three numbers the checker prints for it.
func WideNumber(days, seconds, nanos string) string {
	of := func(digits string) constant.Value {
		return constant.MakeFromLiteral(strings.TrimPrefix(digits, "-"), token.INT, 0)
	}
	d := of(days)
	if strings.HasPrefix(days, "-") {
		d = constant.UnaryOp(token.SUB, d, 0)
	}
	total := constant.BinaryOp(d, token.MUL, constant.MakeInt64(secondsPerDay))
	total = constant.BinaryOp(total, token.ADD, of(seconds))
	total = constant.BinaryOp(total, token.MUL, constant.MakeInt64(nanosPerSecond))
	return constant.BinaryOp(total, token.ADD, of(nanos)).ExactString()
}

// number writes an integer the checker holds. It reads a number and its
// sign apart, and the digits of the smallest one are past 32 bits.
func number(n int64) string {
	switch {
	case n == math.MinInt32:
		return "(-2147483647 - 1)"
	case n < 0:
		return "(" + strconv.FormatInt(n, 10) + ")"
	}
	return strconv.FormatInt(n, 10)
}
