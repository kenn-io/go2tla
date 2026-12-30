package collectrows

import (
	"context"
	"uuid"

	"github.com/jackc/pgx/v5"
)

// The listings below collect rows in ways the check does not read.

// heldNamesTx collects with a function a variable holds.
func heldNamesTx(ctx context.Context, tx pgx.Tx, projectID uuid.UUID) ([]string, error) {
	rows, err := tx.Query(ctx, ownerNames, projectID)
	if err != nil {
		return nil, err
	}
	scan := pgx.RowTo[string]
	return pgx.CollectRows(rows, scan)
}

func (db *database) listHeld() {
	tx := &transaction{db: db}
	names, err := heldNamesTx(context.Background(), tx, uuid.UUID{1})
	tx.finish(err)
	db.failed, db.count = err != nil, len(names)
}

type namedOwner struct {
	UserID uuid.UUID
	Name   string
}

func (db *database) listByName() {
	rows, _ := (&transaction{db: db}).Query(context.Background(), ownerNames, uuid.UUID{1})
	owners, _ := pgx.CollectRows(rows, pgx.RowToStructByName[namedOwner])
	db.count = len(owners)
}

// ownersByName makes listByName's call in a function of its own.
func (db *database) ownersByName() ([]namedOwner, error) {
	rows, _ := (&transaction{db: db}).Query(context.Background(), ownerNames, uuid.UUID{1})
	return pgx.CollectRows(rows, pgx.RowToStructByName[namedOwner])
}

func (db *database) listByNameApart() {
	owners, err := db.ownersByName()
	db.failed, db.count = err != nil, len(owners)
}

func (db *database) listLists() {
	rows, _ := (&transaction{db: db}).Query(context.Background(), ownerNames, uuid.UUID{1})
	lists, _ := pgx.CollectRows(rows, pgx.RowTo[[]string])
	db.count = len(lists)
}

func (db *database) listPointers() {
	rows, _ := (&transaction{db: db}).Query(context.Background(), ownerNames, uuid.UUID{1})
	names, _ := pgx.CollectRows(rows, pgx.RowTo[*string])
	db.count = len(names)
}

func (db *database) listNotAStruct() {
	rows, _ := (&transaction{db: db}).Query(context.Background(), ownerNames, uuid.UUID{1})
	names, _ := pgx.CollectRows(rows, pgx.RowToStructByPos[string])
	db.count = len(names)
}

type embeddedOwner struct {
	namedOwner
	Active bool
}

func (db *database) listEmbedded() {
	rows, _ := (&transaction{db: db}).Query(context.Background(), ownerNames, uuid.UUID{1})
	owners, _ := pgx.CollectRows(rows, pgx.RowToStructByPos[embeddedOwner])
	db.count = len(owners)
}

func (db *database) listUnexported() {
	rows, _ := (&transaction{db: db}).Query(context.Background(), ownerNames, uuid.UUID{1})
	owners, _ := pgx.CollectRows(rows, pgx.RowToStructByPos[ownershipRow])
	db.count = len(owners)
}

type taggedOwner struct {
	UserID uuid.UUID
	Name   string `db:"-"`
}

func (db *database) listTagged() {
	rows, _ := (&transaction{db: db}).Query(context.Background(), ownerNames, uuid.UUID{1})
	owners, _ := pgx.CollectRows(rows, pgx.RowToStructByPos[taggedOwner])
	db.count = len(owners)
}

type listedOwner struct {
	UserID uuid.UUID
	Names  []string
}

func (db *database) listSliceField() {
	rows, _ := (&transaction{db: db}).Query(context.Background(), ownerNames, uuid.UUID{1})
	owners, _ := pgx.CollectRows(rows, pgx.RowToStructByPos[listedOwner])
	db.count = len(owners)
}
