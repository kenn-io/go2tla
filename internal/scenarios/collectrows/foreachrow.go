package collectrows

import (
	"sync"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"go.kenn.io/go2tla/internal/scenarios/collectrows/elsewhere"
)

// each reads the listing with a function that writes what the ledger
// holds.
func (l *ledger) each() {
	var value string
	_, err := pgx.ForEachRow(l.listing(), []any{&value}, func() error {
		l.trace += "f"
		l.count++
		if l.count == l.refusing {
			return errScan
		}
		l.last = value
		return nil
	})
	l.failed, l.scanned = err != nil, value
}

// eachTwice reads a listing, and then one whose first row cannot be
// scanned.
func (l *ledger) eachTwice() {
	for range 2 {
		l.each()
		l.failing = 1
	}
}

func tagged() *ledger {
	return &ledger{rows: 2, columns: 1, tag: pgconn.NewCommandTag("SELECT 2")}
}

// eachTagged writes down the tag of a listing that is read, and then that
// of one whose first row cannot be scanned. One call reads both. A tag
// another package makes may be empty in the check, which tells nothing
// apart.
func (l *ledger) eachTagged() {
	if l.tag == (pgconn.CommandTag{}) {
		l.untagged = true
		return
	}
	for range 2 {
		tag, _ := pgx.ForEachRow(l.listing(), []any{&l.row}, l.note)
		switch tag {
		case l.tag:
			l.tags += "T"
		case pgconn.CommandTag{}:
			l.tags += "0"
		}
		l.failing = 1
	}
}

// note is each's function as one of the package.
func (l *ledger) note() error {
	l.trace += "f"
	l.count++
	return nil
}

func (l *ledger) eachNoted() {
	_, err := pgx.ForEachRow(l.listing(), []any{&l.row}, l.note)
	l.failed, l.scanned = err != nil, l.row
}

// eachNil reads rows that are nil.
func (l *ledger) eachNil() {
	var rows pgx.Rows
	_, err := pgx.ForEachRow(rows, nil, l.note)
	l.failed = err != nil
}

// eachNilGuarded does so under a deferred recover.
func (l *ledger) eachNilGuarded() {
	defer l.recover()
	l.eachNil()
}

func (l *ledger) recover() {
	if recover() != nil {
		l.recovered = true
	}
}

// eachTorn has a function that stops the program on a row.
func (l *ledger) eachTorn() {
	var value string
	var none []string
	_, _ = pgx.ForEachRow(l.listing(), []any{&value}, func() error {
		l.last = none[l.count]
		return nil
	})
}

func (l *ledger) eachTornGuarded() {
	defer l.recover()
	l.eachTorn()
}

// eachElsewhere has a function of another package.
func (l *ledger) eachElsewhere() {
	l.failed = l.readElsewhere() != nil
}

// eachElsewhereItself makes the call itself.
func (l *ledger) eachElsewhereItself() {
	_, err := pgx.ForEachRow(l.listing(), []any{&l.row}, elsewhere.Note)
	l.failed = err != nil
}

func (l *ledger) readElsewhere() error {
	var value string
	_, err := pgx.ForEachRow(l.listing(), []any{&value}, elsewhere.Note)
	return err
}

// board counts the plans of a catalog, which two refreshes may count at
// once.
type board struct {
	mu    sync.Mutex
	plans int
}

func emptyBoard() *board { return &board{} }

func listing() pgx.Rows { return (&ledger{rows: 2, columns: 1}).listing() }

// refresh counts the plans of a listing from none, under one lock.
func (b *board) refresh() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.plans = 0
	var plan string
	_, _ = pgx.ForEachRow(listing(), []any{&plan}, func() error {
		b.plans++
		return nil
	})
}

// refreshByRow takes the lock for each plan, so another refresh can start
// between two of them.
func (b *board) refreshByRow() {
	b.mu.Lock()
	b.plans = 0
	b.mu.Unlock()
	var plan string
	_, _ = pgx.ForEachRow(listing(), []any{&plan}, func() error {
		b.mu.Lock()
		defer b.mu.Unlock()
		b.plans++
		return nil
	})
}
