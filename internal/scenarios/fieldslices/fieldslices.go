// Package fieldslices holds the fixtures for a slice of an array that a
// field holds, given to a call that may write into it or keep it: a query
// argument of a transaction, as binding.Thumbprint[:] is given to
// pgx.Tx.QueryRow.
package fieldslices

import (
	"context"
	"io"
	"strings"
	"sync"

	"go.kenn.io/go2tla/internal/scenarios/fieldslices/db"
)

// binding names an installation by the thumbprint of its key, as a struct
// a gateway is given by value does.
type binding struct {
	generation int64
	algorithm  string
	thumbprint [32]byte
	other      [32]byte
}

// reservation holds a binding by value beside a digest of its own.
type reservation struct {
	binding binding
	csr     [32]byte
}

// lease is what a gateway gives back: the reservation it was given.
type lease struct {
	id          int
	reservation reservation
}

// proof holds a digest a request may leave out.
type proof struct {
	current *[32]byte
}

// receipt holds the identifier a query filled, as a stored token's does.
type receipt struct {
	accessID [32]byte
}

// ledger is the database the fake transaction reads and writes: which key
// holds the reservation, and what each gateway made of the answer.
type ledger struct {
	mu       sync.Mutex
	held     bool
	owner    byte
	reserved int
	conflict int
	seen     int
	count    int
	tx       db.Tx
	rows     []receipt
	ids      [][32]byte
}

// reserve asks the database to reserve the binding and decides from the
// outcome the query gives, as a gateway of one statement does.
func (l *ledger) reserve(ctx context.Context, tx db.Tx, b binding) {
	var outcome string
	err := tx.QueryRow(ctx, `SELECT outcome FROM reserve($1, $2, $3)`,
		b.generation, b.algorithm, b.thumbprint[:],
	).Scan(&outcome)
	if err != nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	switch outcome {
	case "reserved":
		l.reserved++
	case "conflict":
		l.conflict++
	}
}

// reserveOther gives the query another array of the binding.
func (l *ledger) reserveOther(ctx context.Context, tx db.Tx, b binding) {
	var outcome string
	err := tx.QueryRow(ctx, `SELECT outcome FROM reserve($1, $2, $3)`,
		b.generation, b.algorithm, b.other[:],
	).Scan(&outcome)
	if err != nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	switch outcome {
	case "reserved":
		l.reserved++
	case "conflict":
		l.conflict++
	}
}

func key(first byte) binding {
	return binding{generation: 1, algorithm: "ES256", thumbprint: [32]byte{first}, other: [32]byte{9}}
}

// first and second reserve under two keys.
func (l *ledger) first()  { l.reserve(context.Background(), l.tx, key(1)) }
func (l *ledger) second() { l.reserve(context.Background(), l.tx, key(2)) }

// firstOther and secondOther give the query an array both keys hold the
// same.
func (l *ledger) firstOther()  { l.reserveOther(context.Background(), l.tx, key(1)) }
func (l *ledger) secondOther() { l.reserveOther(context.Background(), l.tx, key(2)) }

// stamped gives a statement a slice of an array in a struct held by value,
// and reads the array after: the statement writes into the slice, which
// shares the array.
func (l *ledger) stamped() {
	b := key(1)
	if _, err := l.tx.Exec(context.Background(), `SELECT stamp($1)`, b.thumbprint[:]); err != nil {
		return
	}
	l.seen = int(b.thumbprint[0])
}

// stampedCopy gives the statement a copy, which the array does not share.
func (l *ledger) stampedCopy() {
	b := key(1)
	given := b.thumbprint
	if _, err := l.tx.Exec(context.Background(), `SELECT stamp($1)`, given[:]); err != nil {
		return
	}
	l.seen = int(b.thumbprint[0])
}

// acquired gives a gateway a reservation by value and reads what the
// lease it gives back holds.
func (l *ledger) acquired() {
	got := l.acquire(context.Background(), reservation{binding: key(1), csr: [32]byte{3}})
	l.seen = int(got.reservation.binding.thumbprint[0])*10 + int(got.reservation.csr[0])
}

// acquiredCopy gives the statements copies of the arrays.
func (l *ledger) acquiredCopy() {
	r := reservation{binding: key(1), csr: [32]byte{3}}
	thumbprint, csr := r.binding.thumbprint, r.csr
	if _, err := l.tx.Exec(context.Background(), `SELECT stamp($1)`, thumbprint[:]); err != nil {
		return
	}
	if _, err := l.tx.Exec(context.Background(), `SELECT stamp($1)`, csr[:]); err != nil {
		return
	}
	l.seen = int(r.binding.thumbprint[0])*10 + int(r.csr[0])
}

