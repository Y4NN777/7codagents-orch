package sqlite

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"github.com/Y4NN777/7codagents-orch/internal/policy"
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

func loadAttempt(t *testing.T, db *DB, missionID, runID string) store.Attempt {
	t.Helper()
	a, err := scanAttempt(db.db.QueryRow(
		`SELECT `+attemptColumns+` FROM attempts WHERE mission_id = ? AND run_id = ?`, missionID, runID))
	if err != nil {
		t.Fatalf("load attempt %s: %v", runID, err)
	}
	return a
}

func TestFinishRunExited(t *testing.T) {
	db, _ := openTemp(t)
	ctx := context.Background()
	readyMission(t, db, "M-001")
	_, attempt, _, err := db.BeginRun(ctx, "M-001", 2, "/tmp/ws", []string{"sh", "-c", "true"}, at)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.RecordProcess(ctx, "M-001", attempt.RunID, 123, "boot:1"); err != nil {
		t.Fatal(err)
	}
	finishAt := at.Add(2 * time.Minute)
	m, done, ev, err := db.FinishRun(ctx, "M-001", attempt.RunID, store.RunResult{Outcome: store.RunExited}, finishAt)
	if err != nil {
		t.Fatal(err)
	}
	if m.State != mission.Verifying || m.Revision != 4 || m.Reason != "" {
		t.Fatalf("mission = %+v", m)
	}
	if done.Outcome != store.RunExited || done.Active() || done.EndedAt == nil || !done.EndedAt.Equal(finishAt) {
		t.Fatalf("attempt = %+v", done)
	}
	if done.ExitCode != 0 || done.Signal != 0 || done.PID != 123 || done.PIDStart != "boot:1" {
		t.Fatalf("attempt result = %+v", done)
	}
	if ev.Type != "run.terminated" || ev.RunID != attempt.RunID || ev.Attempt != 1 || ev.Sequence != 6 {
		t.Fatalf("event = %+v", ev)
	}
	if ev.Payload["outcome"] != string(store.RunExited) {
		t.Fatalf("payload = %+v", ev.Payload)
	}
	events, err := db.Events(ctx, "M-001", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 6 {
		t.Fatalf("events = %d, want 6", len(events))
	}
	if events[4].Type != "mission.transitioned" || events[4].Payload["to"] != string(mission.Verifying) {
		t.Fatalf("transition event = %+v", events[4])
	}
	if events[5].Type != "run.terminated" || events[5].RunID != attempt.RunID || events[5].Attempt != 1 {
		t.Fatalf("terminated event = %+v", events[5])
	}
	reloaded := loadAttempt(t, db, "M-001", attempt.RunID)
	if reloaded.Outcome != store.RunExited || reloaded.EndedAt == nil || !reloaded.EndedAt.Equal(finishAt) {
		t.Fatalf("reloaded = %+v", reloaded)
	}
}

func TestFinishRunOutcomes(t *testing.T) {
	cases := []struct {
		name       string
		result     store.RunResult
		wantState  mission.State
		wantReason string
	}{
		{"failed", store.RunResult{Outcome: store.RunFailed, ExitCode: 7}, mission.Failed, ""},
		{"failed to start", store.RunResult{Outcome: store.RunFailed, ExitCode: -1}, mission.Failed, ""},
		{"timed out", store.RunResult{Outcome: store.RunTimedOut, ExitCode: -1, Signal: 15}, mission.Failed, ""},
		{"timed out after clean exit", store.RunResult{Outcome: store.RunTimedOut, ExitCode: 0}, mission.Failed, ""},
		{"cancelled before start", store.RunResult{Outcome: store.RunCancelled, ExitCode: 0}, mission.Cancelled, ""},
		{"signaled", store.RunResult{Outcome: store.RunSignaled, ExitCode: -1, Signal: 9}, mission.Failed, ""},
		{"cancelled with reason", store.RunResult{Outcome: store.RunCancelled, ExitCode: -1, Signal: 15, Reason: "interrupted by user"}, mission.Cancelled, "interrupted by user"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			db, _ := openTemp(t)
			ctx := context.Background()
			readyMission(t, db, "M-001")
			_, attempt, _, err := db.BeginRun(ctx, "M-001", 2, "/tmp/ws", []string{"true"}, at)
			if err != nil {
				t.Fatal(err)
			}
			m, done, ev, err := db.FinishRun(ctx, "M-001", attempt.RunID, tc.result, at.Add(time.Minute))
			if err != nil {
				t.Fatal(err)
			}
			if m.State != tc.wantState || m.Revision != 4 {
				t.Fatalf("mission = %+v", m)
			}
			wantReason := tc.wantReason
			if wantReason == "" {
				wantReason = fmt.Sprintf("run %s ended %s", attempt.RunID, tc.result.Outcome)
			}
			if m.Reason != wantReason || done.Reason != wantReason || ev.Payload["reason"] != wantReason {
				t.Fatalf("reason mission=%q attempt=%q event=%v, want %q", m.Reason, done.Reason, ev.Payload["reason"], wantReason)
			}
			if done.Outcome != tc.result.Outcome || done.ExitCode != tc.result.ExitCode || done.Signal != tc.result.Signal {
				t.Fatalf("attempt result = %+v", done)
			}
			if ev.Type != "run.terminated" || ev.RunID != attempt.RunID || ev.Attempt != 1 {
				t.Fatalf("event = %+v", ev)
			}
		})
	}
}

