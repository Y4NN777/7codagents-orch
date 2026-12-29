// Package sqlite is the SQLite implementation of the state port, using the
// pure-Go modernc.org/sqlite driver (ADR-001).
package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	modernc "modernc.org/sqlite"

	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"github.com/Y4NN777/7codagents-orch/internal/store"
)

const schemaVersion = 16

// DB is an opened state database.
type DB struct {
	db *sql.DB
}

// Open creates or opens the database at path, applies pragmas and migrates
// the schema. The caller owns Close.
func Open(path string) (*DB, error) {
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("empty database path")
	}
	if path != ":memory:" {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return nil, fmt.Errorf("create state directory: %w", err)
		}
	}
	// Pragmas travel in the DSN so every pooled connection, including one
	// reopened after a transient close, gets busy_timeout, foreign keys and
	// the write-ahead journal. busy_timeout is applied first by the driver and
	// _txlock=immediate makes every transaction acquire the write lock up
	// front, so concurrent openers serialize cleanly during migration.
	params := url.Values{}
	for _, pragma := range []string{
		"busy_timeout(5000)",
		"journal_mode(WAL)",
		"synchronous(FULL)",
		"foreign_keys(ON)",
	} {
		params.Add("_pragma", pragma)
	}
	params.Set("_txlock", "immediate")
	db, err := sql.Open("sqlite", path+"?"+params.Encode())
	if err != nil {
		return nil, err
	}
	// One writer keeps the local controller simple and makes the optimistic
	// revision check the only concurrency gate.
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)

	if err := migrate(db); err != nil {
		db.Close()
		return nil, err
	}
	return &DB{db: db}, nil
}

// migration is one ordered schema step, applied in its own transaction.
type migration struct {
	version int
	stmts   []string
}

