package sqlite

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"github.com/Y4NN777/7codagents-orch/internal/store"
)

func TestBeginHostRunRecordsHostAndAllowsEmptyArgv(t *testing.T) {
	db, _ := openTemp(t)
	ctx := context.Background()
	readyMission(t, db, "M-001")

	if _, _, _, err := db.BeginHostRun(ctx, "M-001", 2, store.HostWorkspace{Root: "/tmp/ws"}, nil, "  ", at); !errors.Is(err, store.ErrInvalidRun) {
		t.Fatalf("empty host error = %v", err)
	}
	m, attempt, ev, err := db.BeginHostRun(ctx, "M-001", 2, store.HostWorkspace{Root: "/tmp/ws"}, nil, "fake", at.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if m.State != mission.Running || m.Revision != 3 {
		t.Fatalf("mission = %+v", m)
	}
	if attempt.Host != "fake" || attempt.RunID != "M-001-run-1" || attempt.Attempt != 1 || attempt.Argv == nil || len(attempt.Argv) != 0 {
		t.Fatalf("attempt = %+v", attempt)
	}
	if ev.Type != "run.started" || ev.Payload["host"] != "fake" || ev.RunID != attempt.RunID || ev.Attempt != 1 {
		t.Fatalf("event = %+v", ev)
	}
	loaded, err := db.Attempts(ctx, "M-001")
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded) != 1 || loaded[0].Host != "fake" || loaded[0].NativeSessionID != "" {
		t.Fatalf("loaded attempts = %+v", loaded)
	}
	if _, _, _, err := db.BeginHostRun(ctx, "M-001", 3, store.HostWorkspace{Root: "/tmp/ws"}, nil, "fake", at); !errors.Is(err, store.ErrStaleRevision) && !errors.Is(err, store.ErrInvalidTransition) {
		t.Fatalf("second host run error = %v", err)
	}
}

