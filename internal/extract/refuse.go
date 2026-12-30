package extract

import (
	"cmp"
	"fmt"
	"go/token"
	"path/filepath"
	"slices"
	"strings"
)

// Refusal is one piece of code a scenario check cannot read.
type Refusal struct {
	Pos     token.Position
	Message string
}

// Refused lists everything that keeps a scenario from being read. A check
// that cannot follow some code says so and checks nothing, because a model
// that left the code out could pass where the program fails.
type Refused struct{ Items []Refusal }

func (r *Refused) Error() string {
	var b strings.Builder
	b.WriteString("modelcheck: the scenario cannot be read:")
	for _, item := range r.Items {
		fmt.Fprintf(&b, "\n  %s: %s", item.Pos, item.Message)
	}
	return b.String()
}

// position gives a place in the source, with its file named from the
// directory the check runs in when the file is under it, as a test names a
// file of its own package.
func (l *lowerer) position(pos token.Pos) token.Position {
	p := l.pkg.Fset.Position(pos)
	if rel, err := filepath.Rel(l.dir, p.Filename); l.dir != "" && filepath.IsAbs(p.Filename) && err == nil && filepath.IsLocal(rel) {
		p.Filename = rel
	}
	return p
}

// refuse records code the check cannot read. The walk goes on, so one run
// lists every refusal.
func (l *lowerer) refuse(pos token.Pos, format string, args ...any) {
	// Every refusal counts, also one that is listed already because another
	// caller runs the same code.
	l.refusals++
	// A statement refused as a whole says it once, not for each part.
	for _, extent := range l.whole {
		if pos > extent[0] && pos < extent[1] {
			return
		}
	}
	item := Refusal{Pos: l.position(pos), Message: fmt.Sprintf(format, args...)}
	// Two callers that run one function reach the same code twice.
	if !slices.Contains(l.refused, item) {
		l.refused = append(l.refused, item)
	}
}

// refusal returns the refusals in source order, or nil when there are none.
func (l *lowerer) refusal() error {
	if len(l.refused) == 0 {
		return nil
	}
	items := slices.Clone(l.refused)
	slices.SortStableFunc(items, func(a, b Refusal) int {
		return cmp.Or(strings.Compare(a.Pos.Filename, b.Pos.Filename), a.Pos.Offset-b.Pos.Offset)
	})
	return &Refused{Items: items}
}
