package extract

import (
	"go/ast"
	"go/token"
	"go/types"
	"strings"

	"golang.org/x/tools/go/cfg"

	"go.kenn.io/go2tla/internal/oneway"
)

// branching is a block of a function's flow that ends in a condition.
type branching struct {
	graph *cfg.CFG
	block *cfg.Block
	cond  ast.Expr
}

// answers are the values a condition can have, as a set.
type answers uint8

const (
	yes answers = 1 << iota
	no
)

// runsThrough gives the code that runs only where e, a part of the condition being
// lowered, is true, is false, or is evaluated at all.
func (l *lowerer) runsThrough(e ast.Expr) oneway.Behind {
	if b, ok := l.behinds[e]; ok {
		return b
	}
	b := oneway.Behind{True: l.without(e, no), False: l.without(e, yes), Any: l.without(e, 0)}
	l.behinds[e] = b
	return b
}

// without gives the code of the function, and of the functions it calls, that
// does not run where e has only the answers in can.
func (l *lowerer) without(e ast.Expr, can answers) oneway.Code {
	at := l.branching
	read := map[ast.Expr]bool{}
	result := l.possible(at.cond, e, can, read)
	var dead []ast.Node
	operands(at.cond, func(x ast.Expr) {
		if !read[x] {
			dead = append(dead, x)
		}
	})
	reached := make([]bool, len(at.graph.Blocks))
	next := []*cfg.Block{at.graph.Blocks[0]}
	for len(next) > 0 {
		b := next[len(next)-1]
		next = next[:len(next)-1]
		if reached[b.Index] {
			continue
		}
		reached[b.Index] = true
		for i, to := range b.Succs {
			if b != at.block || result&[]answers{yes, no}[i] != 0 {
				next = append(next, to)
			}
		}
	}
	for _, b := range at.graph.Blocks {
		if b.Live && !reached[b.Index] {
			dead = append(dead, b.Nodes...)
		}
	}
	c := &codeReader{l: l, calls: map[*ast.BlockStmt]bool{}}
	for _, n := range dead {
		c.add(n, false)
	}
	return c.code
}

// possible gives the answers cond can have where the operand e has only those
// in can, and notes the operands Go then evaluates.
func (l *lowerer) possible(cond, e ast.Expr, can answers, read map[ast.Expr]bool) answers {
	if cond == e {
		read[cond] = true
		return can
	}
	switch x := cond.(type) {
	case *ast.ParenExpr:
		return l.possible(x.X, e, can, read)
	case *ast.UnaryExpr:
		if x.Op == token.NOT {
			a := l.possible(x.X, e, can, read)
			return a>>1&yes | a<<1&no
		}
	case *ast.BinaryExpr:
		if x.Op == token.LAND || x.Op == token.LOR {
			// on is the answer of the first operand that has Go read the second.
			on, off := yes, no
			if x.Op == token.LOR {
				on, off = no, yes
			}
			a := l.possible(x.X, e, can, read)
			if a&on == 0 {
				return a
			}
			return a&off | l.possible(x.Y, e, can, read)
		}
	}
	read[cond] = true
	return yes | no
}

// operands calls f with each part of a condition Go evaluates on its own.
func operands(cond ast.Expr, f func(ast.Expr)) {
	switch x := cond.(type) {
	case *ast.ParenExpr:
		operands(x.X, f)
		return
	case *ast.UnaryExpr:
		if x.Op == token.NOT {
			operands(x.X, f)
			return
		}
	case *ast.BinaryExpr:
		if x.Op == token.LAND || x.Op == token.LOR {
			operands(x.X, f)
			operands(x.Y, f)
			return
		}
	}
	f(cond)
}

// codeReader gathers what a stretch of code spans, with the functions of the
// package it calls by name, and what it writes. A call through an interface or
// a function value is not followed. The result orders and shortens a list for
// a reader, so a call it does not see costs a line, not a wrong statement.
type codeReader struct {
	l     *lowerer
	calls map[*ast.BlockStmt]bool
	code  oneway.Code
}

// callee adds the body of a function, once.
func (c *codeReader) callee(body *ast.BlockStmt) {
	if body != nil && !c.calls[body] {
		c.calls[body] = true
		c.add(body, true)
	}
}

