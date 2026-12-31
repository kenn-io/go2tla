package engine

import (
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"go.kenn.io/go2tla/internal/extract"
)

// question asks whether reading a, or 1970 where a is -1, is less than
// distance after reading b, or gives the sign of a less b less distance.
type question struct {
	a, b, distance int
	sign           bool
}

// The model keeps bounds on the distance between clock readings in place of
// the readings. For random questions about three or four readings, the
// answers it can give together must be the answers some clock gives, no more
// and no fewer. Every clock is tried: the questions are about distances of a
// few nanoseconds, so readings in a short range cover them.
func TestTheModelsClockAnswersAsSomeClockDoes(t *testing.T) {
	random := rand.New(rand.NewPCG(3, 4))
	const programs, questions, most = 400, 4, 2
	var defs, agrees, wrong []string
	branching, unordered := 0, 0
	for n := range programs {
		mono := n%2 == 0
		readings := 3 + random.IntN(2)
		// before lists, for each reading, the ones known to come before it.
		// Another caller's may not be.
		before := make([][]int, readings)
		clock, built := "mono", "<<>>"
		if !mono {
			clock = "wall"
		}
		node := func(i int) string {
			if i < 0 {
				return "GoYearOne"
			}
			return fmt.Sprintf(`<<"A", %d, %q>>`, i+1, clock)
		}
		for i := range readings {
			var names []string
			for j := range i {
				if mono && random.IntN(3) > 0 {
					before[i] = append(before[i], j)
					names = append(names, node(j))
				} else {
					unordered++
				}
			}
			if mono {
				built = fmt.Sprintf("GoClockAfter(%s, %s, {%s})", built, node(i), strings.Join(names, ", "))
			}
		}
		asked := make([]question, questions)
		var texts []string
		for i := range asked {
			q := question{a: random.IntN(readings), b: random.IntN(readings), distance: random.IntN(2*most+1) - most, sign: random.IntN(3) == 0}
			at := q.distance
			offset := fmt.Sprintf("<<%d, %d, %d>>", floor(at, 86400e9), floor(at, 1e9)-86400*floor(at, 86400e9), at-1e9*floor(at, 1e9))
			if !mono && random.IntN(3) == 0 {
				// How long after 1970, itself a time the program computes.
				q.b = -1
				offset = fmt.Sprintf("GoSpanAdd(<<719162, 0, 0>>, %s)", offset)
			}
			asked[i] = q
			operator := "GoClockLess"
			if q.sign {
				operator = "GoClockSign"
			}
			texts = append(texts, fmt.Sprintf("[] i = %d -> %s(c, %s, %s, %s)", i+1, operator, node(q.a), node(q.b), offset))
		}
		answers := map[string]bool{}
		at := make([]int, readings)
		var try func(i int)
		try = func(i int) {
			if i < readings {
				for at[i] = 0; at[i] <= most*questions+1; at[i]++ {
					if !slices.ContainsFunc(before[i], func(j int) bool { return at[j] > at[i] }) {
						try(i + 1)
					}
				}
				return
			}
			var given []string
			for _, q := range asked {
				from := 0
				if q.b >= 0 {
					from = at[q.b]
				}
				rest := at[q.a] - from - q.distance
				switch {
				case !q.sign:
					given = append(given, strings.ToUpper(fmt.Sprint(rest < 0)))
				case rest < 0:
					given = append(given, "-1")
				case rest > 0:
					given = append(given, "1")
				default:
					given = append(given, "0")
				}
			}
			answers["<<"+strings.Join(given, ", ")+">>"] = true
		}
		try(0)
		if len(answers) > 1 {
			branching++
		}
		ask := fmt.Sprintf("Ask%d", n)
		defs = append(defs, fmt.Sprintf("%s(c, i) == CASE FALSE -> {} %s\nRECURSIVE Run%d(_, _)\nRun%d(c, i) == IF i > %d THEN {<<>>} ELSE UNION {{<<o.v>> \\o rest : rest \\in Run%d(o.c, i + 1)} : o \\in %s(c, i)}",
			ask, strings.Join(texts, " "), n, n, questions, n, ask))
		want := slices.Sorted(maps.Keys(answers))
		agrees = append(agrees, fmt.Sprintf("/\\ Run%d(%s, 1) = {%s}", n, built, strings.Join(want, ", ")))
		wrong = append(wrong, fmt.Sprintf("/\\ Run%d(%s, 1) = {%s}", n, built, strings.Join(want[1:], ", ")))
	}
	if branching < programs/2 || unordered < programs/2 {
		t.Fatalf("%d of %d programs have more than one answer, and %d readings are unordered: too few to test the bounds", branching, programs, unordered)
	}
	check := func(rows []string) verdict {
		return arithmeticVerdict(t, "GoClocks", "---- MODULE GoClocks ----\nEXTENDS Integers, Sequences, FiniteSets, TLC\nVARIABLE held\n"+extract.Spans+extract.Times+
			strings.Join(defs, "\n")+"\nAgrees ==\n  "+strings.Join(rows, "\n  ")+"\nInit == held = 0\nNext == held' = held\n====\n")
	}
	started := time.Now()
	if got := check(agrees); got.Status != "ok" || !got.clean || got.Distinct != 1 {
		t.Errorf("the model's clock gives other answers than Go's clocks do: %s %s", got.Status, got.Message)
	}
	t.Logf("%d programs in %s, %d with more than one answer", programs, time.Since(started), branching)
	// The control leaves out one set of answers a clock gives.
	if got := check(wrong[:1]); got.Status != "invariant-init" || got.Name != "Agrees" {
		t.Errorf("want a missing answer to break the rule, got %s %s %s", got.Status, got.Name, got.Message)
	}
}

func floor(a, b int) int {
	q := a / b
	if a%b < 0 {
		q--
	}
	return q
}
