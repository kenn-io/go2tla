package modelcheck

import (
	"context"
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"os"
	"os/exec"
	slashpath "path"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"strings"
)

// placed is where the Go runtime says a function value's code is.
type placed struct {
	file string
	// pkg is the import path of the function's package, as the runtime
	// names it. A test's own package and its external test package are in
	// one directory and are two packages.
	pkg string
	// name is the function as the runtime names it, without its package:
	// "leaseSetup", or "TestLease.func2" for a literal.
	name string
	// line is where the runtime says the function starts.
	line int
}

// literalPart matches one part of a function literal's runtime name. The
// name ends in one part for the literal and one for each literal around it.
// Go 1.27.3 names a literal inside the second literal of TestLease
// TestLease.func2.func1 or TestLease.func2.1, depending on how the literal
// around it is used.
var literalPart = regexp.MustCompile(`^(?:func)?\d+$`)

// variableLiteral matches the runtime's name of a function literal in the
// value of a package variable, and of one inside it. Go 1.27.5 names the
// literals of a package's variables init.func1, init.func2 and so on, and
// a literal of the first init function init.0.func1.
var variableLiteral = regexp.MustCompile(`^init\.func\d+(?:\.(?:func)?\d+)*$`)

// whereIs asks the runtime where fn's code is. It never calls fn.
func whereIs(fn any) (placed, error) {
	v := reflect.ValueOf(fn)
	if !v.IsValid() || v.Kind() != reflect.Func {
		return placed{}, fmt.Errorf("%T is not a function", fn)
	}
	if v.IsNil() {
		return placed{}, fmt.Errorf("a nil function has no code to read")
	}
	pc := v.Pointer()
	f := runtime.FuncForPC(pc)
	if f == nil {
		return placed{}, fmt.Errorf("the Go runtime has no record of this function")
	}
	file, line := f.FileLine(pc)
	name := f.Name()
	// The package path may hold dots; the function starts after the first
	// dot that follows the last slash.
	rest := name[strings.LastIndexByte(name, '/')+1:]
	if _, after, ok := strings.Cut(rest, "."); ok {
		rest = after
	}
	switch {
	case strings.HasSuffix(rest, "-fm"):
		return placed{}, fmt.Errorf("%s is a method value, which holds its receiver; write a function literal that makes the call", strings.TrimSuffix(rest, "-fm"))
	case strings.Contains(rest, "["):
		return placed{}, fmt.Errorf("%s is a generic function, which a scenario cannot read yet", rest)
	case strings.Contains(rest, "-range"):
		// The body of a loop that ranges over a function is a function of
		// its own to the compiler, and a literal in it is named after that.
		return placed{}, fmt.Errorf("%s is a function literal inside a loop that ranges over a function, which the Go runtime does not name by its declaration; declare the function, or write the literal outside the loop", rest)
	case rest == "init" || strings.HasPrefix(rest, "init.") && !variableLiteral.MatchString(rest):
		// The runtime numbers the init functions of a package, so its
		// name does not say which declaration holds the literal.
		return placed{}, fmt.Errorf("%s is a function literal of an init function, which the Go runtime does not name by its declaration; declare the function, or write the literal in the test or in a package variable", rest)
	}
	return placed{file: file, pkg: strings.TrimSuffix(name, "."+rest), name: rest, line: line}, nil
}

// find returns the declaration or the function literal that p names in
// src. The declaration is the one in the runtime's file that holds the
// runtime's line. A literal is the one inside it that holds the line, as deep
// in other literals as the runtime's name says.
func (p placed) find(src *checked) (ast.Node, error) {
	var file *ast.File
	for _, f := range src.files {
		if filepath.Clean(src.fset.PositionFor(f.Pos(), false).Filename) == filepath.Clean(p.file) {
			file = f
		}
	}
	if file == nil {
		return nil, fmt.Errorf("%s is in %s, which is not a file of package %s; the functions read together are of one package", p.name, p.file, src.file.Name.Name)
	}
	node, err := p.declaration(src, file)
	if err != nil {
		return nil, err
	}
	// A directive before the function can change its start. One inside
	// can move a statement and then restore the original file and line.
	if src.fset.Position(node.Pos()) != src.fset.PositionFor(node.Pos(), false) {
		return nil, fmt.Errorf("%s: a line directive changes the function's position; remove the directive", p.name)
	}
	for _, group := range file.Comments {
		for _, c := range group.List {
			if node.Pos() < c.Pos() && c.Pos() < node.End() &&
				(strings.HasPrefix(c.Text, "/*line ") || strings.HasPrefix(c.Text, "//line ") && src.fset.PositionFor(c.Pos(), false).Column == 1) {
				return nil, fmt.Errorf("%s: remove the line directive at %s", p.name, src.fset.PositionFor(c.Pos(), false))
			}
		}
	}
	return node, nil
}

