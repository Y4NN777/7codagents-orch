package sqlite

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"github.com/Y4NN777/7codagents-orch/internal/store"
)

// v1Schema is the historical schema exactly as shipped by P0.2. It is kept
// here as an independent fixture so the migration is tested against what
// existed, not against the migration code itself.
var v1Schema = []string{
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
}

func createV1Database(t *testing.T, path string) {
	t.Helper()
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	for _, stmt := range v1Schema {
		if _, err := raw.Exec(stmt); err != nil {
			t.Fatalf("v1 fixture: %v", err)
		}
	}
	if _, err := raw.Exec("PRAGMA user_version=1"); err != nil {
		t.Fatal(err)
	}
	goal := `{"statement":"legacy mission","acceptance_criteria":[{"criterion_id":"C-1","statement":"works","mandatory":true}]}`
	ts := formatTime(at)
	if _, err := raw.Exec(
		`INSERT INTO missions(mission_id, revision, state, reason, goal_json, created_at, updated_at)
		 VALUES (?, 1, 'Ready', '', ?, ?, ?)`, "M-LEGACY", goal, ts, ts); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(
		`INSERT INTO events(event_id, mission_id, task_id, sequence, type, source, timestamp, payload_json)
		 VALUES (?, ?, '', 1, 'mission.created', 'controller', ?, ?)`,
		"M-LEGACY-000001", "M-LEGACY", ts, `{"state":"Ready","revision":1}`); err != nil {
		t.Fatal(err)
	}
}

func TestOpenFreshDatabaseUsesLatestSchema(t *testing.T) {
	db, _ := openTemp(t)
	var version int
	if err := db.db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != schemaVersion {
		t.Fatalf("user_version = %d, want %d", version, schemaVersion)
	}
	var name string
	if err := db.db.QueryRow(
		`SELECT name FROM sqlite_master WHERE type = 'table' AND name = 'attempts'`).Scan(&name); err != nil {
		t.Fatalf("attempts table missing: %v", err)
	}
}

func TestMigrateV1ToLatest(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	createV1Database(t, path)

	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()

	var version int
	if err := db.db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != schemaVersion {
		t.Fatalf("user_version = %d, want %d", version, schemaVersion)
	}

	m, err := db.LoadMission(ctx, "M-LEGACY")
	if err != nil {
		t.Fatalf("legacy mission unreadable: %v", err)
	}
	if m.State != mission.Ready || m.Revision != 1 || m.Goal.Statement != "legacy mission" {
		t.Fatalf("legacy mission = %+v", m)
	}
	events, err := db.Events(ctx, "M-LEGACY", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || events[0].Type != "mission.created" {
		t.Fatalf("legacy events = %+v", events)
	}
	if events[0].RunID != "" || events[0].Attempt != 0 {
		t.Fatalf("legacy event gained run fields: %+v", events[0])
	}

	for _, column := range []string{"run_id", "attempt"} {
		rows, err := db.db.Query("PRAGMA table_info(events)")
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for rows.Next() {
			var (
				cid       int
				name      string
				ctype     string
				notNull   int
				dfltValue sql.NullString
				pk        int
			)
			if err := rows.Scan(&cid, &name, &ctype, &notNull, &dfltValue, &pk); err != nil {
				t.Fatal(err)
			}
			if name == column {
				found = true
			}
		}
		rows.Close()
		if !found {
			t.Fatalf("events column %s missing after migration", column)
		}
	}
	var attempts int
	if err := db.db.QueryRow(
		`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'attempts'`).Scan(&attempts); err != nil {
		t.Fatal(err)
	}
	if attempts != 1 {
		t.Fatal("attempts table missing after migration")
	}

	if _, _, err := db.Transition(ctx, "M-LEGACY", 1, mission.Running, "", at); err != nil {
		t.Fatalf("migrated database cannot transition: %v", err)
	}
}

func TestOpenRejectsNewerSchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "future.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec("PRAGMA user_version=99"); err != nil {
		t.Fatal(err)
	}
	raw.Close()
	if _, err := Open(path); err == nil || !strings.Contains(err.Error(), "newer than supported") {
		t.Fatalf("error = %v", err)
	}
}

