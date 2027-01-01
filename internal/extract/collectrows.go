package extract

import (
	"go/ast"
	"go/token"
	"go/types"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"go.kenn.io/go2tla/internal/tla"
)

// pgx.CollectRows(rows, f) of github.com/jackc/pgx/v5 reads every row and
// gives the values f makes of them. Where the rows are of a type of the
// package, as the rows a fake database gives, the check reads the call as
// pgx writes it:
//
//	defer rows.Close()
//	for rows.Next() {
//		value, err := f(rows)
//		if err != nil {
//			return nil, err
//		}
//		slice = append(slice, value)
//	}
//	if err := rows.Err(); err != nil {
//		return nil, err
//	}
//	return slice, nil
//
// so the slice holds what the rows' own Next and Scan give, and nothing
// the check makes up. f is a function the check runs, as a function
// literal, or pgx.RowTo[T] or pgx.RowToStructByPos[T], which the check
// reads as pgx writes them too (see scanRow). Rows of another package end
// the check: it runs none of their methods, and what those give and change
// is not known.

const pgxPath = "github.com/jackc/pgx/v5"

// columnSite starts the name of the place that makes the cells Scan fills
// for one field of the struct pgx.RowToStructByPos makes, in an object's
// identity: the field's name follows. The fields of one call share its
// position, and a place makes 16 objects for a caller, so one place for
// them all would give a struct of five fields the cells of three rows.
const columnSite = "column "

// rowScan is how pgx.RowTo or pgx.RowToStructByPos makes a value of a row.
type rowScan struct {
	// name is the function, as RowTo.
	name string
	// columns are the types Scan is given a pointer to, in order: the
	// value's own for RowTo, and each field's for RowToStructByPos, whose
	// names fields holds.
	columns []types.Type
	fields  []string
	// byPos is set for RowToStructByPos.
	byPos bool
}

// rowFunction reads f, which CollectRows is given to make a value of type
// elem of each row, as pgx.RowTo or pgx.RowToStructByPos. It gives nil for
// any other function, and why where it is one of the two for a type the
// check does not read.
func (l *lowerer) rowFunction(f ast.Expr, elem types.Type) (*rowScan, string) {
	x := ast.Unparen(f)
	if instance, ok := x.(*ast.IndexExpr); ok {
		x = ast.Unparen(instance.X)
	}
	fn := l.functionOf(x)
	if fn == nil {
		return nil, ""
	}
	// A column is a value the model keeps in a cell and reads back whole.
	column := func(t types.Type) bool {
		switch k, _ := l.kindOf(t); k {
		case boolean, integer, duration, text, opaque:
			return true
		}
		return false
	}
	spelled := types.TypeString(elem, l.qualify)
	switch writerKey(fn) {
	case pgxPath + ".RowTo":
		if !column(elem) {
			return nil, "a scenario check reads pgx.RowTo of a boolean, an integer, a string or a value held whole, as a uuid.UUID, and this is a " + spelled
		}
		return &rowScan{name: "pgx.RowTo", columns: []types.Type{elem}}, ""
	case pgxPath + ".RowToStructByPos":
		st, ok := elem.Underlying().(*types.Struct)
		if !ok {
			return nil, "pgx.RowToStructByPos makes a struct, and this is a " + spelled
		}
		scan := &rowScan{name: "pgx.RowToStructByPos", byPos: true}
		for i := range st.NumFields() {
			field := st.Field(i)
			// pgx skips a field that is not exported or whose tag is
			// db:"-", and scans into the fields of an embedded struct.
			switch {
			case field.Embedded():
				return nil, "a scenario check reads pgx.RowToStructByPos of a struct with no embedded field, and " + spelled + " embeds " + field.Name()
			case !field.Exported():
				return nil, "a scenario check reads pgx.RowToStructByPos of a struct whose fields are all exported, and " + field.Name() + " of " + spelled + " is not, so pgx leaves it out"
			case reflect.StructTag(st.Tag(i)).Get("db") == "-":
				return nil, "a scenario check reads pgx.RowToStructByPos of a struct with no field tagged db:\"-\", and " + field.Name() + " of " + spelled + " is, so pgx leaves it out"
			case !column(field.Type()):
				return nil, "a scenario check reads pgx.RowToStructByPos of a struct of booleans, integers, strings and values held whole, as a uuid.UUID, and " + field.Name() + " of " + spelled + " is a " + types.TypeString(field.Type(), l.qualify)
			}
			scan.columns = append(scan.columns, field.Type())
			scan.fields = append(scan.fields, field.Name())
		}
		return scan, ""
	}
	return nil, ""
}

