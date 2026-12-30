package extract

import (
	"go/ast"
	"go/types"
)

// pgx.ForEachRow(rows, scans, f) of github.com/jackc/pgx/v5 scans every row
// into the same variables and runs f after each. The check reads it over the
// rows pgx.CollectRows is read over, those of a type of the package, as pgx
// writes it:
//
//	defer rows.Close()
//	for rows.Next() {
//		if err := rows.Scan(scans...); err != nil {
//			return pgconn.CommandTag{}, err
//		}
//		if err := f(); err != nil {
//			return pgconn.CommandTag{}, err
//		}
//	}
//	if err := rows.Err(); err != nil {
//		return pgconn.CommandTag{}, err
//	}
//	return rows.CommandTag(), nil
//
// f runs where the call is, on the goroutine that makes it, so what it
// writes in the caller is written as it is by any function the caller calls.

// forEachRow lowers pgx.ForEachRow, and reports whether the call is one.
func (l *lowerer) forEachRow(call *ast.CallExpr, fn *types.Func) bool {
	if writerKey(fn) != pgxPath+".ForEachRow" || len(call.Args) != 3 {
		return false
	}
	params, results := fn.Signature().Params(), fn.Signature().Results()
	rowsType := params.At(0).Type()
	iface, ok := rowsType.Underlying().(*types.Interface)
	if !ok {
		return false
	}
	pos, f, text := call.Pos(), call.Args[2], types.ExprString(call.Fun)
	if !l.runnable(f) {
		l.refuse(f.Pos(), "a scenario check runs a function literal or a function of the package with no stub on each row, and this is %s: %s", types.ExprString(f), stubTheCaller)
		return true
	}
	if len(l.guards) > 0 {
		l.refuse(pos, "%s reads rows on the right of && or ||, which a scenario check does not read yet. This is a limit of the tool, not something to change in the code", types.ExprString(call))
		return true
	}
	own := l.implementers(iface, "Next")
	tag := l.local("result", results.At(0).Type())
	failed := l.local("result", results.At(1).Type())
	l.setResults(call, tag, failed)
	held := l.temporary("rows", nilBox)
	scans := l.temporary("scans", nilSlice)
	callee := l.temporary("callee", nilFunc)
	clear := []string{write(held) + " = " + nilBox, write(scans) + " = " + nilSlice, write(callee) + " = " + nilFunc}
	// Go evaluates all three before the call. A call that fails gives an
	// empty tag, also where the one before it, in a loop, gave another.
	l.update(pos, write(tag)+" = "+l.zero(results.At(0).Type()),
		write(held)+" = "+l.value(call.Args[0], rowsType),
		write(scans)+" = "+l.value(call.Args[1], params.At(1).Type()),
		write(callee)+" = "+l.expr(f))
	if l.ownRows(pos, held, text, own) {
		methods := types.NewMethodSet(rowsType)
		l.eachRow(call, held, methods, failed, func(stopOn func(err string)) bool {
			scanned := l.rowsCall(call, held, methods, "Scan", scans)
			if len(scanned) != 1 {
				return false
			}
			stopOn(read(scanned[0]))
			ran := l.runFor(call, f, callee, nil, nil)
			if len(ran) != 1 {
				return false
			}
			stopOn(read(ran[0]))
			return true
		}, func() bool {
			given := l.rowsCall(call, held, methods, "CommandTag", "")
			if len(given) == 1 {
				l.update(pos, write(tag)+" = "+read(given[0]))
			}
			return len(given) == 1
		})
	}
	l.update(pos, clear...)
	return true
}
