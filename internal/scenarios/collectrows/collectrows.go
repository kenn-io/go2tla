// Package collectrows holds the fixtures for pgx.CollectRows and
// pgx.ForEachRow over the rows a fake database of the package gives. Of
// pgx.CollectRows: given pgx.RowTo,
// pgx.RowToStructByPos or a function literal, it collects what the fake's
// Next and Scan yield. The code under check lists the owners of a
// project and removes one only where another remains, so what a
// listing collects decides what the removal does.
package collectrows

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"go.kenn.io/go2tla/internal/scenarios/collectrows/elsewhere"
)

const (
	otherOwners        = `SELECT project_id, user_id FROM grants WHERE project_id = $1 AND user_id <> $2 FOR UPDATE`
	ownerIDs           = `SELECT user_id FROM grants WHERE project_id = $1`
	ownerNames         = `SELECT name FROM grants WHERE project_id = $1`
	ownerships         = `SELECT project_id, user_id, name, active, suspended FROM grants WHERE project_id = $1`
	ownershipsByColumn = `SELECT project_id, user_id, name FROM grants WHERE project_id = $1`
	deleteGrant        = `DELETE FROM grants WHERE project_id = $1 AND user_id = $2`
)

var (
	errLastOwner = errors.New("the project would have no owner")
	errScan      = errors.New("the row cannot be scanned")
	errRows      = errors.New("the rows ended early")
)

// removeOwnerTx removes an owner's grant unless it is the last one. Its
// row type is declared in the function, so no other code can name it.
func removeOwnerTx(ctx context.Context, tx pgx.Tx, projectID, userID uuid.UUID) error {
	rows, err := tx.Query(ctx, otherOwners, projectID, userID)
	if err != nil {
		return fmt.Errorf("listing the other owners of a project: %w", err)
	}
	type ownerPair struct{ ProjectID, UserID uuid.UUID }
	owners, err := pgx.CollectRows(rows, pgx.RowToStructByPos[ownerPair])
	if err != nil {
		return fmt.Errorf("scanning the other owners of a project: %w", err)
	}
	ownerIDs := make([]uuid.UUID, 0, len(owners))
	for _, owner := range owners {
		ownerIDs = append(ownerIDs, owner.UserID)
	}
	if len(ownerIDs) == 0 {
		return errLastOwner
	}
	if _, err := tx.Exec(ctx, deleteGrant, projectID, userID); err != nil {
		return fmt.Errorf("removing an owner of a project: %w", err)
	}
	return nil
}

// ownerIDsTx lists the owners of a project.
func ownerIDsTx(ctx context.Context, tx pgx.Tx, projectID uuid.UUID) ([]uuid.UUID, error) {
	rows, err := tx.Query(ctx, ownerIDs, projectID)
	if err != nil {
		return nil, fmt.Errorf("listing the owners of a project: %w", err)
	}
	userIDs, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return nil, fmt.Errorf("scanning the owners of a project: %w", err)
	}
	return userIDs, nil
}

// ownerNamesTx lists the names of the owners of a project.
func ownerNamesTx(ctx context.Context, tx pgx.Tx, projectID uuid.UUID) ([]string, error) {
	rows, err := tx.Query(ctx, ownerNames, projectID)
	if err != nil {
		return nil, fmt.Errorf("listing the names of a project's owners: %w", err)
	}
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("scanning the names of a project's owners: %w", err)
	}
	return names, nil
}

// lastOwnershipTx gives the last of a project's ownerships, and how
// many it has.
func lastOwnershipTx(ctx context.Context, tx pgx.Tx, projectID uuid.UUID) (uuid.UUID, string, bool, int, error) {
	rows, err := tx.Query(ctx, ownerships, projectID)
	if err != nil {
		return uuid.UUID{}, "", false, 0, fmt.Errorf("listing the ownerships of a project: %w", err)
	}
	type ownership struct {
		ProjectID, UserID uuid.UUID
		Name              string
		Active, Suspended bool
	}
	held, err := pgx.CollectRows(rows, pgx.RowToStructByPos[ownership])
	if err != nil {
		return uuid.UUID{}, "", false, 0, fmt.Errorf("scanning the ownerships of a project: %w", err)
	}
	if len(held) == 0 {
		return uuid.UUID{}, "", false, 0, nil
	}
	last := held[len(held)-1]
	return last.UserID, last.Name, last.Active && !last.Suspended, len(held), nil
}

// ownershipRow is a row a function literal scans.
type ownershipRow struct {
	projectID, userID uuid.UUID
	name              string
}

// scannedOwnershipsTx lists a project's ownerships with a function
// that scans each row itself.
func scannedOwnershipsTx(ctx context.Context, tx pgx.Tx, projectID uuid.UUID) ([]ownershipRow, error) {
	rows, err := tx.Query(ctx, ownershipsByColumn, projectID)
	if err != nil {
		return nil, fmt.Errorf("listing the ownerships of a project: %w", err)
	}
	held, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (ownershipRow, error) {
		var item ownershipRow
		err := row.Scan(&item.projectID, &item.userID, &item.name)
		return item, err
	})
	if err != nil {
		return nil, fmt.Errorf("scanning the ownerships of a project: %w", err)
	}
	return held, nil
}