var migrations = []migration{
	{
		version: 1,
		stmts: []string{
			`CREATE TABLE missions (
				mission_id TEXT PRIMARY KEY,
				revision INTEGER NOT NULL CHECK (revision >= 1),
				state TEXT NOT NULL,
				reason TEXT NOT NULL DEFAULT '',
				goal_json TEXT NOT NULL,
				created_at TEXT NOT NULL,
				updated_at TEXT NOT NULL
			)`,
			`CREATE TABLE tasks (
				mission_id TEXT NOT NULL REFERENCES missions(mission_id) ON DELETE CASCADE,
				task_id TEXT NOT NULL,
				state TEXT NOT NULL,
				contract_digest TEXT NOT NULL DEFAULT '',
				PRIMARY KEY (mission_id, task_id)
			)`,
			`CREATE TABLE dependencies (
				mission_id TEXT NOT NULL,
				task_id TEXT NOT NULL,
				prerequisite_id TEXT NOT NULL,
				required_output TEXT NOT NULL DEFAULT '',
				PRIMARY KEY (mission_id, task_id, prerequisite_id),
				FOREIGN KEY (mission_id, task_id) REFERENCES tasks(mission_id, task_id) ON DELETE CASCADE,
				FOREIGN KEY (mission_id, prerequisite_id) REFERENCES tasks(mission_id, task_id) ON DELETE CASCADE,
				CHECK (task_id <> prerequisite_id)
			)`,
			`CREATE TABLE events (
				global_id INTEGER PRIMARY KEY AUTOINCREMENT,
				event_id TEXT NOT NULL UNIQUE,
				mission_id TEXT NOT NULL REFERENCES missions(mission_id) ON DELETE CASCADE,
				task_id TEXT NOT NULL DEFAULT '',
				sequence INTEGER NOT NULL,
				type TEXT NOT NULL,
				source TEXT NOT NULL,
				timestamp TEXT NOT NULL,
				payload_json TEXT NOT NULL DEFAULT '{}',
				UNIQUE (mission_id, sequence)
			)`,
			`CREATE INDEX events_by_mission_sequence ON events(mission_id, sequence)`,
		},
	},
	{
		version: 2,
		stmts: []string{
			`ALTER TABLE events ADD COLUMN run_id TEXT NOT NULL DEFAULT ''`,
			`ALTER TABLE events ADD COLUMN attempt INTEGER NOT NULL DEFAULT 0`,
			`CREATE TABLE attempts (
				mission_id TEXT NOT NULL REFERENCES missions(mission_id) ON DELETE CASCADE,
				attempt INTEGER NOT NULL CHECK (attempt >= 1),
				run_id TEXT NOT NULL UNIQUE,
				workspace TEXT NOT NULL DEFAULT '',
				argv_json TEXT NOT NULL DEFAULT '[]',
				pid INTEGER NOT NULL DEFAULT 0,
				pid_start TEXT NOT NULL DEFAULT '',
				outcome TEXT NOT NULL DEFAULT '',
				exit_code INTEGER NOT NULL DEFAULT 0,
				signal INTEGER NOT NULL DEFAULT 0,
				reason TEXT NOT NULL DEFAULT '',
				started_at TEXT NOT NULL,
				ended_at TEXT NOT NULL DEFAULT '',
				PRIMARY KEY (mission_id, attempt)
			)`,
			`CREATE INDEX attempts_open ON attempts(mission_id, attempt) WHERE ended_at = ''`,
		},
	},
	{
		version: 3,
		stmts: []string{
			`CREATE TABLE attempts_v3 (
				mission_id TEXT NOT NULL REFERENCES missions(mission_id) ON DELETE CASCADE,
				attempt INTEGER NOT NULL CHECK (attempt >= 1),
				run_id TEXT NOT NULL UNIQUE CHECK (run_id <> ''),
				workspace TEXT NOT NULL DEFAULT '',
				argv_json TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(argv_json) AND json_type(argv_json) = 'array'),
				pid INTEGER NOT NULL DEFAULT 0 CHECK (pid >= 0),
				pid_start TEXT NOT NULL DEFAULT '',
				outcome TEXT NOT NULL DEFAULT '' CHECK (outcome IN ('', 'exited', 'failed', 'timed_out', 'cancelled', 'signaled', 'lost')),
				exit_code INTEGER NOT NULL DEFAULT 0 CHECK (exit_code >= -1 AND exit_code <= 255),
				signal INTEGER NOT NULL DEFAULT 0 CHECK (signal >= 0 AND signal <= 64),
				reason TEXT NOT NULL DEFAULT '',
				started_at TEXT NOT NULL CHECK (started_at <> ''),
				ended_at TEXT NOT NULL DEFAULT '',
				PRIMARY KEY (mission_id, attempt),
				CHECK ((pid = 0 AND pid_start = '') OR (pid > 0 AND pid_start <> '')),
				CHECK (
					(ended_at = '' AND outcome = '' AND exit_code = 0 AND signal = 0)
					OR
					(ended_at <> '' AND (
						(outcome = 'lost' AND exit_code = 0 AND signal = 0)
						OR (outcome = 'exited' AND exit_code = 0 AND signal = 0)
						OR (outcome = 'failed' AND exit_code <> 0 AND signal = 0)
						OR (outcome = 'signaled' AND exit_code = -1 AND signal > 0)
						OR (outcome IN ('timed_out', 'cancelled') AND (
							(exit_code = -1 AND signal > 0)
							OR (exit_code >= 0 AND signal = 0)
						))
					))
				)
			)`,
			`INSERT INTO attempts_v3 (
				mission_id, attempt, run_id, workspace, argv_json, pid, pid_start,
				outcome, exit_code, signal, reason, started_at, ended_at
			) SELECT
				mission_id, attempt, run_id, workspace, argv_json, pid, pid_start,
				outcome, exit_code, signal, reason, started_at, ended_at
			FROM attempts`,
			`DROP TABLE attempts`,
			`ALTER TABLE attempts_v3 RENAME TO attempts`,
			`CREATE UNIQUE INDEX attempts_open ON attempts(mission_id) WHERE ended_at = ''`,
		},
	},
	{
		version: 4,
		stmts: []string{
			`ALTER TABLE attempts ADD COLUMN host TEXT NOT NULL DEFAULT ''`,
			`ALTER TABLE attempts ADD COLUMN native_session_id TEXT NOT NULL DEFAULT ''`,
			`ALTER TABLE events ADD COLUMN host_event_id TEXT NOT NULL DEFAULT ''`,
			`ALTER TABLE events ADD COLUMN host_sequence INTEGER NOT NULL DEFAULT 0 CHECK (host_sequence >= 0)`,
			`CREATE UNIQUE INDEX events_host_identity ON events(run_id, attempt, host_event_id) WHERE host_event_id <> ''`,
		},
	},
	{version: 5, stmts: []string{
		`CREATE TABLE notes (
 scope TEXT NOT NULL CHECK(scope IN ('private','project')),
 owner INTEGER NOT NULL,
 id TEXT NOT NULL,
 revision INTEGER NOT NULL,
 mission_id TEXT REFERENCES missions(mission_id),
 source_revision INTEGER,
 body TEXT,
 digest TEXT,
 updated TEXT NOT NULL,
 shared INTEGER NOT NULL DEFAULT 0,
 PRIMARY KEY(scope,owner,id)
 )`,
	}},
	{version: 6, stmts: []string{
		`CREATE TABLE dispatches (
 session TEXT PRIMARY KEY, contract TEXT NOT NULL,
 state TEXT NOT NULL, updated TEXT NOT NULL
 )`,
	}},
	{version: 7, stmts: []string{
		`ALTER TABLE dispatches ADD COLUMN due INTEGER NOT NULL DEFAULT 0`,
	}},
	{version: 8, stmts: []string{
		`CREATE TABLE native_turns(
 mission_id TEXT NOT NULL, attempt INTEGER NOT NULL,
 operation TEXT NOT NULL UNIQUE, generation INTEGER NOT NULL CHECK(generation>=0),
 assignment TEXT NOT NULL,model TEXT NOT NULL,
 ceiling INTEGER NOT NULL CHECK(ceiling>0), reserved INTEGER NOT NULL CHECK(reserved>0 AND reserved<=ceiling),
 charged INTEGER CHECK(charged>=0), artifact TEXT NOT NULL DEFAULT '',
 PRIMARY KEY(mission_id,generation), UNIQUE(mission_id,attempt),
 FOREIGN KEY(mission_id,attempt) REFERENCES attempts(mission_id,attempt) ON DELETE CASCADE)`,
	}},
	{version: 9, stmts: []string{
		`ALTER TABLE dispatches ADD COLUMN report TEXT CHECK(report IS NULL OR json_valid(report))`,
	}},
	{version: 10, stmts: []string{
		`CREATE TABLE delivery_inbox(channel TEXT NOT NULL,session TEXT NOT NULL,body TEXT NOT NULL CHECK(json_valid(body)),received TEXT NOT NULL,PRIMARY KEY(channel,session))`,
	}},
	{version: 11, stmts: []string{
		`CREATE TABLE dispatch_budgets(series TEXT PRIMARY KEY, ceiling INTEGER NOT NULL CHECK(ceiling>0), reserve INTEGER NOT NULL CHECK(reserve>0 AND reserve<=ceiling))`,
		`ALTER TABLE dispatches ADD COLUMN series TEXT REFERENCES dispatch_budgets(series)`,
		`CREATE INDEX dispatch_budget_states ON dispatches(series,state)`,
	}},
	{version: 12, stmts: []string{
		`ALTER TABLE dispatches ADD COLUMN remote INTEGER NOT NULL DEFAULT 0 CHECK(remote IN (0,1))`,
		`CREATE TABLE dispatch_leases(session TEXT PRIMARY KEY REFERENCES dispatches(session), peer TEXT NOT NULL,channel TEXT NOT NULL,attempt TEXT NOT NULL,expires INTEGER NOT NULL, UNIQUE(peer,channel,attempt))`,
	}},
	{version: 13, stmts: []string{
		`CREATE TABLE dispatch_charges(dispatch_id TEXT PRIMARY KEY REFERENCES dispatches(session), report_digest TEXT NOT NULL, source_digest TEXT NOT NULL UNIQUE, amount INTEGER NOT NULL CHECK(amount>=0), settled TEXT NOT NULL)`,
	}},
	{version: 14, stmts: []string{
		`CREATE TABLE native_charges(
 operation TEXT PRIMARY KEY NOT NULL REFERENCES native_turns(operation),
 binding TEXT NOT NULL, source_digest TEXT NOT NULL UNIQUE,
 amount INTEGER NOT NULL CHECK(amount>=0), settled TEXT NOT NULL)`,
	}},
	{version: 15, stmts: []string{
		`CREATE TABLE dispatch_events(
 session TEXT NOT NULL REFERENCES dispatches(session), sequence INTEGER NOT NULL CHECK(sequence>0),
 state TEXT NOT NULL, updated TEXT NOT NULL, baseline INTEGER NOT NULL DEFAULT 0 CHECK(baseline IN (0,1)),
 PRIMARY KEY(session,sequence))`,
		`INSERT INTO dispatch_events SELECT session,1,state,updated,1 FROM dispatches`,
		`CREATE TRIGGER dispatch_created AFTER INSERT ON dispatches BEGIN
 INSERT INTO dispatch_events(session,sequence,state,updated) VALUES(NEW.session,1,NEW.state,NEW.updated);
 END`,
		`CREATE TRIGGER dispatch_changed AFTER UPDATE OF state ON dispatches WHEN OLD.state<>NEW.state BEGIN
 INSERT INTO dispatch_events(session,sequence,state,updated)
 SELECT NEW.session,max(sequence)+1,NEW.state,NEW.updated FROM dispatch_events WHERE session=NEW.session;
 END`,
	}},
	{version: 16, stmts: []string{
		`CREATE TABLE native_redirects(
 id INTEGER PRIMARY KEY, mission_id TEXT NOT NULL, attempt INTEGER NOT NULL,
 digest TEXT NOT NULL, state TEXT NOT NULL CHECK(state IN ('pending','admitted','withdrawn')),
 created TEXT NOT NULL, resolved TEXT NOT NULL DEFAULT '', admitted_run TEXT NOT NULL DEFAULT '',
 FOREIGN KEY(mission_id,attempt) REFERENCES native_turns(mission_id,attempt))`,
		`CREATE UNIQUE INDEX one_pending_redirect ON native_redirects(mission_id) WHERE state='pending'`,
		`CREATE INDEX redirect_history ON native_redirects(mission_id,id)`,
	}},
}

