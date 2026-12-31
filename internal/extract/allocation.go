package extract

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"path/filepath"
	"strconv"
	"strings"

	"go.kenn.io/go2tla/internal/tla"
)

// An allocation advances the caller's pool counter. The model cannot
// emit that step conditionally on the left operand of && or ||.
func (l *lowerer) canAllocate(e ast.Expr) bool {
	if len(l.guards) == 0 {
		return true
	}
	l.refuse(e.Pos(), "%s makes an object on the right of && or ||, which a scenario check does not read yet. This is a limit of the tool, not something to change in the code", types.ExprString(e))
	return false
}

// siteKey is where a site is and the type of what it makes. All the
// packages of a check share one file set, so pos is a file and an offset
// in it. A line directive changes neither.
type siteKey struct {
	pos token.Pos
	typ string
	// instance labels the type arguments of a library body, in which one
	// place makes maps or variables of several types.
	instance string
}

// An object identity includes the column only when two allocations
// of the same type share a line. A line directive cannot alias them.
type siteLocation struct {
	typ, position string
	lineOnly      bool
	// The package and type arguments of a library body. Its sites are
	// named by them, and never change the name of a site of the scenario.
	pkg, instance string
}

func (l *lowerer) site(pos token.Pos, typ string) *site {
	key := siteKey{pos: pos, typ: typ}
	var library string
	if l.pkg.Pkg != l.home.Pkg {
		library, key.instance = l.pkg.Pkg.Path(), l.info.instanceKey()
	}
	if s := l.sites[key]; s != nil {
		return s
	}
	s := &site{index: len(l.p.sites) + 1, typ: typ, pos: l.position(pos), qualifier: library, instance: key.instance}
	if l.locations == nil {
		l.locations = make(map[siteLocation]*site)
	}
	exact := siteLocation{typ, s.pos.String(), false, library, key.instance}
	if l.locations[exact] != nil {
		l.refuse(pos, "a line directive gives this allocation the position of another, and a scenario check names objects by where they are made: remove the directive")
	}
	line := siteLocation{typ, filepath.Base(s.pos.Filename) + ":" + strconv.Itoa(s.pos.Line), true, library, key.instance}
	if other := l.locations[line]; other != nil {
		if library == "" && (other.pos.Filename != s.pos.Filename || other.qualifier != "") {
			// Use import paths, never machine-specific absolute paths.
			s.qualifier = l.sitePackage(pos)
			for prior, site := range l.sites {
				if prior.typ != typ || prior.instance != "" || site.pos.Line != s.pos.Line || filepath.Base(site.pos.Filename) != filepath.Base(s.pos.Filename) {
					continue
				}
				site.qualifier = l.sitePackage(prior.pos)
				if s.qualifier == "" || site.qualifier == "" || site.qualifier == s.qualifier && site.pos.Column == s.pos.Column {
					l.refuse(pos, "cannot distinguish allocation sites at %s and %s", site.pos, s.pos)
				}
			}
		}
		s.column, other.column = true, true
	}
	l.locations[exact], l.locations[line] = s, s
	l.sites[key] = s
	l.p.sites = append(l.p.sites, s)
	return s
}

func (l *lowerer) sitePackage(pos token.Pos) string {
	file := l.pkg.Fset.File(pos)
	for pkg, src := range l.pkg.Source {
		for _, f := range src.Syntax {
			if l.pkg.Fset.File(f.Pos()) == file {
				return pkg.Path()
			}
		}
	}
	return ""
}

// Each routine has its own pool at a site, even when it calls the
// same allocator several times. Both lists retain source order.
//
// One place may make objects that hold several types, as a generic function
// called with several does, or Scan(&n, &name). Two paths of a step may then
// have made different ones there, so each type has identities of its own, and
// an object's identity fixes the kind of what it holds (see boxes.go). The
// pools of one place and routine count together.
type sitePool struct {
	*site
	r *routine
	// holds labels the Go type of what the objects hold, or is "" where the
	// site's type says what that is.
	holds string
	// of is the Go type holds labels, or nil.
	of       types.Type
	capacity *int
	ids      []string
}

type poolUse struct {
	pc   int
	pool *sitePool
}

// A pool supplies one caller's object identities at one place in the
// source. The caller takes the next identity only when it makes an object.
type objectPool struct {
	next, advance string
	full, halt    string
}

