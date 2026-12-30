package scandests

import (
	"fmt"
	"testing"
	"time"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenarios/scandests/pg"
	"go.kenn.io/go2tla/internal/scenariotest"
)

// fakeTx answers each statement with a fake row, which writes what the
// statement's row holds through the pointers Scan is given.
type fakeTx struct{ s *store }

type fakeRow struct {
	s   *store
	sql string
}

// fakeRows gives two sessions: the first belongs to a scene, and
// the second's scene columns are NULL.
type fakeRows struct {
	s  *store
	at int
}

func (tx *fakeTx) QueryRow(sql string, _ ...any) pg.Row { return &fakeRow{s: tx.s, sql: sql} }

func (tx *fakeTx) Query(string, ...any) (pg.Rows, error) { return &fakeRows{s: tx.s}, nil }

func (r *fakeRow) Scan(dest ...any) error {
	if r.s.blank {
		return nil
	}
	switch r.sql {
	case "SELECT operation":
		id, _ := dest[0].(*pg.ID)
		*id = pg.ID{1}
		reason, _ := dest[1].(*string)
		*reason = "lost"
		attempts, _ := dest[2].(*int64)
		*attempts = 2
		actor, _ := dest[3].(*pg.ID)
		*actor = pg.ID{7}
		job, _ := dest[4].(*pg.ID)
		*job = pg.ID{8}
		frame, _ := dest[5].(*int64)
		*frame = 3
	case "SELECT frame":
		frame, _ := dest[0].(*int64)
		*frame = 3
	case "SELECT cutoff":
		cutoff, _ := dest[0].(*int64)
		*cutoff = 5
	case "UPDATE jobs":
		removing, _ := dest[0].(*bool)
		*removing = true
	case "SELECT session":
		scanSession(dest, 4, true)
		if len(dest) == 7 {
			now, _ := dest[6].(*int64)
			*now = 9
		}
	default:
		panic("unexpected statement")
	}
	return nil
}

// scanSession writes a session's row: its generation, and its
// scene where it has one.
func scanSession(dest []any, generation int64, hasScene bool) {
	project, _ := dest[0].(*pg.ID)
	*project = pg.ID{1}
	gen, _ := dest[1].(*int64)
	*gen = generation
	if hasScene {
		scene, _ := dest[2].(*pg.ID)
		*scene = pg.ID{5}
		sceneGen, _ := dest[3].(*pg.Int8)
		*sceneGen = pg.Int8{Int64: 6, Valid: true}
		label, _ := dest[4].(*pg.Text)
		*label = pg.Text{String: "intro", Valid: true}
	}
	issued, _ := dest[5].(*time.Time)
	*issued = time.Unix(1, 0)
}

func (r *fakeRows) Next() bool {
	r.at++
	return r.at <= 2
}

func (r *fakeRows) Scan(dest ...any) error {
	if r.s.blank {
		return nil
	}
	scanSession(dest, int64(3+r.at), r.at == 1)
	return nil
}

func (r *fakeRows) Err() error { return nil }

func fresh() *store {
	s := &store{id: pg.ID{1}}
	s.tx = &fakeTx{s: s}
	return s
}

// blank is a store whose rows write nothing through what Scan is given.
func blank() *store {
	s := fresh()
	s.blank = true
	return s
}

// check runs one caller against the rule: it holds where the rows write
// what they hold, in Go and in the model, and breaks where they write
// nothing, so the rule rests on what Scan wrote reaching what the code
// reads after it.
func check(t *testing.T, run func(*store), name string, rule func(*store) bool) {
	t.Helper()
	for _, setup := range []func() *store{fresh, blank} {
		s := setup()
		run(s)
		if rule(s) == s.blank {
			t.Fatalf("Go: the rule is %v where blank is %v", rule(s), s.blank)
		}
	}
	of := func(setup func() *store) modelcheck.Scenario[*store] {
		return scenariotest.One(setup, run, name, rule)
	}
	of(fresh).Verify(t, "")
	of(blank).ExpectViolation(t, "", name)
}

// A scan given the address of a field reached through a pointer to a
// struct of another package, as &scope.Actor.ID, writes that field: the
// code reads it through the pointer and through the struct it is in.
func TestAScanFillsAFieldReachedThroughAPointer(t *testing.T) {
	check(t, (*store).claim, "Loaded", func(s *store) bool {
		return !s.done || !s.failed && s.actor == 7 && s.work.scope.Frame == 3 && s.work.attempts == 2 &&
			s.work.prior == "lost" && s.work.scope.Queue == "render" && s.work.scope.Actor.Kind == "worker"
	})
}

