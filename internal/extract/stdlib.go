package extract

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/types"
	"slices"
	"strings"

	"go.kenn.io/go2tla/internal/tla"
)

// format writes the text of fmt.Sprintf, or of fmt.Errorf where errorf
// is set, and gives the errors %w names and every error it prints. An error
// the format prints, with %v, %s or %w, prints its text.
func (l *lowerer) format(call *ast.CallExpr, errorf bool) (string, []string, []string, bool) {
	name := "fmt.Sprintf"
	if errorf {
		name = "fmt.Errorf"
	}
	refuse := func(why string) (string, []string, []string, bool) {
		l.refuse(call.Pos(), "a scenario check reads %s with a constant format and the verbs %%s, %%d, %%v, %%t, %%q, %%x, %%X, %%c, %%T, %%p and %%%%, with a fixed width and optional zero padding only for integer %%d, %%x and %%X: %s", name, why)
		return "", nil, nil, false
	}
	var wrapped, printed []string
	errType := types.Universe.Lookup("error").Type()
	format := l.info.value(call.Args[0]).Value
	if format == nil || format.Kind() != constant.String || call.Ellipsis.IsValid() {
		return refuse("this format is not a constant")
	}
	// held lists the parts that may be a text the check does not know.
	var parts, held []string
	var literal strings.Builder
	flush := func() {
		if literal.Len() > 0 {
			parts = append(parts, quote(literal.String()))
			literal.Reset()
		}
	}
	args := call.Args[1:]
	written := constant.StringVal(format)
	if !l.printable(call.Args[0], written) {
		return "", nil, nil, false
	}
	for i := 0; i < len(written); i++ {
		if written[i] != '%' {
			literal.WriteByte(written[i])
			continue
		}
		if i+1 == len(written) {
			return refuse("the format ends in %")
		}
		i++
		start := i
		width := 0
		for i < len(written) && written[i] >= '0' && written[i] <= '9' {
			width = width*10 + int(written[i]-'0')
			if width > 1024 {
				return refuse("the field width exceeds 1024")
			}
			i++
		}
		if i == len(written) {
			return refuse("the format ends in a width")
		}
		verb := written[i]
		if i != start && (width == 0 || !strings.ContainsRune("dxX", rune(verb))) {
			return refuse("only %d, %x and %X take a positive width")
		}
		if !('a' <= verb && verb <= 'z' || 'A' <= verb && verb <= 'Z' || verb == '%') {
			return refuse("the format has a flag, a width or a precision")
		}
		if verb == '%' {
			literal.WriteByte('%')
			continue
		}
		if len(args) == 0 {
			return refuse("the format has more verbs than arguments")
		}
		arg := args[0]
		if verb != 'T' && verb != 'p' && !l.guardPrinted(call, len(call.Args)-len(args)) {
			return "", nil, nil, false
		}
		args = args[1:]
		t := l.info.TypeOf(arg)
		// An error Errorf wraps prints its text, as does one Errorf only
		// prints, unless the package declares its Error method: Sprintf's
		// way calls that. Where the check does not know the text, the error
		// Errorf makes does not know its own.
		var stringer *types.Selection
		if strings.IndexByte("vsqxX", verb) >= 0 && !isInterface(t) {
			stringer = stringMethod(t)
		}
		if width > 0 {
			if k, _ := l.kindOf(types.Default(t)); k != integer && k != duration || stringer != nil {
				return refuse("a width requires an integer printed as digits")
			}
		}
		printError := errorf && strings.IndexByte("vsq", verb) >= 0 && (stringer == nil || !l.pkg.hasBody(stringer.Obj().(*types.Func)))
		if (errorf && verb == 'w' || printError) && types.Implements(t, errType.Underlying().(*types.Interface)) {
			flush()
			value := l.value(arg, errType)
			text := "GoErrText(s.h, " + value + ")"
			if verb == 'q' {
				text = "GoQuote(" + text + ")"
			}
			parts = append(parts, "(IF "+boxedType(value)+` = "" THEN `+nilText(verb)+` ELSE `+text+")")
			printed = append(printed, "GoKnown(s.h, "+value+")")
			if verb == 'w' {
				wrapped = append(wrapped, value)
			}
			continue
		}
		if stringer != nil && packagePath(stringer.Obj().Pkg()) == "time" && !formats(t) {
			text := l.unknown(arg.Pos(), "the text of a "+types.TypeString(t, l.qualify))
			// Go evaluates it, with its checks.
			l.carried(arg, t)
			if computedType(t) && verb != 'x' && verb != 'X' {
				text = l.printedTime(arg, t)
			}
			if verb == 'q' {
				text = l.ifKnownScalar("GoQuote("+text+")", text)
			}
			flush()
			parts, held = append(parts, text), append(held, text)
			continue
		}
		piece, why := l.printed(arg, t, verb, stringer)
		if why != "" {
			return refuse(why)
		}
		if piece == "" {
			// Refused where it was read.
			return "", nil, nil, false
		}
		flush()
		if width > 0 {
			pad := " "
			if written[start] == '0' {
				pad = "0"
			}
			piece = l.ifKnownScalar("GoPadInt("+piece+", "+quote(strings.Repeat(pad, width))+")", piece)
		}
		parts, held = append(parts, piece), append(held, piece)
	}
	if len(args) > 0 {
		return refuse("the format has fewer verbs than arguments")
	}
	flush()
	if len(parts) == 0 {
		return `""`, wrapped, printed, true
	}
	text := "(" + strings.Join(parts, ` \o `) + ")"
	if errorf && l.unknowns() {
		// An error keeps whether its text is known, and only a use of the
		// text ends the check.
		for _, part := range held {
			printed = append(printed, "~GoUnknown("+part+")")
			text = "(IF GoUnknown(" + part + ") THEN " + part + " ELSE " + text + ")"
		}
		return text, wrapped, printed, true
	}
	return l.ifKnownScalar(text, held...), wrapped, printed, true
}

