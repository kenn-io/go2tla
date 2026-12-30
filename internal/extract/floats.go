package extract

import (
	"go/constant"
	"go/types"
	"strconv"
)

// A float is held whole, as an opaque value: the model stores, copies and
// passes it, keeps it in a field or behind a *float64, and compares it with
// == and !=, but does no arithmetic on it and does not order it, which the
// checker's integers cannot do exactly. A constant is its exact value as
// text, so 2 and 2.0 are one value, as in Go. A float a call outside the
// package gives is 0 or madeFloat, a value other than 0 whose number the
// check does not know: compared with anything but 0, or as a map key, it
// ends the check.

// madeFloat is a float other than 0 the outside call policy made up.
const madeFloat = `"{float}"`

// isFloat reports a float type.
func isFloat(t types.Type) bool {
	b, ok := t.Underlying().(*types.Basic)
	return ok && b.Info()&types.IsFloat != 0
}

// floatText writes a float constant of the type t as the model holds it.
func floatText(v constant.Value, t types.Type) string {
	bits := 64
	if b, ok := t.Underlying().(*types.Basic); ok && b.Kind() == types.Float32 {
		bits = 32
	}
	f, _ := constant.Float64Val(constant.ToFloat(v))
	return quote(strconv.FormatFloat(f, 'g', -1, bits))
}

// unknownFloat gives the condition that two floats a and b compare in a
// way the check does not know: one is madeFloat and the other is not 0.
func unknownFloat(a, b string) string {
	return "((" + a + " = " + madeFloat + " /\\ " + b + ` # "0") \/ (` + b + " = " + madeFloat + " /\\ " + a + ` # "0"))`
}