// v2AttemptsSchema is the historical attempts table as shipped by P0.3
// before schema v3 added integrity constraints.
const v2AttemptsMigration = `
CREATE TABLE attempts (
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
);
CREATE INDEX attempts_open ON attempts(mission_id, attempt) WHERE ended_at = '';
ALTER TABLE events ADD COLUMN run_id TEXT NOT NULL DEFAULT '';
ALTER TABLE events ADD COLUMN attempt INTEGER NOT NULL DEFAULT 0;
PRAGMA user_version=2;
`

func createV2Database(t *testing.T, path string) {
	t.Helper()
	createV1Database(t, path)
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	if _, err := raw.Exec(v2AttemptsMigration); err != nil {
		t.Fatalf("v2 fixture: %v", err)
	}
	ts := formatTime(at)
	if _, err := raw.Exec(`UPDATE missions SET state = 'Running', revision = 3 WHERE mission_id = 'M-LEGACY'`); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(
		`INSERT INTO attempts(mission_id, attempt, run_id, workspace, argv_json, pid, pid_start,
			outcome, exit_code, signal, reason, started_at, ended_at)
		 VALUES ('M-LEGACY', 1, 'M-LEGACY-run-1', '/tmp/ws1', '["true"]', 42, 'boot:1',
			'exited', 0, 0, '', ?, ?)`, ts, ts); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(
		`INSERT INTO attempts(mission_id, attempt, run_id, workspace, argv_json, pid, pid_start,
			outcome, exit_code, signal, reason, started_at, ended_at)
		 VALUES ('M-LEGACY', 2, 'M-LEGACY-run-2', '/tmp/ws2', '["true"]', 0, '',
			'', 0, 0, '', ?, '')`, ts); err != nil {
		t.Fatal(err)
	}
}

func TestMigrateV2ToLatestPreservesAttemptsAndEnforcesIntegrity(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy-v2.db")
	createV2Database(t, path)

	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()

	var version int
	if err := db.db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != schemaVersion {
		t.Fatalf("user_version = %d, want %d", version, schemaVersion)
	}
	attempts, err := db.Attempts(ctx, "M-LEGACY")
	if err != nil {
		t.Fatal(err)
	}
	if len(attempts) != 2 || attempts[0].RunID != "M-LEGACY-run-1" || attempts[0].Outcome != store.RunExited ||
		!attempts[1].Active() || attempts[1].Workspace != "/tmp/ws2" {
		t.Fatalf("migrated attempts = %+v", attempts)
	}
	if active, err := db.ListActiveAttempts(ctx); err != nil || len(active) != 1 || active[0].Attempt != 2 {
		t.Fatalf("active = %+v, err = %v", active, err)
	}

	// The unique partial index forbids a second active attempt for a mission.
	if _, err := db.db.Exec(
		`INSERT INTO attempts(mission_id, attempt, run_id, started_at) VALUES ('M-LEGACY', 3, 'M-LEGACY-run-3', ?)`,
		formatTime(at)); err == nil {
		t.Fatal("second active attempt was accepted")
	}
	// Integrity checks reject inconsistent finished attempts and identity pairs.
	badStatements := []string{
		`INSERT INTO attempts(mission_id, attempt, run_id, started_at) VALUES ('M-LEGACY', 4, 'M-LEGACY-run-4', '')`,
		`INSERT INTO attempts(mission_id, attempt, run_id, started_at, argv_json) VALUES ('M-LEGACY', 5, 'M-LEGACY-run-5', '2026-12-13T10:00:00Z', 'nope')`,
		`INSERT INTO attempts(mission_id, attempt, run_id, started_at, pid, pid_start) VALUES ('M-LEGACY', 6, 'M-LEGACY-run-6', '2026-12-13T10:00:00Z', 7, '')`,
	}
	for _, stmt := range badStatements {
		if _, err := db.db.Exec(stmt); err == nil {
			t.Fatalf("invalid attempt row accepted: %s", stmt)
		}
	}
	if _, err := db.db.Exec(
		`UPDATE attempts SET outcome = 'exited', exit_code = 3, ended_at = ? WHERE mission_id = 'M-LEGACY' AND attempt = 2`,
		formatTime(at)); err == nil {
		t.Fatal("inconsistent finished attempt was accepted")
	}
}

