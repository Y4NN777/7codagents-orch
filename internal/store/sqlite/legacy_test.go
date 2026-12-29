package sqlite

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
)

// Original P0.3 at 9d644e6, independent of the audited v2 fixture.
const legacyV2 = `
CREATE TABLE runs (
 run_id TEXT PRIMARY KEY,
 mission_id TEXT NOT NULL REFERENCES missions(mission_id),
 revision INTEGER NOT NULL CHECK (revision >= 1),
 state TEXT NOT NULL CHECK (state IN ('Intent','Running','Finished','Uncertain')),
 record_json TEXT NOT NULL
);
CREATE UNIQUE INDEX one_unresolved_run_per_mission ON runs(mission_id) WHERE state <> 'Finished';
PRAGMA user_version=2;`

func legacyFixture(t *testing.T, ddl string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "legacy.db")
	createV1Database(t, path)
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	if _, err := raw.Exec(ddl); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestV2RejectsAmbiguousLayouts(t *testing.T) {
	for name, ddl := range map[string]string{
		"both": legacyV2 + v2AttemptsMigration, "neither": "PRAGMA user_version=2;",
		"partial":    legacyV2 + "ALTER TABLE events ADD COLUMN attempt INTEGER;",
		"wrong runs": strings.Replace(legacyV2, "record_json", "other", 1),
		"wrong base": legacyV2 + "ALTER TABLE missions RENAME COLUMN goal_json TO other;",
	} {
		t.Run(name, func(t *testing.T) {
			path := legacyFixture(t, ddl)
			db, err := Open(path)
			if err == nil {
				db.Close()
				t.Fatal("accepted ambiguous layout")
			}
			if !strings.Contains(err.Error(), "unrecognized schema v2") {
				t.Fatal(err)
			}
			assertStillV2(t, path)
		})
	}
}

func assertStillV2(t *testing.T, path string) {
	t.Helper()
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	var v, n int
	if err := raw.QueryRow("PRAGMA user_version").Scan(&v); err != nil || v != 2 {
		t.Fatalf("version %d: %v", v, err)
	}
	if err := raw.QueryRow("SELECT count(*) FROM events WHERE mission_id='M-LEGACY'").Scan(&n); err != nil || n != 1 {
		t.Fatalf("events %d: %v", n, err)
	}
}

func TestLegacyUnresolvedRun(t *testing.T) {
	for _, state := range []string{"Intent", "Running", "Uncertain"} {
		t.Run(state, func(t *testing.T) {
			path := legacyFixture(t, legacyV2+"INSERT INTO runs VALUES ('R','M-LEGACY',1,'"+state+"','{}');")
			db, err := Open(path)
			if err == nil {
				db.Close()
				t.Fatal("accepted unresolved run")
			}
			if !strings.Contains(err.Error(), "reconcile") {
				t.Fatal(err)
			}
			assertStillV2(t, path)
		})
	}
}

const finishedRecord = `{"schema_version":"1","run_id":"R","mission_id":"M-LEGACY","revision":3,"state":"Finished","termination_confirmed":true,"reason":"exit_failed","exit_code":2}`
const finishedSQL = `INSERT INTO runs VALUES ('R','M-LEGACY',3,'Finished','` + finishedRecord + `');
INSERT INTO events(event_id,mission_id,sequence,type,source,timestamp,payload_json)
SELECT 'E2',mission_id,2,'run.finished',source,timestamp,'{"run":` + finishedRecord + `}' FROM events WHERE sequence=1;`

func TestLegacyMigration(t *testing.T) {
	for _, extra := range []string{"", finishedSQL} {
		path := legacyFixture(t, legacyV2+extra)
		for i := 0; i < 2; i++ {
			db, err := Open(path)
			if err != nil {
				t.Fatal(err)
			}
			events, err := db.Events(context.Background(), "M-LEGACY", 0)
			if err != nil || len(events) == 0 || events[0].Sequence != 1 {
				t.Fatalf("events %v: %v", events, err)
			}
			attempts, err := db.Attempts(context.Background(), "M-LEGACY")
			if err != nil || len(attempts) != 0 {
				t.Fatalf("attempts %v: %v", attempts, err)
			}
			if extra != "" {
				var record string
				if err := db.db.QueryRow("SELECT record_json FROM legacy_runs WHERE run_id='R'").Scan(&record); err != nil || record != finishedRecord {
					t.Fatalf("record %q: %v", record, err)
				}
				if len(events) != 2 || events[1].Type != "run.finished" || events[1].Sequence != 2 {
					t.Fatalf("events %v", events)
				}
			}
			db.Close()
		}
	}
}

func TestLegacyMigrationRollback(t *testing.T) {
	for name, extra := range map[string]string{
		"malformed":         `INSERT INTO runs VALUES ('R','M-LEGACY',3,'Finished','bad');`,
		"unconfirmed":       `INSERT INTO runs VALUES ('R','M-LEGACY',3,'Finished','{}');`,
		"conflicting index": `CREATE INDEX attempts_open ON tasks(task_id);`,
	} {
		t.Run(name, func(t *testing.T) {
			path := legacyFixture(t, legacyV2+extra)
			db, err := Open(path)
			if err == nil {
				db.Close()
				t.Fatal("accepted invalid migration")
			}
			assertStillV2(t, path)
			raw, err := sql.Open("sqlite", path)
			if err != nil {
				t.Fatal(err)
			}
			defer raw.Close()
			var n int
			if err := raw.QueryRow("SELECT count(*) FROM runs").Scan(&n); err != nil {
				t.Fatal(err)
			}
			if err := raw.QueryRow("SELECT count(*) FROM pragma_table_info('events') WHERE name='attempt'").Scan(&n); err != nil || n != 0 {
				t.Fatalf("partial migration: %d %v", n, err)
			}
		})
	}
}