// stubTheCaller ends each refusal and stop of a call that reads rows. The
// check runs an actor and Setup themselves, and no stub in their place, so
// the stub is for a function that one of them calls.
const stubTheCaller = "make this call in a function of the package that an actor or Setup calls, and give that function a stub"

// outsideRows ends the reason the check stops on rows that are not nil and
// of no type of the package. The place of the call follows it.
const outsideRows = " is given rows of a type outside the package, whose Next, Scan, Err and Close a scenario check does not run, so it cannot know what they give or change: declare the rows' type in the package the check reads, or " + stubTheCaller + ","

// stubbedRowFunction says why the scenario's stub for the function f that
// pgx.CollectRows is given is refused, or gives "" where f is not pgx.RowTo
// or pgx.RowToStructByPos, or has no stub. pgx runs f, and the check reads
// the two itself and runs no stub, and a stub that runs nowhere leaves the
// check to read what its author meant it to replace. A stub under the
// function's name with type arguments, as pgx.RowTo[string], is refused for
// the same reason: misnamedStubs would say to name it pgx.RowTo, which is
// refused here.
func (l *lowerer) stubbedRowFunction(f ast.Expr) string {
	fn := l.functionOf(unindexed(f))
	if fn == nil {
		return ""
	}
	if key := writerKey(fn); key != pgxPath+".RowTo" && key != pgxPath+".RowToStructByPos" {
		return ""
	}
	name, why := l.calleeName(fn), ""
	for _, stub := range slices.Sorted(maps.Keys(l.stubs)) {
		if !l.namesInstanceOf(stub, fn) {
			continue
		}
		l.asked[stub] = true
		why = "the stub for " + stub + " stands in for no call: pgx.CollectRows runs " + name + ", and a scenario check reads pgx.CollectRows without the stub. Remove the stub, or " + stubTheCaller
	}
	return why
}

// collectRows lowers pgx.CollectRows, and reports whether the call is one.
func (l *lowerer) collectRows(call *ast.CallExpr, fn *types.Func) bool {
	if writerKey(fn) != pgxPath+".CollectRows" || len(call.Args) != 2 {
		return false
	}
	if why := l.stubbedRowFunction(call.Args[1]); why != "" {
		l.refuse(call.Args[1].Pos(), "%s", why)
		return true
	}
	sig := l.calledSig(call, fn)
	if sig.Params().Len() != 2 || sig.Results().Len() != 2 {
		return false
	}
	rowsType := sig.Params().At(0).Type()
	iface, _ := rowsType.Underlying().(*types.Interface)
	st, _ := sig.Results().At(0).Type().Underlying().(*types.Slice)
	if iface == nil || st == nil {
		return false
	}
	own := l.implementers(iface, "Next")
	pos, f, elem := call.Pos(), call.Args[1], st.Elem()
	text := types.ExprString(call.Fun)
	scan, why := l.rowFunction(f, elem)
	if why != "" {
		l.refuse(f.Pos(), "%s: %s", why, stubTheCaller)
		return true
	}
	if what := "a row " + text + " collects"; !l.held(pos, elem, what) || l.copies(pos, elem, what) {
		return true
	}
	if scan == nil && !l.runnable(f) {
		// A stub for pgx.CollectRows serves the calls of one row type, and
		// cannot name a type a function declares, and a function literal
		// that calls pgx.RowTo is refused. A stub for a function that makes
		// the call serves them all.
		l.refuse(f.Pos(), "a scenario check runs pgx.RowTo, pgx.RowToStructByPos, a function literal or a function of the package with no stub, and this is %s: %s", types.ExprString(f), stubTheCaller)
		return true
	}
	if !l.canAllocate(call) {
		return true
	}
	result := l.local("result", sig.Results().At(0).Type())
	failed := l.local("result", sig.Results().At(1).Type())
	l.setResults(call, result, failed)
	held := l.temporary("rows", nilBox)
	collected := l.temporary("collected", "<<>>")
	callee := l.temporary("callee", nilFunc)
	scanned := l.temporary("scanned", nilBox)
	clear := []string{write(held) + " = " + nilBox, write(collected) + " = <<>>", write(callee) + " = " + nilFunc, write(scanned) + " = " + nilBox}
	// Go evaluates the rows and the function before the call.
	given := []string{write(held) + " = " + l.value(call.Args[0], rowsType)}
	if scan == nil {
		given = append(given, write(callee)+" = "+l.expr(f))
	}
	l.update(pos, given...)
	if !l.ownRows(pos, held, text, own) {
		l.update(pos, clear...)
		return true
	}
	methods := types.NewMethodSet(rowsType)
	l.eachRow(call, held, methods, failed, func(stopOn func(err string)) bool {
		value, err := "", read(scanned)
		if scan != nil {
			value = l.scanRow(call, held, scanned, methods, scan, elem)
		} else if keys := l.runFor(call, f, callee, []string{held}, []string{types.ExprString(call.Args[0])}); len(keys) == 2 {
			value, err = read(keys[0]), read(keys[1])
		}
		if value == "" {
			return false
		}
		stopOn(err)
		l.update(pos, write(collected)+" = Append(@, "+value+")")
		return true
	}, nil)
	// The slice starts as []T{}, so it is never nil where no row failed,
	// and Go does not say how much room its appends leave.
	n := "Len(" + read(collected) + ")"
	l.makeObject(pos, result, allocation{
		kind: arraySite, holds: elem, object: arrayObject(read(collected), "(IF "+n+" = 0 THEN 0 ELSE -1)"), result: sliceAt("new", "0", n),
		isNil: read(failed) + " # " + nilBox, nilValue: nilSlice,
	})
	l.update(pos, clear...)
	return true
}

