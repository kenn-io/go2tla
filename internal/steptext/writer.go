package steptext

import (
	"cmp"
	"fmt"
	"go/constant"
	"go/token"
	"go/types"
	"math/big"
	"regexp"
	"strconv"
	"strings"
	"time"

	"go.kenn.io/go2tla/internal/extract"
	"go.kenn.io/go2tla/internal/tla"
)

// writer shows values of one state.
type writer struct {
	*Reader
	heap state
	// shown gets each element of an array the text shows.
	shown map[cellOf]bool
	// own reports an array that needs no name beside the slice that has it.
	// plain is set for a slice whose line says itself which array it has.
	own   func(array, size string) bool
	plain bool
	// contents, where it is not nil, is set once the text shows elements of an
	// array, which are those of the state and no part of the value itself.
	contents *bool
	// later, where it is set, reports an array that the step wrote to after the
	// place the text is about. Its elements were others there.
	later func(array string) bool
	// depth counts the slices around the value: one can hold itself.
	depth int
}

// onceState says where a sync.Once is, which the model holds as a number.
var onceState = map[string]string{"0": "not run", "1": "running", "2": "done"}

var digits = regexp.MustCompile(`^-?\d+$`)

// once says where a function of the type t is that sync.OnceFunc or one of its
// like made, and what it gave once it has run.
func (w *writer) once(n *node, t types.Type) (string, bool) {
	made, isFunc := under[*types.Signature](t)
	f, ok := n.fields("o", "r")
	if !ok || t != nil && !isFunc {
		return "", false
	}
	state, ok := onceState[f[0].text]
	if !ok || state != "done" || len(f[1].items) == 0 {
		return state, ok
	}
	gave := make([]string, len(f[1].items))
	for i, one := range f[1].items {
		var result types.Type
		if made != nil && i < made.Results().Len() {
			result = made.Results().At(i).Type()
		}
		gave[i] = w.value(one, result)
	}
	return state + ", gave " + strings.Join(gave, ", "), true
}

// value shows a value of the Go type t in Go, or as the checker prints it
// where t is nil, where the model knows only part of it, or where it does not
// have the form such a value has.
func (w *writer) value(n *node, t types.Type) string {
	if text, ok := w.inGo(n, t); ok {
		return text
	}
	if from, ok := n.fields("unknown"); ok {
		if text, ok := tla.Unquote(from[0].text); ok {
			return "<unknown, from " + text + ">"
		}
	}
	return w.raw(n.text, 0)
}

func (w *writer) inGo(n *node, t types.Type) (string, bool) {
	if t == nil || generic(t) {
		return w.untyped(n)
	}
	text, quoted := tla.Unquote(n.text)
	switch typeName(t) {
	case "sync.Mutex":
		if !quoted {
			return "", false
		}
		if text == "" {
			return "unlocked", true
		}
		return "locked by " + text, true
	case "sync.RWMutex":
		return w.rwMutex(n)
	case "sync.Once":
		state, ok := onceState[n.text]
		return state, ok
	case "sync.WaitGroup":
		return n.text, digits.MatchString(n.text)
	case "golang.org/x/sync/errgroup.Group":
		if f, ok := n.fields("n", "e", "m"); ok {
			err, ok := w.boxed(f[1])
			return "{running: " + f[0].text + ", error: " + err + ", limit: " + f[2].text + "}", ok
		}
		return "", false
	case "time.Time":
		// The one form with a text of its own, which readable knows.
		shown := w.readable(n.text)
		return shown, shown != n.text
	case "time.Duration":
		return w.duration(n)
	case "sync/atomic.Bool":
		return w.inGo(n, types.Typ[types.Bool])
	case "sync/atomic.Int32", "sync/atomic.Int64", "sync/atomic.Uint32", "sync/atomic.Uint64":
		return w.inGo(n, types.Typ[types.Int64])
	case "sync/atomic.Pointer":
		if args := types.Unalias(t).(*types.Named).TypeArgs(); args.Len() == 1 {
			return w.inGo(n, types.NewPointer(args.At(0)))
		}
		return "", false
	}
	if special(t) {
		return "", false
	}
	switch u := t.Underlying().(type) {
	case *types.Basic:
		shown, ok := w.basic(n, u, text, quoted)
		if name := ""; ok && u.Info()&types.IsInteger != 0 {
			if name = constantName(t, shown); name != "" {
				shown = name + " (" + shown + ")"
			}
		}
		return shown, ok
	case *types.Pointer, *types.Map, *types.Chan:
		if !quoted {
			return "", false
		}
		if text == "" {
			return "nil", true
		}
		return w.names[text], w.names[text] != ""
	case *types.Slice:
		return w.slice(n, u)
	case *types.Array:
		if n.kind != tuple || int64(len(n.items)) != u.Len() {
			return "", false
		}
		if zero(n, t) {
			return w.typeText(t) + "{}", true
		}
		return w.list(n.items, u.Elem()), true
	case *types.Struct:
		return w.structure(n, u)
	case *types.Interface:
		return w.boxed(n)
	case *types.Signature:
		return w.function(n)
	}
	return "", false
}

