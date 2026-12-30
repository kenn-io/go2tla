// Package instrument rewrites Go source so that it reports to package probe
// what it does, for modelcheck.Conform.
//
// It splices text into the file at byte offsets and never prints the syntax
// tree. So every line keeps its number, and nothing changes but the probes.
// A probe is a call placed where Go's order of evaluation runs it just
// before or just after the node it reports on: it never moves an operand, a
// result or a deferred call.
package instrument

import (
	"cmp"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
)

// Kind says what a site is and so which probes it gets.
type Kind int

const (
	// Func is a function body: Enter first, and a deferred Leave.
	Func Kind = iota + 1
	// Call is a call the model follows: Call just before it.
	Call
	// Sync is a call on a sync value: Before and After around it.
	Sync
	// Run is a deferred call: Before just before it runs.
	Run
	// Cond is a condition: Cond around it.
	Cond
	// Turn is a body the code enters, a loop's or that of a case of a
	// switch or a select: Turn first.
	Turn
	// Ran is the function given to Once.Do: Ran around it.
	Ran
	// Kept is the value a switch is on. The switch keeps it in a variable,
	// as in switch kept := x; kept, for the probes of its cases to read.
	Kept
)

// Site is one node to put probes on.
type Site struct {
	ID   int
	Kind Kind
	// File is the source file as it is on disk, and Start and End the byte
	// offsets of the node in it.
	File       string
	Start, End int
	// Several says a Call or a Sync call has more or fewer results than
	// one, so no expression can wrap it.
	Several bool
	// Switch is, for a Turn on a case with several values, the ID of the
	// Kept site of its switch. The probe then says which value matched.
	Switch int
}

// insertion is text to splice in at an offset. Texts at one offset go in
// order of class, then of the two keys.
type insertion struct {
	offset, class, first, second int
	text                         string
}

const (
	// atBrace follows the opening brace of a body.
	atBrace = iota
	// beforeStatement is a statement of its own in front of another.
	beforeStatement
	// opening starts a call that wraps an expression. A wider wrap opens
	// first, and a condition's wrap opens before any other of the same
	// expression.
	opening
	// closing ends such a call. A narrower wrap closes first.
	closing
	// afterStatement is a statement of its own behind another.
	afterStatement
)

// Rewrite returns the new text of each file that has a site. alias and path
// name the import of package probe.
func Rewrite(sites []Site, alias, path string) (map[string][]byte, error) {
	byFile := map[string][]Site{}
	for _, s := range sites {
		byFile[s.File] = append(byFile[s.File], s)
	}
	out := map[string][]byte{}
	for file, sites := range byFile {
		text, err := rewrite(file, sites, alias, path)
		if err != nil {
			return nil, err
		}
		out[file] = text
	}
	return out, nil
}