func TestFinishRunRefusalsLeaveNoTrace(t *testing.T) {
	db, _ := openTemp(t)
	ctx := context.Background()
	readyMission(t, db, "M-001")
	_, attempt, _, err := db.BeginRun(ctx, "M-001", 2, "/tmp/ws", []string{"true"}, at)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := db.FinishRun(ctx, "M-001", attempt.RunID, store.RunResult{Outcome: store.RunLost}, at); !errors.Is(err, store.ErrInvalidRun) {
		t.Fatalf("lost outcome error = %v", err)
	}
	if _, _, _, err := db.FinishRun(ctx, "M-001", attempt.RunID, store.RunResult{Outcome: "bogus"}, at); !errors.Is(err, store.ErrInvalidRun) {
		t.Fatalf("unknown outcome error = %v", err)
	}
	invalid := []store.RunResult{
		{Outcome: store.RunExited, ExitCode: 1},
		{Outcome: store.RunExited, ExitCode: -1, Signal: 9},
		{Outcome: store.RunFailed, ExitCode: 0},
		{Outcome: store.RunFailed, ExitCode: -1, Signal: 9},
		{Outcome: store.RunSignaled, ExitCode: -1},
		{Outcome: store.RunSignaled, ExitCode: 1, Signal: 9},
		{Outcome: store.RunTimedOut, ExitCode: -1},
		{Outcome: store.RunCancelled, ExitCode: -1},
		{Outcome: store.RunFailed, ExitCode: -2},
		{Outcome: store.RunFailed, ExitCode: 256},
		{Outcome: store.RunFailed, ExitCode: -1, Signal: -1},
		{Outcome: store.RunFailed, ExitCode: -1, Signal: 65},
	}
	for _, result := range invalid {
		if _, _, _, err := db.FinishRun(ctx, "M-001", attempt.RunID, result, at); !errors.Is(err, store.ErrInvalidRun) {
			t.Fatalf("invalid result %+v error = %v", result, err)
		}
	}
	if _, _, _, err := db.FinishRun(ctx, "M-001", "M-001-run-9", store.RunResult{Outcome: store.RunExited}, at); !errors.Is(err, store.ErrAttemptNotFound) {
		t.Fatalf("unknown run error = %v", err)
	}
	events, err := db.Events(ctx, "M-001", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 4 {
		t.Fatalf("events after refusals = %d, want 4", len(events))
	}
	m, err := db.LoadMission(ctx, "M-001")
	if err != nil {
		t.Fatal(err)
	}
	if m.State != mission.Running || m.Revision != 3 {
		t.Fatalf("mission after refusals = %+v", m)
	}
	if reloaded := loadAttempt(t, db, "M-001", attempt.RunID); !reloaded.Active() {
		t.Fatalf("attempt after refusals = %+v", reloaded)
	}

	if _, _, _, err := db.FinishRun(ctx, "M-001", attempt.RunID, store.RunResult{Outcome: store.RunExited}, at.Add(time.Minute)); err != nil {
		t.Fatalf("first finish: %v", err)
	}
	if _, _, _, err := db.FinishRun(ctx, "M-001", attempt.RunID, store.RunResult{Outcome: store.RunFailed, ExitCode: 1}, at.Add(2*time.Minute)); !errors.Is(err, store.ErrAttemptNotActive) {
		t.Fatalf("second finish error = %v", err)
	}
	if err := db.RecordProcess(ctx, "M-001", attempt.RunID, 55, "boot:5"); !errors.Is(err, store.ErrAttemptNotActive) {
		t.Fatalf("record on finished attempt error = %v", err)
	}
	eventsAfter, err := db.Events(ctx, "M-001", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(eventsAfter) != 6 {
		t.Fatalf("events after second finish = %d, want 6", len(eventsAfter))
	}
	if reloaded := loadAttempt(t, db, "M-001", attempt.RunID); reloaded.Outcome != store.RunExited {
		t.Fatalf("second finish changed the attempt: %+v", reloaded)
	}
}

func TestFinishRunRefusedWhenMissionCannotMove(t *testing.T) {
	db, _ := openTemp(t)
	ctx := context.Background()
	readyMission(t, db, "M-001")
	_, attempt, _, err := db.BeginRun(ctx, "M-001", 2, "/tmp/ws", []string{"true"}, at)
	if err != nil {
		t.Fatal(err)
	}
	// Simulate a corrupted state where the mission left Running while the
	// attempt is still active; FinishRun must still refuse to move it.
	if _, err := db.db.Exec(`UPDATE missions SET state = ?, revision = revision + 1 WHERE mission_id = ?`, string(mission.Interrupted), "M-001"); err != nil {
		t.Fatal(err)
	}
	eventsBefore, err := db.Events(ctx, "M-001", 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := db.FinishRun(ctx, "M-001", attempt.RunID, store.RunResult{Outcome: store.RunExited}, at.Add(time.Minute)); !errors.Is(err, store.ErrInvalidTransition) {
		t.Fatalf("error = %v", err)
	}
	eventsAfter, err := db.Events(ctx, "M-001", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(eventsAfter) != len(eventsBefore) {
		t.Fatalf("events changed: %d → %d", len(eventsBefore), len(eventsAfter))
	}
	if reloaded := loadAttempt(t, db, "M-001", attempt.RunID); !reloaded.Active() {
		t.Fatalf("attempt changed: %+v", reloaded)
	}
	m, err := db.LoadMission(ctx, "M-001")
	if err != nil {
		t.Fatal(err)
	}
	if m.State != mission.Interrupted || m.Revision != 4 {
		t.Fatalf("mission changed: %+v", m)
	}
}

func TestSecondAttemptNumbering(t *testing.T) {
	db, _ := openTemp(t)
	ctx := context.Background()
	readyMission(t, db, "M-001")
	_, first, _, err := db.BeginRun(ctx, "M-001", 2, "/tmp/ws1", []string{"true"}, at)
	if err != nil {
		t.Fatal(err)
	}
	m, _, _, err := db.FinishRun(ctx, "M-001", first.RunID, store.RunResult{Outcome: store.RunExited}, at.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if m.State != mission.Verifying || m.Revision != 4 {
		t.Fatalf("mission after first run = %+v", m)
	}
	m, second, ev, err := db.BeginRun(ctx, "M-001", m.Revision, "/tmp/ws2", []string{"sh", "-c", "true"}, at.Add(2*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if m.State != mission.Running || m.Revision != 5 {
		t.Fatalf("mission after second begin = %+v", m)
	}
	if second.Attempt != 2 || second.RunID != "M-001-run-2" {
		t.Fatalf("second attempt = %+v", second)
	}
	if ev.Type != "run.started" || ev.Attempt != 2 || ev.RunID != "M-001-run-2" || ev.Sequence != 8 {
		t.Fatalf("second run.started = %+v", ev)
	}
}

func TestLegacyBeginCannotBypassPolicy(t *testing.T) {
	db, _ := openTemp(t)
	ctx := context.Background()
	readyMission(t, db, "M-001")
	if _, err := db.db.Exec(`UPDATE missions SET goal_json=json_set(goal_json,'$.constraints',json_array('policy:v1:invalid'))`); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := db.BeginRun(ctx, "M-001", 2, "/tmp/ws", []string{"true"}, at); !errors.Is(err, policy.ErrDenied) {
		t.Fatal(err)
	}
	m, err := db.LoadMission(ctx, "M-001")
	if err != nil || m.Revision != 2 || countRows(t, db, "SELECT COUNT(*) FROM attempts") != 0 {
		t.Fatal(m, err)
	}
}

func TestMixedSessionOwnership(t *testing.T) {
	db, _ := openTemp(t)
	ctx := context.Background()
	p, err := policy.Parse([]byte(`{"version":1,"workspace_root":"/tmp","timeout_seconds":10,"max_attempts":1,"rules":[{"actor":"operator","action":"launch","resource":"mixed","effect":"allow"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"M-1", "M-2"} {
		readyMission(t, db, id)
		if _, err := db.db.Exec(`UPDATE missions SET goal_json=json_set(goal_json,'$.constraints',json_array(?)) WHERE mission_id=?`, p.Bind(), id); err != nil {
			t.Fatal(err)
		}
	}
	start := func(id string) error {
		r := policy.Request{Actor: policy.Operator, Action: policy.Launch, Resource: "mixed", Mission: id, Revision: 2, Workspace: "/tmp/" + id, Input: "digest", Subject: "subject", Timeout: time.Second, Attempt: 1}
		_, _, _, err := db.BeginHostRun(ctx, id, 2, store.HostWorkspace{Root: r.Workspace, Digest: r.Input, Revision: "base", Request: &r}, []string{"shared"}, "mixed", at)
		return err
	}
	if err := start("M-1"); err != nil {
		t.Fatal(err)
	}
	if err := start("M-2"); !errors.Is(err, policy.ErrDenied) {
		t.Fatalf("overlapping session: %v", err)
	}
	if _, _, _, err := db.FinishRun(ctx, "M-1", "M-1-run-1", store.RunResult{Outcome: store.RunExited}, at.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := start("M-2"); err != nil {
		t.Fatal(err)
	}
}

func TestBatchAuthorization(t *testing.T) {
	db, _ := openTemp(t)
	ctx := context.Background()
	readyMission(t, db, "M")
	p, err := policy.Parse([]byte(`{"version":1,"workspace_root":"/tmp","timeout_seconds":10,"max_attempts":1,"require_isolation":true,"no_network":true,"rules":[{"actor":"operator","action":"launch","resource":"batch","effect":"allow"},{"actor":"controller","action":"delegate","resource":"isolated-bash","effect":"allow"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	add := func(id string) {
		if _, err := db.AddTask(ctx, "M", mission.Task{ID: id}, nil, at); err != nil {
			t.Fatal(err)
		}
	}
	add("first")
	begin := func(graph string, limit string) error {
		r := policy.Request{Graph: graph, Parallel: 2, Actor: policy.Operator, Action: policy.Launch, Resource: "batch", Mission: "M", Revision: 2, Workspace: "/tmp/ws", Input: "digest", Subject: "script", Timeout: time.Second, Attempt: 1, Isolated: true}
		_, _, _, err := db.BeginHostRun(ctx, "M", 2, store.HostWorkspace{Root: r.Workspace, Digest: r.Input, Revision: "base", Request: &r}, []string{graph, limit}, "batch", at)
		return err
	}
	if err := begin("stale", "2"); !errors.Is(err, policy.ErrDenied) {
		t.Fatalf("unprofiled batch: %v", err)
	}
	if _, err := db.db.Exec(`UPDATE missions SET goal_json=json_set(goal_json,'$.constraints',json_array(?)) WHERE mission_id='M'`, p.Bind()); err != nil {
		t.Fatal(err)
	}
	if err := begin("stale", "2"); !errors.Is(err, store.ErrStaleRevision) {
		t.Fatal(err)
	}

	graph := func() string {
		tasks, deps, err := db.Tasks(ctx, "M")
		if err != nil {
			t.Fatal(err)
		}
		return mission.GraphDigest(tasks, deps)
	}
	old := graph()
	add("second")
	if err := begin(old, "2"); !errors.Is(err, store.ErrStaleRevision) {
		t.Fatal("stale graph", err)
	}
	if err := begin(graph(), "3"); !errors.Is(err, policy.ErrDenied) {
		t.Fatal("changed parallelism", err)
	}
	if err := begin(graph(), "2"); err != nil {
		t.Fatal(err)
	}
}