// ownRows stops the program where the rows in the slot held are nil, which
// pgx closes before it returns, and ends the check where they are of no type
// in own, the types of the package that are rows. text is the call's
// function as the code spells it. It reports whether any rows are read.
func (l *lowerer) ownRows(pos token.Pos, held, text string, own []implementer) bool {
	// pgx defers rows.Close before anything else.
	l.checkNil(pos, boxedType(read(held)))
	names := []string{`""`}
	for _, t := range own {
		names = append(names, quote(l.nameOf(t.typeKey)))
	}
	l.halts(pos, boxedType(read(held))+" \\notin {"+strings.Join(names, ", ")+"}", text+outsideRows)
	if len(own) == 0 {
		return false
	}
	// The stop on nil rows is before the loop, whose panics Go closes the
	// rows for.
	l.update(pos)
	return true
}

// eachRow lowers the loop of pgx.CollectRows and pgx.ForEachRow over the
// rows in the slot held, the first argument of call:
//
//	defer rows.Close()
//	for rows.Next() {
//		// row
//	}
//	if err := rows.Err(); err != nil {
//		return ..., err
//	}
//	// last
//
// row lowers what the loop does with a row, and stopOn, which it is given,
// ends the call where the error it names is not nil. last, where it is not
// nil, lowers what follows the loop. Each reports whether it read its
// calls. The call's error is left in the slot failed.
func (l *lowerer) eachRow(call *ast.CallExpr, held string, methods *types.MethodSet, failed string, row func(stopOn func(err string)) bool, last func() bool) {
	pos, text := call.Pos(), types.ExprString(call.Fun)
	// A call that was refused left no result: the walk goes on with a
	// placeholder, so every label it made is marked.
	before, unread := l.refusals, false
	only := func(keys []string, zero string) string {
		if len(keys) != 1 {
			unread = true
			return zero
		}
		return read(keys[0])
	}
	// A panic in the loop runs the deferred Close on its way out in Go.
	leave := l.unrecovered(len(l.r.instrs)+1, text+", which closes its rows as it returns")
	head, body, drained, closing := l.label(), l.label(), l.label(), l.label()
	stopOn := func(err string) {
		to := tla.If(err+" # "+nilBox, at(closing), l.next())
		l.emit(pos, tla.Transition(to, write(failed)+" = "+err))
	}
	l.mark(head)
	l.branch(pos, only(l.rowsCall(call, held, methods, "Next", ""), "FALSE"), body, drained)
	l.mark(body)
	if !row(stopOn) {
		unread = true
	}
	l.jump(pos, head)
	l.mark(drained)
	stopOn(only(l.rowsCall(call, held, methods, "Err", ""), nilBox))
	if last != nil && !last() {
		unread = true
	}
	l.mark(closing)
	l.rowsCall(call, held, methods, "Close", "")
	leave()
	if unread && l.refusals == before {
		l.refuse(pos, "internal error: the check lost a call %s makes on its rows; please report it", text)
	}
}

