package extract

import (
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"math"
	"slices"
	"strconv"
	"strings"
)

// A constant above the largest int64, as math.MaxUint64, is past every integer
// the model holds. It is read where it is compared with one, as the span of its
// value (see wideints.go), and in min (see minMax). Anywhere else, as in
// arithmetic, it is refused where it is read.

// beyond says where a constant integer lies past int64: 1 above it, -1 below
// it, or 0 within it or for anything else.
func (l *lowerer) beyond(e ast.Expr) int {
	v := l.info.value(e).Value
	if v == nil || v.Kind() != constant.Int {
		return 0
	}
	if _, exact := constant.Int64Val(v); exact {
		return 0
	}
	return constant.Sign(v)
}

// comparand reads one side of a comparison as a value of the type to.
func (l *lowerer) comparand(e ast.Expr, to types.Type) string {
	if k, _ := l.kindOf(l.info.TypeOf(e)); k == integer && l.beyond(e) != 0 {
		l.widen()
		return wideText(l.info.value(e).Value)
	}
	return l.numericAs(e, to)
}

func boolText(b bool) string {
	if b {
		return "TRUE"
	}
	return "FALSE"
}

// above reports an expression above int64 for every value
// the model can hold: a constant past it, or such a constant less an
// integer, as math.MaxUint64 - n. The model holds no integer above
// 9223372036854775807, so math.MaxUint64 - n is at least
// 9223372036854775808. It gives the integer the expression subtracts, or
// nil.
func (l *lowerer) above(e ast.Expr) (ast.Expr, bool) {
	e = ast.Unparen(e)
	if l.beyond(e) > 0 {
		return nil, true
	}
	x, ok := e.(*ast.BinaryExpr)
	if !ok || x.Op != token.SUB || l.beyond(x.X) <= 0 || l.beyond(x.Y) != 0 {
		return nil, false
	}
	largest := constant.MakeInt64(math.MaxInt64)
	least := constant.BinaryOp(l.info.value(x.X).Value, token.SUB, largest)
	if !constant.Compare(least, token.GTR, largest) {
		return nil, false
	}
	return x.Y, true
}

// Ignore an operand beyond int64 only when a smaller
// operand can win. Its subtraction still runs, in source order.
func (l *lowerer) minMax(call *ast.CallExpr, minimum bool) string {
	args, t := call.Args, l.info.TypeOf(call)
	// min(x, max(y, z)) has the names of the one inside the scope of the other,
	// and TLA+ refuses a name there that is in use.
	l.minMaxes++
	a, b := "a"+strconv.Itoa(l.minMaxes), "b"+strconv.Itoa(l.minMaxes)
	first := l.before(t, a, b)
	skipLarge := false
	if minimum {
		first = l.before(t, b, a)
		// If all arguments are too large, read them to report the error.
		skipLarge = slices.ContainsFunc(args, func(arg ast.Expr) bool {
			_, past := l.above(arg)
			return !past
		})
	}
	values := make([]string, 0, len(args))
	for _, arg := range args {
		if skipLarge {
			if sub, past := l.above(arg); past {
				if sub != nil {
					l.numeric(sub)
				}
				continue
			}
		}
		if isDuration(t) {
			values = append(values, l.carried(arg, t))
			continue
		}
		values = append(values, l.numericAs(arg, t))
	}
	if len(values) == 1 {
		return values[0]
	}
	start, middle := "(LET "+a+" == ", " "+b+" == "
	end := " IN IF " + first + " THEN " + b + " ELSE " + a + ")"
	if isDuration(t) && l.elapses() {
		end = " IN IF ~GoGapKnown(" + a + ") \\/ ~GoGapKnown(" + b + ") THEN GoGapAny ELSE IF " + first + " THEN " + b + " ELSE " + a + ")"
	}
	size := (len(values) - 1) * (len(start) + len(middle) + len(end))
	for _, value := range values {
		size += len(value)
	}
	var out strings.Builder
	out.Grow(size)
	for range values[1:] {
		out.WriteString(start)
	}
	out.WriteString(values[0])
	for _, value := range values[1:] {
		out.WriteString(middle)
		out.WriteString(value)
		out.WriteString(end)
	}
	return out.String()
}
