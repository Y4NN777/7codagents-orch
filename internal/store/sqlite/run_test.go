package sqlite

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"github.com/Y4NN777/7codagents-orch/internal/store"
)

func readyMission(t *testing.T, db *DB, id string) {
	t.Helper()
	create(t, db, id)
	if _, _, err := db.Transition(context.Background(), id, 1, mission.Ready, "", at); err != nil {
		t.Fatalf("ready %s: %v", id, err)
	}
}

func countRows(t *testing.T, db *DB, query string, args ...any) int {
	t.Helper()
	var n int
	if err := db.db.QueryRow(query, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return n
}

func TestBeginRunAtomically(t *testing.T) {
	db, _ := openTemp(t)
	ctx := context.Background()
	readyMission(t, db, "M-001")

	startAt := at.Add(time.Minute)
	m, attempt, ev, err := db.BeginRun(ctx, "M-001", 2, "/tmp/ws/one", []string{"sh", "-c", "echo hi"}, startAt)
	if err != nil {
		t.Fatal(err)
	}
	if m.State != mission.Running || m.Revision != 3 {
		t.Fatalf("mission = %+v", m)
	}
	if attempt.MissionID != "M-001" || attempt.Attempt != 1 || attempt.RunID != "M-001-run-1" {
		t.Fatalf("attempt identity = %+v", attempt)
	}
	if attempt.Workspace != "/tmp/ws/one" || len(attempt.Argv) != 3 || attempt.Argv[2] != "echo hi" {
		t.Fatalf("attempt input = %+v", attempt)
	}
	if !attempt.StartedAt.Equal(startAt) || !attempt.Active() {
		t.Fatalf("attempt timestamps = %+v", attempt)
	}
	if ev.Type != "run.started" || ev.RunID != attempt.RunID || ev.Attempt != 1 || ev.Sequence != 4 {
		t.Fatalf("event = %+v", ev)
	}

	events, err := db.Events(ctx, "M-001", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 4 {
		t.Fatalf("events = %d, want 4", len(events))
	}
	if events[2].Type != "mission.transitioned" || events[2].Payload["to"] != string(mission.Running) {
		t.Fatalf("transition event = %+v", events[2])
	}
	if events[3].Type != "run.started" || events[3].RunID != "M-001-run-1" || events[3].Attempt != 1 {
		t.Fatalf("started event = %+v", events[3])
	}

	var (
		workspace string
		argvJSON  string
		pid       int
		endedAt   string
	)
	if err := db.db.QueryRow(
		`SELECT workspace, argv_json, pid, ended_at FROM attempts WHERE mission_id = 'M-001' AND attempt = 1`,
	).Scan(&workspace, &argvJSON, &pid, &endedAt); err != nil {
		t.Fatalf("attempt row: %v", err)
	}
	if workspace != "/tmp/ws/one" || argvJSON != `["sh","-c","echo hi"]` || pid != 0 || endedAt != "" {
		t.Fatalf("attempt row = %q %q %d %q", workspace, argvJSON, pid, endedAt)
	}
}

func TestBeginRunRefusalsLeaveNoTrace(t *testing.T) {
	db, _ := openTemp(t)
	ctx := context.Background()
	create(t, db, "M-001")

	if _, _, _, err := db.BeginRun(ctx, "M-001", 1, "/tmp/ws", []string{"true"}, at); !errors.Is(err, store.ErrInvalidTransition) {
		t.Fatalf("from Draft error = %v", err)
	}
	if n := countRows(t, db, `SELECT COUNT(*) FROM attempts`); n != 0 {
		t.Fatalf("attempt written after refused transition: %d", n)
	}
	if n := countRows(t, db, `SELECT COUNT(*) FROM events WHERE mission_id = 'M-001'`); n != 1 {
		t.Fatalf("event written after refused transition: %d", n)
	}

	if _, _, err := db.Transition(ctx, "M-001", 1, mission.Ready, "", at); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := db.BeginRun(ctx, "M-001", 1, "/tmp/ws", []string{"true"}, at); !errors.Is(err, store.ErrStaleRevision) {
		t.Fatalf("stale revision error = %v", err)
	}
	if _, _, _, err := db.BeginRun(ctx, "M-001", 2, "  ", []string{"true"}, at); !errors.Is(err, store.ErrInvalidRun) {
		t.Fatalf("empty workspace error = %v", err)
	}
	if _, _, _, err := db.BeginRun(ctx, "M-001", 2, "/tmp/ws", nil, at); !errors.Is(err, store.ErrInvalidRun) {
		t.Fatalf("empty argv error = %v", err)
	}
	if _, _, _, err := db.BeginRun(ctx, "M-404", 1, "/tmp/ws", []string{"true"}, at); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unknown mission error = %v", err)
	}
	if n := countRows(t, db, `SELECT COUNT(*) FROM attempts`); n != 0 {
		t.Fatalf("attempt written after refusals: %d", n)
	}
	m, err := db.LoadMission(ctx, "M-001")
	if err != nil {
		t.Fatal(err)
	}
	if m.State != mission.Ready || m.Revision != 2 {
		t.Fatalf("mission changed after refusals: %+v", m)
	}
}

func TestRecordProcess(t *testing.T) {
	db, _ := openTemp(t)
	ctx := context.Background()
	readyMission(t, db, "M-001")
	_, attempt, _, err := db.BeginRun(ctx, "M-001", 2, "/tmp/ws", []string{"true"}, at)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.RecordProcess(ctx, "M-001", attempt.RunID, 4242, "boot-1:99"); err != nil {
		t.Fatal(err)
	}
	var (
		pid      int
		pidStart string
	)
	if err := db.db.QueryRow(
		`SELECT pid, pid_start FROM attempts WHERE mission_id = 'M-001' AND run_id = ?`, attempt.RunID,
	).Scan(&pid, &pidStart); err != nil {
		t.Fatal(err)
	}
	if pid != 4242 || pidStart != "boot-1:99" {
		t.Fatalf("recorded pid = %d, start = %q", pid, pidStart)
	}
	events, err := db.Events(ctx, "M-001", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 4 {
		t.Fatalf("RecordProcess appended an event: %d events", len(events))
	}
	if err := db.RecordProcess(ctx, "M-001", attempt.RunID, 0, "boot-1:99"); !errors.Is(err, store.ErrInvalidRun) {
		t.Fatalf("pid 0 error = %v", err)
	}
	if err := db.RecordProcess(ctx, "M-001", attempt.RunID, 5, "  "); !errors.Is(err, store.ErrInvalidRun) {
		t.Fatalf("empty identity error = %v", err)
	}
	if err := db.RecordProcess(ctx, "M-001", "M-001-run-9", 5, "boot-1:99"); !errors.Is(err, store.ErrAttemptNotFound) {
		t.Fatalf("unknown run error = %v", err)
	}
	if err := db.db.QueryRow(
		`SELECT pid, pid_start FROM attempts WHERE mission_id = 'M-001' AND run_id = ?`, attempt.RunID,
	).Scan(&pid, &pidStart); err != nil {
		t.Fatal(err)
	}
	if pid != 4242 || pidStart != "boot-1:99" {
		t.Fatalf("refusals changed the row: pid = %d, start = %q", pid, pidStart)
	}
}