// printed writes the text fmt prints for arg, of the type t, with the
// verb. A value whose String or Error method the package declares prints
// what that method returns, which the check reads by calling it. Text the
// check does not read, as what a String method of another package returns,
// is any of the texts the outside call policy makes up for a string. It
// gives "" and why where it refuses, and "" and "" where reading the value
// refused already.
func (l *lowerer) printed(arg ast.Expr, t types.Type, verb byte, stringer *types.Selection) (string, string) {
	if l.info.value(arg).IsNil() {
		if verb == 'T' || verb == 'v' {
			return `"<nil>"`, ""
		}
		return "", fmt.Sprintf("%%%c of nil is not read", verb)
	}
	t = types.Default(t)
	k, _ := l.kindOf(t)
	switch verb {
	case 'T':
		if isInterface(t) {
			// The type an interface holds is named as Go names it, but for
			// an error or a value of another package, and an error Errorf
			// or Join made, where the model does not keep which of Go's
			// types it is.
			v := l.expr(arg)
			l.halts(arg.Pos(), boxedType(v)+" = "+quote(contextType), "%T prints the type of a context, and the check does not know which call made it,")
			unknown := boxedType(v) + " \\in {" + quote(wrapSite) + ", " + quote(joinSite) + ", " + quote(outsideError) + ", " + quote(outsideValue) + "}"
			guess, ok := l.sample(arg, unknown)
			if !ok {
				return "", ""
			}
			return `(IF ` + boxedType(v) + ` = "" THEN "<nil>" ELSE IF ` + unknown + ` THEN ` + guess + ` ELSE ` + boxedType(v) + `)`, ""
		}
		// Go prints the type as the runtime names it: uint8 for byte, and
		// the type an alias names.
		spelling, ok := spelled(t)
		if !ok {
			return "", fmt.Sprintf("%%T of a %s is not read", types.TypeString(t, l.qualify))
		}
		return quote(spelling), ""
	case 'p':
		if k == pointer || k == channel {
			// Go prints the address, which the check makes up from the
			// object's identity.
			v := l.expr(arg)
			return `(IF ` + v + ` = "" THEN "0x0" ELSE "0x{" \o ` + v + ` \o "}")`, ""
		}
		return "", fmt.Sprintf("%%p on a value of type %s is not read", types.TypeString(t, l.qualify))
	}
	// Go formats a value with its Format method, and with %v, %s, %q, %x
	// and %X with its Error or String method, where it has one.
	shown := ""
	if formats(t) {
		return "", fmt.Sprintf("%s is a %s, whose Format method fmt calls and the check does not run: convert it first, as string(x) or int(x)", types.ExprString(arg), types.TypeString(t, l.qualify))
	}
	if strings.IndexByte("vsqxX", verb) >= 0 {
		switch {
		case isInterface(t) && types.Implements(t, errorInterface()):
			v := l.value(arg, types.Universe.Lookup("error").Type())
			l.halts(arg.Pos(), boxedType(v)+` # "" /\ ~GoKnown(s.h, `+v+")", "the text of this error comes from an error whose Error the check does not run,")
			out := "GoErrText(s.h, " + v + ")"
			switch verb {
			case 'q':
				out = "GoQuote(" + out + ")"
			case 'x', 'X':
				return "", fmt.Sprintf("%%%c of the text of an error is not read", verb)
			}
			return `(IF ` + boxedType(v) + ` = "" THEN ` + nilText(verb) + ` ELSE ` + out + ")", ""
		case stringer != nil && l.pkg.hasBody(stringer.Obj().(*types.Func)):
			var ok bool
			if shown, ok = l.callStringer(arg, t, stringer); !ok {
				return "", ""
			}
		case stringer != nil:
			// A method of another package, as uuid.UUID's String.
			switch k {
			case text, integer, boolean, opaque, pointer:
				return l.madeUp(arg), ""
			}
			return "", fmt.Sprintf("%s is a %s, whose %s method fmt calls and the check does not run: convert it first, as string(x) or int(x), or call it yourself", types.ExprString(arg), types.TypeString(t, l.qualify), stringer.Obj().Name())
		}
	}
	if shown != "" {
		switch verb {
		case 'v', 's':
			return shown, ""
		case 'q':
			return l.ifKnownScalar("GoQuote("+shown+")", shown), ""
		}
		return "", fmt.Sprintf("%%%c of the text of a %s is not read", verb, types.TypeString(t, l.qualify))
	}
	switch {
	case k == text && (verb == 's' || verb == 'v'):
		return l.carried(arg, t), ""
	case k == text && verb == 'q':
		v := l.carried(arg, t)
		return l.ifKnownScalar("GoQuote("+v+")", v), ""
	case k == duration && verb == 'd':
		n := l.spanNumber(arg.Pos(), l.carried(arg, t))
		return l.ifKnownScalar("ToString("+n+")", n), ""
	case k == integer && (verb == 'd' || verb == 'v'):
		v := l.carried(arg, t)
		return l.ifKnownScalar("ToString("+v+")", v), ""
	case isFloat(t):
		// The model holds a float only to tell it equal to another or not.
		return l.unknown(arg.Pos(), "the text of a "+types.TypeString(t, l.qualify)), ""
	case k == integer && verb == 'x':
		v := l.carried(arg, t)
		return l.ifKnownScalar("GoHex("+v+`, "0123456789abcdef")`, v), ""
	case k == integer && verb == 'X':
		v := l.carried(arg, t)
		return l.ifKnownScalar("GoHex("+v+`, "0123456789ABCDEF")`, v), ""
	case k == integer && verb == 'c':
		v := l.value(arg, t)
		l.halts(arg.Pos(), "~("+v+" >= 32 /\\ "+v+" <= 126)", "fmt prints a character with %c that is not printable ASCII, which the check does not make,")
		return "GoChar(" + v + ")", ""
	case k == boolean && (verb == 't' || verb == 'v'):
		return `(IF ` + l.value(arg, t) + ` THEN "true" ELSE "false")`, ""
	case k == opaque && strings.IndexByte("vsxX", verb) >= 0:
		// A value held whole: an array of bytes, as a hash, or a struct
		// of another package.
		return l.madeUp(arg), ""
	}
	return "", fmt.Sprintf("%%%c on a value of type %s is not read", verb, types.TypeString(t, l.qualify))
}