// acquire gives one statement a slice of an array in a copy of the
// binding the reservation holds, and a function of the package a slice of
// the reservation's own array, and gives the reservation back in a lease.
func (l *ledger) acquire(ctx context.Context, r reservation) lease {
	b := r.binding
	if _, err := l.tx.Exec(ctx, `SELECT stamp($1)`, b.thumbprint[:]); err != nil {
		return lease{}
	}
	if err := l.stamp(ctx, r.csr[:]); err != nil {
		return lease{}
	}
	return lease{id: 1, reservation: r}
}

// stamp gives a statement the digest it is given.
func (l *ledger) stamp(ctx context.Context, digest []byte) error {
	_, err := l.tx.Exec(ctx, `SELECT stamp($1)`, digest)
	return err
}

// loaded copies bytes into an array a struct holds, and gives a query a
// slice of that array through a pointer to the struct, as a function that
// loads a receipt and then its authority does.
func (l *ledger) loaded() {
	var r receipt
	copy(r.accessID[:], []byte{5, 6})
	l.authority(context.Background(), l.tx, &r)
}

// loadedShort copies fewer bytes.
func (l *ledger) loadedShort() {
	var r receipt
	copy(r.accessID[:], []byte{5})
	l.authority(context.Background(), l.tx, &r)
}

func (l *ledger) authority(ctx context.Context, tx db.Tx, r *receipt) {
	var count int
	if err := tx.QueryRow(ctx, `SELECT count_of($1)`, r.accessID[:]).Scan(&count); err != nil {
		return
	}
	l.count = count
}

// later writes the array after the query was given a slice of it, and
// reads the row after that: the fake's row kept the slice, which shares
// the array, so Scan counts the bytes the array holds by then.
func (l *ledger) later() {
	b := key(1)
	row := l.tx.QueryRow(context.Background(), `SELECT count_of($1)`, b.thumbprint[:])
	b.thumbprint[1] = 1
	var count int
	if err := row.Scan(&count); err != nil {
		return
	}
	l.count = count
}

// laterCopy gives the query a copy, which the write does not reach.
func (l *ledger) laterCopy() {
	b := key(1)
	given := b.thumbprint
	row := l.tx.QueryRow(context.Background(), `SELECT count_of($1)`, given[:])
	b.thumbprint[1] = 1
	var count int
	if err := row.Scan(&count); err != nil {
		return
	}
	l.count = count
}

// optional gives a query the slice of an array behind a pointer, kept in
// an any that stays nil where the pointer is, as a column that may be
// NULL is given. The array gets its second byte after the slice is taken:
// the slice is that array, so the query counts both.
func (l *ledger) optional() {
	digest := [32]byte{4}
	l.optionalOf(context.Background(), l.tx, proof{current: &digest})
}

// optionalNone gives the query no digest.
func (l *ledger) optionalNone() {
	l.optionalOf(context.Background(), l.tx, proof{})
}

func (l *ledger) optionalOf(ctx context.Context, tx db.Tx, p proof) {
	var current any
	if p.current != nil {
		current = p.current[:]
		(*p.current)[1] = 2
	}
	var count int
	if err := tx.QueryRow(ctx, `SELECT count_of($1)`, current).Scan(&count); err != nil {
		return
	}
	l.count = count
}

// absent slices the array behind a pointer that is nil.
func (l *ledger) absent() {
	var p proof
	l.count = len(p.current[:])
}

// filled gives a slice of an array in a struct held by value to a call
// outside the package that fills it.
func (l *ledger) filled() {
	var r receipt
	if _, err := io.ReadFull(strings.NewReader("ab"), r.accessID[:2]); err != nil {
		return
	}
	l.seen = int(r.accessID[0])
}

// each gives a statement a slice of an array in a range variable, a copy
// of the element that each turn has of its own.
func (l *ledger) each() {
	rows := []receipt{{accessID: [32]byte{1}}, {accessID: [32]byte{2}}}
	for _, r := range rows {
		if _, err := l.tx.Exec(context.Background(), `SELECT stamp($1)`, r.accessID[:]); err != nil {
			return
		}
		l.seen += int(r.accessID[0])
	}
	l.seen += int(rows[0].accessID[0])
}

// eachCopy gives the statement a copy of each turn's array.
func (l *ledger) eachCopy() {
	rows := []receipt{{accessID: [32]byte{1}}, {accessID: [32]byte{2}}}
	for _, r := range rows {
		given := r.accessID
		if _, err := l.tx.Exec(context.Background(), `SELECT stamp($1)`, given[:]); err != nil {
			return
		}
		l.seen += int(r.accessID[0])
	}
	l.seen += int(rows[0].accessID[0])
}