// migrate applies missing schema steps, one transaction per step. Each step
// begins with BEGIN IMMEDIATE (via the DSN) and re-reads user_version inside
// the transaction, so concurrent Open calls on the same file serialize and a
// late opener sees the work already done instead of replaying it.
//
// Opening a fresh connection executes PRAGMA journal_mode(WAL) from the DSN.
// While another opener is switching the file to WAL, that pragma can report
// SQLITE_BUSY without consulting busy_timeout. A busy attempt is therefore
// rolled back and retried with bounded backoff until a deadline; every retry
// re-reads user_version, so partially applied work is never replayed.
func migrate(db *sql.DB) error {
	deadline := time.Now().Add(5 * time.Second)
	delay := 5 * time.Millisecond
	for {
		err := migrateSteps(db)
		if err == nil {
			return nil
		}
		if !isBusy(err) || !time.Now().Before(deadline) {
			return err
		}
		time.Sleep(delay)
		if delay < 50*time.Millisecond {
			delay *= 2
			if delay > 50*time.Millisecond {
				delay = 50 * time.Millisecond
			}
		}
	}
}

func migrateSteps(db *sql.DB) error {
	for {
		tx, err := db.Begin()
		if err != nil {
			return fmt.Errorf("begin migration: %w", err)
		}
		var version int
		if err := tx.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
			tx.Rollback()
			return fmt.Errorf("read schema version: %w", err)
		}
		if version == 2 {
			if err := prepareV2(tx); err != nil {
				tx.Rollback()
				return err
			}
		}
		if version > schemaVersion {
			tx.Rollback()
			return fmt.Errorf("state schema version %d is newer than supported %d", version, schemaVersion)
		}
		if version == schemaVersion {
			if err := tx.Commit(); err != nil {
				return fmt.Errorf("commit schema check: %w", err)
			}
			return nil
		}
		var next *migration
		for i := range migrations {
			if migrations[i].version == version+1 {
				next = &migrations[i]
				break
			}
		}
		if next == nil {
			tx.Rollback()
			return fmt.Errorf("no migration from schema version %d", version)
		}
		for _, stmt := range next.stmts {
			if _, err := tx.Exec(stmt); err != nil {
				tx.Rollback()
				return fmt.Errorf("migrate to schema v%d: %w", next.version, err)
			}
		}
		if _, err := tx.Exec(fmt.Sprintf("PRAGMA user_version=%d", next.version)); err != nil {
			tx.Rollback()
			return fmt.Errorf("migrate to schema v%d: %w", next.version, err)
		}
		if err := tx.Commit(); err != nil {
			tx.Rollback()
			return fmt.Errorf("migrate to schema v%d: %w", next.version, err)
		}
	}
}