func TestRecordNativeSessionIdempotentAndConflicting(t *testing.T) {
	db, _ := openTemp(t)
	ctx := context.Background()
	readyMission(t, db, "M-001")
	_, attempt, _, err := db.BeginHostRun(ctx, "M-001", 2, store.HostWorkspace{Root: "/tmp/ws"}, nil, "claude-code", at)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.RecordNativeSession(ctx, "M-001", attempt.RunID, "  "); !errors.Is(err, store.ErrInvalidRun) {
		t.Fatalf("empty session error = %v", err)
	}
	if err := db.RecordNativeSession(ctx, "M-001", "M-001-run-9", "sess-1"); !errors.Is(err, store.ErrAttemptNotFound) {
		t.Fatalf("unknown run error = %v", err)
	}
	if err := db.RecordNativeSession(ctx, "M-001", attempt.RunID, "sess-1"); err != nil {
		t.Fatal(err)
	}
	if err := db.RecordNativeSession(ctx, "M-001", attempt.RunID, "sess-1"); err != nil {
		t.Fatalf("idempotent replay error = %v", err)
	}
	if err := db.RecordNativeSession(ctx, "M-001", attempt.RunID, "sess-2"); !errors.Is(err, store.ErrIdentityConflict) {
		t.Fatalf("conflicting session error = %v", err)
	}
	loaded := loadAttempt(t, db, "M-001", attempt.RunID)
	if loaded.NativeSessionID != "sess-1" || loaded.Host != "claude-code" {
		t.Fatalf("attempt = %+v", loaded)
	}
	if n := countRows(t, db, `SELECT COUNT(*) FROM events WHERE mission_id = 'M-001'`); n != 4 {
		t.Fatalf("events = %d, want 4 (RecordNativeSession must not append)", n)
	}
	if _, _, _, err := db.FinishRun(ctx, "M-001", attempt.RunID, store.RunResult{Outcome: store.RunExited}, at.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := db.RecordNativeSession(ctx, "M-001", attempt.RunID, "sess-1"); err != nil {
		t.Fatalf("replay after termination error = %v", err)
	}
	if err := db.RecordNativeSession(ctx, "M-001", attempt.RunID, "sess-3"); !errors.Is(err, store.ErrIdentityConflict) {
		t.Fatalf("new session after termination error = %v", err)
	}
}

func TestAppendObservationIdempotentAndConflict(t *testing.T) {
	db, _ := openTemp(t)
	ctx := context.Background()
	readyMission(t, db, "M-001")
	_, attempt, _, err := db.BeginHostRun(ctx, "M-001", 2, store.HostWorkspace{Root: "/tmp/ws"}, nil, "fake", at)
	if err != nil {
		t.Fatal(err)
	}
	ts := at.Add(time.Second)
	obs := store.Observation{
		HostEventID:  "evt-000002",
		HostSequence: 2,
		RunID:        attempt.RunID,
		Attempt:      1,
		Timestamp:    ts,
		Source:       "host.fake",
		Type:         "run.output",
		Payload:      map[string]any{"stream": "stdout", "text_bytes": 11, "text_sha256": "abc"},
	}
	ev, appended, err := db.AppendObservation(ctx, "M-001", obs)
	if err != nil {
		t.Fatal(err)
	}
	if !appended || ev.Sequence != 5 || ev.EventID != "M-001-000005" || ev.Type != "run.output" ||
		ev.Source != "host.fake" || ev.RunID != attempt.RunID || ev.Attempt != 1 || !ev.Timestamp.Equal(ts) {
		t.Fatalf("appended event = %+v appended=%v", ev, appended)
	}
	var hostEventID string
	var hostSeq int64
	if err := db.db.QueryRow(
		`SELECT host_event_id, host_sequence FROM events WHERE event_id = ?`, ev.EventID,
	).Scan(&hostEventID, &hostSeq); err != nil {
		t.Fatal(err)
	}
	if hostEventID != "evt-000002" || hostSeq != 2 {
		t.Fatalf("stored host identity = %q/%d", hostEventID, hostSeq)
	}

	replay := obs
	replay.Timestamp = ts.Add(time.Minute)
	again, appended, err := db.AppendObservation(ctx, "M-001", replay)
	if err != nil {
		t.Fatal(err)
	}
	if appended || again.EventID != ev.EventID || again.Sequence != ev.Sequence || again.Payload["stream"] != "stdout" {
		t.Fatalf("replay = %+v appended=%v", again, appended)
	}
	if n := countRows(t, db, `SELECT COUNT(*) FROM events WHERE mission_id = 'M-001'`); n != 5 {
		t.Fatalf("events after replay = %d, want 5", n)
	}

	conflicts := []store.Observation{obs, obs, obs, obs}
	conflicts[0].Payload = map[string]any{"stream": "stdout", "text_bytes": 12, "text_sha256": "abc"}
	conflicts[1].Type = "run.tool_use"
	conflicts[2].HostSequence = 9
	conflicts[3].Source = "host.other"
	for i, c := range conflicts {
		if _, _, err := db.AppendObservation(ctx, "M-001", c); !errors.Is(err, store.ErrObservationConflict) {
			t.Fatalf("conflict %d error = %v", i, err)
		}
	}

	bad := []store.Observation{obs, obs, obs, obs, obs, obs, obs, obs, obs, obs}
	bad[0].HostEventID = ""
	bad[1].HostSequence = 0
	bad[2].Type = "run.started"
	bad[3].Type = "run.terminated"
	bad[4].Type = "run.reconciled"
	bad[5].Type = "mission.transitioned"
	bad[6].Source = ""
	bad[7].Timestamp = time.Time{}
	bad[8].Attempt = 2
	bad[9].RunID = "M-001-run-9"
	for i, b := range bad {
		want := store.ErrInvalidRun
		if i == 8 || i == 9 {
			want = store.ErrAttemptNotFound
		}
		if _, _, err := db.AppendObservation(ctx, "M-001", b); !errors.Is(err, want) {
			t.Fatalf("invalid observation %d error = %v, want %v", i, err, want)
		}
	}
	if n := countRows(t, db, `SELECT COUNT(*) FROM events WHERE mission_id = 'M-001'`); n != 5 {
		t.Fatalf("events after refusals = %d, want 5", n)
	}

	if _, _, _, err := db.FinishRun(ctx, "M-001", attempt.RunID, store.RunResult{Outcome: store.RunExited}, at.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if again, appended, err := db.AppendObservation(ctx, "M-001", obs); err != nil || appended || again.EventID != ev.EventID {
		t.Fatalf("post-termination replay = %+v appended=%v err=%v", again, appended, err)
	}
	late := obs
	late.HostEventID = "evt-000099"
	late.HostSequence = 99
	if _, _, err := db.AppendObservation(ctx, "M-001", late); !errors.Is(err, store.ErrAttemptNotActive) {
		t.Fatalf("late observation error = %v", err)
	}
}

func TestHostFinishRunPersistsIdentityAndRecoversAfterReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "host-state.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	readyMission(t, db, "M-001")
	_, attempt, _, err := db.BeginHostRun(ctx, "M-001", 2, store.HostWorkspace{Root: "/tmp/ws"}, []string{"fake-agent"}, "fake", at)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.RecordProcess(ctx, "M-001", attempt.RunID, 4242, "boot:1"); err != nil {
		t.Fatal(err)
	}
	if err := db.RecordNativeSession(ctx, "M-001", attempt.RunID, "sess-42"); err != nil {
		t.Fatal(err)
	}
	obs := store.Observation{
		HostEventID: "evt-000002", HostSequence: 2, RunID: attempt.RunID, Attempt: 1,
		Timestamp: at.Add(time.Second), Source: "host.fake", Type: "run.output",
		Payload: map[string]any{"stream": "stdout", "text_sha256": "abc"},
	}
	if _, appended, err := db.AppendObservation(ctx, "M-001", obs); err != nil || !appended {
		t.Fatalf("append = %v appended=%v", err, appended)
	}
	finishAt := at.Add(2 * time.Minute)
	m, done, term, err := db.FinishRun(ctx, "M-001", attempt.RunID, store.RunResult{
		Outcome: store.RunExited,
		Extra: map[string]any{
			"result":         "success",
			"session_id":     "sess-42",
			"events_dropped": 3,
			"outcome":        "failed",
			"exit_code":      7,
			"host":           "other",
		},
	}, finishAt)
	if err != nil {
		t.Fatal(err)
	}
	if m.State != mission.Verifying || done.Host != "fake" || done.NativeSessionID != "sess-42" || done.PID != 4242 || done.PIDStart != "boot:1" {
		t.Fatalf("mission=%+v attempt=%+v", m, done)
	}
	if term.Type != "run.terminated" || term.Sequence != 7 || term.Payload["outcome"] != "exited" ||
		term.Payload["exit_code"] != 0 || term.Payload["host"] != "fake" ||
		term.Payload["result"] != "success" || term.Payload["session_id"] != "sess-42" ||
		term.Payload["events_dropped"] != 3 {
		t.Fatalf("terminated event = %+v", term)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	db, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	loaded, err := db.Attempts(ctx, "M-001")
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded) != 1 || loaded[0].Host != "fake" || loaded[0].NativeSessionID != "sess-42" || loaded[0].Active() {
		t.Fatalf("reloaded attempts = %+v", loaded)
	}
	events, err := db.Events(ctx, "M-001", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 7 || events[4].Type != "run.output" || events[4].Source != "host.fake" ||
		events[5].Type != "mission.transitioned" || events[6].Type != "run.terminated" {
		t.Fatalf("reloaded events = %+v", events)
	}
	if again, appended, err := db.AppendObservation(ctx, "M-001", obs); err != nil || appended || again.EventID != events[4].EventID {
		t.Fatalf("replay after reopen = %+v appended=%v err=%v", again, appended, err)
	}
}

func TestHostAttemptCrashRecoveryPreservesIdentityAndObservations(t *testing.T) {
	path := filepath.Join(t.TempDir(), "crash-state.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	readyMission(t, db, "M-002")
	_, attempt, _, err := db.BeginHostRun(ctx, "M-002", 2, store.HostWorkspace{Root: "/tmp/ws"}, nil, "claude-code", at)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.RecordProcess(ctx, "M-002", attempt.RunID, 999999, "boot:dead"); err != nil {
		t.Fatal(err)
	}
	if err := db.RecordNativeSession(ctx, "M-002", attempt.RunID, "sess-crash"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := db.AppendObservation(ctx, "M-002", store.Observation{
		HostEventID: "evt-000002", HostSequence: 2, RunID: attempt.RunID, Attempt: 1,
		Timestamp: at.Add(time.Second), Source: "host.claude", Type: "session.started",
		Payload: map[string]any{"session_id": "sess-crash"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	db, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	active, err := db.ListActiveAttempts(ctx)
	if err != nil || len(active) != 1 || active[0].Host != "claude-code" || active[0].NativeSessionID != "sess-crash" {
		t.Fatalf("active after reopen = %+v err=%v", active, err)
	}
	m, done, ev, err := db.ReconcileAttempt(ctx, "M-002", 1, at.Add(time.Minute), func(pid int, identity string) store.Liveness {
		if pid != 999999 || identity != "boot:dead" {
			return store.LivenessUnknown
		}
		return store.LivenessDead
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	if m.State != mission.Interrupted || done.Outcome != store.RunLost || done.Host != "claude-code" ||
		done.NativeSessionID != "sess-crash" || ev.Type != "run.reconciled" {
		t.Fatalf("reconcile result mission=%+v attempt=%+v event=%+v", m, done, ev)
	}
	events, err := db.Events(ctx, "M-002", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 7 || events[4].Type != "session.started" || events[5].Type != "mission.transitioned" ||
		events[6].Type != "run.reconciled" {
		t.Fatalf("events after recovery = %+v", events)
	}
}

func TestHostCannotIssueVerification(t *testing.T) {
	db, _ := openTemp(t)
	ctx := context.Background()
	readyMission(t, db, "M-001")
	_, a, _, err := db.BeginHostRun(ctx, "M-001", 2, store.HostWorkspace{Root: "/tmp/ws"}, nil, "codex", at)
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = db.AppendObservation(ctx, "M-001", store.Observation{HostEventID: "fake", HostSequence: 1, RunID: a.RunID, Attempt: 1, Timestamp: at, Source: "controller", Type: "verification.completed"})
	if !errors.Is(err, store.ErrInvalidRun) {
		t.Fatal(err)
	}
	_, _, _, err = db.FinishRun(ctx, "M-001", a.RunID, store.RunResult{Outcome: store.RunExited}, at)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Verify(ctx, "M-001", 4); !errors.Is(err, store.ErrVerification) {
		t.Fatal(err)
	}
}
