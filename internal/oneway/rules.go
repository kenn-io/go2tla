package oneway

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Rule holds the marks of one rule, to tell which of its conditions the search
// never put to the test.
//
// The report goes by facts about values and not by the form of the rule. A
// value is fixed where each read of the rule gave the same one, and the code
// shows that no order of the callers gives another: nobody has code to set it,
// or the code moves a count and restores it before the rule can see it. All
// that is said is about one place of a condition in the rule. Another place may
// read the same value and get another one:
//
//   - It read fixed values only.
//   - The rule never came to it, since the condition before it read fixed
//     values only, or since a loop had no object.
//
// A guard that went both ways hides states and objects from what is behind it. A
// count may move there, and an object may have another value, so those are left
// out.
//
// Anything else may be what the rule is about. In sold > cap && open the first
// condition is what a lock prevents, so that it never holds is a pass and no
// gap. A line that is not true teaches a reader to skip the list, so the
// report is silent where it is in doubt.
type Rule struct {
	name    string
	marks   *Marks
	parts   []part
	guards  []guard
	watches []watch
}

// part is a condition of a rule that has a mark.
type part struct {
	Condition
	register int // of its first way
	// fails is set for one where one answer makes the rule return false.
	fails bool
	// reads holds the watches of the values it reads, NotFollowed or LoopObject.
	reads []int
	// room tells how far a comparison of integers is from its other answer.
	room *Room
	// operands are the parts of one that has several.
	operands []int
	// unsure is set for one behind a loop or an if that may have ended the rule.
	unsure bool
	// moved is set for one that the checker reads in another place than Go. Its
	// mark says nothing of what Go would do, so it has none.
	moved bool
}

// What a condition may read beside a value with a watch.
const (
	// NotFollowed is a value of which the log knows nothing.
	NotFollowed = -1
	// LoopObject is the variable of a loop, which is each object in turn.
	LoopObject = -2
)

// standing is what the log knows of a value. That it has no note of a change is
// not known to stay: a line may rest on stays, and never on unknown.
type standing int

const (
	unknown standing = iota
	stays
	changes
)

// Room is a comparison that is true for as long as Low is less than High, by
// Least or more. Equal is set for one with == or !=, which has none.
type Room struct {
	Low, High Side
	Least     int
	Equal     bool
}

// Side is a number of a comparison: a constant, or the watch of what is read.
type Side struct {
	Constant bool
	Value    int // the constant, or the number of the watch
}

// guard is a part that keeps the rule from the parts in next for as long as it
// is never way.
type guard struct {
	part int
	way  bool
	next []int
	// skips is set for one that is a way past those parts, as the first operand
	// of n == 0 || n <= limit. Only there a count that is never seen above 0
	// says something: in n > 0 && open it is the state the rule forbids.
	skips bool
	// loop is set for a search over objects, whose part is true for each
	// object. The rule comes to it where the part before is through, or always
	// for a before of -1.
	loop    bool
	before  int
	through bool
	// picks is set for one that picks an object, as p == h.right, while h.right
	// is the same one. Any other one that went both ways hides states from the
	// parts in next.
	picks bool
}

// Rule adds a rule. It returns nil for marks that mark nothing.
func (m *Marks) Rule(name string) *Rule {
	if m == nil {
		return nil
	}
	r := &Rule{name: name, marks: m}
	m.rules = append(m.rules, r)
	return r
}

// Part adds a condition of the rule and returns its number. The ones Go
// evaluates on their own are added in the order of the source.
func (r *Rule) Part(c Condition) int {
	r.parts = append(r.parts, part{Condition: c, register: r.marks.next(mark{Condition: c, rule: true})})
	return len(r.parts) - 1
}

// Fails notes that one answer of a condition makes the rule return false.
func (r *Rule) Fails(n int) { r.parts[n].fails = true }

// Compares notes that a condition compares two integers.
func (r *Rule) Compares(n int, room Room) { r.parts[n].room = &room }

// Whole notes the operands of a part that has several.
func (r *Rule) Whole(n int, operands []int) { r.parts[n].operands = operands }

// Unsure notes conditions behind a statement that may have ended the rule.
func (r *Rule) Unsure(parts []int) {
	for _, n := range parts {
		r.parts[n].unsure = true
	}
}