func (c *codeReader) add(n ast.Node, callee bool) {
	from, to := c.l.position(n.Pos()), c.l.position(n.End())
	c.code.Spans = append(c.code.Spans, oneway.Span{File: from.Filename, Start: from.Offset, End: to.Offset, Callee: callee})
	info := c.l.home.Info
	ast.Inspect(n, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.AssignStmt:
			if x.Tok != token.DEFINE {
				for _, to := range x.Lhs {
					c.write(to)
				}
			}
		case *ast.IncDecStmt:
			c.write(x.X)
		case *ast.SendStmt:
			c.write(x.Chan)
			c.effect(oneway.SharedWrite)
		case *ast.CallExpr:
			switch f := typeCallee(info, x).(type) {
			case *types.Builtin:
				switch f.Name() {
				case "delete", "clear", "copy", "close":
					c.write(x.Args[0])
				}
			case *types.Func:
				if f.Pkg() != nil && f.Pkg().Path() == "sync/atomic" && !strings.HasPrefix(f.Name(), "Load") {
					if sel, ok := ast.Unparen(x.Fun).(*ast.SelectorExpr); ok && f.Signature().Recv() != nil {
						c.write(sel.X)
					} else if len(x.Args) > 0 {
						c.write(x.Args[0])
					}
				}
				c.callee(declBody(c.l.home.decls[f.Origin()]))
			}
		}
		return true
	})
}

func typeCallee(info *types.Info, call *ast.CallExpr) types.Object {
	obj, _ := callTarget(info, call.Fun)
	return obj
}

func (c *codeReader) effect(e oneway.Effect) { c.code.Effect = max(c.code.Effect, e) }

// write notes a write to a place. One in a local variable is nobody else's.
func (c *codeReader) write(to ast.Expr) {
	info := c.l.home.Info
	// A struct is stored whole, and so are the fields a rule reads of it.
	defer func(before oneway.Effect) {
		if c.code.Effect == oneway.SharedWrite && c.holdsRuleField(info.TypeOf(to)) {
			c.effect(oneway.RuleWrite)
		}
		c.effect(before)
	}(c.code.Effect)
	c.code.Effect = oneway.NoWrite
	switch x := ast.Unparen(to).(type) {
	case *ast.Ident:
		if v, ok := info.Uses[x].(*types.Var); ok && v.Pkg() != nil && v.Parent() == v.Pkg().Scope() {
			c.effect(oneway.SharedWrite)
		}
	case *ast.StarExpr:
		c.effect(oneway.SharedWrite)
	case *ast.UnaryExpr:
		c.write(x.X)
	case *ast.IndexExpr:
		c.write(x.X)
	case *ast.SelectorExpr:
		sel := info.Selections[x]
		if sel == nil {
			c.effect(oneway.SharedWrite) // a variable of another package
			return
		}
		if sel.Kind() != types.FieldVal {
			return
		}
		_, pointer := info.TypeOf(x.X).Underlying().(*types.Pointer)
		if !pointer && !sel.Indirect() {
			if c.write(x.X); c.code.Effect == oneway.NoWrite {
				return
			}
			c.code.Effect = oneway.NoWrite // this field alone is set
		}
		c.effect(oneway.SharedWrite)
		if v, ok := sel.Obj().(*types.Var); ok && c.l.ruleFields[v.Origin()] {
			c.effect(oneway.RuleWrite)
		}
	}
}

func (c *codeReader) holdsRuleField(t types.Type) bool {
	if t == nil {
		return false
	}
	st, ok := t.Underlying().(*types.Struct)
	if !ok {
		return false
	}
	for f := range st.Fields() {
		if c.l.ruleFields[f.Origin()] || c.holdsRuleField(f.Type()) {
			return true
		}
	}
	return false
}

// fieldsRead gives the fields the rules name.
func fieldsRead(info *types.Info, rules []GoRule) map[*types.Var]bool {
	fields := map[*types.Var]bool{}
	for _, r := range rules {
		ast.Inspect(r.Func, func(n ast.Node) bool {
			if x, ok := n.(*ast.SelectorExpr); ok {
				if sel := info.Selections[x]; sel != nil && sel.Kind() == types.FieldVal {
					if v, ok := sel.Obj().(*types.Var); ok {
						fields[v.Origin()] = true
					}
				}
			}
			return true
		})
	}
	return fields
}