func isBusy(err error) bool {
	var sqliteErr *modernc.Error
	if !errors.As(err, &sqliteErr) {
		return false
	}
	switch code := sqliteErr.Code() & 0xff; code {
	case 5, 6: // SQLITE_BUSY, SQLITE_LOCKED
		return true
	default:
		return false
	}
}

// Close releases the database.
func (s *DB) Close() error { return s.db.Close() }

func inTx(ctx context.Context, db *sql.DB, fn func(*sql.Tx) error) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit()
}

func formatTime(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

func parseTime(v string) (time.Time, error) { return time.Parse(time.RFC3339Nano, v) }

func nextSequence(ctx context.Context, tx *sql.Tx, missionID string) (int64, error) {
	var seq int64
	err := tx.QueryRowContext(ctx,
		`SELECT COALESCE(MAX(sequence), 0) + 1 FROM events WHERE mission_id = ?`, missionID).Scan(&seq)
	return seq, err
}

func makeEvent(missionID string, seq int64, typ, taskID string, at time.Time, payload map[string]any) mission.Event {
	if payload == nil {
		payload = map[string]any{}
	}
	return mission.Event{
		SchemaVersion: "1",
		EventID:       fmt.Sprintf("%s-%06d", missionID, seq),
		MissionID:     missionID,
		TaskID:        taskID,
		Sequence:      seq,
		Timestamp:     at.UTC(),
		Source:        "controller",
		Type:          typ,
		Payload:       payload,
	}
}

func insertEvent(ctx context.Context, tx *sql.Tx, ev mission.Event) error {
	return insertEventWithHost(ctx, tx, ev, "", 0)
}

func insertEventWithHost(ctx context.Context, tx *sql.Tx, ev mission.Event, hostEventID string, hostSequence int64) error {
	payload, err := json.Marshal(ev.Payload)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx,
		`INSERT INTO events(event_id, mission_id, task_id, run_id, attempt, sequence, type, source, timestamp, payload_json, host_event_id, host_sequence)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		ev.EventID, ev.MissionID, ev.TaskID, ev.RunID, ev.Attempt, ev.Sequence, ev.Type, ev.Source, formatTime(ev.Timestamp), string(payload), hostEventID, hostSequence)
	if err != nil {
		return fmt.Errorf("append event: %w", err)
	}
	return nil
}

// CreateMission stores a new Draft mission and its creation event atomically.
func (s *DB) CreateMission(ctx context.Context, m mission.Mission) (mission.Event, error) {
	if !mission.ValidID(m.ID) {
		return mission.Event{}, fmt.Errorf("%w: invalid mission_id %q", mission.ErrInvalidMission, m.ID)
	}
	if m.SchemaVersion != "1" {
		return mission.Event{}, fmt.Errorf("%w: unsupported schema_version %q", mission.ErrInvalidMission, m.SchemaVersion)
	}
	if m.Revision != 1 {
		return mission.Event{}, fmt.Errorf("%w: new mission revision must be 1, got %d", mission.ErrInvalidMission, m.Revision)
	}
	if m.State != mission.Draft {
		return mission.Event{}, fmt.Errorf("%w: new mission must be Draft, got %q", mission.ErrInvalidMission, m.State)
	}
	if err := mission.ValidateGoal(m.Goal); err != nil {
		return mission.Event{}, fmt.Errorf("%w: %v", mission.ErrInvalidMission, err)
	}
	goalJSON, err := json.Marshal(m.Goal)
	if err != nil {
		return mission.Event{}, err
	}
	event := makeEvent(m.ID, 1, "mission.created", "", m.CreatedAt, map[string]any{
		"state":    string(m.State),
		"revision": m.Revision,
	})
	err = inTx(ctx, s.db, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx,
			`INSERT INTO missions(mission_id, revision, state, reason, goal_json, created_at, updated_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?)`,
			m.ID, m.Revision, string(m.State), m.Reason, string(goalJSON),
			formatTime(m.CreatedAt), formatTime(m.UpdatedAt))
		if err != nil {
			if isUnique(err) {
				return fmt.Errorf("%w: %q", store.ErrMissionExists, m.ID)
			}
			return err
		}
		return insertEvent(ctx, tx, event)
	})
	return event, err
}

// LoadMission returns the current mission record.
func (s *DB) LoadMission(ctx context.Context, id string) (mission.Mission, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT revision, state, reason, goal_json, created_at, updated_at
		 FROM missions WHERE mission_id = ?`, id)
	return scanMission(id, row)
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanMission(id string, row rowScanner) (mission.Mission, error) {
	var (
		revision             int64
		state, reason, goal  string
		createdAt, updatedAt string
	)
	if err := row.Scan(&revision, &state, &reason, &goal, &createdAt, &updatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return mission.Mission{}, fmt.Errorf("%w: %q", store.ErrNotFound, id)
		}
		return mission.Mission{}, err
	}
	parsedState, err := mission.ParseState(state)
	if err != nil {
		return mission.Mission{}, err
	}
	var parsedGoal mission.Goal
	if err := json.Unmarshal([]byte(goal), &parsedGoal); err != nil {
		return mission.Mission{}, fmt.Errorf("mission %q goal: %w", id, err)
	}
	created, err := parseTime(createdAt)
	if err != nil {
		return mission.Mission{}, err
	}
	updated, err := parseTime(updatedAt)
	if err != nil {
		return mission.Mission{}, err
	}
	return mission.Mission{
		SchemaVersion: "1",
		ID:            id,
		Revision:      revision,
		State:         parsedState,
		Reason:        reason,
		CreatedAt:     created,
		UpdatedAt:     updated,
		Goal:          parsedGoal,
	}, nil
}

