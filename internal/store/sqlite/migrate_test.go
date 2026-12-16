package sqlite

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Y4NN777/7codagents-orch/internal/mission"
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

func TestMigrateV1ToV2(t *testing.T) {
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
	if version != 2 {
		t.Fatalf("user_version = %d, want 2", version)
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
