package extract

import (
	"fmt"
	"go/token"
	"go/types"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// A stub runs where the check reads a call whose name is the stub's. A stub
// under a name no call can have runs nowhere, and says nothing: the check
// reads the real code, or follows the policy, where its author meant the
// stub to stand, and passes or fails on that.
//
// A name that some function has is not refused where the scenario reads no
// call of it. One map of stubs serves the scenarios of a package, and each
// of them reaches some of its calls only.

// misnamedStubs refuses each stub the check never asked for whose name is
// that of no function, method or function variable. It says the name such a
// call has, where it found one close to the stub's. A name the check did
// ask for is some function's, so what is refused does not depend on how far
// the check read.
func (l *lowerer) misnamedStubs() {
	called := slices.Sorted(maps.Keys(l.asked))
	for _, name := range slices.Sorted(maps.Keys(l.stubs)) {
		if l.asked[name] {
			continue
		}
		spelled, ok := l.spelling(name)
		if ok {
			continue
		}
		written, elsewhere := "", false
		if strings.Contains(name, "[") {
			written, elsewhere = closest(name, l.selectedNames())
		}
		// A call the check read under the stub's name but for its type
		// arguments says more than the name the type's declaration gives.
		hint := ""
		switch read, same := closest(name, called); {
		case same, spelled == "" && read != "":
			hint = "; the check reads a call of " + strconv.Quote(read)
		case elsewhere:
			// The package makes the call, where this scenario does not.
			hint = "; the check names that call " + strconv.Quote(written)
		case spelled != "":
			hint = "; the check names that call " + strconv.Quote(spelled)
			// A generic type declares its method with type parameters where
			// a call has types.
			if _, ok := l.spelling(spelled); !ok && strings.Contains(spelled, "[") {
				hint += ", with the call's types between the brackets"
			}
		}
		l.refusals++
		l.refused = append(l.refused, Refusal{Pos: l.position(l.stubs[name].Pos()), Message: "the stub " + strconv.Quote(name) +
			" names no function, method or function variable of the package or of a package it uses, so it stands in for no call: name a stub as a refusal names the call" + hint})
	}
}

// selectedNames lists what the check calls the methods the package's code
// selects.
func (l *lowerer) selectedNames() []string {
	names := map[string]bool{}
	for _, selection := range l.home.Info.Selections {
		if fn, ok := selection.Obj().(*types.Func); ok && !unresolved(fn) {
			names[l.calleeName(fn)] = true
		}
	}
	return slices.Sorted(maps.Keys(names))
}

// unresolved reports a method whose receiver names a type parameter, as a
// generic type declares it and generic code calls it. No call the check runs
// is of one: it reads generic code with the types of a call.
func unresolved(fn *types.Func) bool {
	recv := fn.Signature().Recv()
	return recv != nil && parameterIn(recv.Type())
}

// spelling reports whether name is what the check calls some function,
// method or function variable. Where it is not, and it leads to one whose
// name the check spells otherwise, spelling gives that name: a method by
// the type that declares it and not one that embeds that type, a function
// of the package without the package, a method of a generic type with its
// type arguments.
func (l *lowerer) spelling(name string) (string, bool) {
	if l.home.Pkg == nil {
		return "", true
	}
	if strings.Contains(name, "[") {
		if methods := l.instanceMethods(name); len(methods) > 0 {
			// The type that declares a method names it, and not an alias of
			// that type or one that embeds it. Some searches know a stub by
			// its name alone.
			return l.calleeName(methods[0].fn), !methods[0].indirect
		}
		// A shared map may name another instance used elsewhere in the package.
		if _, ok := l.methodSelected(name); ok {
			return name, true
		}
		for id := range l.home.Info.Instances {
			if fn, ok := l.info.use(id).(*types.Func); ok && l.instanceName(fn, l.functionInstance(id, fn)) == name {
				return name, true
			}
		}
	}
	var found []*types.Func
	parts := nameParts(name)
	if path := l.qualified[bare(name)]; path != "" {
		parts = append([]string{path}, nameParts(strings.TrimPrefix(name, path+"."))...)
	}
	switch len(parts) {
	case 1:
		found = l.functionsNamed(l.home.Pkg, parts[0])
	case 2, 3:
		if len(parts) == 2 {
			found = methodsNamed(l.home.Pkg, parts[0], parts[1])
		}
		for p := range reachablePackages(nil, l.home.Pkg) {
			if p.Name() != parts[0] && p.Path() != parts[0] {
				continue
			}
			if len(parts) == 2 {
				found = append(found, l.functionsNamed(p, parts[1])...)
			} else {
				found = append(found, methodsNamed(p, parts[1], parts[2])...)
			}
		}
	}
	if len(found) == 0 {
		return l.methodSelected(name)
	}
	spelled := ""
	for _, fn := range found {
		spelled = l.calleeName(fn)
		if spelled == name && !strings.Contains(name, "[") {
			return spelled, true
		}
	}
	return spelled, false
}

// methodSelected finds a method by the code that selects it, for a type no
// scope holds: an interface a field or a parameter writes out and gives no
// name, whose method the check calls interface{Now() int}.Now, as Go prints
// the type. It reports whether the package's code selects a method the check
// calls name, and otherwise gives the name of one that differs by its spaces
// alone, as the source writes interface{ Now() int }.
func (l *lowerer) methodSelected(name string) (string, bool) {
	unspaced := strings.NewReplacer(" ", "")
	spelled := ""
	for _, selection := range l.home.Info.Selections {
		fn, ok := selection.Obj().(*types.Func)
		if !ok || unresolved(fn) {
			continue
		}
		switch called := l.calleeName(fn); {
		case called == name:
			return called, true
		case unspaced.Replace(called) == unspaced.Replace(name):
			spelled = called
		}
	}
	return spelled, false
}

// nameParts splits a stub's name at its dots, but for those between the
// brackets of type arguments.
func nameParts(name string) []string {
	var parts []string
	depth, start := 0, 0
	for i, r := range name {
		switch {
		case r == '[':
			depth++
		case r == ']':
			depth--
		case r == '.' && depth == 0:
			parts = append(parts, name[start:i])
			start = i + 1
		}
	}
	return append(parts, name[start:])
}

// functionsNamed gives the function of that name in p, or a variable of
// another package that holds a function, as the function a stub for it
// stands in for (see seamOf).
func (l *lowerer) functionsNamed(p *types.Package, name string) []*types.Func {
	switch obj := p.Scope().Lookup(name).(type) {
	case *types.Func:
		return []*types.Func{obj}
	case *types.Var:
		if p != l.home.Pkg {
			if fn := variableFunc(obj); fn != nil {
				return []*types.Func{fn}
			}
		}
	}
	return nil
}

// methodsNamed gives the method of that name of a type of p, where the type
// is written with or without type arguments. error is a type of every
// package.
func methodsNamed(p *types.Package, typ, method string) []*types.Func {
	typ, _, _ = strings.Cut(typ, "[")
	obj := p.Scope().Lookup(typ)
	if obj == nil {
		obj = types.Universe.Lookup(typ)
	}
	name, ok := obj.(*types.TypeName)
	if !ok {
		return nil
	}
	// A method with a pointer receiver is one of the pointer's.
	t := name.Type()
	if !types.IsInterface(t) {
		t = types.NewPointer(t)
	}
	found, _, _ := types.LookupFieldOrMethod(t, true, p, method)
	if fn, ok := found.(*types.Func); ok {
		return []*types.Func{fn}
	}
	return nil
}

// closest gives the name among called that a stub named name was most
// likely written for, or "". same reports the same name with other type
// arguments or none, as core.Stream.Recv for core.Stream[Event].Recv.
// Otherwise it is a name one or two letters away, or else the same function
// or method of another type or package.
func closest(name string, called []string) (best string, same bool) {
	for _, c := range called {
		if bare(c) == bare(name) && (best == "" || distance(name, c) < distance(name, best)) {
			best = c
		}
	}
	if best != "" {
		return best, true
	}
	least := 3
	for _, c := range called {
		if d := distance(name, c); d < least {
			best, least = c, d
		}
	}
	if best != "" {
		return best, false
	}
	last := func(s string) string { return s[strings.LastIndex(s, ".")+1:] }
	for _, c := range called {
		if last(c) == last(name) {
			return c, false
		}
	}
	return "", false
}

// bare gives a name without its type arguments.
func bare(name string) string {
	var b strings.Builder
	depth := 0
	for _, r := range name {
		switch {
		case r == '[':
			depth++
		case r == ']':
			depth--
		case depth == 0:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// distance counts the letters to add, drop or change to turn a into b.
func distance(a, b string) int {
	row := make([]int, len(b)+1)
	for j := range row {
		row[j] = j
	}
	for i := 1; i <= len(a); i++ {
		diagonal := row[0]
		row[0] = i
		for j := 1; j <= len(b); j++ {
			change := diagonal
			if a[i-1] != b[j-1] {
				change++
			}
			diagonal = row[j]
			row[j] = min(change, row[j]+1, row[j-1]+1)
		}
	}
	return row[len(b)]
}

// findStubInstances finds the method each stub named with type arguments
// stands in for. An alias, byte and uint8, or a constant length of an array
// give one instance several names, so a call looks for its instance and not
// only for its name. Two names of one instance are refused, as only one of
// the stubs could run, and so is one name of two instances.
func (l *lowerer) findStubInstances() {
	for _, name := range slices.Sorted(maps.Keys(l.stubs)) {
		methods := l.instanceMethods(name)
		if len(methods) == 0 {
			continue
		}
		first, last := methods[0], methods[len(methods)-1]
		if len(methods) > 1 {
			// resolveStubs settles which package declares the type itself.
			if first.target.origin == last.target.origin {
				l.refuse(l.stubs[name].Pos(), "%s", severalInstances(name, l.fullName(first.fn, first.target), l.fullName(last.fn, last.target)))
			}
			continue
		}
		if first.indirect {
			continue
		}
		for _, other := range slices.Sorted(maps.Keys(l.stubInstances)) {
			if l.stubInstances[other].same(first.target) {
				l.refuse(l.stubs[name].Pos(), "the stubs %q and %q name one call, and only one of them could run: keep one", other, name)
			}
		}
		if l.stubInstances == nil {
			l.stubInstances = map[string]functionInstance{}
		}
		l.stubInstances[name] = first.target
	}
}

// pathQualified matches a type or a constant written with the import path
// of its package.
var pathQualified = regexp.MustCompile(`(\w[\w.~-]*(?:/[\w.~-]+)+)\.(\w+)`)

// namedMethod is what a stub's name spells with a type and its arguments.
type namedMethod struct {
	fn     *types.Func
	target functionInstance
	// indirect is set where the name's type is not the one that declares
	// the method: it embeds that type, or is an alias of it.
	indirect bool
}

// instanceMethods gives the method that name, as crate[event].get, spells
// with a type and its arguments: none where Go finds no such type or
// method, and two where a package's name in it may mean either of two.
func (l *lowerer) instanceMethods(name string) []namedMethod {
	parts := nameParts(name)
	method := parts[len(parts)-1]
	if !strings.Contains(name, "[") || len(parts) < 2 || l.home.Pkg == nil {
		return nil
	}
	text := pathQualified.ReplaceAllStringFunc(strings.TrimSuffix(name, "."+method), func(s string) string {
		m := pathQualified.FindStringSubmatch(s)
		if p := importedFrom(l.home.Pkg, m[1]); p != nil {
			return pathIdent(p) + "." + m[2]
		}
		return s
	})
	var found []namedMethod
	for _, scope := range l.stubScopes() {
		tv, err := types.Eval(token.NewFileSet(), scope, token.NoPos, text)
		if err != nil || !tv.IsType() {
			continue
		}
		named, ok := types.Unalias(tv.Type).(*types.Named)
		if !ok || named.TypeArgs().Len() == 0 {
			continue
		}
		obj, _, _ := types.LookupFieldOrMethod(named, true, l.home.Pkg, method)
		fn, ok := obj.(*types.Func)
		if !ok {
			continue
		}
		recv := fn.Signature().Recv()
		declaring, _ := receiverOf(recv)
		_, alias := tv.Type.(*types.Alias)
		m := namedMethod{fn, functionInstance{fn.Origin(), receiverTypeArgs(recv)}, alias || !types.Identical(declaring, named)}
		if !slices.ContainsFunc(found, func(o namedMethod) bool { return o.target.same(m.target) }) {
			found = append(found, m)
		}
	}
	return found
}

// pathIdent is an identifier for a package that no other object has.
func pathIdent(p *types.Package) string { return fmt.Sprintf("path%x", p.Path()) }

// stubScopes gives the scopes that the types in a stub's name are read in.
// Each holds the types and constants of the package by their names alone,
// and every package it reaches by that package's name, as the check prints
// types. A name stands for a package this one imports before any other. The
// two scopes differ only where it stands for two alike.
func (l *lowerer) stubScopes() []*types.Package {
	if l.typeScopes != nil || l.home.Pkg == nil {
		return l.typeScopes
	}
	// The closest package of a path is the one the package's own code uses.
	reached := map[string]*types.Package{}
	for p := range reachablePackages(nil, l.home.Pkg) {
		if reached[p.Path()] == nil {
			reached[p.Path()] = p
		}
	}
	paths := slices.Sorted(maps.Keys(reached))
	for range 2 {
		// Go takes the unexported fields of a struct written in a name to
		// be of the package with this path.
		scope := types.NewPackage(l.home.Pkg.Path(), l.home.Pkg.Name())
		for _, name := range l.home.Pkg.Scope().Names() {
			switch obj := l.home.Pkg.Scope().Lookup(name).(type) {
			case *types.TypeName, *types.Const:
				scope.Scope().Insert(obj)
			}
		}
		for _, near := range []bool{true, false} {
			for _, path := range paths {
				p := reached[path]
				if p == l.home.Pkg || (directImport(l.home.Pkg, path) != nil) != near {
					continue
				}
				// The first object under a name keeps it.
				scope.Scope().Insert(types.NewPkgName(token.NoPos, scope, p.Name(), p))
				scope.Scope().Insert(types.NewPkgName(token.NoPos, scope, pathIdent(p), p))
			}
		}
		l.typeScopes = append(l.typeScopes, scope)
		slices.Reverse(paths)
	}
	return l.typeScopes
}

// nameable qualifies a type argument so that a stub's name can hold it:
// by the package's name, or by its import path where the name may stand for
// something else.
func (l *lowerer) nameable(p *types.Package) string {
	if p == l.home.Pkg {
		return ""
	}
	for _, scope := range l.stubScopes() {
		if named, ok := scope.Scope().Lookup(p.Name()).(*types.PkgName); !ok || named.Imported().Path() != p.Path() {
			return p.Path()
		}
	}
	return p.Name()
}

// A short key in a shared stub map must have the same meaning in every
// actor, including calls in initializers, and in every package the check
// follows. The scenario's package is resolved before discovery, and any
// other when the check first enters one of its bodies.
func (l *lowerer) resolveStubs(pkg *types.Package, info *types.Info) {
	if len(l.stubs) == 0 || l.admitted[pkg] {
		return
	}
	if l.admitted == nil {
		l.admitted, l.stubOwners, l.qualified = map[*types.Package]bool{}, map[string]map[string]bool{}, map[string]string{}
	}
	l.admitted[pkg] = true
	owners := l.stubOwners
	for _, obj := range info.Uses {
		p := obj.Pkg()
		if p == nil || p == l.home.Pkg {
			continue
		}
		fn, ok := obj.(*types.Func)
		if !ok {
			v, ok := obj.(*types.Var)
			if !ok || v.Parent() != p.Scope() {
				continue
			}
			fn = variableFunc(v)
			if fn == nil {
				continue
			}
		}
		name := bare(l.shortName(fn))
		if owners[name] == nil {
			owners[name] = map[string]bool{}
		}
		owners[name][p.Path()] = true
	}
	for name := range l.stubs {
		key := bare(name)
		for p := range reachablePackages(nil, l.home.Pkg) {
			if p.Path() != p.Name() && strings.HasPrefix(key, p.Path()+".") && len(p.Path()) > len(l.qualified[key]) {
				l.qualified[key] = p.Path()
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(l.stubs)) {
		key := bare(name)
		paths := owners[key]
		// The import path of a standard package such as strings is a short
		// name too. Only a package this one can name competes for the key.
		// The test framework imports most of the others.
		path, rest, _ := strings.Cut(key, ".")
		if paths[path] {
			for other := range paths {
				l.qualified[other+"."+rest] = other
			}
			continue
		}
		var meanings []string
		for other := range paths {
			meanings = append(meanings, other+"."+rest)
		}
		if p := directImport(l.home.Pkg, path); p != nil && l.declares(p, rest) {
			// A stub under its full path settles what another call runs.
			meanings = slices.DeleteFunc(meanings, func(full string) bool { return l.qualified[full] != "" })
			if len(meanings) > 0 {
				meanings = append(meanings, key)
			}
		}
		if len(meanings) > 1 {
			slices.Sort(meanings)
			l.refuse(l.stubs[name].Pos(), "ambiguous stub %q may stand for %s: use the package import path", name, strings.Join(meanings, " or "))
		}
	}
}

// declares reports whether p has the function, function variable or method
// a stub names after the package, as Count or Builder.Len.
func (l *lowerer) declares(p *types.Package, name string) bool {
	if typ, method, ok := strings.Cut(name, "."); ok {
		return len(methodsNamed(p, typ, method)) != 0
	}
	return len(l.functionsNamed(p, name)) != 0
}