// Reads notes the watches of what a condition reads, NotFollowed or LoopObject.
func (r *Rule) Reads(n int, watches []int) {
	for _, w := range watches {
		if !slices.Contains(r.parts[n].reads, w) {
			r.parts[n].reads = append(r.parts[n].reads, w)
		}
	}
}

// Moved notes conditions that the checker reads in another place than Go.
func (r *Rule) Moved(parts []int) {
	for _, n := range parts {
		r.parts[n].moved = true
	}
}

// Of is Marks.Of for a condition of the rule.
func (r *Rule) Of(n int, cond string) string { return record(r.parts[n].register, cond) }

// Guard notes that the rule comes to the parts in next only where the part n
// is way.
func (r *Rule) Guard(n int, way bool, next []int, skips, picks bool) {
	r.guards = append(r.guards, guard{part: n, way: way, next: next, skips: skips, picks: picks})
}

// Loop notes a search over objects that comes to the parts in next only with
// an object, for which the part n is true. The rule comes to the search where
// the part before is through, or always for a before of -1.
func (r *Rule) Loop(n, before int, through bool, next []int) {
	r.guards = append(r.guards, guard{part: n, way: true, next: next, loop: true, before: before, through: through})
}

// untested gives the causes that kept conditions of the rule from their test.
func (r *Rule) untested(open map[int]bool, known facts) []cause {
	was := func(n int, way bool) bool {
		if way {
			return !open[r.parts[n].register]
		}
		return !open[r.parts[n].register+1]
	}
	// value tells whether a value that was read was the same each time.
	value := func(w int) standing {
		switch {
		case w == LoopObject:
			return stays
		case w < 0 || open[r.watches[w].mark]:
			return unknown
		case open[r.watches[w].mark+1]:
			return stays
		}
		return changes
	}
	// same reports a part all of whose values are known to have stayed.
	var same func(n int) bool
	same = func(n int) bool {
		p := r.parts[n]
		if p.moved || len(p.reads)+len(p.operands) == 0 {
			return false
		}
		return !slices.ContainsFunc(p.reads, func(w int) bool { return value(w) != stays }) &&
			!slices.ContainsFunc(p.operands, func(o int) bool { return !same(o) })
	}
	// answer tells whether a condition gave the same answer each time. There is
	// no record of one that is moved, or whose operands a loop in a loop reads
	// one by one.
	answer := func(n int) standing {
		switch yes, no := was(n, true), was(n, false); {
		case r.parts[n].moved || !yes && !no:
			return unknown
		case yes && no:
			return changes
		}
		return stays
	}
	// hidden reports a part that may not have been read in every state, for what
	// the rule asked before it. The count or the loop may be another one there.
	var hidden func(n int) bool
	hidden = func(n int) bool {
		p := r.parts[n]
		if len(p.operands) > 0 && hidden(p.operands[0]) {
			return true
		}
		return p.unsure || slices.ContainsFunc(r.guards, func(g guard) bool {
			return !g.loop && !(g.picks && same(g.part)) && slices.Contains(g.next, n) && answer(g.part) != stays
		})
	}
	var causes []cause
	// add notes that the cause holds at a part, and that it kept the rule from
	// another one, or from none.
	add := func(c cause, at part, missing ...Condition) {
		for i := range causes {
			if p := &causes[i].places[0]; p.at == at.Condition && causes[i].key == c.key && causes[i].is == c.is && len(p.missing) > 0 && len(missing) > 0 {
				p.missing = append(p.missing, missing...)
				return
			}
		}
		c.places = []place{{rule: r.name, at: at.Condition, missing: missing}}
		causes = append(causes, c)
	}
	for n, p := range r.parts {
		if !p.fails {
			continue
		}
		if !p.moved && (was(n, true) || was(n, false)) {
			if c, counts, ok := r.fixed(p, hidden(n), open, known); ok && (!counts && c.zero || counts && !p.isEqual() && r.hasRoom(n, was, known)) {
				add(c, p)
			}
			continue
		}
		for _, g := range r.guards {
			if !slices.Contains(g.next, n) {
				continue
			}
			at := r.parts[g.part]
			if g.loop {
				if !was(g.part, true) && (g.before < 0 || answer(g.before) != unknown && was(g.before, g.through)) && !hidden(g.part) {
					text := at.Text + "  is empty wherever the rule reads it here"
					add(cause{key: text, text: text}, at, p.Condition)
					break
				}
				continue
			}
			if p.moved || answer(g.part) != stays || was(g.part, g.way) {
				continue
			}
			if c, counts, ok := r.fixed(at, hidden(g.part), open, known); ok && (!counts || g.skips && r.hasRoom(g.part, was, known)) {
				add(c, at, p.Condition)
				break
			}
		}
	}
	return causes
}