// untyped shows a value of the model's own that names an object: no text of a
// program looks like the identity of one, which says where it was made.
func (w *writer) untyped(n *node) (string, bool) {
	if id, ok := tla.Unquote(n.text); ok {
		if _, made := w.p.Object(id); made && w.names[id] != "" {
			return w.names[id], true
		}
	}
	if f, ok := n.fields("a", "o", "n"); ok {
		id, _ := tla.Unquote(f[0].text)
		if o, made := w.p.Object(id); made && o.Kind == extract.ArrayObject {
			return w.slice(n, types.NewSlice(o.Type))
		}
	}
	return "", false
}

func (w *writer) basic(n *node, u *types.Basic, text string, quoted bool) (string, bool) {
	switch info := u.Info(); {
	case info&types.IsBoolean != 0:
		switch n.text {
		case "TRUE":
			return "true", true
		case "FALSE":
			return "false", true
		}
	case info&types.IsInteger != 0:
		// One past 32 bits is held in three parts, which readable joins.
		shown := w.readable(n.text)
		return shown, digits.MatchString(shown)
	case info&types.IsString != 0:
		if quoted {
			return strconv.Quote(strings.Map(extract.TextRune, text)), true
		}
	case info&types.IsFloat != 0:
		// Held as the text of an exact constant.
		if quoted && constant.MakeFromLiteral(strings.TrimPrefix(text, "-"), token.FLOAT, 0).Kind() != constant.Unknown {
			return text, true
		}
	}
	return "", false
}

// rwMutex says who holds the lock. A writer that has asked for it is in w
// already while it waits for the readers inside to leave, or has not yet gone
// on since they left.
func (w *writer) rwMutex(n *node) (string, bool) {
	f, ok := n.fields("w", "r")
	if !ok || !digits.MatchString(f[1].text) {
		return "", false
	}
	writer, ok := tla.Unquote(f[0].text)
	if !ok {
		return "", false
	}
	readers := f[1].text + " reading"
	// It may wait for the readers of another lock while it has this one.
	stop, _ := w.p.StopAt(writer, w.heap.pc(writer))
	lock, _, known := w.awaits(w.heap, writer)
	if stop.Part == 2 && !known {
		if f[1].text == "0" {
			return writer + " has it or waits to write", true
		}
		return readers + ", " + writer + " has it or waits to write", true
	}
	waits := stop.Part == 2 && lock == n
	switch {
	case writer == "" && f[1].text == "0":
		return "unlocked", true
	case writer == "":
		return readers, true
	case f[1].text == "0" && !waits:
		return "locked by " + writer, true
	case f[1].text == "0":
		return writer + " waits to write", true
	}
	return readers + ", " + writer + " waits to write", true
}

