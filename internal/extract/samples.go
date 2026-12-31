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
	if l.receivers == nil {
		return nil
	}
	d, ok := l.receivers.demands[made]
	k, _ := l.kindOf(t)
	if !ok || k != integer && k != text {
		return nil
	}
	var more []string
	if k == text {
		for _, text := range slices.Sorted(maps.Keys(d.texts)) {
			if value := quote(text); unkept(text) == "" && !slices.Contains(own, value) {
				more = append(more, value)
			}
		}
		return more
	}
	return numbersFor(d, t, own)
}

// numbersFor gives a number of the integer type t for each way the comparisons d
// can go that none of own takes.
func numbersFor(d demand, t types.Type, own []string) []string {
	var more []string
	least, most := bounds(t)
	tried := map[int64]bool{}
	for _, value := range own {
		if n, err := strconv.ParseInt(value, 10, 64); err == nil {
			tried[n] = true
		}
	}
	add := func(n int64) {
		if least <= n && n <= most && !pastChecker(constant.MakeInt64(n)) && !tried[n] {
			tried[n] = true
			more = append(more, number(n))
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

// maxFilled is how many further values of one struct the policy makes up.
const maxFilled = 64

// moreFilled gives further values of a struct type t the policy fills. Each
// field the code compares takes every value it needs, in every combination, and
// any other field the one filled gives it. Where those are more than maxFilled,
// the fields take their values together, and a branch that needs two fields to
// differ may be left out. zero says that the policy gives the zero struct too.
func (l *lowerer) moreFilled(call *ast.CallExpr, at int, t types.Type, zero bool) []string {
	if l.receivers == nil || len(l.receivers.demands) == 0 {
		return nil
	}
	choices := map[*types.Var][]string{}
	var compared []*types.Var
	for _, field := range l.madeFields(t) {
		made := madeUp{idOf(call), at, field}
		if _, ok := l.receivers.demands[made]; !ok || choices[field] != nil {
			continue
		}
		none := l.zero(field.Type())
		other, _ := nonzero(l.anyValues(field.Type()), none)
		own := []string{other, none}
		choices[field] = append(own, l.moreValues(made, field.Type(), own)...)
		compared = append(compared, field)
	}
	if len(compared) == 0 {
		return nil
	}
	if len(compared) == 1 && zero {
		choices[compared[0]] = slices.Delete(choices[compared[0]], 1, 2)
	}
	product, longest := 1, 0
	for _, field := range compared {
		product = min(product*len(choices[field]), maxFilled+2)
		longest = max(longest, len(choices[field]))
	}
	var out []string
	add := func(pick map[*types.Var]string) { out = append(out, l.filledWith(t, pick)) }
	pick := map[*types.Var]string{}
	if product > maxFilled+1 {
		for i := 1; i < longest; i++ {
			for _, field := range compared {
				pick[field] = choices[field][min(i, len(choices[field])-1)]
			}
			add(pick)
		}
		return out
	}
	var choose func(i int, own bool)
	choose = func(i int, own bool) {
		if i == len(compared) {
			if !own { // filled gives the one whose fields all take their first.
				add(pick)
			}
			return
		}
		for n, v := range choices[compared[i]] {
			pick[compared[i]] = v
			choose(i+1, own && n == 0)
		}
	}
	choose(0, true)
	return out
}

// filledWith writes the struct filled gives, with the values in pick.
func (l *lowerer) filledWith(t types.Type, pick map[*types.Var]string) string {
	return l.recordValue(t.Underlying().(*types.Struct), func(f *types.Var) string {
		if v, ok := pick[f.Origin()]; ok {
			return v
		}
		if k, _ := l.kindOf(f.Type()); k == record {
			return l.filledWith(f.Type(), pick)
		}
		value, _ := nonzero(l.anyValues(f.Type()), l.zero(f.Type()))
		return value
	})
}

// moreOf gives further values of the type t for what a call makes up at a place:
// a struct, a number or a text. own are the values the policy gives it there.
func (l *lowerer) moreOf(call *ast.CallExpr, at int, t types.Type, own ...string) []string {
	var more []string
	if k, _ := l.kindOf(t); k == record {
		more = l.moreFilled(call, at, t, slices.Contains(own, l.zero(t)))
		for i, v := range more {
			more[i] = l.ownLengths(v)
		}
	} else {
		more = l.moreValues(madeUp{call: idOf(call), at: at}, t, own)
	}
	if len(more) > 0 {
		l.receivers.tried[l.supplierName(call)] = true
	}
	return more
}

// oneOf gives own, or in a step of its own any of it and the values moreOf
// gives, for what a new object, cell or element holds.
func (l *lowerer) oneOf(call *ast.CallExpr, at int, t types.Type, own string) string {
	more := l.moreOf(call, at, t, own)
	if len(more) == 0 {
		return own
	}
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
