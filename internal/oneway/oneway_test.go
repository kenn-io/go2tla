package oneway

import (
	"fmt"
	"go/token"
	"slices"
	"strings"
	"testing"
)

func at(line int) token.Position {
	return token.Position{Filename: "shelf.go", Offset: 10 * line, Line: line, Column: 5}
}

func marked(conditions ...Condition) *Marks {
	m := &Marks{}
	for _, c := range conditions {
		m.Of(c, false, "TRUE")
	}
	return m
}

// printed is the answer that leaves the registers unset, counted from 0.
func printed(unset ...int) string {
	var set []string
	for _, n := range unset {
		set = append(set, fmt.Sprint(first+n))
	}
	return `<<"GoOneWay", {` + strings.Join(set, ", ") + "}>>\n" + `{"status":"ok"}`
}

func TestEachWayAConditionCanGo(t *testing.T) {
	m := marked(Condition{at(1), "both", Plain}, Condition{at(2), "no", Plain}, Condition{at(3), "yes", Plain}, Condition{at(4), "skipped", Plain})
	r := m.Read([]byte(printed(2, 5, 6, 7)))
	want := []string{"shelf.go:2:5  no  is never true", "shelf.go:3:5  yes  is never false"}
	if !slices.Equal(r.OneWay, want) || !slices.Equal(r.Never, []string{"shelf.go:4:5"}) || r.Unread {
		t.Errorf("got %+v", r)
	}
}

// Two callers run one condition, and each goes another way.
func TestAConditionCountsForAllItsCallers(t *testing.T) {
	c := Condition{at(1), "n > 0", Plain}
	if r := marked(c, c).Read([]byte(printed(1, 2))); r.String() != "" {
		t.Errorf("want nothing to say, got %v", r)
	}
	if r := marked(c, c).Read([]byte(printed(1, 3))); len(r.OneWay) != 1 {
		t.Errorf("want one line for the two callers, got %v", r)
	}
}

func TestWhatSetupAloneRunsIsLeftOut(t *testing.T) {
	c := Condition{at(1), "size <= 0", Plain}
	m := &Marks{}
	m.Of(c, true, "TRUE")
	if r := m.Read([]byte(printed(0))); r.String() != "" {
		t.Errorf("want nothing to say, got %v", r)
	}
	m.Of(c, false, "TRUE")
	if r := m.Read([]byte(printed(0, 2))); len(r.OneWay) != 1 {
		t.Errorf("want the condition a caller runs too, got %v", r)
	}
	if r := m.Read([]byte(printed(0, 3))); r.String() != "" {
		t.Errorf("Setup went the other way, got %v", r)
	}
}

// Only an error that never came is left out, and the count says so.
func TestErrorsAndConstantCasesAreCounted(t *testing.T) {
	m := marked(Condition{at(1), "err != nil", ErrNotNil}, Condition{at(2), "err == nil", ErrIsNil}, Condition{at(3), "s == open", ConstantCase},
		Condition{at(4), "err != nil", ErrNotNil}, Condition{at(5), "err == nil", ErrIsNil})
	r := m.Read([]byte(printed(0, 3, 4, 7, 8)))
	if r.Errors != 2 || r.Cases != 1 || len(r.Never) != 0 {
		t.Errorf("got %+v", r)
	}
	if want := []string{"shelf.go:4:5  err != nil  is never false", "shelf.go:5:5  err == nil  is never true"}; !slices.Equal(r.OneWay, want) {
		t.Errorf("an error that always comes has to be listed, got %q", r.OneWay)
	}
	if text := r.String(); !strings.HasSuffix(text, "\n  not listed: 2 comparisons of an error with nil that never saw an error, 1 constant case of a switch") {
		t.Errorf("got %s", text)
	}
}

// The checker breaks a long set over lines and prints a full range as a..b.
func TestTheFormsOfTheAnswer(t *testing.T) {
	var many []Condition
	for line := range 20 {
		many = append(many, Condition{at(line + 1), "c", Plain})
	}
	m := marked(many...)
	var set []string
	for n := range 20 {
		set = append(set, fmt.Sprint(first+2*n))
	}
	wrapped := "<< \"GoOneWay\",\n   { " + strings.Join(set[:12], ",\n     ") + ",\n     " + strings.Join(set[12:], ", ") + " } >>\n{}"
	if r := m.Read([]byte(wrapped)); len(r.OneWay) != 20 {
		t.Errorf("a wrapped set: got %+v", r)
	}
	if r := m.Read(fmt.Appendf(nil, "<<\"GoOneWay\", %d..%d>>\n{}", first, first+39)); len(r.Never) != 20 {
		t.Errorf("a full range: got %+v", r)
	}
	if r := m.Read([]byte(`<<"GoOneWay", {}>>`)); r.String() != "" {
		t.Errorf("an empty set: got %+v", r)
	}
}

func TestAnAnswerThatCannotBeReadIsSaid(t *testing.T) {
	m := marked(Condition{at(1), "c", Plain})
	for name, out := range map[string]string{
		"missing":       `{"status":"ok"}`,
		"cut off":       fmt.Sprintf("<<\"GoOneWay\", {%d, ", first),
		"not a number":  `<<"GoOneWay", {TRUE}>>`,
		"no such mark":  `<<"GoOneWay", {5}>>`,
		"another range": fmt.Sprintf("<<\"GoOneWay\", %d..%d>>", first, first+7),
		"given twice":   printed(0) + printed(1),
		"gap":           fmt.Sprintf("<<\"GoOneWay\", {%d, , %d}>>", first, first+1),
	} {
		if r := m.Read([]byte(out)); !r.Unread || !strings.Contains(r.String(), "missing or cannot be read") {
			t.Errorf("%s: got %+v", name, r)
		}
	}
	if r := (&Marks{}).Read(nil); r.String() != "" {
		t.Errorf("no condition to ask about: got %v", r)
	}
}