// duration reads the days, seconds and nanoseconds of a time.Duration. One the
// model cannot say the length of has more parts.
func (w *writer) duration(n *node) (string, bool) {
	if n.kind == tuple && len(n.items) == 5 {
		return w.gap(n)
	}
	if n.kind != tuple || len(n.items) != 3 {
		return "", false
	}
	total := new(big.Int)
	for i, unit := range []int64{int64(24 * time.Hour), int64(time.Second), 1} {
		part, err := strconv.ParseInt(n.items[i].text, 10, 64)
		if err != nil {
			return "", false
		}
		total.Add(total, new(big.Int).Mul(big.NewInt(part), big.NewInt(unit)))
	}
	return time.Duration(total.Int64()).String(), total.IsInt64()
}

// gap shows the time between two readings of the clock, whose length the check
// does not know: what it adds to that, and the two readings.
func (w *writer) gap(n *node) (string, bool) {
	reading := func(origin *node) (string, bool) {
		text := w.readable("[at |-> <<0, 0, 0>>, by |-> " + origin.text + "]")
		return text, !checkers.MatchString(text)
	}
	extra, ok := w.duration(&node{kind: tuple, items: n.items[:3]})
	to, ok1 := reading(n.items[3])
	from, ok2 := reading(n.items[4])
	if !ok || !ok1 || !ok2 {
		return "", false
	}
	if extra != "0s" {
		extra = " + " + extra
	} else {
		extra = ""
	}
	return "(" + to + " - " + from + extra + ")", true
}

// number reports a type whose zero is 0.
func number(t types.Type) bool {
	b, ok := under[*types.Basic](t)
	return ok && b.Info()&types.IsNumeric != 0
}

func (w *writer) list(items []*node, elem types.Type) string {
	var parts []string
	for i := 0; i < len(items); i++ {
		// A run of zero numbers, as in an identifier made up for the check.
		run := i
		for number(elem) && run < len(items) && zero(items[run], elem) {
			run++
		}
		if run-i > 3 {
			parts = append(parts, strconv.Itoa(run-i)+" zeros")
			i = run - 1
			continue
		}
		parts = append(parts, w.value(items[i], elem))
	}
	return "[" + strings.Join(parts, ", ") + "]"
}

// slice shows the elements a slice has in the state.
func (w *writer) slice(n *node, u *types.Slice) (string, bool) {
	f, ok := n.fields("a", "o", "n")
	if !ok {
		return "", false
	}
	id, ok := tla.Unquote(f[0].text)
	if !ok {
		return "", false
	}
	if id == "" {
		return "nil", f[1].text == "0" && f[2].text == "0"
	}
	if w.contents != nil {
		*w.contents = true
	}
	if w.later != nil && w.later(id) && w.names[id] != "" && digits.MatchString(f[1].text) && digits.MatchString(f[2].text) {
		from, _ := strconv.Atoi(f[1].text)
		size, _ := strconv.Atoi(f[2].text)
		return fmt.Sprintf("%s[%d:%d]", w.names[id], from, from+size), true
	}
	from, err1 := strconv.Atoi(f[1].text)
	size, err2 := strconv.Atoi(f[2].text)
	array, found := w.heap.object(id)
	if err1 != nil || err2 != nil || !found || w.depth > 3 {
		return "", false
	}
	parts, ok := array.fields("e", "c")
	if !ok || parts[0].kind != tuple || from < 0 || size < 0 || from+size > len(parts[0].items) {
		return "", false
	}
	inner := *w
	inner.depth++
	inner.plain = false
	shown := inner.list(parts[0].items[from:from+size], u.Elem())
	for i := range size {
		w.shown[cellOf{id, from + i}] = true
	}
	if !w.plain {
		shown += w.of(f[0], f[1], f[2])
	}
	return shown, true
}

// of names the array a slice is part of, unless it is the slice's own and the
// slice shows all of it.
func (w *writer) of(array, from, size *node) string {
	id, _ := tla.Unquote(array.text)
	if from.text == "0" && w.own != nil && w.own(id, size.text) {
		return ""
	}
	return " of " + w.startsAt(array, from)
}

