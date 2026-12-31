package extract

import (
	"go/ast"
	"go/token"
	"go/types"
	"runtime"
	"strings"
)

// Go's bit operators read the bits of an integer as two's complement. The
// model holds an integer as a number, and two's complement of any width is
// the number's halves: n is 2 * (n \div 2) + n % 2, with \div rounding down,
// so -1 is all ones and 0 all zeros at every width. GoBits combines two
// numbers a bit at a time until both are 0 or -1, so &, |, ^ and &^ give
// what Go gives for any width. Neither result leaves the range of the
// operands' type, so these need no test.
//
// x << n doubles x n times and x >> n halves it, rounding down, which Go's
// >> does for a negative x too. A count at or past the width of the type
// gives 0, or -1 for a negative x shifted right, and a negative count stops
// the program. A << whose result leaves the type is tested as arithmetic
// is: Go drops the bits that leave, and the model does not follow that.

// Bits holds the operators the model reads Go's bit operators with.
const Bits = `GoBit(op, x, y) == CASE op = "&" -> x * y [] op = "|" -> x + y - x * y [] op = "^" -> (x + y) % 2 [] op = "&^" -> x * (1 - y)
RECURSIVE GoBits(_, _, _)
GoBits(op, a, b) == IF a \in {-1, 0} /\ b \in {-1, 0} THEN 0 - GoBit(op, a % 2, b % 2)
                    ELSE 2 * GoBits(op, a \div 2, b \div 2) + GoBit(op, a % 2, b % 2)
RECURSIVE GoShl(_, _)
GoShl(a, n) == IF n = 0 \/ a = 0 THEN a ELSE GoShl(2 * a, n - 1)
RECURSIVE GoShr(_, _)
GoShr(a, n) == IF n = 0 \/ a \in {-1, 0} THEN a ELSE GoShr(a \div 2, n - 1)
`

// usesBits reports a module body that uses the operators of Bits.
func usesBits(body string) bool {
	for _, name := range []string{"GoBits(", "GoShl(", "GoShr("} {
		if strings.Contains(body, name) {
			return true
		}
	}
	return false
}

// bitOperators are the bit operators the model reads, by the token of
// their assignment form.
var bitOperators = map[token.Token]token.Token{
	token.AND_ASSIGN: token.AND, token.OR_ASSIGN: token.OR, token.XOR_ASSIGN: token.XOR,
	token.AND_NOT_ASSIGN: token.AND_NOT, token.SHL_ASSIGN: token.SHL, token.SHR_ASSIGN: token.SHR,
}

// isBitOperator reports a bit operator with two operands.
func isBitOperator(op token.Token) bool {
	switch op {
	case token.AND, token.OR, token.XOR, token.AND_NOT, token.SHL, token.SHR:
		return true
	}
	return false
}

// bitwise reads a op b for integers of type t. a and b are read already;
// count is the expression of b, the count of a shift.
func (l *lowerer) bitwise(pos token.Pos, op token.Token, t types.Type, a, b string, count ast.Expr) string {
	if shift := op == token.SHL || op == token.SHR; shift && isDuration(l.info.TypeOf(count)) {
		l.refuse(pos, "a scenario check does not shift by a time.Duration")
		return l.zero(t)
	} else if shift && isDuration(t) {
		return l.shiftSpan(pos, op, a, b, count)
	}
	if k, _ := l.kindOf(t); k != integer {
		l.refuse(pos, "a scenario check reads the operator %s of integers only, and this is a %s", op, types.TypeString(t, l.qualify))
		return "0"
	}
	shr, shl, join := "GoShr(", "GoShl(", "GoBits("
	negative := a + " < 0"
	if l.wides() {
		shr, shl, join = "GoIntShr(", "GoIntShl(", "GoIntBits("
		negative = "GoIntLess(" + a + ", 0)"
	}
	switch op {
	case token.SHL, token.SHR:
		l.checkShift(b, count)
		bits := l.width(t)
		if op == token.SHR {
			return "(IF " + b + " >= " + bits + " THEN (IF " + negative + " THEN -1 ELSE 0) ELSE " + shr + a + ", " + b + "))"
		}
		value := "(IF " + b + " >= " + bits + " THEN 0 ELSE " + shl + a + ", " + b + "))"
		l.within(pos, t, value)
		return value
	}
	return join + quote(op.String()) + ", " + a + ", " + b + ")"
}

// bits reads the right operand of a bit operator. The count of a shift is a
// number the checker holds.
func (l *lowerer) bits(op token.Token, e ast.Expr) string {
	if op == token.SHL || op == token.SHR {
		return l.expr(e)
	}
	return l.numeric(e)
}

// checkShift adds Go's stop on a shift by a negative count.
func (l *lowerer) checkShift(n string, count ast.Expr) {
	if ct, ok := l.info.TypeOf(count).Underlying().(*types.Basic); ok && ct.Info()&types.IsUnsigned == 0 && l.info.value(count).Value == nil {
		l.panics(count.Pos(), n+" < 0", "panic: runtime error: negative shift amount")
	}
}

// complement reads ^x: -x - 1 in a signed type, and the largest value of an
// unsigned type less x. The largest value of a 64-bit one is past what the
// model holds.
func (l *lowerer) complement(x *ast.UnaryExpr) string {
	t := l.info.TypeOf(x)
	if k, _ := l.kindOf(t); k != integer {
		l.refuse(x.Pos(), "a scenario check reads the operator ^ of integers only, and this is a %s", types.TypeString(t, l.qualify))
		return "0"
	}
	value := l.numeric(x.X)
	basic, _ := t.Underlying().(*types.Basic)
	if basic == nil || basic.Info()&types.IsUnsigned == 0 {
		if l.wides() {
			return "GoIntSub(-1, " + value + ")"
		}
		return "(-1 - " + value + ")"
	}
	size := types.SizesFor("gc", runtime.GOARCH).Sizeof(basic)
	if size >= 8 {
		l.refuse(x.Pos(), "%s is above 9223372036854775807, the largest integer the model holds, for every %s the model holds", types.ExprString(x), types.TypeString(t, l.qualify))
		return "0"
	}
	largest := l.integer(1<<(8*size) - 1)
	if l.wides() {
		return "GoIntSub(" + largest + ", " + value + ")"
	}
	return "(" + largest + " - " + value + ")"
}

// width is the number of bits of an integer type, as TLA+.
func (l *lowerer) width(t types.Type) string {
	basic, ok := t.Underlying().(*types.Basic)
	if !ok {
		return "64"
	}
	return number(8 * types.SizesFor("gc", runtime.GOARCH).Sizeof(basic))
}