// scanOwnership scans a row of a project's ownerships.
func scanOwnership(row pgx.CollectableRow) (ownershipRow, error) {
	var item ownershipRow
	err := row.Scan(&item.projectID, &item.userID, &item.name)
	return item, err
}

// namedOwnershipsTx lists a project's ownerships with a function of
// the package that scans each row.
func namedOwnershipsTx(ctx context.Context, tx pgx.Tx, projectID uuid.UUID) ([]ownershipRow, error) {
	rows, err := tx.Query(ctx, ownershipsByColumn, projectID)
	if err != nil {
		return nil, fmt.Errorf("listing the ownerships of a project: %w", err)
	}
	held, err := pgx.CollectRows(rows, scanOwnership)
	if err != nil {
		return nil, fmt.Errorf("scanning the ownerships of a project: %w", err)
	}
	return held, nil
}

// database is the fake: one project, uuid.UUID{1}, and whether each
// of its two owners, uuid.UUID{2} and uuid.UUID{3}, still holds a grant.
type database struct {
	// mu is the lock a listing FOR UPDATE takes on the grants.
	mu            sync.Mutex
	first, second bool
	// early lets a listing go of the lock when it has read, where the
	// database holds it until the transaction ends.
	early bool
	// failing is the row a Scan fails on, counted from 1, or 0. broken
	// ends the rows with an error, wide gives each row a value more than
	// any listing has columns, and torn makes Scan read past the rows.
	failing            int
	broken, wide, torn bool
	// bare gives rows with no RawValues of their own.
	bare bool
	// more is how many more owners the project has, each with a
	// grant.
	more int
	// rows are rows of another package, or nil.
	rows pgx.Rows
	// scans and closed count the rows scanned and the listings closed.
	scans, closed int

	// What a caller read.
	count      int
	listed     bool
	failed     bool
	lastUser   uuid.UUID
	lastName   string
	lastMarked bool
}

func twoOwners() *database { return &database{first: true, second: true} }

func unlockedEarly() *database { return &database{first: true, second: true, early: true} }

func (db *database) removeFirst() { db.remove(uuid.UUID{2}) }

func (db *database) removeSecond() { db.remove(uuid.UUID{3}) }

func (db *database) remove(userID uuid.UUID) {
	tx := &transaction{db: db}
	tx.finish(removeOwnerTx(context.Background(), tx, uuid.UUID{1}, userID))
}

func (db *database) listIDs() {
	tx := &transaction{db: db}
	userIDs, err := ownerIDsTx(context.Background(), tx, uuid.UUID{1})
	tx.finish(err)
	db.failed, db.listed, db.count = err != nil, userIDs != nil, len(userIDs)
	if len(userIDs) > 0 {
		db.lastUser = userIDs[len(userIDs)-1]
	}
}

func (db *database) listNames() {
	tx := &transaction{db: db}
	names, err := ownerNamesTx(context.Background(), tx, uuid.UUID{1})
	tx.finish(err)
	db.failed, db.listed, db.count = err != nil, names != nil, len(names)
	if len(names) > 0 {
		db.lastName = names[len(names)-1]
	}
}

func (db *database) listOwnerships() {
	tx := &transaction{db: db}
	userID, name, marked, count, err := lastOwnershipTx(context.Background(), tx, uuid.UUID{1})
	tx.finish(err)
	db.failed, db.count = err != nil, count
	db.lastUser, db.lastName, db.lastMarked = userID, name, marked
}

func (db *database) listScanned() {
	tx := &transaction{db: db}
	held, err := scannedOwnershipsTx(context.Background(), tx, uuid.UUID{1})
	tx.finish(err)
	db.failed, db.listed, db.count = err != nil, held != nil, len(held)
	if len(held) > 0 {
		db.lastUser, db.lastName = held[len(held)-1].userID, held[len(held)-1].name
	}
}

func (db *database) listNamed() {
	tx := &transaction{db: db}
	held, err := namedOwnershipsTx(context.Background(), tx, uuid.UUID{1})
	tx.finish(err)
	db.failed, db.listed, db.count = err != nil, held != nil, len(held)
	if len(held) > 0 {
		db.lastUser, db.lastName = held[len(held)-1].userID, held[len(held)-1].name
	}
}

// transaction is one transaction of the fake.
type transaction struct {
	pgx.Tx
	db     *database
	locked bool
}

// grant is a row of the fake's one table.
type grant struct {
	projectID, userID uuid.UUID
	name              string
	active            bool
}

