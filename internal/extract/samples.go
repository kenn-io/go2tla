package extract

import (
	"go/ast"
	"go/constant"
	"go/types"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"

	"go.kenn.io/go2tla/internal/tla"
)

// The outside call policy gives a number or a text it makes up a few values
// (see anyValues). A branch as n > 5 or s == "ready" needs another one, so the
// policy also tries what the code compares the value with (see compared.go). The
// constants part the numbers into ranges the code does not tell apart, and
// each range the policy's own values leave out gets one value: for n > 5 that is
// 6, and for 10 < n && n < 20 it is 11 and 20. A number or a text that is equal
// to a constant or not gets each constant.
//
// A number past 32 bits is not tried. The model holds one in another form (see
// wideints.go), and the checker stops at a step that leaves one of each form in
// the same place, as every call with both would.

// moreValues gives those values for the one made, of type t, beside the
// policy's own.
func (l *lowerer) moreValues(made madeUp, t types.Type, own []string) []string {
	k, _ := l.kindOf(t)
	if l.receivers == nil || l.receivers.facts.own == nil || k != integer && k != text {
		return nil
	}
	l.receivers.facts.own[made] = ownValues{t: t, values: own}
	var more []string
	for _, v := range l.receivers.demands[made].values(t, own) {
		more = append(more, v.literal())
	}
	return more
}

// literal writes a number or a text as the model holds it.
func (v flowConst) literal() string {
	if v.isText {
		return quote(v.text)
	}
	return Integer(v.number)
}

// values gives the number or the text of type t for each way the comparisons d
// can go that none of own takes. A value the code compares takes two at least, so
// that one made up elsewhere can differ from it.
func (d demand) values(t types.Type, own []string) []flowConst {
	var more []flowConst
	if isString(t) {
		for _, text := range slices.Sorted(maps.Keys(d.texts)) {
			if unkept(text) == "" && !slices.Contains(own, quote(text)) {
				more = append(more, flowConst{text: text, isText: true})
			}
		}
		if d.compared() && len(own)+len(more) == 1 {
			more = append(more, flowConst{isText: true})
		}
		return more
	}
	for _, n := range numbersFor(d, t, own) {
		more = append(more, flowConst{number: n})
	}
	if d.compared() && len(own)+len(more) == 1 {
		other := flowConst{}
		if slices.Contains(own, "0") {
			other.number = 1
		}
		more = append(more, other)
	}
	return more
}

// compared reports the demand of a value a comparison reaches.
func (d demand) compared() bool { return d.points != nil }

// numbersFor is values for the integer type t.
func numbersFor(d demand, t types.Type, own []string) []int64 {
	var more []int64
	least, most := bounds(t)
	tried := map[int64]bool{}
	for _, value := range own {
		tried[parsed(value)] = true
	}
	add := func(n int64) {
		if least <= n && n <= most && !pastChecker(constant.MakeInt64(n)) && !tried[n] {
			tried[n] = true
			more = append(more, n)
		}
	}
	for _, n := range slices.Sorted(maps.Keys(d.points)) {
		add(n)
	}
	starts := slices.DeleteFunc(slices.Sorted(maps.Keys(d.cuts)), func(n int64) bool { return n <= least || n > most })
	for i := range len(starts) + 1 {
		first, last := least, most
		if i > 0 {
			first = starts[i-1]
		}
		if i < len(starts) {
			last = starts[i] - 1
		}
		// The numbers of the range that equal none of the points take one
		// path. The one nearest zero stands for them, so that a sum of it
		// stays small.
		covered := false
		for n := int64(-1); n <= 1; n++ {
			covered = covered || first <= n && n <= last && !d.points[n] && tried[n]
		}
		if covered {
			continue
		}
		value, step := max(first, 0), int64(1)
		if last < 0 {
			value, step = last, -1
		}
		for d.points[value] && first <= value+step && value+step <= last {
			value += step
		}
		if !d.points[value] {
			add(value)
		}
	}
	return more
}

// parsed reads a number of the policy's own.
func parsed(value string) int64 {
	n, _ := strconv.ParseInt(value, 10, 64)
	return n
}

// bounds gives the least and the most the integer type t holds, up to the most
// an int64 does.
func bounds(t types.Type) (least, most int64) {
	b := t.Underlying().(*types.Basic)
	bits := 8 * types.SizesFor("gc", "amd64").Sizeof(b)
	if b.Info()&types.IsUnsigned != 0 {
		if bits == 64 {
			return 0, math.MaxInt64
		}
		return 0, 1<<bits - 1
	}
	return -1 << (bits - 1), 1<<(bits-1) - 1
}

// maxFilled is how many values of one struct the policy makes up beside its own.
const maxFilled = 64

