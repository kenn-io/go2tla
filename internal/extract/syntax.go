package extract

import (
	"iter"
	"strconv"
	"strings"

	"go.kenn.io/go2tla/internal/tla"
)

// An unrendered tail call has exactly one target. Otherwise collect
// the GoFrom calls in the expression, including both arms of a branch.
func (s fusedStep) calls(prefix string) iter.Seq2[int, error] {
	return operatorRefs(s.text, prefix, s.nextPC)
}

func operatorRefs(text, prefix string, tail int) iter.Seq2[int, error] {
	return func(yield func(int, error) bool) {
		if tail != 0 {
			yield(tail, nil)
			return
		}
		for remaining := text; ; {
			at := tla.Index(remaining, prefix)
			if at < 0 {
				return
			}
			rest := remaining[at+len(prefix):]
			n := 0
			for n < len(rest) && rest[n] >= '0' && rest[n] <= '9' {
				n++
			}
			if !yield(strconv.Atoi(rest[:n])) {
				return
			}
			remaining = rest[n:]
		}
	}
}

func (f *routineFlow) markFrames(text string) {
	for n, err := range operatorRefs(text, f.lay.r.framePrefix(), 0) {
		if err == nil {
			f.frames[n] = true
		}
	}
}

// edits applies non-overlapping replacements in source order. Most expressions
// survive a pass unchanged, in which case there is no buffer to allocate.
type edits struct {
	text  string
	start int
	out   strings.Builder
}

func (e *edits) replace(from, to int, value string) {
	e.out.WriteString(e.text[e.start:from])
	e.out.WriteString(value)
	e.start = to
}

func (e *edits) result() string {
	if e.start == 0 {
		return e.text
	}
	e.out.WriteString(e.text[e.start:])
	return e.out.String()
}

func matchTwoArgCall(text, name string) (string, bool) {
	prefix := name + "(s, "
	if !strings.HasPrefix(text, prefix) || !strings.HasSuffix(text, ")") {
		return "", false
	}
	if tla.Closing(text, len(name)) != len(text)-1 {
		return "", false
	}
	return strings.TrimSpace(text[len(prefix) : len(text)-1]), true
}