// A scan given the address of a named result writes the result the
// function returns.
func TestAScanFillsANamedResult(t *testing.T) {
	check(t, (*store).cancel, "Canceled", func(s *store) bool {
		return !s.done || !s.failed && s.removing && s.cutoff == 5
	})
}

// A scan given the addresses a method of a local scanner returns writes
// the scanner's fields, which the code reads after it.
func TestAScanFillsTheFieldsOfALocalScanner(t *testing.T) {
	check(t, (*store).read, "Read", func(s *store) bool {
		return !s.done || !s.failed && s.session.Generation == 4 && s.scene == 5 && s.session.SceneGen == 6 &&
			s.session.Label == "intro" && s.cutoff == 9
	})
}

// Each turn of a loop has a scanner of its own: the second row's NULL
// scene leaves the second session without the first one's.
func TestEachRowHasAScannerOfItsOwn(t *testing.T) {
	check(t, (*store).list, "Listed", func(s *store) bool {
		return !s.done || !s.failed && s.count == 2 && s.session.Generation == 4 && s.session.SceneGen == 6 &&
			s.second.Generation == 5 && s.second.SceneGen == 0 && s.second.Label == ""
	})
}

// tally is what the rows of TestScanAddressesAgreeWithGo end with.
type tally struct {
	tx      pg.Tx
	n, m, k int64
}

func newTally() *tally { return &tally{tx: &fakeTx{s: &store{}}} }

// scanFrame scans a frame, 3, into the scope it is given.
func scanFrame(tx pg.Tx, scope *pg.Scope) { _ = tx.QueryRow("SELECT frame").Scan(&scope.Frame) }

// scanned scans a session through a scanner it is given by value, and
// gives the scene generation its copy then holds.
func scanned(tx pg.Tx, scanner rowScanner) int64 {
	var sess session
	_ = tx.QueryRow("SELECT session").Scan(scanner.destinations(&sess)...)
	return scanner.sceneGen.Int64
}

// Each row ends in the model as it ends in Go: the field a scan writes is
// the one field, however its struct is reached, a copy of the struct is
// another, and a local scanner is one variable for as long as Go keeps it.
func TestScanAddressesAgreeWithGo(t *testing.T) {
	scenariotest.AsGo(t, newTally, map[string]func(*tally){
		"a scope in a field, in an object of its own and in a local": func(b *tally) {
			w := &work{}
			scanFrame(b.tx, &w.scope)
			made := new(pg.Scope)
			scanFrame(b.tx, made)
			var local pg.Scope
			scanFrame(b.tx, &local)
			b.n, b.m, b.k = w.scope.Frame, made.Frame, local.Frame
		},
		"a copy made before the scan, and a store of the struct after it": func(b *tally) {
			w := &work{}
			w.scope.Frame = 1
			before := w.scope
			scope := &w.scope
			_ = b.tx.QueryRow("SELECT frame").Scan(&scope.Frame)
			after := *scope
			*scope = pg.Scope{}
			b.n, b.m, b.k = before.Frame, after.Frame, w.scope.Frame
		},
		"a scanner given by value is the callee's own": func(b *tally) {
			var scanner rowScanner
			b.n = scanned(b.tx, scanner)
			b.m = scanner.sceneGen.Int64
		},
		"one scanner for every row keeps the first row's scene": func(b *tally) {
			rows, _ := b.tx.Query("SELECT sessions")
			var scanner rowScanner
			for rows.Next() {
				var sess session
				_ = rows.Scan(scanner.destinations(&sess)...)
				scanner.finish(&sess)
				b.n = b.n*10 + sess.SceneGen
			}
		},
		"a scanner whose method gets the addresses from another of its methods": func(b *tally) {
			var scanner rowScanner
			var sess session
			_ = b.tx.QueryRow("SELECT session").Scan(scanner.all(&sess)...)
			scanner.finish(&sess)
			b.n, b.m = sess.SceneGen, scanner.sceneGen.Int64
		},
		"a copy of a scanner keeps what it held": func(b *tally) {
			var scanner rowScanner
			var sess session
			before := scanner
			_ = b.tx.QueryRow("SELECT session").Scan(scanner.destinations(&sess)...)
			after := scanner
			scanner.sceneGen.Int64 = 1
			b.n, b.m, b.k = before.sceneGen.Int64, after.sceneGen.Int64, scanner.sceneGen.Int64
		},
	}, func(b *tally) string {
		return fmt.Sprintf(`Box["n"] = %d /\ Box["m"] = %d /\ Box["k"] = %d`, b.n, b.m, b.k)
	})
}