// fixed reports that a part read fixed values only, with the cause that says
// so. counts is set where one of them is a count the code writes. hidden is set
// for a part that may not have been read in every state, or for every object.
//
// A value is fixed where nothing the log did not see can differ. So no caller
// writes a field on the way to it, since that would lead to another object. And
// either it is one value for good, which nobody writes and which is not of a
// loop's object, or the part is not hidden.
func (r *Rule) fixed(p part, hidden bool, open map[int]bool, known facts) (c cause, counts, ok bool) {
	var moved, unset []watch
	// add leaves out a value the condition reads a second time.
	add := func(to []watch, w watch) []watch {
		if slices.ContainsFunc(to, func(o watch) bool { return o.Text == w.Text && known.first[o.mark] == known.first[w.mark] }) {
			return to
		}
		return append(to, w)
	}
	var at []string
	for _, i := range p.reads {
		if i < 0 {
			return cause{}, false, false
		}
		w := r.watches[i]
		if open[w.mark] {
			continue // the rule never came to it
		}
		if !open[w.mark+1] {
			return cause{}, false, false
		}
		written := func(f any) bool { return r.marks.written[f] }
		last := len(w.fields) - 1
		if w.Alias || slices.ContainsFunc(w.fields[:last], written) {
			return cause{}, false, false
		}
		wrote := false
		for k, m := range r.marks.all {
			if known.changed[[2]int{w.mark, first + 2*k}] {
				wrote = true
				if where := m.Pos.String(); !slices.Contains(at, where) {
					at = append(at, where)
				}
			}
		}
		switch {
		case !wrote && written(w.fields[last]) || hidden && (wrote || w.Loop):
			return cause{}, false, false
		case wrote:
			moved = add(moved, w)
		default:
			unset = add(unset, w)
		}
	}
	switch {
	case len(moved) > 0:
		return counted(moved, known, at), true, true
	case len(unset) > 0:
		return nobody(unset, known), false, true
	}
	return cause{}, false, false
}

func (p part) isEqual() bool { return p.room != nil && p.room.Equal }

// hasRoom reports that the answer of a part would be the same for a count one
// further too. At its edge it is put to the test each time it is read: the next
// step of the count gives the other answer. Two counts that both move may meet
// anywhere between them, so for those there is none.
func (r *Rule) hasRoom(n int, was func(n int, way bool) bool, known facts) bool {
	p := r.parts[n]
	if len(p.operands) > 0 {
		for _, o := range p.operands {
			counts := slices.ContainsFunc(r.parts[o].reads, func(w int) bool { return w == NotFollowed || w >= 0 && r.watches[w].counts })
			if read := was(o, true) || was(o, false); read && counts && !r.hasRoom(o, was, known) {
				return false
			}
		}
		return true
	}
	if p.room == nil {
		return false
	}
	if p.room.Equal {
		return true
	}
	value := func(s Side) (int, bool) {
		if s.Constant {
			return s.Value, true
		}
		if s.Value < 0 {
			return 0, false
		}
		n, err := strconv.Atoi(known.first[r.watches[s.Value].mark])
		return n, err == nil
	}
	low, ok1 := value(p.room.Low)
	high, ok2 := value(p.room.High)
	if !ok1 || !ok2 {
		return false
	}
	if r.moves(p.room.Low, known) && r.moves(p.room.High, known) {
		return false
	}
	if was(n, true) {
		return high-low-1 >= p.room.Least
	}
	return high-low+1 < p.room.Least
}