// rowsCall lowers a call of the method name on the rows in the slot held,
// as the call rows.name(dest...) is: it runs the method of the type of the
// package the rows hold. dest is the slot of the slice Scan is given, or
// "". It gives the slots of the results.
func (l *lowerer) rowsCall(call *ast.CallExpr, held string, methods *types.MethodSet, name, dest string) []string {
	at := call.Args[0].Pos()
	fun := l.methodSelector(call.Args[0], at, name, methods.Lookup(nil, name))
	inner := &ast.CallExpr{Fun: fun, Lparen: at, Rparen: at}
	// The rows were read once, before the first row.
	l.saveTemp(fun, held)
	defer delete(l.temps, fun)
	if dest != "" {
		passed := &ast.Ident{NamePos: at, Name: "dest"}
		inner.Args, inner.Ellipsis = []ast.Expr{passed}, at
		l.temps[passed] = dest
		defer delete(l.temps, passed)
	}
	l.call(inner)
	keys := l.results[inner]
	delete(l.results, inner)
	return keys
}

// scanRow lowers one run of pgx.RowTo or pgx.RowToStructByPos on the rows
// in the slot held: it gives the value the run makes, or "" where it
// refused, and leaves its error in the slot err. pgx writes them as
//
//	var value T
//	err := row.Scan(&value)
//	return value, err
//
// and RowToStructByPos gives Scan a pointer to each field of value in
// place of &value, once RawValues has shown that the row has no more values
// than the struct has fields. The calls made on the rows are pgx's, in its
// order, since a fake may count or lock in any of them. Each run has a
// variable of its own, so each pointer is to a new cell, which the value is
// read back from. The cells of one field are made at a place of their own
// (see columnSite), so a row takes one object from each place, however many
// fields the struct has.
func (l *lowerer) scanRow(call *ast.CallExpr, held, err string, methods *types.MethodSet, scan *rowScan, elem types.Type) string {
	pos := call.Pos()
	skip := l.label()
	if scan.byPos {
		raw := l.rowsCall(call, held, methods, "RawValues", "")
		if len(raw) != 1 {
			return ""
		}
		// pgx gives an error of its own for a row that is too wide, and
		// asks RawValues once more for the count its text gives:
		//
		//	if len(rows.RawValues()) > len(fields) {
		//		return fmt.Errorf("got %d values, ...", len(rows.RawValues()), len(fields))
		//	}
		//
		// so a fake that counts the calls, or takes a lock in them, sees
		// two.
		wide, fits := l.label(), l.label()
		l.branch(pos, read(raw[0])+".n > "+strconv.Itoa(len(scan.fields)), wide, fits)
		l.mark(wide)
		if again := l.rowsCall(call, held, methods, "RawValues", ""); len(again) != 1 {
			l.mark(fits)
			l.mark(skip)
			return ""
		}
		l.boxKind(outsideErrorTag)
		l.madeError()
		l.update(pos, write(err)+" = "+outsideErrorBox)
		l.jump(pos, skip)
		l.mark(fits)
	}
	var cells, boxes []string
	for i, column := range scan.columns {
		pointer := types.NewPointer(column)
		kind := varSite
		if scan.byPos {
			kind = columnSite + scan.fields[i]
		}
		of, ok := l.boxName(pos, pointer, "a pointer "+scan.name+" gives Scan")
		if !ok {
			l.mark(skip)
			return ""
		}
		cell := l.local("new", pointer)
		l.objectAt(pos, cell, l.cellObject(column, l.zero(column)), kind, column)
		cells = append(cells, l.cellPlace(read(cell), column).read())
		boxes = append(boxes, boxValue(of, read(cell)))
	}
	n := strconv.Itoa(len(boxes))
	dest := l.arrayKey(pos, types.NewSlice(types.Universe.Lookup("any").Type()), "<<"+strings.Join(boxes, ", ")+">>", n, n)
	scanned := l.rowsCall(call, held, methods, "Scan", dest)
	if len(scanned) != 1 {
		l.mark(skip)
		return ""
	}
	l.update(pos, write(err)+" = "+read(scanned[0]))
	l.mark(skip)
	if !scan.byPos {
		return cells[0]
	}
	given := map[string]string{}
	for i, field := range scan.fields {
		given[field] = cells[i]
	}
	return l.object(elem.Underlying().(*types.Struct), given)
}
