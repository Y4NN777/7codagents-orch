package cli

import (
	"context"
	"os/exec"
	"testing"
	"time"

	"github.com/Y4NN777/7codagents-orch/internal/execution"
	"github.com/Y4NN777/7codagents-orch/internal/store/sqlite"
)

func TestMissionReconcileRefusesAliveThenRedeemsLost(t *testing.T) {
	sh := requireSh(t)
	db := dbPath(t)
	ctx := context.Background()
	readyCLI(t, db, "M-001")

	worker := exec.Command(sh, "-c", "sleep 30")
	if err := worker.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = worker.Process.Kill()
		_ = worker.Wait()
	})
	identity, err := execution.ProcessIdentity(worker.Process.Pid)
	if err != nil {
		t.Fatal(err)
	}

	st, err := sqlite.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	_, attempt, _, err := st.BeginRun(ctx, "M-001", 2, "/tmp/ws-live", []string{sh, "-c", "sleep 30"}, time.Now())
	if err != nil {
		st.Close()
		t.Fatal(err)
	}
	if err := st.RecordProcess(ctx, "M-001", attempt.RunID, worker.Process.Pid, identity); err != nil {
		st.Close()
		t.Fatal(err)
	}
	st.Close()

	code, env := runDB(t, db, "mission", "reconcile", "--id", "M-001", "--attempt", "1")
	if code != ExitBlocked || env.OK || env.Error == nil || env.Error.Kind != "attempt_alive" {
		t.Fatalf("alive worker: exit = %d, env = %+v", code, env)
	}
	code, env = runDB(t, db, "mission", "show", "--id", "M-001")
	if code != ExitOK || resultMap(t, env)["state"] != "Running" || resultMap(t, env)["revision"] != float64(3) {
		t.Fatalf("mission changed while alive: %+v", env)
	}
	code, env = runDB(t, db, "mission", "events", "--id", "M-001")
	if code != ExitOK {
		t.Fatal("events failed")
	}
	if events := resultMap(t, env)["events"].([]any); len(events) != 4 {
		t.Fatalf("refusal wrote events: %d", len(events))
	}

	if err := worker.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = worker.Wait()

	code, env = runDB(t, db, "mission", "reconcile", "--id", "M-001", "--attempt", "1")
	if code != ExitInconsistent {
		t.Fatalf("lost attempt: exit = %d, env = %+v", code, env)
	}
	if env.OK || env.Error == nil || env.Error.Kind != "attempt_lost" {
		t.Fatalf("lost attempt envelope = %+v", env)
	}
	res := resultMap(t, env)
	if res["outcome"] != "lost" {
		t.Fatalf("outcome = %v", res["outcome"])
	}
	m := res["mission"].(map[string]any)
	if m["state"] != "Interrupted" || m["revision"] != float64(4) {
		t.Fatalf("mission = %+v", m)
	}
	att := res["attempt"].(map[string]any)
	if att["outcome"] != "lost" || att["attempt"] != float64(1) || att["run_id"] != "M-001-run-1" {
		t.Fatalf("attempt = %+v", att)
	}
	ev := res["event"].(map[string]any)
	if ev["type"] != "run.reconciled" || ev["run_id"] != "M-001-run-1" || ev["attempt"] != float64(1) {
		t.Fatalf("event = %+v", ev)
	}

	code, env = runDB(t, db, "mission", "attempts", "--active")
	if code != ExitOK {
		t.Fatalf("active after reconcile: exit = %d, env = %+v", code, env)
	}
	if got := resultMap(t, env)["attempts"].([]any); len(got) != 0 {
		t.Fatalf("reconciled attempt still active: %+v", got)
	}

	code, env = runDB(t, db, "mission", "reconcile", "--id", "M-001", "--attempt", "1")
	if code != ExitFailed || env.Error == nil || env.Error.Kind != "attempt_not_active" {
		t.Fatalf("second reconcile: exit = %d, env = %+v", code, env)
	}
}

func TestMissionReconcileRefusals(t *testing.T) {
	db := dbPath(t)
	readyCLI(t, db, "M-001")

	for _, args := range [][]string{
		{"mission", "reconcile"},
		{"mission", "reconcile", "--id", "M-001"},
		{"mission", "reconcile", "--id", "M-001", "--attempt", "0"},
		{"mission", "reconcile", "--attempt", "1"},
	} {
		code, env := runDB(t, db, args...)
		if code != ExitUsage || env.Error == nil || env.Error.Kind != "usage" {
			t.Fatalf("%v: exit = %d, env = %+v", args, code, env)
		}
	}
	code, env := runDB(t, db, "mission", "reconcile", "--id", "M-404", "--attempt", "1")
	if code != ExitFailed || env.Error == nil || env.Error.Kind != "not_found" {
		t.Fatalf("unknown mission: exit = %d, env = %+v", code, env)
	}
	code, env = runDB(t, db, "mission", "reconcile", "--id", "M-001", "--attempt", "1")
	if code != ExitFailed || env.Error == nil || env.Error.Kind != "attempt_not_found" {
		t.Fatalf("unknown attempt: exit = %d, env = %+v", code, env)
	}
}

func TestMissionReconcileWithoutProcessRequiresForce(t *testing.T) {
	db := dbPath(t)
	ctx := context.Background()
	readyCLI(t, db, "M-001")
	st, err := sqlite.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := st.BeginRun(ctx, "M-001", 2, "/tmp/ws", []string{"true"}, time.Now()); err != nil {
		st.Close()
		t.Fatal(err)
	}
	st.Close()

	code, env := runDB(t, db, "mission", "reconcile", "--id", "M-001", "--attempt", "1")
	if code != ExitInconsistent || env.OK || env.Error == nil || env.Error.Kind != "attempt_unverifiable" {
		t.Fatalf("unforced: exit = %d, env = %+v", code, env)
	}
	code, env = runDB(t, db, "mission", "show", "--id", "M-001")
	if code != ExitOK || resultMap(t, env)["state"] != "Running" || resultMap(t, env)["revision"] != float64(3) {
		t.Fatalf("mission changed after refusal: %+v", env)
	}

	code, env = runDB(t, db, "mission", "reconcile", "--id", "M-001", "--attempt", "1", "--force")
	if code != ExitInconsistent || env.Error == nil || env.Error.Kind != "attempt_lost" {
		t.Fatalf("forced: exit = %d, env = %+v", code, env)
	}
	res := resultMap(t, env)
	ev := res["event"].(map[string]any)
	payload := ev["payload"].(map[string]any)
	if payload["forced"] != true || payload["liveness"] != "unknown" {
		t.Fatalf("reconciled payload = %+v", payload)
	}
}

func TestMissionTransitionRefusesActiveAttempt(t *testing.T) {
	db := dbPath(t)
	ctx := context.Background()
	readyCLI(t, db, "M-001")
	st, err := sqlite.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := st.BeginRun(ctx, "M-001", 2, "/tmp/ws", []string{"true"}, time.Now()); err != nil {
		st.Close()
		t.Fatal(err)
	}
	st.Close()

	code, env := runDB(t, db, "mission", "transition", "--id", "M-001", "--to", "Cancelled", "--reason", "stop", "--expect", "3")
	if code != ExitBlocked || env.OK || env.Error == nil || env.Error.Kind != "attempt_active" {
		t.Fatalf("transition: exit = %d, env = %+v", code, env)
	}
	code, env = runDB(t, db, "mission", "show", "--id", "M-001")
	if code != ExitOK || resultMap(t, env)["state"] != "Running" || resultMap(t, env)["revision"] != float64(3) {
		t.Fatalf("mission changed after refusal: %+v", env)
	}
}