func (p placed) declaration(src *checked, file *ast.File) (ast.Node, error) {
	if variableLiteral.MatchString(p.name) {
		return p.variable(src, file)
	}
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || src.fset.Position(fn.Pos()).Line > p.line || src.fset.Position(fn.End()).Line < p.line {
			continue
		}
		if fn.Body == nil {
			continue
		}
		outer, err := runtimeName(src, fn)
		if err != nil {
			return nil, err
		}
		if outer == p.name {
			return fn, nil
		}
		rest, ok := strings.CutPrefix(p.name, outer+".")
		if !ok {
			continue
		}
		depth := strings.Split(rest, ".")
		for _, part := range depth {
			if !literalPart.MatchString(part) {
				return nil, fmt.Errorf("%s:%d: the Go runtime names this function %s, which is not %s or a function literal in it", p.file, p.line, p.name, outer)
			}
		}
		return p.literal(src, literalsOf(src, fn.Body), Selector(fn), len(depth)-1)
	}
	return nil, fmt.Errorf("no function %s with a body in package %s", p.name, src.file.Name.Name)
}

// variable finds a function literal in the value of a package variable of
// file. The runtime numbers those literals through the package and names
// no variable, so the literal is found by its line, among those of every
// package variable of the file.
func (p placed) variable(src *checked, file *ast.File) (ast.Node, error) {
	var level []*ast.FuncLit
	for _, decl := range file.Decls {
		if vars, ok := decl.(*ast.GenDecl); ok && vars.Tok == token.VAR {
			level = append(level, literalsOf(src, vars)...)
		}
	}
	return p.literal(src, level, "a package variable", strings.Count(p.name, ".")-1)
}

// literal finds the function literal that holds the runtime's line, depth
// literals deep in level, the literals of where that are inside no other.
// Two literals can hold one line, and the runtime does not say which of
// them it means, so that is refused.
func (p placed) literal(src *checked, level []*ast.FuncLit, where string, depth int) (ast.Node, error) {
	for range depth {
		var next []*ast.FuncLit
		for _, lit := range level {
			next = append(next, literalsOf(src, lit.Body)...)
		}
		level = next
	}
	var inside []*ast.FuncLit
	for _, lit := range level {
		if src.fset.Position(lit.Pos()).Line <= p.line && p.line <= src.fset.Position(lit.End()).Line {
			inside = append(inside, lit)
		}
	}
	switch {
	case len(inside) == 0:
		return nil, fmt.Errorf("%s:%d: no function literal of %s has this line; the Go runtime names it %s", p.file, p.line, where, p.name)
	case len(inside) > 1:
		return nil, fmt.Errorf("%s:%d: %d function literals have line %d, and the Go runtime does not say which one this is; put each on lines of its own, or name the function", p.file, p.line, len(inside), p.line)
	}
	return inside[0], nil
}

// literalsOf lists the function literals in body that are not inside
// another one, in the order they are written. The body of a loop that
// ranges over a function is a function of its own to the compiler, which
// names the literals in it apart, so they are left out. A literal the loop
// ranges over is evaluated outside that body, and is counted.
func literalsOf(src *checked, body ast.Node) []*ast.FuncLit {
	var found []*ast.FuncLit
	ast.Inspect(body, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.FuncLit:
			found = append(found, x)
			return false
		case *ast.RangeStmt:
			// The function ranged over often has a named type, iter.Seq.
			if t := src.typeOf(x.X); t != nil {
				if _, ok := t.Underlying().(*types.Signature); ok {
					found = append(found, literalsOf(src, x.X)...)
					return false
				}
			}
		}
		return true
	})
	return found
}