// kept gives a statement a slice of a field's array, which puts the field
// in a cell of its own, and then keeps another slice of it in a variable.
func (l *ledger) kept() {
	b := key(1)
	if _, err := l.tx.Exec(context.Background(), `SELECT stamp($1)`, b.thumbprint[:]); err != nil {
		return
	}
	s := b.thumbprint[:]
	l.seen = int(s[0])
}

// converted converts the slice in the argument of a statement.
func (l *ledger) converted() {
	b := key(1)
	if _, err := l.tx.Exec(context.Background(), `SELECT stamp($1)`, []byte(b.thumbprint[:])); err != nil {
		return
	}
	l.seen = int(b.thumbprint[0])
}

// element gives a statement a slice of an array in a field of an element
// of a slice.
func (l *ledger) element() {
	if _, err := l.tx.Exec(context.Background(), `SELECT stamp($1)`, l.rows[0].accessID[:]); err != nil {
		return
	}
	l.seen = int(l.rows[0].accessID[0])
}

// result gives a statement a slice of an array in a named result, which
// the statement writes into, and gives the result back.
func (l *ledger) result() (r receipt) {
	if _, err := l.tx.Exec(context.Background(), `SELECT stamp($1)`, r.accessID[:]); err != nil {
		return r
	}
	return r
}

// resultCopy gives the statement a copy of the named result's array.
func (l *ledger) resultCopy() (r receipt) {
	given := r.accessID
	if _, err := l.tx.Exec(context.Background(), `SELECT stamp($1)`, given[:]); err != nil {
		return r
	}
	return r
}

// returned and returnedCopy read what the caller is given.
func (l *ledger) returned()     { l.seen = int(l.result().accessID[0]) }
func (l *ledger) returnedCopy() { l.seen = int(l.resultCopy().accessID[0]) }

// sealed gives the result its value with a return, and a deferred call
// then gives a statement a slice of the result's array: the caller gets
// what the statement wrote after the return.
func (l *ledger) sealed() (r receipt) {
	defer func() {
		if _, err := l.tx.Exec(context.Background(), `SELECT stamp($1)`, r.accessID[:]); err != nil {
			return
		}
	}()
	return receipt{accessID: [32]byte{1, 2}}
}

// sealedCopy gives the deferred statement a copy.
func (l *ledger) sealedCopy() (r receipt) {
	defer func() {
		given := r.accessID
		if _, err := l.tx.Exec(context.Background(), `SELECT stamp($1)`, given[:]); err != nil {
			return
		}
	}()
	return receipt{accessID: [32]byte{1, 2}}
}

func (l *ledger) closed() {
	r := l.sealed()
	l.seen = int(r.accessID[0])*10 + int(r.accessID[1])
}

func (l *ledger) closedCopy() {
	r := l.sealedCopy()
	l.seen = int(r.accessID[0])*10 + int(r.accessID[1])
}

// open gives a query a slice of an array in a named result and gives back
// the result beside the row, which keeps the slice.
func (l *ledger) open() (r receipt, row db.Row) {
	r.accessID[0] = 5
	row = l.tx.QueryRow(context.Background(), `SELECT count_of($1)`, r.accessID[:])
	return r, row
}

// openBoth sets a second byte before the query.
func (l *ledger) openBoth() (r receipt, row db.Row) {
	r.accessID[0], r.accessID[1] = 5, 1
	row = l.tx.QueryRow(context.Background(), `SELECT count_of($1)`, r.accessID[:])
	return r, row
}

// opened writes the receipt it is given back and then reads the row. The
// receipt is the caller's copy of the result, so the row, which kept a
// slice of the result's own array, does not count the byte written here.
func (l *ledger) opened() {
	r, row := l.open()
	r.accessID[1] = 1
	var count int
	if err := row.Scan(&count); err != nil {
		return
	}
	l.count = count*10 + int(r.accessID[1])
}

// openedBoth reads a row whose result held both bytes.
func (l *ledger) openedBoth() {
	r, row := l.openBoth()
	r.accessID[1] = 1
	var count int
	if err := row.Scan(&count); err != nil {
		return
	}
	l.count = count*10 + int(r.accessID[1])
}

// loopVariable gives a statement a slice of an array in a variable of a
// for loop with no post statement.
func (l *ledger) loopVariable() {
	for r := (receipt{}); r.accessID[0] == 0; {
		if _, err := l.tx.Exec(context.Background(), `SELECT stamp($1)`, r.accessID[:]); err != nil {
			return
		}
	}
}

// arrayElement gives a statement a slice of an array that is an element
// of a slice.
func (l *ledger) arrayElement() {
	if _, err := l.tx.Exec(context.Background(), `SELECT stamp($1)`, l.ids[0][:]); err != nil {
		return
	}
	l.seen = int(l.ids[0][0])
}
