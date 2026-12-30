package tla

import (
	"slices"
	"strconv"
	"strings"
)

// A program counter either names one instruction or branches on the old state.
type Jump struct {
	Target int
	Cond   string
	ElsePC int
}

// ParseJump accepts a literal destination or a branch with two literal
// destinations. Unknown targets must stay in the general evaluator.
func ParseJump(text string) (Jump, bool) {
	if len(text) > 0 && text[0] >= '0' && text[0] <= '9' {
		pc, err := strconv.Atoi(text)
		return Jump{Target: pc}, err == nil
	}
	if !strings.HasPrefix(text, "IF ") {
		return Jump{}, false
	}
	cond, yes, no, ok := SplitIf(text)
	if !ok || cond == "" {
		return Jump{}, false
	}
	a, okA := destination(yes)
	b, okB := destination(no)
	return Jump{Target: a, Cond: cond, ElsePC: b}, okA && okB
}

func destination(text string) (int, bool) {
	if text == "" || text[0] < '0' || text[0] > '9' {
		return 0, false
	}
	pc, err := strconv.Atoi(text)
	return pc, err == nil
}

// AppendSuccessors adds the possible next program counters to dst.
// An unreadable jump makes the entire result unknown.
func AppendSuccessors(dst []int, text string) ([]int, bool) {
	for {
		i := Index(text, pcWrite)
		if i < 0 {
			return dst, true
		}
		text = text[i+len(pcWrite):]
		j, ok := ParseJump(ClauseValue(text))
		if !ok {
			return nil, false
		}
		dst = append(dst, j.Target)
		if j.Cond != "" {
			dst = append(dst, j.ElsePC)
		}
	}
}

// Cycles returns a slice indexed by 1-based pc reporting whether instruction
// pc can reach itself in one or more CFG transitions (i.e. can execute more
// than once in a single run). When any instruction's successors
// cannot be parsed statically, every instruction is treated as cyclic.
func Cycles(n int, instruction func(pc int) string) []bool {
	cyclic := make([]bool, n+1)
	// Tarjan's algorithm. While a component is open, its nodes keep
	// their order on the stack. Reuse their positions once it closes.
	// Zero means unvisited and -1 means finished.
	position := make([]int, n+1)
	var stack []int
	var visit func(int) int
	visit = func(v int) int {
		stack = append(stack, v)
		position[v] = len(stack)
		low := position[v]
		edges, ok := AppendSuccessors(make([]int, 0, 2), instruction(v))
		if !ok {
			return 0 // unknown jump
		}
		for _, w := range edges {
			if w < 1 || w > n {
				continue
			}
			switch position[w] {
			case -1:
				continue
			case 0:
				low = min(low, visit(w))
				if low == 0 {
					return 0
				}
			default:
				low = min(low, position[w])
			}
		}
		if low == position[v] {
			component := stack[low-1:]
			cycle := len(component) > 1 || slices.Contains(edges, v)
			for _, w := range component {
				position[w] = -1
				cyclic[w] = cycle
			}
			stack = stack[:low-1]
		}
		return low
	}
	for pc := 1; pc <= n; pc++ {
		if position[pc] == 0 && visit(pc) == 0 {
			for i := 1; i <= n; i++ {
				cyclic[i] = true
			}
			break
		}
	}
	return cyclic
}
