package extract

import (
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"

	"golang.org/x/tools/go/cfg"
)

// A followed body often has branches for uses the scenario never makes: an
// error for a size it does not pass, a callback it does not give. Reading
// them would refuse the check for code that cannot run. A branch is left
// out only where its condition has one value whatever the scenario does:
//
//   - An argument written as a constant at the call keeps that value in a
//     parameter the body never assigns.
//   - A function value in a body of an opened package is nil. The list for
//     those bodies admits no other in code the check reads (see preflight),
//     and no other package can write their private fields.
//
// The model still evaluates the condition, and halts where it has the other
// value, so a wrong assumption ends the check as unfinished.
type fixedValues struct {
	info typeView
	// known holds the parameters that keep a constant, for this run of the
	// body alone: another call of it may pass something else.
	known map[*types.Var]constant.Value
	// heap is set for a body of an opened package.
	heap bool
}

// of gives the one value an expression has, or nil.
func (f fixedValues) of(e ast.Expr) constant.Value {
	if v := f.info.value(e).Value; v != nil {
		return v
	}
	switch x := e.(type) {
	case *ast.ParenExpr:
		return f.of(x.X)
	case *ast.Ident:
		v, _ := f.info.use(x).(*types.Var)
		return f.known[v]
	case *ast.UnaryExpr:
		if v := f.of(x.X); v != nil && x.Op == token.NOT {
			return constant.MakeBool(!constant.BoolVal(v))
		}
	case *ast.BinaryExpr:
		return f.binary(x)
	}
	return nil
}

func (f fixedValues) binary(x *ast.BinaryExpr) constant.Value {
	if f.heap && (x.Op == token.EQL || x.Op == token.NEQ) && (f.info.value(x.Y).IsNil() && isFunc(f.info.TypeOf(x.X)) || f.info.value(x.X).IsNil() && isFunc(f.info.TypeOf(x.Y))) {
		return constant.MakeBool(x.Op == token.EQL)
	}
	a, b := f.of(x.X), f.of(x.Y)
	switch x.Op {
	case token.LAND, token.LOR:
		// One operand can settle the result alone.
		settles := x.Op == token.LOR
		for _, v := range []constant.Value{a, b} {
			if v != nil && constant.BoolVal(v) == settles {
				return v
			}
		}
		if a != nil && b != nil {
			return constant.MakeBool(!settles)
		}
	case token.EQL, token.NEQ, token.LSS, token.LEQ, token.GTR, token.GEQ:
		if a != nil && b != nil {
			return constant.MakeBool(constant.Compare(a, x.Op, b))
		}
	}
	return nil
}

func isFunc(t types.Type) bool { return callableSig(t) != nil }

// constantArgs gives the parameters of a followed body that hold a constant
// throughout this call.
func (l *lowerer) constantArgs(call *ast.CallExpr, sig *types.Signature, body *ast.BlockStmt, info typeView) map[*types.Var]constant.Value {
	var known map[*types.Var]constant.Value
	if sig.Variadic() || len(call.Args) != sig.Params().Len() {
		return nil
	}
	here := l.settledValues()
	for i, arg := range call.Args {
		param := sig.Params().At(i)
		v := here.of(arg)
		if v == nil || info.modified(body, param) {
			continue
		}
		if known == nil {
			known = map[*types.Var]constant.Value{}
		}
		known[param] = v
	}
	return known
}

// settledValues reads the values fixed in the body being lowered. Only a followed
// body has any but constants.
func (l *lowerer) settledValues() fixedValues {
	return fixedValues{info: l.info, known: l.f.known, heap: l.f.followed && l.opensPackage(l.pkg.Pkg)}
}

// prune marks in skip the blocks only a branch never taken leads to.
func (l *lowerer) prune(graph *cfg.CFG, skip map[int32]bool) {
	if !l.f.followed {
		return
	}
	reached := map[int32]bool{}
	next := []*cfg.Block{graph.Blocks[0]}
	for len(next) > 0 {
		b := next[len(next)-1]
		next = next[:len(next)-1]
		if reached[b.Index] {
			continue
		}
		reached[b.Index] = true
		succs := b.Succs
		if len(succs) == 2 && len(b.Nodes) > 0 {
			if cond, ok := b.Nodes[len(b.Nodes)-1].(ast.Expr); ok {
				if v := l.settledValues().of(cond); v != nil && v.Kind() == constant.Bool {
					if constant.BoolVal(v) {
						succs = succs[:1]
					} else {
						succs = succs[1:]
					}
				}
			}
		}
		next = append(next, succs...)
	}
	for _, b := range graph.Blocks {
		if !reached[b.Index] {
			skip[b.Index] = true
		}
	}
}

// settledBranch lowers a branch whose condition has one value, and reports
// whether it was one.
func (l *lowerer) settledBranch(cond ast.Expr, yes, no int) bool {
	if !l.f.followed {
		return false
	}
	v := l.settledValues().of(cond)
	if v == nil || v.Kind() != constant.Bool {
		return false
	}
	taken, other := yes, "~"
	if !constant.BoolVal(v) {
		taken, other = no, ""
	}
	l.results, l.temps = nil, nil
	if l.ready(cond.Pos(), []ast.Expr{cond}, nil) {
		l.halts(cond.Pos(), other+"("+l.direct(cond, types.Typ[types.Bool])+")", "the check left out a branch it took for one that never runs,")
	}
	l.update(cond.Pos())
	l.jump(cond.Pos(), taken)
	return true
}