// Transition applies an accepted state change and appends its event in one
// transaction, guarded by expectedRevision.
func (s *DB) Transition(ctx context.Context, id string, expectRevision int64, to mission.State, reason string, now time.Time) (mission.Mission, mission.Event, error) {
	if !to.Valid() {
		return mission.Mission{}, mission.Event{}, fmt.Errorf("%w: unknown state %q", store.ErrInvalidTransition, to)
	}
	reason = strings.TrimSpace(reason)
	if mission.RequiresReason(to) && reason == "" {
		return mission.Mission{}, mission.Event{}, fmt.Errorf("%w: entering %s", store.ErrReasonRequired, to)
	}

	var (
		m     mission.Mission
		event mission.Event
	)
	err := inTx(ctx, s.db, func(tx *sql.Tx) error {
		row := tx.QueryRowContext(ctx,
			`SELECT revision, state, reason, goal_json, created_at, updated_at
			 FROM missions WHERE mission_id = ?`, id)
		current, err := scanMission(id, row)
		if err != nil {
			return err
		}
		if current.Revision != expectRevision {
			return fmt.Errorf("%w: mission %q is at revision %d, expected %d",
				store.ErrStaleRevision, id, current.Revision, expectRevision)
		}
		if current.State == mission.Verifying && to == mission.Succeeded {
			return store.ErrVerification
		}
		// A generic transition must not strand an active attempt in a state
		// other than Running. FinishRun and ReconcileAttempt close the attempt
		// atomically with their own transition.
		var active int
		err = tx.QueryRowContext(ctx,
			`SELECT 1 FROM attempts WHERE mission_id = ? AND ended_at = '' LIMIT 1`, id).Scan(&active)
		if err == nil && current.State == mission.Running {
			return fmt.Errorf("%w: mission %q has an active attempt", store.ErrAttemptActive, id)
		}
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		m, event, err = transitionTx(ctx, tx, current, to, reason, now)
		return err
	})
	if err != nil {
		return mission.Mission{}, mission.Event{}, err
	}
	return m, event, nil
}