// formats reports a type with the Format method of a fmt.Formatter, which fmt
// calls in place of String.
func formats(t types.Type) bool {
	format := methodSelection(t, nil, "Format")
	if format == nil {
		return false
	}
	params := format.Obj().Type().(*types.Signature).Params()
	return params.Len() == 2 && types.Identical(params.At(1).Type(), types.Typ[types.Rune])
}

// madeUp gives the text of a value fmt prints in a way the check does not
// read, or "" where it refused.
func (l *lowerer) madeUp(arg ast.Expr) string {
	// A literal is left to what consumes it, and Go still makes it, with
	// its checks.
	if makes(l, arg) {
		l.carry(arg)
	}
	if l.printsTime(arg) {
		return l.unknown(arg.Pos(), "the text of a "+types.TypeString(l.info.TypeOf(arg), l.qualify))
	}
	l.knownArgument(arg)
	text, _ := l.sample(arg, "TRUE")
	return text
}

// sprint lowers fmt.Sprint and fmt.Sprintln where they may print a time or a duration,
// whose text must not be sampled. It reports false for any other call.
func (l *lowerer) sprint(call *ast.CallExpr, fn *types.Func) bool {
	if !slices.ContainsFunc(call.Args, l.printsTime) {
		return false
	}
	if len(call.Args) > 1 || !computedType(types.Default(l.info.TypeOf(call.Args[0]))) {
		// The String of another argument may write, as for any call.
		if why := l.unguessable(call, fn, nil, false); why != "" {
			l.refuse(call.Pos(), "%s", why)
			return true
		}
		l.fill(call, fn)
		l.makeArgs(call, nil)
		l.endTime(call, fn)
		return true
	}
	arg := call.Args[0]
	t := types.Default(l.info.TypeOf(arg))
	text := l.printedTime(arg, t)
	if fn.Name() == "Sprintln" {
		text = l.ifKnownScalar("("+text+` \o "\n")`, text)
	}
	l.give(call, types.Typ[types.String], text)
	return true
}

