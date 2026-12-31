package steptext

import (
	"go/constant"
	"go/types"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"go.kenn.io/go2tla/internal/tla"
)

// This file keeps the text short: it leaves out what is zero, names constants,
// breaks long lines, and cuts the checker's own text.

// zero reports the zero value of a type, as a struct's text leaves it out.
func zero(n *node, t types.Type) bool {
	if t == nil || generic(t) {
		return false
	}
	switch typeName(t) {
	case "sync.Mutex":
		return n.text == `""`
	case "sync.RWMutex":
		f, ok := n.fields("w", "r")
		return ok && f[0].text == `""` && f[1].text == "0"
	case "sync.Once", "sync.WaitGroup":
		return n.text == "0"
	case "sync/atomic.Bool":
		return n.text == "FALSE"
	case "sync/atomic.Pointer":
		return n.text == `""`
	case "time.Duration":
		return n.text == "<<0, 0, 0>>"
	case "time.Time":
		f, ok := n.fields("at", "by")
		return ok && f[0].text == "<<0, 0, 0>>" && f[1].text == `<<"", 0, "wall">>`
	}
	if strings.HasPrefix(typeName(t), "sync/atomic.") {
		return n.text == "0"
	}
	if special(t) {
		return false
	}
	switch u := t.Underlying().(type) {
	case *types.Basic:
		switch info := u.Info(); {
		case info&types.IsBoolean != 0:
			return n.text == "FALSE"
		case info&types.IsInteger != 0:
			return n.text == "0"
		case info&types.IsString != 0:
			return n.text == `""`
		case info&types.IsFloat != 0:
			return n.text == `"0"`
		}
	case *types.Pointer, *types.Map, *types.Chan:
		return n.text == `""`
	case *types.Slice:
		f, ok := n.fields("a", "o", "n")
		return ok && f[0].text == `""` && f[1].text == "0" && f[2].text == "0"
	case *types.Interface:
		return n.text == `<<"", "">>`
	case *types.Signature:
		return n.text == `<<"">>`
	case *types.Array:
		return n.kind == tuple && int64(len(n.items)) == u.Len() &&
			!slices.ContainsFunc(n.items, func(item *node) bool { return !zero(item, u.Elem()) })
	case *types.Struct:
		if n.text == "<<>>" {
			return true
		}
		found := 0
		for f := range u.Fields() {
			if v, ok := n.at(f.Name()); ok {
				if found++; !zero(v, f.Type()) {
					return false
				}
			}
		}
		return found > 0 && found == len(n.keys)
	}
	return false
}

// differences counts the values with no parts in which two values differ.
func differences(a, b *node) int {
	if same(a, b) {
		return 0
	}
	if a.kind != b.kind || a.kind == leaf || len(a.items) != len(b.items) {
		return 1
	}
	count := 0
	for i, item := range b.items {
		old := a.items[i]
		if b.kind != tuple {
			var ok bool
			if old, ok = a.entry(b.keys[i]); !ok {
				return 1
			}
		}
		count += differences(old, item)
	}
	return count
}

// constant gives the name of the constant of a type that has a value, where
// the type's package has exactly one.
func constantName(t types.Type, value string) string {
	named, ok := types.Unalias(t).(*types.Named)
	if !ok || named.Obj().Pkg() == nil || named.Obj().Parent() != named.Obj().Pkg().Scope() {
		return ""
	}
	found, scope := "", named.Obj().Pkg().Scope()
	for _, name := range scope.Names() {
		c, ok := scope.Lookup(name).(*types.Const)
		if !ok || !types.Identical(c.Type(), t) || constant.ToInt(c.Val()).ExactString() != value {
			continue
		}
		if found != "" {
			return ""
		}
		found = name
	}
	return found
}

var importDirs = regexp.MustCompile(`([\w.~-]+/)+`)

// typeText names a type as code of the scenario's package does.
func (r *Reader) typeText(t types.Type) string {
	return importDirs.ReplaceAllString(r.p.FuncName(types.TypeString(t, nil)), "")
}

// checkers finds the notation of the checker, which is not Go's.
var checkers = regexp.MustCompile(`<<|\|->|:>|@@`)

// mostRaw is how much of the checker's text stands in for one value.
const mostRaw = 60

// raw gives the text of a value that has none in Go: the checker's, cut to
// one short line and marked. from is where the part to show begins.
func (r *Reader) raw(text string, from int) string { return clip(r.readable(text), from) }

func clip(text string, from int) string {
	if !checkers.MatchString(text) {
		return text
	}
	size := utf8.RuneCountInString(text)
	if size <= mostRaw {
		return "{checker: " + text + "}"
	}
	runes := []rune(text)
	from = max(0, min(from-10, size-mostRaw))
	cut := string(runes[from : from+mostRaw])
	if from > 0 {
		cut = "..." + cut
	}
	if from+mostRaw < size {
		cut += "..."
	}
	return "{checker: " + cut + ", " + strconv.Itoa(size) + " characters}"
}

// rawPair gives the texts of two values where they begin to differ.
func (r *Reader) rawPair(was, is string) (string, string) {
	if before, after := r.raw(was, 0), r.raw(is, 0); before != after {
		return before, after
	}
	a, b := []rune(r.readable(was)), []rune(r.readable(is))
	if slices.Equal(a, b) {
		a, b = []rune(was), []rune(is)
	}
	at := 0
	for at < min(len(a), len(b)) && a[at] == b[at] {
		at++
	}
	return clip(string(a), at), clip(string(b), at)
}

// width is where a line breaks, and further is what the rest is set in by.
const (
	width   = 110
	further = "    "
)

// wrap breaks a long line after commas, between its largest parts: in a call,
// between two arguments sooner than between two fields of one. A part that is
// longer than a line stays whole.
func wrap(line, indent string) string {
	var out strings.Builder
	room := width
	for utf8.RuneCountInString(line) > room {
		at, least, depth, size := 0, 0, 0, 0
		for i, last := 0, 0; i < len(line) && (at == 0 || size < room); i++ {
			switch line[i] {
			case '"':
				i = tla.SkipString(line, i)
			case '(', '[', '{':
				depth++
			case ')', ']', '}':
				depth--
			case ',':
				size, last = size+utf8.RuneCountInString(line[last:i+1]), i+1
				if (at == 0 || size <= room && depth <= least) && strings.HasPrefix(line[i:], ", ") {
					at, least = i+1, depth
				}
			}
		}
		if at == 0 {
			break
		}
		out.WriteString(line[:at] + "\n" + indent + further)
		line, room = line[at+1:], width-len(further)
	}
	return out.String() + line
}