// AddTask inserts a task and its dependencies, rejecting a duplicate task, an
// unknown prerequisite, a self dependency or a cycle.
func (s *DB) AddTask(ctx context.Context, missionID string, task mission.Task, deps []mission.Dependency, now time.Time) (mission.Event, error) {
	if !mission.ValidID(task.ID) {
		return mission.Event{}, fmt.Errorf("%w: invalid task_id %q", mission.ErrInvalidTask, task.ID)
	}
	if task.State == "" {
		task.State = "Pending"
	}
	if task.State != "Pending" {
		return mission.Event{}, fmt.Errorf("%w: %q", mission.ErrInvalidTaskState, task.State)
	}
	var event mission.Event
	err := inTx(ctx, s.db, func(tx *sql.Tx) error {
		var state string
		if err := tx.QueryRowContext(ctx, `SELECT state FROM missions WHERE mission_id = ?`, missionID).Scan(&state); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return fmt.Errorf("%w: %q", store.ErrNotFound, missionID)
			}
			return err
		}
		if state != string(mission.Draft) && state != string(mission.Ready) {
			return fmt.Errorf("%w: mission %q is %s", store.ErrMissionState, missionID, state)
		}
		_, err := tx.ExecContext(ctx,
			`INSERT INTO tasks(mission_id, task_id, state, contract_digest) VALUES (?, ?, ?, ?)`,
			missionID, task.ID, task.State, task.ContractDigest)
		if err != nil {
			if isUnique(err) {
				return fmt.Errorf("%w: %q", store.ErrTaskExists, task.ID)
			}
			return err
		}
		for _, dep := range deps {
			if dep.TaskID != task.ID {
				return fmt.Errorf("%w: dependency target %q does not match task %q", mission.ErrInvalidDependency, dep.TaskID, task.ID)
			}
			if dep.PrerequisiteID == task.ID {
				return fmt.Errorf("%w: %q", mission.ErrSelfDependency, task.ID)
			}
			var exists int
			if err := tx.QueryRowContext(ctx,
				`SELECT 1 FROM tasks WHERE mission_id = ? AND task_id = ?`,
				missionID, dep.PrerequisiteID).Scan(&exists); err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					return fmt.Errorf("%w: prerequisite %q", mission.ErrMissingTask, dep.PrerequisiteID)
				}
				return err
			}
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO dependencies(mission_id, task_id, prerequisite_id, required_output) VALUES (?, ?, ?, ?)`,
				missionID, task.ID, dep.PrerequisiteID, dep.RequiredOutput); err != nil {
				if isUnique(err) {
					return fmt.Errorf("%w: %s requires %s", mission.ErrDuplicateDependency, task.ID, dep.PrerequisiteID)
				}
				return err
			}
		}
		tasks, allDeps, err := loadTasks(ctx, tx, missionID)
		if err != nil {
			return err
		}
		if _, err := mission.ValidateDAG(tasks, allDeps); err != nil {
			return err
		}
		seq, err := nextSequence(ctx, tx, missionID)
		if err != nil {
			return err
		}
		event = makeEvent(missionID, seq, "task.created", task.ID, now.UTC(), map[string]any{
			"task_id":      task.ID,
			"state":        task.State,
			"dependencies": depIDs(deps),
		})
		return insertEvent(ctx, tx, event)
	})
	if err != nil {
		return mission.Event{}, err
	}
	return event, nil
}

func depIDs(deps []mission.Dependency) []string {
	out := make([]string, 0, len(deps))
	for _, dep := range deps {
		out = append(out, dep.PrerequisiteID)
	}
	return out
}

type taskQueryer interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

func loadTasks(ctx context.Context, q taskQueryer, missionID string) ([]mission.Task, []mission.Dependency, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT task_id, state, contract_digest FROM tasks WHERE mission_id = ? ORDER BY task_id`, missionID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var tasks []mission.Task
	for rows.Next() {
		var t mission.Task
		if err := rows.Scan(&t.ID, &t.State, &t.ContractDigest); err != nil {
			return nil, nil, err
		}
		tasks = append(tasks, t)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	depRows, err := q.QueryContext(ctx,
		`SELECT task_id, prerequisite_id, required_output FROM dependencies
		 WHERE mission_id = ? ORDER BY task_id, prerequisite_id`, missionID)
	if err != nil {
		return nil, nil, err
	}
	defer depRows.Close()
	var deps []mission.Dependency
	for depRows.Next() {
		var d mission.Dependency
		if err := depRows.Scan(&d.TaskID, &d.PrerequisiteID, &d.RequiredOutput); err != nil {
			return nil, nil, err
		}
		deps = append(deps, d)
	}
	return tasks, deps, depRows.Err()
}