// printsTime reports an operand of fmt whose text comes from a time or a
// duration: one, or anything fmt prints that holds one or may.
func (l *lowerer) printsTime(arg ast.Expr) bool {
	return l.showsTime(types.Default(l.info.TypeOf(arg)), nil)
}

func (l *lowerer) showsTime(t types.Type, seen []types.Type) bool {
	if t == nil || slices.Contains(seen, t) || isError(t) {
		return false
	}
	seen = append(seen, t)
	if stringer := stringMethod(t); computedType(t) || stringer != nil && packagePath(stringer.Obj().Pkg()) == "time" {
		return true
	}
	switch u := t.Underlying().(type) {
	case *types.Interface:
		// Read this call again if the scenario boxes one later.
		l.receivers.guessing = true
		return len(l.receivers.timeBoxes) > 0
	case *types.Pointer:
		return l.showsTime(u.Elem(), seen)
	case *types.Slice:
		return l.showsTime(u.Elem(), seen)
	case *types.Array:
		return l.showsTime(u.Elem(), seen)
	case *types.Map:
		return l.showsTime(u.Key(), seen) || l.showsTime(u.Elem(), seen)
	case *types.Struct:
		for field := range u.Fields() {
			if l.showsTime(field.Type(), seen) {
				return true
			}
		}
	}
	return false
}

// sample adds a step that makes up a text where when holds, as the outside
// call policy makes up a string, and gives it.
func (l *lowerer) sample(arg ast.Expr, when string) (string, bool) {
	pos := arg.Pos()
	l.approximate(arg)
	l.madeBy("the text fmt prints for " + types.ExprString(arg))
	if len(l.guards) > 0 {
		l.refuse(pos, "fmt prints a text the check makes up on the right of && or ||, which a scenario check does not read yet: print it on a line of its own")
		return "", false
	}
	key := l.local("text", types.Typ[types.String])
	values := "{" + strings.Join(l.anyValues(types.Typ[types.String]), ", ") + "}"
	if when != "TRUE" {
		values = "(IF " + when + ` THEN ` + values + ` ELSE {""})`
	}
	l.emit(pos, tla.Choices(l.next(), "made", values, write(key)+" = made"))
	return read(key), true
}