func (w *writer) structure(n *node, st *types.Struct) (string, bool) {
	if n.text == "<<>>" {
		// The model holds none of the fields.
		return "{}", true
	}
	// A field with its zero value is left out, as in a literal.
	var parts []string
	found := 0
	for f := range st.Fields() {
		if v, ok := n.at(f.Name()); ok {
			if found++; !zero(v, f.Type()) {
				parts = append(parts, f.Name()+": "+w.value(v, f.Type()))
			}
		}
	}
	if found == 0 || found != len(n.keys) {
		return "", false
	}
	return "{" + strings.Join(parts, ", ") + "}", true
}

// boxed shows what an interface holds, with its type where the value does not
// name it.
func (w *writer) boxed(n *node) (string, bool) {
	if n.kind != tuple || len(n.items) != 2 {
		return "", false
	}
	name, ok := tla.Unquote(n.items[0].text)
	if !ok {
		return "", false
	}
	if name == "" {
		return "nil", n.items[1].text == `""`
	}
	t := w.p.BoxedType(name)
	if t == nil {
		return w.library(name, n.items[1])
	}
	shown, ok := w.inGo(n.items[1], t)
	if !ok {
		return "", false
	}
	if p, ok := t.Underlying().(*types.Pointer); ok && shown != "nil" && structType(p.Elem()) != nil {
		// The object has the type, unless the state holds no such value.
		id, _ := tla.Unquote(n.items[1].text)
		of := w.object(id).Type
		return shown, of != nil && types.Identical(of, p.Elem())
	}
	if structType(t) != nil && strings.HasPrefix(shown, "{") {
		return w.typeText(t) + shown, true
	}
	if name == "string" || name == "bool" {
		// Written as it is, the value has no other type.
		return shown, true
	}
	return name + "(" + shown + ")", true
}

// library shows an interface value of a type the model makes: an error of the
// errors or the fmt package, or a value of another package.
func (w *writer) library(name string, n *node) (string, bool) {
	if extract.MadeContext(name) {
		return w.context(name, n)
	}
	id, ok := tla.Unquote(n.text)
	if !ok {
		return "", false
	}
	if strings.HasSuffix(name, " of another package") {
		if variable, ok := extract.Sentinel(id); ok {
			return w.p.Variable(variable), true
		}
		if id != "" {
			id = " " + id
		}
		return "<" + name + id + ">", true
	}
	if sentinel, ok := extract.Sentinel(id); ok {
		return cmp.Or(w.names[id], w.p.Variable(sentinel)), name == cmp.Or(extract.SentinelType(sentinel), "*errors.errorString")
	}
	return w.names[id], w.names[id] != "" && strings.HasPrefix(id, name+"@")
}

// context shows a context by its type and the values it carries. The checker has those in
// the order a lookup meets them.
func (w *writer) context(name string, n *node) (string, bool) {
	if n.kind != tuple {
		return "", false
	}
	var values []string
	for _, item := range n.items {
		f, ok := item.fields("key", "value")
		if !ok {
			return "", false
		}
		if f[0].text == `<<"", "">>` {
			values = append(values, "values the check does not know")
			continue
		}
		key, ok1 := w.boxed(f[0])
		value, ok2 := w.boxed(f[1])
		if !ok1 || !ok2 {
			return "", false
		}
		values = append(values, key+" = "+value)
	}
	switch name {
	case "context.backgroundCtx":
		name = "context.Background()"
	case "context.todoCtx":
		name = "context.TODO()"
	case "*context.valueCtx":
		// What it carries says so.
		name = "context"
	}
	if len(values) == 0 {
		return name, true
	}
	return name + " with " + strings.Join(values, ", "), true
}