// Tasks returns the mission's tasks and dependencies.
func (s *DB) Tasks(ctx context.Context, missionID string) ([]mission.Task, []mission.Dependency, error) {
	if _, err := s.LoadMission(ctx, missionID); err != nil {
		return nil, nil, err
	}
	return loadTasks(ctx, s.db, missionID)
}

// Events returns the mission journal ordered by sequence, optionally after a
// sequence number.
func (s *DB) Events(ctx context.Context, missionID string, afterSequence int64) ([]mission.Event, error) {
	if _, err := s.LoadMission(ctx, missionID); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT event_id, task_id, run_id, attempt, sequence, type, source, timestamp, payload_json
		 FROM events WHERE mission_id = ? AND sequence > ? ORDER BY sequence`,
		missionID, afterSequence)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var events []mission.Event
	for rows.Next() {
		var (
			ev          mission.Event
			taskID      sql.NullString
			runID       string
			attempt     int
			timestamp   string
			payloadJSON string
		)
		if err := rows.Scan(&ev.EventID, &taskID, &runID, &attempt, &ev.Sequence, &ev.Type, &ev.Source, &timestamp, &payloadJSON); err != nil {
			return nil, err
		}
		ev.SchemaVersion = "1"
		ev.MissionID = missionID
		ev.TaskID = taskID.String
		ev.RunID = runID
		if attempt > 0 {
			ev.Attempt = attempt
		}
		at, err := parseTime(timestamp)
		if err != nil {
			return nil, err
		}
		ev.Timestamp = at
		if err := json.Unmarshal([]byte(payloadJSON), &ev.Payload); err != nil {
			return nil, fmt.Errorf("event %s payload: %w", ev.EventID, err)
		}
		events = append(events, ev)
	}
	return events, rows.Err()
}

// ValidateDAG validates the stored task graph and returns a topological order.
func (s *DB) ValidateDAG(ctx context.Context, missionID string) ([]string, error) {
	tasks, deps, err := s.Tasks(ctx, missionID)
	if err != nil {
		return nil, err
	}
	return mission.ValidateDAG(tasks, deps)
}

func isUnique(err error) bool {
	msg := err.Error()
	return strings.Contains(msg, "UNIQUE constraint failed") || strings.Contains(msg, "constraint failed: UNIQUE")
}
