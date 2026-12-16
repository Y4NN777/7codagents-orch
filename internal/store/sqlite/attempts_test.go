package sqlite

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Y4NN777/7codagents-orch/internal/store"
)

func TestListActiveAttempts(t *testing.T) {
	db, _ := openTemp(t)
	ctx := context.Background()

	active, err := db.ListActiveAttempts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(active) != 0 {
		t.Fatalf("fresh database has active attempts: %+v", active)
	}

	readyMission(t, db, "M-001")
	readyMission(t, db, "M-002")
	_, first, _, err := db.BeginRun(ctx, "M-001", 2, "/tmp/ws1", []string{"true"}, at)
	if err != nil {
		t.Fatal(err)
	}
	_, second, _, err := db.BeginRun(ctx, "M-002", 2, "/tmp/ws2", []string{"true"}, at)
	if err != nil {
		t.Fatal(err)
	}

	active, err = db.ListActiveAttempts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(active) != 2 || active[0].RunID != first.RunID || active[1].RunID != second.RunID {
		t.Fatalf("active = %+v", active)
	}

	if _, _, _, err := db.FinishRun(ctx, "M-001", first.RunID, store.RunResult{Outcome: store.RunExited}, at.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	active, err = db.ListActiveAttempts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(active) != 1 || active[0].RunID != second.RunID {
		t.Fatalf("active after finish = %+v", active)
	}
}

func TestAttemptsByMission(t *testing.T) {
	db, _ := openTemp(t)
	ctx := context.Background()
	readyMission(t, db, "M-001")

	none, err := db.Attempts(ctx, "M-001")
	if err != nil {
		t.Fatal(err)
	}
	if len(none) != 0 {
		t.Fatalf("attempts before any run = %+v", none)
	}
	if _, err := db.Attempts(ctx, "M-404"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unknown mission error = %v", err)
	}

	_, first, _, err := db.BeginRun(ctx, "M-001", 2, "/tmp/ws1", []string{"true"}, at)
	if err != nil {
		t.Fatal(err)
	}
	m, _, _, err := db.FinishRun(ctx, "M-001", first.RunID, store.RunResult{Outcome: store.RunExited}, at.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	_, second, _, err := db.BeginRun(ctx, "M-001", m.Revision, "/tmp/ws2", []string{"true"}, at.Add(2*time.Minute))
	if err != nil {
		t.Fatal(err)
	}

	got, err := db.Attempts(ctx, "M-001")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("attempts = %d, want 2", len(got))
	}
	if got[0].Attempt != 1 || got[0].Outcome != store.RunExited || got[0].Active() {
		t.Fatalf("first attempt = %+v", got[0])
	}
	if got[1].RunID != second.RunID || got[1].Attempt != 2 || !got[1].Active() {
		t.Fatalf("second attempt = %+v", got[1])
	}
}