func rewrite(path string, sites []Site, alias, probes string) ([]byte, error) {
	source, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, source, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	in := fset.File(file.FileStart)
	offset := func(p token.Pos) int { return in.Offset(p) }
	at := func(start int) string {
		p := in.PositionFor(in.Pos(start), false)
		return fmt.Sprintf("%s:%d:%d", path, p.Line, p.Column)
	}

	// Index only the requested spans and the paths to them. An expression
	// statement and its call can have exactly the same span.
	type span struct{ start, end int }
	nodes := make(map[span][]ast.Node, len(sites))
	for _, s := range sites {
		nodes[span{s.Start, s.End}] = nil
	}
	parent := map[ast.Node]ast.Node{}
	ast.PreorderStack(file, nil, func(n ast.Node, stack []ast.Node) bool {
		key := span{offset(n.Pos()), offset(n.End())}
		if found, wanted := nodes[key]; wanted {
			nodes[key] = append(found, n)
			for _, ancestor := range slices.Backward(stack) {
				if parent[n] != nil {
					break
				}
				parent[n] = ancestor
				n = ancestor
			}
		}
		return true
	})
	// listed reports a statement that stands directly in a list of
	// statements, where another can be put beside it.
	listed := func(s ast.Stmt) bool {
		var list []ast.Stmt
		switch p := parent[s].(type) {
		case *ast.BlockStmt:
			list = p.List
		case *ast.CaseClause:
			list = p.Body
		case *ast.CommClause:
			list = p.Body
		}
		return slices.Contains(list, s)
	}

	inserts := []insertion{{offset: offset(file.Name.End()), class: atBrace, text: fmt.Sprintf("; import %s %q", alias, probes)}}
	add := func(offset, class, first, second int, format string, args ...any) {
		inserts = append(inserts, insertion{offset, class, first, second, fmt.Sprintf(format, args...)})
	}
	// apart is a space where text written at an offset would run into a
	// word before it, as a keyword in source that is not formatted: if!ok.
	apart := func(offset int) string {
		if offset > 0 && (source[offset-1] == '_' || unicode.IsLetter(rune(source[offset-1])) || unicode.IsDigit(rune(source[offset-1]))) {
			return " "
		}
		return ""
	}
	// wrap puts a call around the bytes of an expression.
	wrap := func(s Site, rank int, format string, args ...any) {
		add(s.Start, opening, -s.End, rank, apart(s.Start)+format, args...)
		add(s.End, closing, -s.Start, -rank, ")")
	}
	for _, s := range sites {
		if s.Start < 0 || s.Start > s.End || s.End > len(source) {
			return nil, fmt.Errorf("%s: the bytes %d to %d are not in the file, which has %d; the file may have changed since the model was read", path, s.Start, s.End, len(source))
		}
		found := nodes[span{s.Start, s.End}]
		if len(found) == 0 {
			return nil, fmt.Errorf("%s: no Go node has exactly the bytes %d to %d; the file may have changed since the model was read", at(s.Start), s.Start, s.End)
		}
		pick := func(ok func(ast.Node) bool) ast.Node {
			i := slices.IndexFunc(found, ok)
			if i < 0 {
				return nil
			}
			return found[i]
		}
		switch s.Kind {
		case Func, Turn:
			// A body is a block, or for a case of a switch or a select what
			// follows its colon.
			after := -1
			var block *ast.BlockStmt
			switch b := pick(func(n ast.Node) bool {
				switch n.(type) {
				case *ast.BlockStmt:
					return true
				case *ast.CaseClause, *ast.CommClause:
					return s.Kind == Turn
				}
				return false
			}).(type) {
			case *ast.BlockStmt:
				after, block = s.Start+1, b
			case *ast.CaseClause:
				after = offset(b.Colon) + 1
				if s.Switch != 0 {
					// The values are read again, as they are written.
					var values []string
					for _, value := range b.List {
						text := string(source[offset(value.Pos()):offset(value.End())])
						// The probe repeats the value on the case's line, in
						// brackets: "false || true" compared as it stands
						// would be another expression.
						if strings.Contains(text, "\n") {
							return nil, fmt.Errorf("%s: cannot repeat the value %s in a probe: it is written over several lines, and the copy must keep every line where it is", at(offset(value.Pos())), strings.Join(strings.Fields(text), " "))
						}
						values = append(values, fmt.Sprintf("func() bool { return %s == (%s) }", kept(alias, s.Switch), text))
					}
					add(after, atBrace, 1, 0, " %s.Case(%d, %s);", alias, s.ID, strings.Join(values, ", "))
					continue
				}
			case *ast.CommClause:
				after = offset(b.Colon) + 1
			}
			switch {
			case after < 0 && s.Kind == Func:
				return nil, fmt.Errorf("%s: want the body of a function here", at(s.Start))
			case after < 0:
				return nil, fmt.Errorf("%s: want the body of a loop or a case here", at(s.Start))
			case s.Kind == Func:
				add(after, atBrace, 0, 0, " %[1]s.Enter(%[2]d); defer %[1]s.Leave(%[2]d);", alias, s.ID)
				// A deferred call may recover a panic, and the function
				// would then be seen to return. A probe deferred after each
				// defer statement runs before the call it deferred, and
				// before that call's own probe. A literal called where it
				// stands is read with the function. One handed on is not,
				// and a panic it recovers by itself skips no step.
				called := map[*ast.FuncLit]bool{}
				ast.Inspect(block, func(n ast.Node) bool {
					switch n := n.(type) {
					case *ast.CallExpr:
						if lit, ok := ast.Unparen(n.Fun).(*ast.FuncLit); ok {
							called[lit] = true
						}
					case *ast.FuncLit:
						return called[n]
					case *ast.DeferStmt:
						add(offset(n.End()), afterStatement, 2, 0, "; defer %s.Unwind(%d)", alias, s.ID)
					}
					return true
				})
			default:
				add(after, atBrace, 1, 0, " %s.Turn(%d);", alias, s.ID)
			}
		case Kept:
			e, _ := pick(func(n ast.Node) bool { _, ok := n.(ast.Expr); return ok }).(ast.Expr)
			sw, _ := parent[e].(*ast.SwitchStmt)
			if e == nil || sw == nil || sw.Tag != e {
				return nil, fmt.Errorf("%s: want the value a switch is on here", at(s.Start))
			}
			// Go allows one statement before a switch's value.
			if sw.Init != nil {
				return nil, fmt.Errorf("%s: cannot keep the value of this switch: it has a statement before its value already", at(s.Start))
			}
			add(s.Start, beforeStatement, 0, 0, "%s%s := ", apart(s.Start), kept(alias, s.ID))
			add(s.End, afterStatement, 0, 0, "; %s", kept(alias, s.ID))
		case Cond, Ran:
			if e, _ := pick(func(n ast.Node) bool { _, ok := n.(ast.Expr); return ok }).(ast.Expr); e == nil {
				return nil, fmt.Errorf("%s: want an expression here", at(s.Start))
			}
			if s.Kind == Ran {
				wrap(s, 0, "%s.Ran(%d, ", alias, s.ID)
			} else {
				wrap(s, 0, "%s.Cond(%d, ", alias, s.ID)
			}
		case Call, Sync, Run:
			call, _ := pick(func(n ast.Node) bool { _, ok := n.(*ast.CallExpr); return ok }).(*ast.CallExpr)
			if call == nil {
				return nil, fmt.Errorf("%s: want a call here", at(s.Start))
			}
			// beside is the statement a probe can stand next to.
			beside := func(stmt ast.Stmt, why string) (start, end int, err error) {
				if !listed(stmt) {
					return 0, 0, fmt.Errorf("%s: cannot put a probe on this call: %s, and its statement is not directly in a block or a case, so no statement can go beside it", at(s.Start), why)
				}
				return offset(stmt.Pos()), offset(stmt.End()), nil
			}
			switch p := parent[call].(type) {
			case *ast.GoStmt:
				return nil, fmt.Errorf("%s: cannot put a probe on the call of a go statement: it runs on another goroutine", at(s.Start))
			case *ast.DeferStmt:
				start, end, err := beside(p, "it is deferred")
				if err != nil {
					return nil, err
				}
				// Deferred calls run newest first, so the one registered
				// after the call runs just before it, and the one before
				// it just after.
				switch s.Kind {
				case Sync:
					add(start, beforeStatement, 0, 0, "defer %s.After(%d); ", alias, s.ID)
					add(end, afterStatement, 1, 0, "; defer %s.Before(%d)", alias, s.ID)
				case Run:
					add(end, afterStatement, 1, 0, "; defer %s.Before(%d)", alias, s.ID)
				case Call:
					// A call that one caller's model follows and another's
					// binds has both probes. Call is registered first, so it
					// runs last, with nothing between it and the entry.
					add(end, afterStatement, 0, 0, "; defer %s.Call(%d)", alias, s.ID)
				}
			case *ast.ExprStmt:
				if s.Kind == Run {
					return nil, fmt.Errorf("%s: want a deferred call here", at(s.Start))
				}
				start, end, err := beside(p, "it is a statement")
				if err != nil {
					return nil, err
				}
				if s.Kind == Sync {
					add(start, beforeStatement, 0, 0, "%s.Before(%d); ", alias, s.ID)
					add(end, afterStatement, 0, 0, "; %s.After(%d)", alias, s.ID)
				} else {
					add(start, beforeStatement, 0, 0, "%s.Call(%d); ", alias, s.ID)
				}
			default:
				switch {
				case s.Kind == Run:
					return nil, fmt.Errorf("%s: want a deferred call here", at(s.Start))
				case s.Kind == Sync && !s.Several:
					// Go evaluates the calls of an expression from left to
					// right, so Before runs just before the call.
					wrap(s, 1, "%[1]s.Value(%[1]s.Before(%[2]d), ", alias, s.ID)
				case !s.Several:
					wrap(s, 1, "%[1]s.Pass(%[1]s.Call(%[2]d), ", alias, s.ID)
				default:
					var stmt ast.Stmt
					for n := parent[call]; n != nil && stmt == nil; n = parent[n] {
						stmt, _ = n.(ast.Stmt)
					}
					if stmt == nil {
						return nil, fmt.Errorf("%s: cannot put a probe on this call: it has several results and is in no statement", at(s.Start))
					}
					// One probe before a group of declarations would run
					// before every call of the group, not just before its own.
					if decl, ok := stmt.(*ast.DeclStmt); ok {
						if group, ok := decl.Decl.(*ast.GenDecl); ok && len(group.Specs) > 1 {
							return nil, fmt.Errorf("%s: cannot put a probe on this call: it has several results, so nothing can wrap it, and it is one of several declarations in a group, so a statement before the group would not be next to it", at(s.Start))
						}
					}
					start, end, err := beside(stmt, "it has several results, so nothing can wrap it")
					if err != nil {
						return nil, err
					}
					if s.Kind == Call {
						add(start, beforeStatement, 0, 0, "%s.Call(%d); ", alias, s.ID)
						break
					}
					if _, returned := stmt.(*ast.ReturnStmt); returned {
						return nil, fmt.Errorf("%s: cannot put a probe on this call: it has several results, so nothing can wrap it, and they are returned, so no statement can run after it", at(s.Start))
					}
					add(start, beforeStatement, 0, 0, "%s.Before(%d); ", alias, s.ID)
					add(end, afterStatement, 0, 0, "; %s.After(%d)", alias, s.ID)
				}
			}
		default:
			return nil, fmt.Errorf("%s: unknown kind of site %d", at(s.Start), s.Kind)
		}
	}

	slices.SortStableFunc(inserts, func(a, b insertion) int {
		return cmp.Or(cmp.Compare(a.offset, b.offset), cmp.Compare(a.class, b.class), cmp.Compare(a.first, b.first), cmp.Compare(a.second, b.second))
	})
	size := len(source)
	for _, i := range inserts {
		size += len(i.text)
	}
	out := make([]byte, 0, size)
	done := 0
	for _, i := range inserts {
		out = append(out, source[done:i.offset]...)
		out = append(out, i.text...)
		done = i.offset
	}
	return append(out, source[done:]...), nil
}

// kept names the variable that holds the value of the switch whose Kept
// site has the ID.
func kept(alias string, id int) string { return fmt.Sprintf("%sKept%d", alias, id) }

// Overlay writes the files under dir and returns the path of a file to give
// go build as -overlay, which makes the build read them in place of the
// originals.
func Overlay(dir string, files map[string][]byte) (string, error) {
	replace := map[string]string{}
	n := 0
	for _, original := range slices.Sorted(maps.Keys(files)) {
		n++
		copied := filepath.Join(dir, fmt.Sprintf("%d_%s", n, filepath.Base(original)))
		if err := os.WriteFile(copied, files[original], 0o600); err != nil {
			return "", err
		}
		replace[original] = copied
	}
	data, err := json.Marshal(map[string]any{"Replace": replace})
	if err != nil {
		return "", err
	}
	overlay := filepath.Join(dir, "overlay.json")
	return overlay, os.WriteFile(overlay, data, 0o600)
}