func TestSchemaConstraintsRejectInvalidRows(t *testing.T) {
	db, _ := openTemp(t)
	ctx := context.Background()
	readyMission(t, db, "M-001")
	_, attempt, _, err := db.BeginRun(ctx, "M-001", 2, "/tmp/ws", []string{"true"}, at)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.db.Exec(
		`UPDATE attempts SET outcome = 'exited', exit_code = 1, ended_at = ? WHERE run_id = ?`,
		formatTime(at), attempt.RunID); err == nil {
		t.Fatal("schema accepted exited with non-zero code")
	}
	if _, err := db.db.Exec(
		`UPDATE attempts SET signal = 9 WHERE run_id = ?`, attempt.RunID); err == nil {
		t.Fatal("schema accepted active attempt with a signal")
	}
	if _, err := db.db.Exec(
		`INSERT INTO attempts(mission_id, attempt, run_id, started_at) VALUES ('M-001', 2, 'M-001-run-2', ?)`,
		formatTime(at)); err == nil {
		t.Fatal("schema accepted a second active attempt")
	}
}

// v3AttemptsMigration is the historical schema v3 as shipped after P0.3
// integrity hardening. It is kept as an independent fixture for v3→v4.
const v3AttemptsMigration = `
CREATE TABLE attempts_v3 (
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
);
INSERT INTO attempts_v3 (
	mission_id, attempt, run_id, workspace, argv_json, pid, pid_start,
	outcome, exit_code, signal, reason, started_at, ended_at
) SELECT
	mission_id, attempt, run_id, workspace, argv_json, pid, pid_start,
	outcome, exit_code, signal, reason, started_at, ended_at
FROM attempts;
DROP TABLE attempts;
ALTER TABLE attempts_v3 RENAME TO attempts;
CREATE UNIQUE INDEX attempts_open ON attempts(mission_id) WHERE ended_at = '';
PRAGMA user_version=3;
`

func createV3Database(t *testing.T, path string) {
	t.Helper()
	createV2Database(t, path)
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	if _, err := raw.Exec(v3AttemptsMigration); err != nil {
		t.Fatalf("v3 fixture: %v", err)
	}
}

func TestMigrateV3ToV4AddsHostIdentityWithoutLosingAttempts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy-v3.db")
	createV3Database(t, path)

	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()

	var version int
	if err := db.db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != schemaVersion {
		t.Fatalf("user_version = %d, want %d", version, schemaVersion)
	}
	attempts, err := db.Attempts(ctx, "M-LEGACY")
	if err != nil {
		t.Fatal(err)
	}
	if len(attempts) != 2 || attempts[0].Host != "" || attempts[0].NativeSessionID != "" || !attempts[1].Active() {
		t.Fatalf("migrated attempts = %+v", attempts)
	}
	var hostEventID string
	var hostSequence int64
	if err := db.db.QueryRow(
		`SELECT host_event_id, host_sequence FROM events WHERE mission_id = 'M-LEGACY' LIMIT 1`,
	).Scan(&hostEventID, &hostSequence); err != nil {
		t.Fatal(err)
	}
	if hostEventID != "" || hostSequence != 0 {
		t.Fatalf("legacy event host fields = %q/%d", hostEventID, hostSequence)
	}

	// v4 identity columns accept writes for new attempts and enforce a unique
	// host event identity per run and attempt, and non-negative host sequence.
	if _, err := db.db.Exec(
		`UPDATE attempts SET host = 'fake', native_session_id = 'sess-1' WHERE run_id = 'M-LEGACY-run-1'`); err != nil {
		t.Fatalf("update host identity: %v", err)
	}
	ts := formatTime(at)
	insert := `INSERT INTO events(event_id, mission_id, run_id, attempt, sequence, type, source, timestamp, host_event_id, host_sequence)
		VALUES (?, 'M-LEGACY', 'M-LEGACY-run-1', 1, ?, 'run.output', 'host.fake', ?, ?, ?)`
	if _, err := db.db.Exec(insert, "M-LEGACY-000002", 2, ts, "host-ev-1", 2); err != nil {
		t.Fatalf("insert host event: %v", err)
	}
	if _, err := db.db.Exec(insert, "M-LEGACY-000003", 3, ts, "host-ev-1", 3); err == nil {
		t.Fatal("duplicate host event identity was accepted")
	}
	if _, err := db.db.Exec(insert, "M-LEGACY-000004", 4, ts, "host-ev-2", -1); err == nil {
		t.Fatal("negative host sequence was accepted")
	}
}
