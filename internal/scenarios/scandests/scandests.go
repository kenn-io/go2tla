// Package scandests holds the fixtures for the addresses a row scan is
// given: a field reached through a pointer to a struct of another package,
// a named result, and the fields of a local row scanner whose method
// returns their addresses. A fake row of the package writes through them,
// and the code reads what it wrote.
package scandests

import (
	"errors"
	"fmt"
	"sync"
	"time"

	"go.kenn.io/go2tla/internal/scenarios/scandests/pg"
)

var errInvalid = errors.New("invalid session")

type operation struct {
	ID     pg.ID
	Reason string
}

// work is what a claim loads of an operation.
type work struct {
	operation operation
	scope     pg.Scope
	attempts  int64
	prior     string
}

// session is one row of the sessions table.
type session struct {
	Project    pg.ID
	Generation int64
	Scene      pg.ID
	SceneGen   int64
	Label      string
	StartedAt  time.Time
}

type store struct {
	mu sync.Mutex
	tx pg.Tx
	id pg.ID
	// blank makes the fake's rows write nothing, for the controls.
	blank bool

	// What the callers read of the rows.
	work     work
	actor    int
	removing bool
	cutoff   int64
	session  session
	scene    int
	second   session
	count    int
	failed   bool
	done     bool
}

// load scans a row into the fields of the work it is given, some of them
// through a pointer to its scope, as a claim loads an operation.
func load(tx pg.Tx, id pg.ID, w *work) error {
	scope := &w.scope
	err := tx.QueryRow("SELECT operation", id).Scan(
		&w.operation.ID, &w.operation.Reason, &w.attempts,
		&scope.Actor.ID, &scope.Job, &scope.Frame,
	)
	if errors.Is(err, pg.ErrNoRows) {
		return errInvalid
	}
	if err != nil {
		return fmt.Errorf("locking operation: %w", err)
	}
	w.prior = ""
	if w.operation.Reason == "lost" {
		w.prior = w.operation.Reason
	}
	scope.Project = id
	scope.Actor.Kind = "worker"
	scope.Queue = "render"
	return nil
}

func (s *store) claim() {
	s.mu.Lock()
	var w work
	if err := load(s.tx, s.id, &w); err != nil {
		s.failed = true
	} else {
		s.work = w
		s.actor = int(w.scope.Actor.ID[0])
	}
	s.done = true
	s.mu.Unlock()
}

// cancel scans a row into one of its named results, and a deferred
// function reads another, as a cancellation of a job's sessions does.
func cancel(tx pg.Tx, id pg.ID) (cutoff int64, removing bool, err error) {
	defer func() {
		if errors.Is(err, pg.ErrNoRows) {
			err = fmt.Errorf("%w: %w", errInvalid, err)
		}
	}()
	if err := tx.QueryRow("SELECT cutoff", id).Scan(&cutoff); err != nil {
		return 0, false, fmt.Errorf("locking job: %w", err)
	}
	err = tx.QueryRow("UPDATE jobs", id, cutoff).Scan(&removing)
	if err != nil {
		return 0, false, err
	}
	return cutoff, removing, nil
}

func (s *store) cancel() {
	s.mu.Lock()
	cutoff, removing, err := cancel(s.tx, s.id)
	if err != nil {
		s.failed = true
	} else {
		s.cutoff, s.removing = cutoff, removing
	}
	s.done = true
	s.mu.Unlock()
}

// rowScanner holds the columns of a session's row that may be NULL until
// finish copies them into the session.
type rowScanner struct {
	scene    pg.ID
	sceneGen pg.Int8
	label    pg.Text
}

func (scanner *rowScanner) destinations(sess *session) []any {
	return []any{
		&sess.Project, &sess.Generation,
		&scanner.scene, &scanner.sceneGen,
		&scanner.label, &sess.StartedAt,
	}
}

func (scanner *rowScanner) finish(sess *session) {
	if scanner.sceneGen.Valid {
		sess.Scene = scanner.scene
		sess.SceneGen = scanner.sceneGen.Int64
	}
	if scanner.label.Valid {
		sess.Label = scanner.label.String
	}
	sess.StartedAt = sess.StartedAt.UTC()
}

// all gives the destinations through another method of the scanner.
func (scanner *rowScanner) all(sess *session) []any { return scanner.destinations(sess) }

// loadSession scans one row into a session and the time the database read
// it at, through the addresses a local scanner gives.
func loadSession(tx pg.Tx, id pg.ID) (session, int64, error) {
	var sess session
	var now int64
	var scanner rowScanner
	err := tx.QueryRow("SELECT session", id).Scan(append(scanner.destinations(&sess), &now)...)
	if errors.Is(err, pg.ErrNoRows) {
		return session{}, 0, errInvalid
	}
	if err != nil {
		return session{}, 0, fmt.Errorf("loading session: %w", err)
	}
	scanner.finish(&sess)
	return sess, now, nil
}

func (s *store) read() {
	s.mu.Lock()
	sess, now, err := loadSession(s.tx, s.id)
	if err != nil {
		s.failed = true
	} else {
		s.session, s.cutoff = sess, now
		s.scene = int(sess.Scene[0])
	}
	s.done = true
	s.mu.Unlock()
}

// loadSessions scans every row into a session of its own, each through a
// scanner of its own turn.
func loadSessions(tx pg.Tx) ([]session, error) {
	rows, err := tx.Query("SELECT sessions")
	if err != nil {
		return nil, fmt.Errorf("loading sessions: %w", err)
	}
	var sessions []session
	for rows.Next() {
		var sess session
		var scanner rowScanner
		if err := rows.Scan(scanner.destinations(&sess)...); err != nil {
			return nil, fmt.Errorf("scanning session: %w", err)
		}
		scanner.finish(&sess)
		sessions = append(sessions, sess)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating sessions: %w", err)
	}
	return sessions, nil
}

func (s *store) list() {
	s.mu.Lock()
	sessions, err := loadSessions(s.tx)
	if err != nil {
		s.failed = true
	} else {
		s.count = len(sessions)
		if len(sessions) == 2 {
			s.session, s.second = sessions[0], sessions[1]
		}
	}
	s.done = true
	s.mu.Unlock()
}
