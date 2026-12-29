package sqlite

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Y4NN777/7codagents-orch/internal/store"
)

func TestDispatchJournalUpgrade(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = raw.Exec(`CREATE TABLE dispatches(session TEXT PRIMARY KEY,contract TEXT NOT NULL,state TEXT NOT NULL,updated TEXT NOT NULL);
 INSERT INTO dispatches VALUES('old','contract','reserved','2026-01-01T00:00:00Z');
 PRAGMA user_version=14;`)
	raw.Close()
	if err != nil {
		t.Fatal(err)
	}
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err = db.CancelDispatch(context.Background(), "old"); err != nil {
		t.Fatal(err)
	}
	var count, baseline int
	if err = db.db.QueryRow("SELECT count(*),sum(baseline) FROM dispatch_events WHERE session='old'").Scan(&count, &baseline); err != nil || count != 2 || baseline != 1 {
		t.Fatal(count, baseline, err)
	}
}

func TestDispatchJournal(t *testing.T) {
	ctx := context.Background()
	db, path := openTemp(t)
	if _, err := db.ScheduleRemote(ctx, "series", "contract", 1, 1, 2, 10, 10); err != nil {
		t.Fatal(err)
	}
	l := store.Lease{Session: "series.1", Peer: "peer", Channel: "team", Contract: "contract", Attempt: "a"}
	until := time.Now().Unix() + 20
	if err := db.Claim(ctx, l, until); err != nil {
		t.Fatal(err)
	}
	other := l
	other.Session, other.Attempt = "series.2", "b"
	if err := db.Claim(ctx, other, until); err != store.ErrBudget {
		t.Fatal(err)
	}
	report := []byte(`{"passed":true}`)
	if err := db.ReportLease(ctx, l, report); err != nil {
		t.Fatal(err)
	}
	if err := db.ReviewLease(ctx, l.Session, l.Contract, report); err != nil {
		t.Fatal(err)
	}
	if err := db.ReportLease(ctx, l, report); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	for id, want := range map[string]string{"series.1": "scheduled,leased,reported,verified", "series.2": "scheduled"} {
		trace, err := reopened.DispatchTrace(ctx, id)
		if err != nil || trace.Session != id || trace.Contract != "contract" {
			t.Fatal(trace, err)
		}
		var states []string
		for i, ev := range trace.Events {
			if ev.Sequence != i+1 || ev.Baseline || ev.Updated == "" {
				t.Fatal(ev)
			}
			states = append(states, ev.State)
		}
		if strings.Join(states, ",") != want || trace.State != states[len(states)-1] {
			t.Fatal(trace)
		}
	}
	if _, err := reopened.DispatchTrace(ctx, "missing"); err != store.ErrNotFound {
		t.Fatal(err)
	}
}