// Query lists the grants the project's owners hold, but the one of
// the User a listing of the other owners leaves out. That listing takes
// the lock on the grants.
func (tx *transaction) Query(_ context.Context, sql string, args ...any) (pgx.Rows, error) {
	db := tx.db
	projectID, _ := args[0].(uuid.UUID)
	var except uuid.UUID
	if sql == otherOwners {
		except, _ = args[1].(uuid.UUID)
		db.mu.Lock()
	}
	found := make([]grant, 0, 2+db.more)
	if db.first && except != (uuid.UUID{2}) {
		found = append(found, grant{projectID, uuid.UUID{2}, "first", false})
	}
	if db.second && except != (uuid.UUID{3}) {
		found = append(found, grant{projectID, uuid.UUID{3}, "second", true})
	}
	for range db.more {
		found = append(found, grant{projectID, uuid.UUID{4}, "more", false})
	}
	if sql == otherOwners {
		if db.early {
			db.mu.Unlock()
		} else {
			tx.locked = true
		}
	}
	if db.bare {
		return &bareRows{inner: &grantRows{db: db, sql: sql, found: found}}, nil
	}
	return &grantRows{db: db, sql: sql, found: found}, nil
}

// Exec deletes a grant, under the lock on the grants.
func (tx *transaction) Exec(_ context.Context, _ string, args ...any) (pgconn.CommandTag, error) {
	db := tx.db
	userID, _ := args[1].(uuid.UUID)
	if !tx.locked {
		db.mu.Lock()
	}
	if userID == (uuid.UUID{2}) {
		db.first = false
	} else {
		db.second = false
	}
	if !tx.locked {
		db.mu.Unlock()
	}
	return pgconn.CommandTag{}, nil
}

// finish ends the transaction, which lets go of its locks.
func (tx *transaction) finish(error) {
	if tx.locked {
		tx.db.mu.Unlock()
	}
}

// grantRows are the rows of a listing of grants.
type grantRows struct {
	pgx.Rows
	db    *database
	sql   string
	found []grant
	at    int
}

func (r *grantRows) Next() bool {
	r.at++
	return r.at <= len(r.found)
}

// Scan gives the columns of the listing's query, in its order.
func (r *grantRows) Scan(dest ...any) error {
	if r.at == r.db.failing {
		return errScan
	}
	r.db.scans++
	row := r.found[r.at-1]
	if r.db.torn {
		row = r.found[len(r.found)]
	}
	switch r.sql {
	case ownerIDs:
		userID, _ := dest[0].(*uuid.UUID)
		*userID = row.userID
	case ownerNames:
		name, _ := dest[0].(*string)
		*name = row.name
	default:
		projectID, _ := dest[0].(*uuid.UUID)
		*projectID = row.projectID
		userID, _ := dest[1].(*uuid.UUID)
		*userID = row.userID
	}
	switch r.sql {
	case ownerships, ownershipsByColumn:
		name, _ := dest[2].(*string)
		*name = row.name
	}
	if r.sql == ownerships {
		active, _ := dest[3].(*bool)
		*active = row.active
	}
	return nil
}

// RawValues has an entry for each column of the row.
func (r *grantRows) RawValues() [][]byte {
	if r.db.wide {
		return make([][]byte, 6)
	}
	return nil
}

func (r *grantRows) Err() error {
	if r.db.broken {
		return errRows
	}
	return nil
}

func (r *grantRows) Close() { r.db.closed++ }

// bareRows are rows with no RawValues of their own, as a fake written for
// pgx.RowTo alone has: the method is the nil pgx.Rows's it embeds.
type bareRows struct {
	pgx.Rows
	inner *grantRows
}

func (r *bareRows) Next() bool { return r.inner.Next() }

func (r *bareRows) Scan(dest ...any) error { return r.inner.Scan(dest...) }

func (r *bareRows) Err() error { return r.inner.Err() }

func (r *bareRows) Close() { r.inner.Close() }

// listGuarded lists the names under a deferred recover, as a handler
// that reports a panic does.
func (db *database) listGuarded() {
	defer func() {
		if recover() != nil {
			db.failed = true
		}
	}()
	db.listNames()
}

// fromAnotherPackage gives a database whose rows no fake made.
func fromAnotherPackage() *database {
	return &database{first: true, rows: pgx.RowsFromResultReader(nil, nil)}
}

// fromAFakeElsewhere gives a database whose rows are a fake's that another
// package of the module declares: two rows, which count their scans.
func fromAFakeElsewhere() *database {
	return &database{first: true, rows: &elsewhere.Rows{Counter: &elsewhere.Counter{}, Left: 2}}
}

// listGiven collects the names in the rows the database holds.
func (db *database) listGiven() {
	names, err := pgx.CollectRows(db.rows, pgx.RowTo[string])
	db.failed, db.listed, db.count = err != nil, names != nil, len(names)
}

// listGivenScanned collects the rows the database holds with a function
// that scans each row itself.
func (db *database) listGivenScanned() {
	held, err := pgx.CollectRows(db.rows, func(row pgx.CollectableRow) (ownershipRow, error) {
		var item ownershipRow
		err := row.Scan(&item.projectID, &item.userID, &item.name)
		return item, err
	})
	db.failed, db.listed, db.count = err != nil, held != nil, len(held)
}

// listFromFactory collects the rows a function of another package makes,
// and reads what they counted.
func (db *database) listFromFactory() {
	counter := &elsewhere.Counter{}
	rows := elsewhere.NewRows(counter)
	_, _ = pgx.CollectRows(rows, pgx.RowTo[string])
	db.scans, db.closed = counter.Scans, counter.Closed
}
