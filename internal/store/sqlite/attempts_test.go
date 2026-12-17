package sqlite

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Y4NN777/7codagents-orch/internal/mission"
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

func TestReconcileLostAttempt(t *testing.T) {
	db, _ := openTemp(t)
	ctx := context.Background()
	readyMission(t, db, "M-001")
	_, attempt, _, err := db.BeginRun(ctx, "M-001", 2, "/tmp/ws", []string{"true"}, at)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.RecordProcess(ctx, "M-001", attempt.RunID, 321, "boot:7"); err != nil {
		t.Fatal(err)
	}

	calls := 0
	var gotPID int
	var gotIdentity string
	alive := func(pid int, identity string) store.Liveness {
		calls++
		gotPID, gotIdentity = pid, identity
		return store.LivenessDead
	}
	reconcileAt := at.Add(3 * time.Minute)
	m, lost, ev, err := db.ReconcileAttempt(ctx, "M-001", 1, reconcileAt, alive, false)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 || gotPID != 321 || gotIdentity != "boot:7" {
		t.Fatalf("liveness called %d times with pid=%d identity=%q", calls, gotPID, gotIdentity)
	}
	if m.State != mission.Interrupted || m.Revision != 4 {
		t.Fatalf("mission = %+v", m)
	}
	wantReason := "worker lost: M-001 attempt 1 process 321 is gone"
	if m.Reason != wantReason || lost.Reason != wantReason {
		t.Fatalf("reason mission=%q attempt=%q, want %q", m.Reason, lost.Reason, wantReason)
	}
	if lost.Outcome != store.RunLost || lost.Active() || lost.EndedAt == nil || !lost.EndedAt.Equal(reconcileAt) {
		t.Fatalf("attempt = %+v", lost)
	}
	if ev.Type != "run.reconciled" || ev.RunID != attempt.RunID || ev.Attempt != 1 || ev.Sequence != 6 {
		t.Fatalf("event = %+v", ev)
	}
	if ev.Payload["outcome"] != string(store.RunLost) || ev.Payload["reason"] != wantReason ||
		ev.Payload["liveness"] != string(store.LivenessDead) || ev.Payload["forced"] != false {
		t.Fatalf("payload = %+v", ev.Payload)
	}
	events, err := db.Events(ctx, "M-001", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 6 {
		t.Fatalf("events = %d, want 6", len(events))
	}
	if events[4].Type != "mission.transitioned" || events[4].Payload["to"] != string(mission.Interrupted) {
		t.Fatalf("transition event = %+v", events[4])
	}
	if events[5].Type != "run.reconciled" || events[5].RunID != attempt.RunID || events[5].Attempt != 1 {
		t.Fatalf("reconciled event = %+v", events[5])
	}
	active, err := db.ListActiveAttempts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(active) != 0 {
		t.Fatalf("reconciled attempt still active: %+v", active)
	}
	if reloaded := loadAttempt(t, db, "M-001", attempt.RunID); reloaded.Outcome != store.RunLost || reloaded.Active() {
		t.Fatalf("reloaded = %+v", reloaded)
	}
}

func TestReconcileRefusesAliveWorker(t *testing.T) {
	db, _ := openTemp(t)
	ctx := context.Background()
	readyMission(t, db, "M-001")
	_, attempt, _, err := db.BeginRun(ctx, "M-001", 2, "/tmp/ws", []string{"true"}, at)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.RecordProcess(ctx, "M-001", attempt.RunID, 321, "boot:7"); err != nil {
		t.Fatal(err)
	}
	eventsBefore, err := db.Events(ctx, "M-001", 0)
	if err != nil {
		t.Fatal(err)
	}
	alive := func(int, string) store.Liveness { return store.LivenessAlive }
	for _, force := range []bool{false, true} {
		if _, _, _, err := db.ReconcileAttempt(ctx, "M-001", 1, at, alive, force); !errors.Is(err, store.ErrAttemptAlive) {
			t.Fatalf("alive worker (force=%v) error = %v", force, err)
		}
	}
	if _, _, _, err := db.ReconcileAttempt(ctx, "M-001", 1, at, nil, false); !errors.Is(err, store.ErrAttemptUnverifiable) {
		t.Fatalf("missing liveness check error = %v", err)
	}
	if _, err := db.db.Exec(
		`UPDATE attempts SET pid = 0, pid_start = '' WHERE mission_id = 'M-001' AND attempt = 1`); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := db.ReconcileAttempt(ctx, "M-001", 1, at, alive, false); !errors.Is(err, store.ErrAttemptUnverifiable) {
		t.Fatalf("missing process after clearing identity error = %v", err)
	}

	eventsAfter, err := db.Events(ctx, "M-001", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(eventsAfter) != len(eventsBefore) {
		t.Fatalf("events changed: %d → %d", len(eventsBefore), len(eventsAfter))
	}
	m, err := db.LoadMission(ctx, "M-001")
	if err != nil {
		t.Fatal(err)
	}
	if m.State != mission.Running || m.Revision != 3 {
		t.Fatalf("mission changed: %+v", m)
	}
	if reloaded := loadAttempt(t, db, "M-001", attempt.RunID); !reloaded.Active() || reloaded.Outcome != "" {
		t.Fatalf("attempt changed: %+v", reloaded)
	}
}

func TestReconcileWithoutRecordedProcess(t *testing.T) {
	db, _ := openTemp(t)
	ctx := context.Background()
	readyMission(t, db, "M-001")
	if _, _, _, err := db.BeginRun(ctx, "M-001", 2, "/tmp/ws", []string{"true"}, at); err != nil {
		t.Fatal(err)
	}
	called := false
	check := func(int, string) store.Liveness {
		called = true
		return store.LivenessAlive
	}
	if _, _, _, err := db.ReconcileAttempt(ctx, "M-001", 1, at.Add(time.Minute), check, false); !errors.Is(err, store.ErrAttemptUnverifiable) {
		t.Fatalf("unforced error = %v, want ErrAttemptUnverifiable", err)
	}
	m, lost, ev, err := db.ReconcileAttempt(ctx, "M-001", 1, at.Add(time.Minute), check, true)
	if err != nil {
		t.Fatal(err)
	}
	if called {
		t.Fatal("liveness was called although no process was recorded")
	}
	if m.State != mission.Interrupted || lost.Outcome != store.RunLost {
		t.Fatalf("mission=%+v attempt=%+v", m, lost)
	}
	if !strings.Contains(lost.Reason, "recorded no process") {
		t.Fatalf("reason = %q", lost.Reason)
	}
	if ev.Payload["liveness"] != string(store.LivenessUnknown) || ev.Payload["forced"] != true {
		t.Fatalf("payload = %+v", ev.Payload)
	}
}

func TestReconcileUnknownLivenessRequiresForce(t *testing.T) {
	db, _ := openTemp(t)
	ctx := context.Background()
	readyMission(t, db, "M-001")
	_, attempt, _, err := db.BeginRun(ctx, "M-001", 2, "/tmp/ws", []string{"true"}, at)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.RecordProcess(ctx, "M-001", attempt.RunID, 321, "boot:7"); err != nil {
		t.Fatal(err)
	}
	unknown := func(int, string) store.Liveness { return store.LivenessUnknown }
	eventsBefore, err := db.Events(ctx, "M-001", 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := db.ReconcileAttempt(ctx, "M-001", 1, at, unknown, false); !errors.Is(err, store.ErrAttemptUnverifiable) {
		t.Fatalf("unknown liveness error = %v, want ErrAttemptUnverifiable", err)
	}
	// An unrecognised callback result is also treated as unknown, never dead.
	if _, _, _, err := db.ReconcileAttempt(ctx, "M-001", 1, at, func(int, string) store.Liveness { return store.Liveness("bogus") }, false); !errors.Is(err, store.ErrAttemptUnverifiable) {
		t.Fatalf("invalid liveness error = %v, want ErrAttemptUnverifiable", err)
	}
	eventsAfter, err := db.Events(ctx, "M-001", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(eventsAfter) != len(eventsBefore) {
		t.Fatalf("refusal wrote events: %d → %d", len(eventsBefore), len(eventsAfter))
	}
	m, lost, ev, err := db.ReconcileAttempt(ctx, "M-001", 1, at.Add(time.Minute), unknown, true)
	if err != nil {
		t.Fatal(err)
	}
	if m.State != mission.Interrupted || lost.Outcome != store.RunLost {
		t.Fatalf("mission=%+v attempt=%+v", m, lost)
	}
	if !strings.Contains(lost.Reason, "liveness unverified") {
		t.Fatalf("reason = %q", lost.Reason)
	}
	if ev.Payload["liveness"] != string(store.LivenessUnknown) || ev.Payload["forced"] != true {
		t.Fatalf("payload = %+v", ev.Payload)
	}
}

func TestReconcileRefusals(t *testing.T) {
	db, _ := openTemp(t)
	ctx := context.Background()
	readyMission(t, db, "M-001")
	_, attempt, _, err := db.BeginRun(ctx, "M-001", 2, "/tmp/ws", []string{"true"}, at)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := db.ReconcileAttempt(ctx, "M-404", 1, at, nil, false); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unknown mission error = %v", err)
	}
	if _, _, _, err := db.ReconcileAttempt(ctx, "M-001", 0, at, nil, false); !errors.Is(err, store.ErrInvalidRun) {
		t.Fatalf("attempt 0 error = %v", err)
	}
	if _, _, _, err := db.ReconcileAttempt(ctx, "M-001", 9, at, nil, false); !errors.Is(err, store.ErrAttemptNotFound) {
		t.Fatalf("unknown attempt error = %v", err)
	}

	m, _, _, err := db.FinishRun(ctx, "M-001", attempt.RunID, store.RunResult{Outcome: store.RunExited}, at.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	eventsBefore, err := db.Events(ctx, "M-001", 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := db.ReconcileAttempt(ctx, "M-001", 1, at.Add(2*time.Minute), nil, false); !errors.Is(err, store.ErrAttemptNotActive) {
		t.Fatalf("finished attempt error = %v", err)
	}
	eventsAfter, err := db.Events(ctx, "M-001", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(eventsAfter) != len(eventsBefore) {
		t.Fatalf("events changed: %d → %d", len(eventsBefore), len(eventsAfter))
	}
	reloadedMission, err := db.LoadMission(ctx, "M-001")
	if err != nil {
		t.Fatal(err)
	}
	if reloadedMission.State != m.State || reloadedMission.Revision != m.Revision {
		t.Fatalf("mission changed: %+v", reloadedMission)
	}
	if reloaded := loadAttempt(t, db, "M-001", attempt.RunID); reloaded.Outcome != store.RunExited || reloaded.Active() {
		t.Fatalf("attempt changed: %+v", reloaded)
	}
}

func TestReconcileRefusedWhenMissionCannotMove(t *testing.T) {
	db, _ := openTemp(t)
	ctx := context.Background()
	readyMission(t, db, "M-001")
	if _, _, _, err := db.BeginRun(ctx, "M-001", 2, "/tmp/ws", []string{"true"}, at); err != nil {
		t.Fatal(err)
	}
	// Simulate a corrupted state where the mission left Running while the
	// attempt is still active; reconcile must still refuse the transition.
	if _, err := db.db.Exec(`UPDATE missions SET state = ?, revision = revision + 1 WHERE mission_id = ?`, string(mission.Interrupted), "M-001"); err != nil {
		t.Fatal(err)
	}
	eventsBefore, err := db.Events(ctx, "M-001", 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := db.ReconcileAttempt(ctx, "M-001", 1, at.Add(time.Minute), func(int, string) store.Liveness { return store.LivenessDead }, true); !errors.Is(err, store.ErrInvalidTransition) {
		t.Fatalf("error = %v", err)
	}
	eventsAfter, err := db.Events(ctx, "M-001", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(eventsAfter) != len(eventsBefore) {
		t.Fatalf("events changed: %d → %d", len(eventsBefore), len(eventsAfter))
	}
	got, err := db.Attempts(ctx, "M-001")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || !got[0].Active() || got[0].Outcome != "" {
		t.Fatalf("attempt changed: %+v", got)
	}
}

func TestTransitionRefusesWhileAttemptActive(t *testing.T) {
	db, _ := openTemp(t)
	ctx := context.Background()
	create(t, db, "M-001")
	if _, _, err := db.Transition(ctx, "M-001", 1, mission.Ready, "", at); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := db.BeginRun(ctx, "M-001", 2, "/tmp/ws", []string{"true"}, at); err != nil {
		t.Fatal(err)
	}
	if _, _, err := db.Transition(ctx, "M-001", 3, mission.Cancelled, "operator stop", at.Add(time.Second)); !errors.Is(err, store.ErrAttemptActive) {
		t.Fatalf("transition error = %v, want ErrAttemptActive", err)
	}
	m, err := db.LoadMission(ctx, "M-001")
	if err != nil {
		t.Fatal(err)
	}
	if m.State != mission.Running || m.Revision != 3 {
		t.Fatalf("mission changed after refusal: %+v", m)
	}
	active, err := db.ListActiveAttempts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(active) != 1 {
		t.Fatalf("active attempts = %+v, want the attempt still active", active)
	}
	events, err := db.Events(ctx, "M-001", 0)
	if err != nil {
		t.Fatal(err)
	}
	// mission.created, mission.transitioned (Ready), mission.transitioned
	// (Running), run.started: the refused transition added nothing.
	if len(events) != 4 {
		t.Fatalf("events after refusal = %d, want 4", len(events))
	}
}