// nilText is what fmt prints for a nil interface with the verb.
func nilText(verb byte) string {
	if verb == 'v' {
		return `"<nil>"`
	}
	return quote("%!" + string(verb) + "(<nil>)")
}

// stringMethod gives the Error or String method fmt calls, in that order.
// Looking up the selection once also keeps the path to a promoted method.
func stringMethod(t types.Type) *types.Selection {
	for _, name := range []string{"Error", "String"} {
		if sel := methodSelection(t, nil, name); sel != nil {
			sig := sel.Obj().(*types.Func).Signature()
			if sig.Params().Len() == 0 && sig.Results().Len() == 1 && types.Identical(sig.Results().At(0).Type(), types.Typ[types.String]) {
				return sel
			}
		}
	}
	return nil
}

// callStringer reads the String or Error method of the package that fmt
// calls on arg: a call written arg.String(), at arg, after every argument
// of the call that prints it.
func (l *lowerer) callStringer(arg ast.Expr, t types.Type, sel *types.Selection) (string, bool) {
	method := sel.Obj()
	if len(l.guards) > 0 {
		l.refuse(arg.Pos(), "fmt calls the %s method of %s on the right of && or ||, which a scenario check does not read yet: print it on a line of its own", method.Name(), types.ExprString(arg))
		return "", false
	}
	fun := l.methodSelector(arg, arg.End(), method.Name(), sel)
	call := &ast.CallExpr{Fun: fun, Lparen: arg.End(), Rparen: arg.End()}
	if _, isPointer := t.Underlying().(*types.Pointer); isPointer {
		// Go's fmt prints <nil> for a nil pointer whose method stops, which
		// the check does not follow.
		l.halts(arg.Pos(), l.expr(arg)+` = ""`, "fmt calls "+method.Name()+" on a nil "+types.TypeString(t, l.qualify)+", which the check does not follow,")
	}
	before := l.refusals
	l.call(call)
	if l.refusals != before {
		return "", false
	}
	keys := l.results[call]
	if len(keys) != 1 {
		return "", false
	}
	return read(keys[0]), true
}

// fmtOperators writes the operators the text fmt prints needs, where body
// uses them.
func fmtOperators(body string) string {
	var b strings.Builder
	if strings.Contains(body, "GoQuote(") {
		b.WriteString(`RECURSIVE GoQuoteIn(_)
GoQuoteIn(s) == IF s = "" THEN "" ELSE LET c == SubSeq(s, 1, 1) IN (IF c = "\"" THEN "\\\"" ELSE IF c = "\\" THEN "\\\\" ELSE IF c = "\n" THEN "\\n" ELSE IF c = "\t" THEN "\\t" ELSE c) \o GoQuoteIn(SubSeq(s, 2, Len(s)))
GoQuote(s) == "\"" \o GoQuoteIn(s) \o "\""
`)
	}
	if strings.Contains(body, "GoPadInt(") {
		b.WriteString(`GoPadInt(s, pad) ==
    IF Len(s) >= Len(pad) THEN s
    ELSE LET prefix == SubSeq(pad, 1, Len(pad) - Len(s))
         IN IF SubSeq(pad, 1, 1) = "0" /\ SubSeq(s, 1, 1) = "-"
            THEN "-" \o prefix \o SubSeq(s, 2, Len(s))
            ELSE prefix \o s
`)
	}
	if strings.Contains(body, "GoHex(") {
		b.WriteString(`RECURSIVE GoHexIn(_, _)
GoHexIn(n, d) == IF n < 16 THEN SubSeq(d, n + 1, n + 1) ELSE GoHexIn(n \div 16, d) \o SubSeq(d, (n % 16) + 1, (n % 16) + 1)
GoHex(n, d) == IF n < 0 THEN "-" \o GoHexIn(-n, d) ELSE GoHexIn(n, d)
`)
	}
	if strings.Contains(body, "GoChar(") {
		b.WriteString(`GoChar(n) == SubSeq(" !\"#$%&'()*+,-./0123456789:;<=>?@ABCDEFGHIJKLMNOPQRSTUVWXYZ[\\]^_` + "`" + `abcdefghijklmnopqrstuvwxyz{|}~", n - 31, n - 31)
`)
	}
	return b.String()
}
