package extract

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// A direct action puts variables that no branch changes in a single
// UNCHANGED clause. If any branch changes a variable, every other branch
// must give its next value or say that it stays unchanged.
func (c *directCompiler) render(guard string, bindings [][2]string, body directAction) string {
	var out strings.Builder
	out.Grow(256)
	out.WriteString("goPC[" + c.actorQ + "] = " + strconv.Itoa(c.startPC) + ` /\ goFatal = "" /\ goStop = ""`)
	and := "\n  /\\ "
	if len(bindings) > 0 {
		out.WriteString(and)
		writeLets(&out, bindings)
		and = "\n     /\\ "
	}
	if guard != "" {
		out.WriteString(and + guard)
	}
	out.WriteString(and)
	body(*c, &out)
	out.WriteString("\n  /\\ UNCHANGED <<")
	sep := ""
	for i, name := range variables {
		if !c.changed[i] {
			out.WriteString(sep)
			out.WriteString(name)
			sep = ", "
		}
	}
	out.WriteString(">>")
	return out.String()
}

func writeLets(out *strings.Builder, bindings [][2]string) {
	out.WriteString("LET")
	for _, b := range bindings {
		out.WriteByte(' ')
		out.WriteString(b[0])
		out.WriteString(" == ")
		out.WriteString(b[1])
	}
	out.WriteString(" IN")
}

func (x directLeaf) render(c directCompiler, out *strings.Builder) {
	if c.changed == [len(variables)]bool{} {
		out.WriteString("TRUE")
		return
	}
	next := [len(variables)]string{fatalVar: x.fatal, stopVar: x.stop}
	if len(x.heapClauses) != 0 {
		next[heapVar] = heapUpdate(x.heapExpr, x.heapClauses)
	} else if x.heapExpr != "goHeap" {
		next[heapVar] = x.heapExpr
	}
	if x.pc != c.startPC {
		next[pcVar] = "[goPC EXCEPT ![" + c.actorQ + "] = " + strconv.Itoa(x.pc) + "]"
	}
	if c.changed[localsVar] {
		if clauses := c.localClauses(x.reset, x.updates, x.pc); len(clauses) != 0 {
			next[localsVar] = "[goLocals EXCEPT " + strings.Join(clauses, ", ") + "]"
		}
	}
	out.WriteByte('(')
	sep := ""
	for i, name := range variables {
		if !c.changed[i] {
			continue
		}
		out.WriteString(sep)
		if next[i] == "" {
			out.WriteString("UNCHANGED ")
			out.WriteString(name)
		} else {
			out.WriteString(name)
			out.WriteString("' = ")
			out.WriteString(next[i])
		}
		sep = " /\\ "
	}
	out.WriteByte(')')
}

func (c *directCompiler) localClauses(reset bool, updates []localWrite, pc int) []string {
	actor := "![" + c.actorQ + "]"
	if reset {
		if c.lay.nested {
			return []string{actor + " = <<>>"}
		}
		return []string{fmt.Sprintf("%s = GoLocals%d", actor, c.lay.r.index)}
	}
	if c.lay.nested {
		return c.nestedLocalClauses(updates, pc)
	}
	slices.SortFunc(updates, func(a, b localWrite) int { return strings.Compare(a.key, b.key) })
	clauses := make([]string, 0, len(updates))
	for _, u := range updates {
		clauses = append(clauses, actor+flatIndex(u.key)+" = "+u.val)
	}
	return clauses
}

func (c *directCompiler) nestedLocalClauses(updates []localWrite, pc int) []string {
	// Group dirty updates by frame ID.
	type idxVal struct {
		idx int
		val string
	}
	byFrame := map[int][]idxVal{}
	for _, u := range updates {
		loc := c.lay.slotOf[u.key]
		byFrame[loc.frame.id] = append(byFrame[loc.frame.id], idxVal{idx: loc.index, val: u.val})
	}
	before, after := c.lay.stack(c.startPC), c.lay.stack(pc)
	var clauses []string
	for d := 1; d <= c.lay.maxDepth; d++ {
		was, now := before[d], after[d]
		ups := byFrame[now]
		slices.SortFunc(ups, func(a, b idxVal) int { return a.idx - b.idx })
		switch {
		case was == 0 && now == 0:
			continue
		case was != 0 && now == 0:
			clauses = append(clauses, fmt.Sprintf("![%s][%d] = <<>>", c.actorQ, d))
		case now != 0 && was != now:
			var inits []string
			for _, iv := range ups {
				inits = append(inits, fmt.Sprintf("![%d] = %s", iv.idx, iv.val))
			}
			clauses = append(clauses, fmt.Sprintf("![%s][%d] = %s", c.actorQ, d, c.lay.r.frameValue(now, inits)))
		default: // was == now != 0
			for _, iv := range ups {
				clauses = append(clauses, "!["+c.actorQ+"]"+nestedIndex(d, iv.idx)+" = "+iv.val)
			}
		}
	}
	return clauses
}