// combined picks one of each list of choices, in every combination where those are
// at most maxFilled. Where there are more it picks the nth of each together, and a
// branch that needs two of them to differ may be left out.
func combined(choices [][]string) [][]string {
	product, longest := 1, 0
	for _, each := range choices {
		product = min(product*len(each), maxFilled+1)
		longest = max(longest, len(each))
	}
	var out [][]string
	if product > maxFilled {
		for i := range longest {
			pick := make([]string, len(choices))
			for at, each := range choices {
				pick[at] = each[min(i, len(each)-1)]
			}
			out = append(out, pick)
		}
		return out
	}
	out = [][]string{nil}
	for _, each := range choices {
		var next [][]string
		for _, pick := range out {
			for _, v := range each {
				next = append(next, append(slices.Clone(pick), v))
			}
		}
		out = next
	}
	return out
}

// moreFilled gives further values of a struct type t the policy fills, beside own.
// Each field the code compares takes every value it needs, and any other field the
// one filled gives it.
func (l *lowerer) moreFilled(place madeUp, t types.Type, own []string) []string {
	if l.receivers == nil {
		return nil
	}
	var paths []string
	var choices [][]string
	for _, field := range l.madeFields(t) {
		made := madeUp{call: place.call, at: place.at, field: field.v.Origin()}
		zero := l.zero(field.v.Type())
		other, _ := nonzero(l.anyValues(field.v.Type()), zero)
		each := []string{other, zero}
		each = append(each, l.moreValues(made, field.v.Type(), each)...)
		if _, compared := l.receivers.demands[made]; compared {
			paths, choices = append(paths, field.path), append(choices, each)
		}
	}
	if len(choices) == 0 {
		return nil
	}
	var more []string
	for _, pick := range combined(choices) {
		values := make(map[string]string, len(paths))
		for i, path := range paths {
			values[path] = pick[i]
		}
		if v := l.filledWith(t, "", values); !slices.Contains(own, v) {
			more = append(more, v)
		}
	}
	return more
}

// filledWith writes the struct filled gives, with the values at their paths.
func (l *lowerer) filledWith(t types.Type, path string, values map[string]string) string {
	return l.recordValue(t.Underlying().(*types.Struct), func(f *types.Var) string {
		at := path + "." + f.Name()
		if v, ok := values[at]; ok {
			return v
		}
		if k, _ := l.kindOf(f.Type()); k == record {
			return l.filledWith(f.Type(), at, values)
		}
		value, _ := nonzero(l.anyValues(f.Type()), l.zero(f.Type()))
		return value
	})
}

// moreOf gives further values of the type t for what a call makes up at a place:
// a struct, an array, a number or a text. own are the values the policy gives it
// there.
func (l *lowerer) moreOf(call *ast.CallExpr, made madeUp, t types.Type, own ...string) []string {
	var more []string
	if array := l.heldArray(t); array != nil {
		// The policy's other array has its other value at the first index only, so
		// that counts for none. Every element takes one from here.
		for _, v := range l.moreValues(made, array.Elem(), []string{l.zero(array.Elem())}) {
			more = append(more, "<<"+strings.TrimSuffix(strings.Repeat(v+", ", int(array.Len())), ", ")+">>")
		}
		if own, ok := l.receivers.facts.own[made]; ok {
			own.array = true
			l.receivers.facts.own[made] = own
		}
	} else if k, _ := l.kindOf(t); k == record {
		more = l.moreFilled(made, t, own)
		for i, v := range more {
			more[i] = l.ownLengths(v)
		}
	} else {
		more = l.moreValues(made, t, own)
	}
	if len(more) > 0 {
		l.receivers.tried[l.supplierName(call)] = true
	}
	return more
}

// oneOf gives own, or in a step of its own any of it and the values moreOf
// gives, for what a new object, cell or element holds.
func (l *lowerer) oneOf(call *ast.CallExpr, made madeUp, t types.Type, own string) string {
	more := l.moreOf(call, made, t, own)
	if len(more) == 0 {
		return own
	}
	// Each has durations of its own, which what is kept here names from now on.
	own = l.ownLengths(own)
	key := l.local("made", t)
	values := "{" + strings.Join(append([]string{own}, more...), ", ") + "}"
	if l.giving.chosen != "" {
		// No object is made where the call gives nil.
		values = tla.If(l.giving.chosen, values, "{"+l.zero(t)+"}")
	}
	l.emit(call.Pos(), tla.Choices(l.next(), "made", values, write(key)+" = made"))
	return read(key)
}

// Tries names the calls whose results take values from the code, for a message.
func (p *Program) Tries() string { return strings.Join(slices.Sorted(maps.Keys(p.tried)), ", ") }
