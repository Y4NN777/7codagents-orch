package sqlite

import (
	"context"
	"errors"
	"testing"

	"github.com/Y4NN777/7codagents-orch/internal/execution"
	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"github.com/Y4NN777/7codagents-orch/internal/store"
)

func runIntent() execution.Record {
	return execution.Record{SchemaVersion: "1", Revision: 1, ID: "R-1", MissionID: "M-1", AssignmentID: "A-1", Workspace: "/fixture/repo", StateDir: "/fixture/run", State: "Intent", Deadline: at.Add(1000000000), Argv: []string{"/bin/true"}}
}

func readyMission(t *testing.T, db *DB) {
	t.Helper()
	create(t, db, "M-1")
	if _, _, err := db.Transition(context.Background(), "M-1", 1, mission.Ready, "", at); err != nil {
		t.Fatal(err)
	}
}

func TestRunPersistsIntentAndMissionAtomically(t *testing.T) {
	db, path := openTemp(t)
	readyMission(t, db)
	ctx := context.Background()
	r := runIntent()
	if err := db.BeginRun(ctx, 2, r, at); err != nil {
		t.Fatal(err)
	}
	m, err := db.LoadMission(ctx, "M-1")
	if err != nil || m.State != mission.Running || m.Revision != 3 {
		t.Fatalf("mission=%+v %v", m, err)
	}
	events, err := db.Events(ctx, "M-1", 0)
	if err != nil || len(events) != 4 || events[3].Type != "run.intent" {
		t.Fatalf("events=%+v %v", events, err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	got, err := db.LoadRun(ctx, "M-1", "R-1")
	if err != nil || got.State != "Intent" || got.Revision != 1 || got.Workspace != r.Workspace {
		t.Fatalf("reopened=%+v %v", got, err)
	}
}

func TestRejectedRunLeavesNoStateOrJournal(t *testing.T) {
	db, _ := openTemp(t)
	readyMission(t, db)
	ctx := context.Background()
	if err := db.BeginRun(ctx, 1, runIntent(), at); !errors.Is(err, store.ErrStaleRevision) {
		t.Fatalf("stale begin: %v", err)
	}
	m, _ := db.LoadMission(ctx, "M-1")
	ev, _ := db.Events(ctx, "M-1", 0)
	if m.State != mission.Ready || m.Revision != 2 || len(ev) != 2 {
		t.Fatalf("rejected write changed state: %+v %+v", m, ev)
	}
}

func TestRunTransitionsAndStaleObservation(t *testing.T) {
	db, _ := openTemp(t)
	readyMission(t, db)
	ctx := context.Background()
	r := runIntent()
	if err := db.BeginRun(ctx, 2, r, at); err != nil {
		t.Fatal(err)
	}
	r.State = "Running"
	r.Revision = 2
	r.Process = execution.Identity{PID: 123, Group: 123, BootID: "fixture", StartTicks: "1"}
	if err := db.SaveRun(ctx, 1, r, at); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveRun(ctx, 1, r, at); !errors.Is(err, store.ErrStaleRevision) {
		t.Fatalf("stale observation: %v", err)
	}
	zero := 0
	r.State = "Finished"
	r.Revision = 3
	r.ExitCode = &zero
	r.TerminationConfirmed = true
	r.Reason = "exited"
	if err := db.SaveRun(ctx, 2, r, at); err != nil {
		t.Fatal(err)
	}
	m, err := db.LoadMission(ctx, "M-1")
	if err != nil || m.State != mission.Verifying {
		t.Fatalf("successful process falsely completed mission: %+v %v", m, err)
	}
}

func TestUncertainAttemptPreventsRedispatch(t *testing.T) {
	db, _ := openTemp(t)
	readyMission(t, db)
	ctx := context.Background()
	r := runIntent()
	if err := db.BeginRun(ctx, 2, r, at); err != nil {
		t.Fatal(err)
	}
	r.State = "Uncertain"
	r.Revision = 2
	r.Reason = "launch_unknown"
	if err := db.SaveRun(ctx, 1, r, at); err != nil {
		t.Fatal(err)
	}
	m, _ := db.LoadMission(ctx, "M-1")
	if m.State != mission.Interrupted {
		t.Fatalf("uncertain mission: %+v", m)
	}
	if _, _, err := db.Transition(ctx, "M-1", m.Revision, mission.Ready, "", at); err != nil {
		t.Fatal(err)
	}
	m, _ = db.LoadMission(ctx, "M-1")
	next := runIntent()
	next.ID = "R-2"
	if err := db.BeginRun(ctx, m.Revision, next, at); err == nil {
		t.Fatal("unresolved attempt replayed")
	}
	if _, err := db.LoadRun(ctx, "different-mission", "R-1"); err == nil {
		t.Fatal("cross-mission run returned")
	}
}

func TestRunMigrationPreservesP02State(t *testing.T) {
	db, path := openTemp(t)
	readyMission(t, db)
	// Reconstruct the previous schema: its four tables are unchanged.
	if _, err := db.db.Exec(`DROP TABLE runs; PRAGMA user_version=1`); err != nil {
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
	m, err := reopened.LoadMission(context.Background(), "M-1")
	if err != nil || m.State != mission.Ready || m.Revision != 2 {
		t.Fatalf("migration lost mission: %+v %v", m, err)
	}
	events, err := reopened.Events(context.Background(), "M-1", 0)
	if err != nil || len(events) != 2 {
		t.Fatalf("migration lost history: %+v %v", events, err)
	}
	if err := reopened.BeginRun(context.Background(), 2, runIntent(), at); err != nil {
		t.Fatalf("migrated run table: %v", err)
	}
}

func TestRunRejectsChangedInputsAndFalseCompletion(t *testing.T) {
	db, _ := openTemp(t)
	readyMission(t, db)
	ctx := context.Background()
	r := runIntent()
	if err := db.BeginRun(ctx, 2, r, at); err != nil {
		t.Fatal(err)
	}
	r.Revision = 2
	r.State = "Running"
	r.Process = execution.Identity{PID: 123, Group: 123, BootID: "fixture", StartTicks: "1"}
	r.Workspace = "/changed"
	if err := db.SaveRun(ctx, 1, r, at); !errors.Is(err, store.ErrRunState) {
		t.Fatalf("changed input: %v", err)
	}
	r = runIntent()
	r.Revision = 2
	r.State = "Finished"
	r.Reason = "exited"
	r.TerminationConfirmed = true
	zero := 0
	r.ExitCode = &zero
	if err := db.SaveRun(ctx, 1, r, at); !errors.Is(err, store.ErrRunState) {
		t.Fatalf("unlaunched success: %v", err)
	}
	r = runIntent()
	r.State = "Uncertain"
	r.Revision = 2
	r.Reason = "launch_unknown"
	if err := db.SaveRun(ctx, 1, r, at); err != nil {
		t.Fatal(err)
	}
	r.State = "Finished"
	r.Revision = 3
	r.TerminationConfirmed = true
	r.Reason = "reconciled"
	if err := db.SaveRun(ctx, 2, r, at); !errors.Is(err, store.ErrRunState) {
		t.Fatalf("unknown launch falsely reconciled: %v", err)
	}
}

func TestRunIntentRefusesDeclaredTasks(t *testing.T) {
	db, _ := openTemp(t)
	readyMission(t, db)
	ctx := context.Background()
	if _, err := db.AddTask(ctx, "M-1", mission.Task{ID: "T-1"}, nil, at); err != nil {
		t.Fatal(err)
	}
	if err := db.BeginRun(ctx, 2, runIntent(), at); err == nil {
		t.Fatal("direct run committed despite a declared task graph")
	}
}

func TestExpiredIntentIsRecordedWithoutProcess(t *testing.T) {
	db, _ := openTemp(t)
	readyMission(t, db)
	ctx := context.Background()
	r := runIntent()
	if err := db.BeginRun(ctx, 2, r, at); err != nil {
		t.Fatal(err)
	}
	r.Revision = 2
	r.State = "Finished"
	r.Reason = "timeout"
	r.CancellationRequested = true
	r.TerminationConfirmed = true
	if err := db.SaveRun(ctx, 1, r, at); err != nil {
		t.Fatal(err)
	}
	m, err := db.LoadMission(ctx, "M-1")
	if err != nil || m.State != mission.Interrupted || r.Process.PID != 0 {
		t.Fatalf("expired intent: %+v %+v %v", m, r, err)
	}
}
