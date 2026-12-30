// Package literalargs holds the fixtures for an array literal written as a
// call's argument: a worker that is told which operation to run by two
// identifiers, each a uuid.UUID, which is an array of 16 bytes.
//
// The worker's code has more locals than the model keeps in one record
// (see nestedLocalThreshold in internal/extract), so each call it makes
// starts a record of its own, and that record's first values are the call's
// arguments. That is where the literals are written.
package literalargs

import (
	"context"
	"errors"
	"sync"
	"uuid"
)

var errConflict = errors.New("conflict")

type operation struct {
	ID, QueueID, BatchID uuid.UUID
	State                string
	Generation           int
}

type work struct {
	operation   operation
	rescheduled bool
}

type confirmation struct {
	OperationID uuid.UUID
	Generation  int
	Outcome     string
}

// client is who asks for an operation, and request what they ask for.
type client struct {
	UserID uuid.UUID
	Name   string
}

type request struct {
	OperationID, BatchID uuid.UUID
	File                 string
}

// store is the row a worker claims and completes.
type store struct {
	mu          sync.Mutex
	operation   operation
	owner       string
	user, batch uuid.UUID
	completed   int
}

type worker struct {
	store *store
	owner string
	lease int
}

func fresh() *worker {
	return &worker{store: &store{operation: operation{ID: uuid.UUID{2}, QueueID: uuid.UUID{1}, State: "pending", Generation: 1}}, owner: "w", lease: 3}
}

// claim leases the operation of that queue and identifier to owner.
func (s *store) claim(_ context.Context, queue, id uuid.UUID, owner string, lease int) (work, int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.operation.QueueID != queue || s.operation.ID != id {
		return work{}, 0, errConflict
	}
	if s.owner != "" {
		return work{rescheduled: true}, 0, nil
	}
	s.owner = owner
	remaining := lease
	return work{operation: s.operation}, remaining, nil
}

// complete writes the outcome the worker confirmed.
func (s *store) complete(_ context.Context, w work, owner string, c confirmation) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.owner != owner || c.OperationID != w.operation.ID || c.Generation != w.operation.Generation {
		return errConflict
	}
	s.operation.State = c.Outcome
	s.completed++
	return nil
}

// Dispatch leases one exact operation and completes it.
func (w *worker) Dispatch(ctx context.Context, queueID, operationID uuid.UUID) error {
	started := 0
	claimed, remaining, err := w.store.claim(ctx, queueID, operationID, w.owner, w.lease)
	if err != nil {
		return err
	}
	if claimed.rescheduled || claimed.operation.State == "failed" {
		return nil
	}
	deadline := started + remaining
	if deadline <= 0 {
		return errConflict
	}
	return w.store.complete(ctx, claimed, w.owner, confirmation{
		OperationID: claimed.operation.ID, Generation: claimed.operation.Generation, Outcome: "confirmed",
	})
}

// Submit records who asked, and dispatches the operation they asked for.
func (w *worker) Submit(ctx context.Context, queueID uuid.UUID, who client, asked request) error {
	if who.Name == "" || asked.File == "" {
		return errConflict
	}
	w.store.mu.Lock()
	w.store.user, w.store.batch = who.UserID, asked.BatchID
	w.store.mu.Unlock()
	return w.Dispatch(ctx, queueID, asked.OperationID)
}

// twoLiterals names the operation by two array literals.
func (w *worker) twoLiterals() {
	_ = w.Dispatch(context.Background(), uuid.UUID{1}, uuid.UUID{2})
}

// twoLiteralsControl writes them the other way round, and names no
// operation there is.
func (w *worker) twoLiteralsControl() {
	_ = w.Dispatch(context.Background(), uuid.UUID{2}, uuid.UUID{1})
}

// oneLiteral names the queue by a variable and the operation by a literal.
func (w *worker) oneLiteral() {
	queueID := uuid.UUID{1}
	_ = w.Dispatch(context.Background(), queueID, uuid.UUID{2})
}

// oneLiteralControl keeps the variable and writes another literal, and
// names no operation there is.
func (w *worker) oneLiteralControl() {
	queueID := uuid.UUID{1}
	_ = w.Dispatch(context.Background(), queueID, uuid.UUID{1})
}

// besideStructs gives an array literal beside two struct literals, which
// hold array literals of their own.
func (w *worker) besideStructs() {
	_ = w.Submit(context.Background(), uuid.UUID{1}, client{
		UserID: uuid.UUID{3}, Name: "uploader",
	}, request{OperationID: uuid.UUID{2}, BatchID: uuid.UUID{4}, File: "report.csv"})
}

// besideStructsControl names another queue.
func (w *worker) besideStructsControl() {
	_ = w.Submit(context.Background(), uuid.UUID{9}, client{
		UserID: uuid.UUID{3}, Name: "uploader",
	}, request{OperationID: uuid.UUID{2}, BatchID: uuid.UUID{4}, File: "report.csv"})
}
