package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
)

func checkPragmas(t *testing.T, db *sql.DB) {
	t.Helper()
	var busy, foreign, sync int
	var journal string
	if err := db.QueryRow("PRAGMA busy_timeout").Scan(&busy); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("PRAGMA foreign_keys").Scan(&foreign); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("PRAGMA synchronous").Scan(&sync); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("PRAGMA journal_mode").Scan(&journal); err != nil {
		t.Fatal(err)
	}
	if busy != 5000 || foreign != 1 || sync != 2 || journal != "wal" {
		t.Fatalf("pragmas: busy_timeout=%d foreign_keys=%d synchronous=%d journal_mode=%q",
			busy, foreign, sync, journal)
	}
}

func TestPragmasApplyToEveryConnection(t *testing.T) {
	db, path := openTemp(t)
	checkPragmas(t, db.db)

	// Force database/sql to discard the idle connection; the next query opens
	// a new connection that must still receive all pragmas from the DSN.
	db.db.SetMaxIdleConns(0)
	checkPragmas(t, db.db)

	// Reopening the file after Close also keeps the pragmas and the schema.
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	checkPragmas(t, reopened.db)
}

func TestConcurrentOpenMigratesOnce(t *testing.T) {
	cases := []struct {
		name   string
		legacy bool
	}{
		{"fresh database", false},
		{"legacy v1 database", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "state.db")
			if tc.legacy {
				createV1Database(t, path)
			}
			const openers = 10
			start := make(chan struct{})
			errCh := make(chan error, openers)
			var wg sync.WaitGroup
			for i := 0; i < openers; i++ {
				wg.Add(1)
				go func(n int) {
					defer wg.Done()
					<-start
					db, err := Open(path)
					if err != nil {
						errCh <- fmt.Errorf("opener %d: %w", n, err)
						return
					}
					defer db.Close()
					var version int
					if err := db.db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
						errCh <- fmt.Errorf("opener %d: %w", n, err)
						return
					}
					if version != schemaVersion {
						errCh <- fmt.Errorf("opener %d: version = %d, want %d", n, version, schemaVersion)
						return
					}
					if tc.legacy {
						if _, err := db.LoadMission(context.Background(), "M-LEGACY"); err != nil {
							errCh <- fmt.Errorf("opener %d: load legacy: %w", n, err)
						}
					}
				}(i)
			}
			close(start)
			wg.Wait()
			close(errCh)
			for err := range errCh {
				t.Error(err)
			}
		})
	}
}

func TestReconnectAfterCloseAndDataPersists(t *testing.T) {
	db, path := openTemp(t)
	ctx := context.Background()
	readyMission(t, db, "M-001")
	if _, _, _, err := db.BeginRun(ctx, "M-001", 2, "/tmp/ws", []string{"true"}, at); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	checkPragmas(t, reopened.db)
	active, err := reopened.ListActiveAttempts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(active) != 1 || active[0].RunID != "M-001-run-1" {
		t.Fatalf("active after reconnect = %+v", active)
	}
	// The primary keys and integrity constraints survived across reopen.
	if _, err := reopened.db.Exec(
		`INSERT INTO attempts(mission_id, attempt, run_id, started_at) VALUES ('M-001', 2, 'M-001-run-2', ?)`,
		formatTime(at)); err == nil {
		t.Fatal("second active attempt accepted after reconnect")
	}
}
