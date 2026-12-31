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
		m.Of(c, Behind{}, false, "TRUE")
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
	want := []string{"shelf.go:2:5  no  is never true", "shelf.go:3:5  yes  is never false", "shelf.go:4:5  skipped  is never evaluated"}
	if !slices.Equal(r.Conditions, want) || r.Unread {
		t.Errorf("got %+v", r)
	}
}

// Two callers run one condition, and each goes another way.
func TestAConditionCountsForAllItsCallers(t *testing.T) {
	c := Condition{at(1), "n > 0", Plain}
	if r := marked(c, c).Read([]byte(printed(1, 2))); r.Text("") != "" {
		t.Errorf("want nothing to say, got %v", r)
	}
	if r := marked(c, c).Read([]byte(printed(1, 3))); len(r.Conditions) != 1 {
		t.Errorf("want one line for the two callers, got %v", r)
	}
}

func TestWhatSetupAloneRunsIsLeftOut(t *testing.T) {
	c := Condition{at(1), "size <= 0", Plain}
	m := &Marks{}
	m.Of(c, Behind{}, true, "TRUE")
	if r := m.Read([]byte(printed(0))); r.Text("") != "" {
		t.Errorf("want nothing to say, got %v", r)
	}
	m.Of(c, Behind{}, false, "TRUE")
	if r := m.Read([]byte(printed(0, 2))); len(r.Conditions) != 1 {
		t.Errorf("want the condition a caller runs too, got %v", r)
	}
	if r := m.Read([]byte(printed(0, 3))); r.Text("") != "" {
		t.Errorf("Setup went the other way, got %v", r)
	}
}

// Only an error that never came is left out, and the count says so.
func TestErrorsAndConstantCasesAreCounted(t *testing.T) {
	m := marked(Condition{at(1), "err != nil", ErrNotNil}, Condition{at(2), "err == nil", ErrIsNil}, Condition{at(3), "s == open", ConstantCase},
		Condition{at(4), "err != nil", ErrNotNil}, Condition{at(5), "err == nil", ErrIsNil})
	r := m.Read([]byte(printed(0, 3, 4, 7, 8)))
	if r.Errors != 2 || r.Cases != 1 {
		t.Errorf("got %+v", r)
	}
	if want := []string{"shelf.go:5:5  err == nil  is never true", "shelf.go:4:5  err != nil  is never false"}; !slices.Equal(r.Conditions, want) {
		t.Errorf("an error that always comes has to be listed, got %q", r.Conditions)
	}
	if text := r.Text("ask for all"); !strings.HasSuffix(text, "\n  not listed (ask for all): 2 comparisons of an error with nil that never saw an error, 1 constant case of a switch") {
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
	if r := m.Read([]byte(wrapped)); len(r.Conditions) != 20 {
		t.Errorf("a wrapped set: got %+v", r)
	}
	if r := m.Read(fmt.Appendf(nil, "<<\"GoOneWay\", %d..%d>>\n{}", first, first+39)); len(r.Conditions) != 20 || !strings.HasSuffix(r.Conditions[0], "is never evaluated") {
		t.Errorf("a full range: got %+v", r)
	}
	if r := m.Read([]byte(`<<"GoOneWay", {}>>`)); r.Text("") != "" {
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
		if r := m.Read([]byte(out)); !r.Unread || !strings.Contains(r.Text(""), "missing or cannot be read") {
			t.Errorf("%s: got %+v", name, r)
		}
	}
	if r := (&Marks{}).Read(nil); r.Text("") != "" {
		t.Errorf("no condition to ask about: got %v", r)
	}
}

func TestTheListIsCut(t *testing.T) {
	r := Report{Rules: []Untested{{"n  is 0", []string{"R  a", "R  b"}}}, Errors: 1}
	for n := range 12 {
		r.Conditions = append(r.Conditions, fmt.Sprintf("line %d", n))
	}
	short := r.Text("ask for all")
	if !strings.Contains(short, "\n  line 9\n  and 2 more: ask for all\n  not listed (ask for all): 1 comparison") || strings.Contains(short, "line 10") {
		t.Errorf("want two rules and ten conditions, got %s", short)
	}
	if long := r.Text(""); !strings.Contains(long, "line 11") || strings.Contains(long, "more") {
		t.Errorf("want all, got %s", long)
	}
	// The places count, and a cause whose places are all cut goes with them.
	rules := Report{Rules: []Untested{{"n  is 0", slices.Repeat([]string{"R  a"}, Most-1)}, {"m  is 0", []string{"R  b", "R  c"}}, {"k  is 0", []string{"R  d"}}}}
	if text := rules.Text("ask for all"); !strings.HasSuffix(text, "\n  m  is 0\n    R  b\n  and 2 more: ask for all") || strings.Contains(text, "one way") {
		t.Errorf("want the places that were cut under the rules, got %s", text)
	}
	if text := rules.Text(""); !strings.HasSuffix(text, "\n    R  c\n  k  is 0\n    R  d") {
		t.Errorf("want every place, got %s", text)
	}
	r.Conditions = r.Conditions[:Most]
	if whole := r.Text("ask for all"); strings.Contains(whole, "more") {
		t.Errorf("ten lines fit, got %s", whole)
	}
}