func (l *lowerer) pool(pos token.Pos, kind string, holds types.Type) objectPool {
	s := l.site(pos, kind)
	made := &sitePool{site: s, r: l.r, of: holds, capacity: new(int)}
	if holds != nil {
		made.holds = l.typeLabel(holds)
	}
	known := false
	for _, p := range s.pools {
		s.several = s.several || p.holds != made.holds
		if p.r == l.r {
			made.capacity = p.capacity
			if known = p.holds == made.holds; known {
				made = p
				break
			}
		}
	}
	if !known {
		s.pools = append(s.pools, made)
		l.r.pools = append(l.r.pools, made)
	}
	// All pools of a multi-result call belong to the next instruction.
	l.r.allocations = append(l.r.allocations, poolUse{len(l.r.instrs) + 1, made})
	name := made.name()
	if l.r.instances != nil {
		name += "[s.me]"
	}
	index := strconv.Itoa(s.index)
	count := "s.a[" + index + "]"
	return objectPool{
		next:    name + "[" + count + " + 1]",
		advance: "!.a[" + index + "] = @ + 1",
		full:    count + " = " + strconv.Itoa(poolSize),
		halt:    "GoHalt(s, " + quote(fmt.Sprintf("this place made %d objects, the most one caller may make at one place, at %s", poolSize, s.pos)) + ")",
	}
}

// name is the constant that lists the pool's objects.
func (p *sitePool) name() string {
	name := fmt.Sprintf("GoPool%d_%d", p.index, p.r.index)
	n := 1
	for _, other := range p.pools {
		if other == p {
			break
		}
		if other.r == p.r {
			n++
		}
	}
	if n > 1 {
		name += "_" + strconv.Itoa(n)
	}
	return name
}

// put takes the identity bound to new and adds the object to heap.
func (p objectPool) put(object, heap string) string {
	return p.advance + ", !.h = (new :> " + object + ") @@ " + heap
}

// An allocation stores object in the heap and gives result to the
// caller. result names the new object as new, directly or in a slice or
// interface. Where isNil holds, the caller gets nilValue and uses no
// identity.
type allocation struct {
	kind, object, result string
	// holds is the Go type of what the object holds, or nil where kind alone
	// says what that is.
	holds           types.Type
	isNil, nilValue string
	// Fields that live in separate heap cells.
	cells cellLayout
}

// objectAt puts a new object's identity in the slot key.
func (l *lowerer) objectAt(pos token.Pos, key, value, kind string, holds types.Type) {
	l.makeObject(pos, key, allocation{kind: kind, holds: holds, object: value, result: "new"})
}

// makeObject uses one instruction and leaves the statement's slots as
// they are. A new map starts with no marks from range loops.
func (l *lowerer) makeObject(pos token.Pos, key string, a allocation) {
	pool := l.pool(pos, a.kind, a.holds)
	if marks := l.callerMarks(); marks != nil && a.holds != nil {
		writeAll(marks, a.holds)
	}
	var store string
	if len(a.cells) == 0 {
		store = pool.put(a.object, "@")
	} else {
		// Evaluate the record once before splitting it into cells.
		var entries strings.Builder
		l.storeRecord("new", "made", a.cells, func(id, value string) {
			entries.WriteString("(" + id + " :> " + value + ") @@ ")
		})
		store = pool.advance + ", !.h = LET made == " + a.object + " IN " + entries.String() + "@"
	}
	if a.kind == mapSite {
		store += ", !.w = (new :> {}) @@ @"
	}
	full := pool.full
	next := l.next()
	made := "LET new == " + pool.next + " IN " + tla.Transition(next, store, write(key)+" = "+a.result)
	if l.giving.chosen != "" {
		// An object the call does not give uses its identity up, so those
		// after it have the same ones on every path.
		none := `""`
		if a.kind == arraySite {
			none = nilSlice
		}
		made = tla.If(l.giving.chosen, made, tla.Transition(next, pool.advance, write(key)+" = "+none))
	}
	if a.isNil != "" {
		full = "~(" + a.isNil + ") /\\ " + full
		made = tla.If(a.isNil, tla.Transition(next, write(key)+" = "+a.nilValue), made)
	}
	l.check(full, pool.halt)
	l.emit(pos, made)
}
