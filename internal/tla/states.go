package tla

import (
	"iter"
	"strings"
)

const (
	stateOpen  = "{[s EXCEPT "
	stateClose = "]}"
	pcWrite    = "!.pc = "
)

// If selects one of two expressions in the current state.
func If(cond, yes, no string) string {
	return "IF " + cond + " THEN " + yes + " ELSE " + no
}

// Transition gives the single successor reached by applying the writes
// simultaneously. Put the destination last so fusion can replace just the jump.
func Transition(to string, writes ...string) string {
	return successors(to, stateClose, writes)
}

// Choices produces one successor for each possible binding of name in domain.
func Choices(to, name, domain string, writes ...string) string {
	return successors(to, "] : "+name+" \\in "+domain+"}", writes)
}

func successors(to, suffix string, writes []string) string {
	if len(writes) == 0 || len(writes) == 1 && writes[0] == "" {
		return stateOpen + pcWrite + to + suffix
	}
	if len(writes) == 1 {
		return stateOpen + writes[0] + ", " + pcWrite + to + suffix
	}
	size := len(stateOpen+pcWrite) + len(to) + len(suffix)
	for _, w := range writes {
		size += len(w) + 2
	}
	var b strings.Builder
	b.Grow(size)
	b.WriteString(stateOpen)
	for _, w := range writes {
		b.WriteString(w)
		b.WriteString(", ")
	}
	b.WriteString(pcWrite)
	b.WriteString(to)
	b.WriteString(suffix)
	return b.String()
}

// JumpOnly recognizes a single unconditional jump with no other updates.
func JumpOnly(text string) (int, bool) {
	target, ok := strings.CutPrefix(text, stateOpen+pcWrite)
	if !ok {
		return 0, false
	}
	target, ok = strings.CutSuffix(target, stateClose)
	n, valid := destination(target)
	return n, ok && valid
}

// State locates one explicit successor. Clauses contains every update.
// When pc is last, Writes and PC separate the effects from the jump.
// Otherwise PC is empty and only the general evaluator can follow it.
type State struct {
	Start, End          int
	Clauses, Writes, PC string
}

// SingleState requires the entire expression to denote one explicit successor.
func SingleState(text string) (State, bool) {
	if !strings.HasPrefix(text, stateOpen) || !strings.HasSuffix(text, stateClose) {
		return State{}, false
	}
	s, ok := readState(text, 0)
	return s, ok && s.End == len(text)
}

// States visits explicit successors in source order. An unrecognized
// set (for example, a comprehension) needs the general evaluator.
func States(text string) iter.Seq2[State, bool] {
	return func(yield func(State, bool) bool) {
		for pos := 0; ; {
			offset := Index(text[pos:], stateOpen)
			if offset < 0 {
				return
			}
			state, ok := readState(text, pos+offset)
			if !yield(state, ok) {
				return
			}
			pos = state.End
		}
	}
}

// On failure consume just the opening so States can find later successors.
func readState(text string, start int) (State, bool) {
	s := State{Start: start, End: start + len(stateOpen)}
	body := text[s.End:]
	last := 0
	for i := range TopLevel(body) {
		switch body[i] {
		case ')', '}':
			return s, false
		case ',':
			if strings.HasPrefix(body[i:], ", ") {
				last = i + 2
			}
		case ']':
			if last == i || !strings.HasPrefix(body[i:], stateClose) {
				return s, false
			}
			s.End += i + len(stateClose)
			s.Clauses = body[:i]
			s.Writes = s.Clauses
			if pc, ok := strings.CutPrefix(body[last:i], pcWrite); ok {
				s.PC = pc
				s.Writes = strings.TrimSuffix(body[:last], ", ")
			}
			return s, true
		}
	}
	return s, false
}

// Update is one assignment in an EXCEPT. Its value sees the state
// before any assignment in the same EXCEPT takes effect.
type Update struct{ Target, Value string }

// Updates reads the assignments without splitting nested expressions.
// A malformed clause invalidates the entire update.
func Updates(text string) iter.Seq2[Update, bool] {
	return func(yield func(Update, bool) bool) {
		if text == "" {
			return
		}
		for clause := range Split(text, ", ") {
			target, value, ok := Cut(clause, " = ")
			update := Update{strings.TrimSpace(target), strings.TrimSpace(value)}
			ok = ok && update.Target != "" && update.Value != ""
			if !yield(update, ok) || !ok {
				return
			}
		}
	}
}

// WithPC adds the destination when the next inlined instruction reads s.pc.
func WithPC(writes, to string) string {
	if writes == "" {
		return pcWrite + to
	}
	return writes + ", " + pcWrite + to
}