// runtimeName spells a declaration the way the runtime names it: "open",
// "(*Proxy).Revoke" or "Proxy.String". The runtime names a method by the
// type its receiver is, which an alias in the declaration does not show, so
// the type comes from the type check.
func runtimeName(src *checked, fn *ast.FuncDecl) (string, error) {
	if fn.Recv == nil || len(fn.Recv.List) != 1 {
		return fn.Name.Name, nil
	}
	obj, _ := src.info.Defs[fn.Name].(*types.Func)
	if obj == nil || obj.Signature().Recv() == nil {
		return "", nil
	}
	t := obj.Signature().Recv().Type()
	pointer, isPointer := t.(*types.Pointer)
	if isPointer {
		t = pointer.Elem()
	} else if _, ok := types.Unalias(t).(*types.Pointer); ok {
		return "", fmt.Errorf("%s is declared on an alias of a pointer type, which a scenario does not read; declare it on the pointer itself", Selector(fn))
	}
	named, ok := types.Unalias(t).(*types.Named)
	if !ok || named.TypeArgs().Len() > 0 || named.TypeParams().Len() > 0 {
		// A method of a generic type, which whereIs refuses by its name.
		return "", nil
	}
	if isPointer {
		return "(*" + named.Obj().Name() + ")." + fn.Name.Name, nil
	}
	return named.Obj().Name() + "." + fn.Name.Name, nil
}

// Go starts a test in its package directory. A test can change directory
// before asking a scenario to read its source.
var testDir, testDirErr = os.Getwd()

// With -trimpath the runtime gives a package import path in place of
// the directory. Let Go resolve it in the test's module, including any
// ambiguous import errors. A dependency may have been replaced or vendored.
func packageDir(ctx context.Context, from, pkg string) (string, error) {
	b := building()
	args := append([]string{"list", "-find"}, b.flags...)
	cmd := exec.CommandContext(ctx, "go", append(args, "-f", "{{if and .Module .Module.Main}}{{.Dir}}{{end}}", pkg)...)
	cmd.Dir, cmd.Env = from, append(os.Environ(), b.env...)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("cannot locate source for %s: %w: %s", pkg, err, strings.TrimSpace(stderr.String()))
	}
	dir := strings.TrimSpace(string(out))
	if dir == "" || strings.Contains(dir, "\n") {
		return "", fmt.Errorf("ambiguous source for %s outside the main module; use functions from the test's module", pkg)
	}
	return dir, nil
}

// packageOf replaces trimmed names in places with their paths on disk.
// Read a test file if there is one, so the package includes its test files.
func packageOf(ctx context.Context, places []placed) (*checked, error) {
	first := places[0]
	if first.pkg == "command-line-arguments" {
		return nil, fmt.Errorf("the test was built from files named on the command line, so its package cannot be read; run go test on the package")
	}
	for _, p := range places {
		if p.pkg != first.pkg {
			return nil, fmt.Errorf("%s is of package %s and %s is of package %s; the functions read together are of one package", p.name, p.pkg, first.name, first.pkg)
		}
	}
	if strings.HasSuffix(first.pkg, "_test") {
		return nil, fmt.Errorf("%s is of %s, an external test package; write it in the package under test, so it reaches the unexported fields the callers use", first.name, first.pkg)
	}
	var dir, file string
	for i, p := range places {
		if !filepath.IsAbs(p.file) {
			if slashpath.Dir(p.file) != p.pkg {
				return nil, fmt.Errorf("the Go runtime places %s in %s outside package %s; remove line directives from the function", p.name, p.file, p.pkg)
			}
			if dir == "" {
				if testDirErr != nil {
					return nil, fmt.Errorf("cannot locate the test directory: %w", testDirErr)
				}
				var err error
				dir, err = packageDir(ctx, testDir, p.pkg)
				if err != nil {
					return nil, err
				}
			}
			p.file = filepath.Join(dir, slashpath.Base(p.file))
			places[i] = p
		}
		if _, err := os.Stat(p.file); err != nil {
			return nil, fmt.Errorf("cannot read source for %s: %w; check for a missing file or a line directive", p.name, err)
		}
		if file == "" || strings.HasSuffix(p.file, "_test.go") {
			file = p.file
		}
	}
	return parseIn(ctx, file)
}

// sourceOf reads the package that holds fn's code and returns fn's
// declaration or literal there.
func sourceOf(fn any) (*checked, ast.Node, error) {
	p, err := whereIs(fn)
	if err != nil {
		return nil, nil, err
	}
	places := []placed{p}
	src, err := packageOf(context.Background(), places)
	if err != nil {
		return nil, nil, err
	}
	node, err := places[0].find(src)
	return src, node, err
}