// moves reports a side that is a count the code writes.
func (r *Rule) moves(s Side, known facts) bool {
	if s.Constant || s.Value < 0 {
		return false
	}
	for i := range r.marks.all {
		if known.changed[[2]int{r.watches[s.Value].mark, first + 2*i}] {
			return true
		}
	}
	return false
}

// cause is why conditions were not put to the test, with the places in the
// rules where it holds.
type cause struct {
	key string
	// text says it of the places. is says what they read, where the places of
	// one cause may differ in that.
	text, is string
	// zero is set where nobody sets a value that is still 0 or false. Any other
	// one Setup chose, and a rule that tests it checks the choice.
	zero   bool
	places []place
}

// place is a condition or a loop of a rule at which the cause holds. missing
// holds the conditions the rule never came to from there, and none where the
// condition itself had only fixed values.
type place struct {
	rule, is string
	at       Condition
	missing  []Condition
}

func (p place) String() string {
	s := p.rule + "  " + p.at.Pos.String() + "  "
	if len(p.missing) == 0 {
		s += p.at.Text
	}
	for i, c := range p.missing {
		if i == 0 {
			s += "never came to  "
		} else {
			s += ", "
		}
		// A rule is in one file.
		s += fmt.Sprintf("%s (%d:%d)", c.Text, c.Pos.Line, c.Pos.Column)
	}
	if p.is != "" {
		s += ", where  " + p.is
	}
	return s
}

func counted(counts []watch, known facts, at []string) cause {
	return cause{
		key:  key(counts, known) + " " + strings.Join(at, " "),
		text: say(counts, known) + " wherever the rule reads " + them(counts) + " here, though the code writes " + them(counts) + " at  " + some(at),
	}
}

// unset is the key of every value nobody sets.
const unset = "nobody"

func nobody(all []watch, known facts) cause {
	is := say(all, known)
	return cause{
		zero: slices.ContainsFunc(all, func(w watch) bool { return slices.Contains([]string{"0", "false", "nil", `""`}, known.first[w.mark]) }),
		key:  unset, is: is, text: is + " wherever the rule reads " + them(all) + " here, and no caller sets " + them(all),
	}
}

// some gives the first places of a list, and how many more there are.
func some(at []string) string {
	if len(at) > 3 {
		return strings.Join(at[:3], ", ") + fmt.Sprintf(" and %d more", len(at)-3)
	}
	return strings.Join(at, ", ")
}

// Untested is a cause that kept conditions of rules from their test, with a
// line for each place in a rule. It says nothing of any other place.
type Untested struct {
	Cause  string
	Places []string
}

// untestedBy puts the places of one cause together, and the causes in the order
// of the rules. What nobody sets comes last: it often belongs to a set of rules
// that several checks share, where a count that never moves is mostly a gap.
func untestedBy(causes []cause) []Untested {
	var groups [][]cause
	for _, c := range causes {
		i := slices.IndexFunc(groups, func(g []cause) bool { return g[0].key == c.key })
		if i < 0 {
			groups = append(groups, nil)
			i = len(groups) - 1
		}
		groups[i] = append(groups[i], c)
	}
	slices.SortStableFunc(groups, func(a, b []cause) int { return btoi(a[0].key == unset) - btoi(b[0].key == unset) })
	var out []Untested
	for _, g := range groups {
		// Values nobody sets are together where they are of several rules, and
		// otherwise each has a cause of its own.
		var same []cause
		rules := map[string]bool{}
		all := cause{text: "what these read never changed, and no caller sets it"}
		for _, c := range g {
			i := slices.IndexFunc(same, func(s cause) bool { return s.is == c.is })
			if i < 0 {
				same = append(same, c)
			} else {
				same[i].places = slices.Concat(same[i].places, c.places)
			}
			for _, p := range c.places {
				rules[p.rule] = true
				p.is = c.is
				all.places = append(all.places, p)
			}
		}
		if len(same) > 1 && len(rules) > 1 {
			same = []cause{all}
		}
		for _, c := range same {
			u := Untested{Cause: c.text}
			for _, p := range c.places {
				u.Places = append(u.Places, p.String())
			}
			out = append(out, u)
		}
	}
	return out
}