// failure shows an error the model made: its text, whether the model knows all
// of it, and the errors it wraps.
func (w *writer) failure(n *node) (string, bool) {
	message, ok := n.at("s")
	if !ok {
		return "", false
	}
	text := w.value(message, types.Typ[types.String])
	known, ok := n.at("k")
	if !ok || len(n.keys) > 3 {
		return "", false
	}
	switch known.text {
	case "TRUE":
	case "FALSE":
		text += " (not all of the text is known)"
	default:
		return "", false
	}
	if len(n.keys) == 2 {
		return text, true
	}
	if one, ok := n.at("w"); ok {
		wrapped, ok := w.boxed(one)
		return text + " wrapping " + wrapped, ok
	}
	if several, ok := n.at("es"); ok && several.kind == tuple {
		var all []string
		for _, one := range several.items {
			wrapped, ok := w.boxed(one)
			if !ok {
				return "", false
			}
			all = append(all, wrapped)
		}
		return text + " wrapping " + strings.Join(all, ", "), true
	}
	return "", false
}

func (w *writer) function(n *node) (string, bool) {
	if n.kind != tuple || len(n.items) == 0 {
		return "", false
	}
	name, ok := tla.Unquote(n.items[0].text)
	if !ok {
		return "", false
	}
	if name != "" {
		name = w.p.FuncName(name)
	}
	if len(n.items) > 1 {
		// What a literal captured, or the receiver of a method value.
		held := make([]string, len(n.items)-1)
		for i, item := range n.items[1:] {
			held[i] = w.reference(item)
			// sync.OnceFunc and its kin hold the function they run.
			if inner, ok := w.function(item); ok && strings.HasPrefix(name, "sync.Once") {
				held[i] = inner
			}
		}
		return called(name) + " with " + strings.Join(held, ", "), true
	}
	if name == "" {
		return "nil", true
	}
	return called(name), true
}

// called names a function: a literal by where it is, which says func itself.
func called(name string) string {
	if strings.HasPrefix(name, "func ") {
		return name
	}
	return "func " + name
}

// queue shows one part of a channel. A list of waiting callers has the case of
// the select each waits at, and what a sender sends.
func (w *writer) queue(name string, n *node, list types.Type) string {
	elem := list.(*types.Slice).Elem()
	switch name {
	case "buffer":
		if n.kind == tuple {
			return w.list(n.items, elem)
		}
	case "closed":
		return w.value(n, types.Typ[types.Bool])
	case "receivers waiting", "senders waiting":
		var callers []string
		for _, item := range n.items {
			who, ok1 := item.at("g")
			at, ok2 := item.at("c")
			v, sends := item.at("v")
			if !ok1 || !ok2 || len(item.keys) > 3 || len(item.keys) == 3 && !sends {
				return n.text
			}
			actor, ok := tla.Unquote(who.text)
			if !ok {
				return n.text
			}
			if at.text != "1" {
				actor += " at case " + at.text
			}
			if sends {
				actor += " with " + w.value(v, elem)
			}
			callers = append(callers, actor)
		}
		if n.kind == tuple {
			return "[" + strings.Join(callers, ", ") + "]"
		}
	}
	return w.raw(n.text, 0)
}

func typeName(t types.Type) string {
	named, ok := types.Unalias(t).(*types.Named)
	if !ok || named.Obj().Pkg() == nil {
		return ""
	}
	return named.Obj().Pkg().Path() + "." + named.Obj().Name()
}

// special reports a type the model holds in a way of its own, which is not
// that of the fields it has in Go.
func special(t types.Type) bool {
	name := typeName(t)
	return name == "time.Time" || name == "time.Duration" ||
		strings.HasPrefix(name, "sync.") || strings.HasPrefix(name, "sync/atomic.") || strings.HasPrefix(name, "golang.org/x/sync/")
}

func generic(t types.Type) bool {
	_, ok := types.Unalias(t).(*types.TypeParam)
	return ok
}

func under[T types.Type](t types.Type) (T, bool) {
	var none T
	if t == nil || generic(t) {
		return none, false
	}
	u, ok := t.Underlying().(T)
	return u, ok
}

func structType(t types.Type) *types.Struct {
	st, _ := under[*types.Struct](t)
	return st
}

func arrayType(t types.Type) *types.Array {
	a, _ := under[*types.Array](t)
	return a
}

func fieldType(t types.Type, name string) types.Type {
	if st := structType(t); st != nil {
		for f := range st.Fields() {
			if f.Name() == name {
				return f.Type()
			}
		}
	}
	return nil
}
