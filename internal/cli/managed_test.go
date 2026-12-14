package cli

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/Y4NN777/7codagents-orch/internal/execution"
	"github.com/Y4NN777/7codagents-orch/internal/store/sqlite"
)

func managedFixture(t *testing.T) (string, string) {
	t.Helper()
	db := filepath.Join(t.TempDir(), "state.db")
	source, err := filepath.Abs(filepath.Join("..", "..", "tests", "fixtures", "feature-repo"))
	if err != nil {
		t.Fatal(err)
	}
	code, env, _ := run(t, "--json", "--db", db, "mission", "create", "--id", "M-1", "--goal", "supervise fixture", "--criterion", "C-1:acceptance")
	if code != 0 {
		t.Fatalf("create: %+v", env)
	}
	code, env, _ = run(t, "--json", "--db", db, "mission", "transition", "--id", "M-1", "--to", "Ready", "--expect", "1")
	if code != 0 {
		t.Fatalf("ready: %+v", env)
	}
	return db, source
}

func TestManagedControllerHelper(t *testing.T) {
	if os.Getenv("ORCH_MANAGED_HELPER") != "1" {
		return
	}
	for i, arg := range os.Args {
		if arg == "--" {
			os.Exit(New(os.Stdout, os.Stderr).Run(os.Args[i+1:]))
		}
	}
	os.Exit(99)
}

func controller(t *testing.T, db, source, script string) (*exec.Cmd, *bytes.Buffer) {
	t.Helper()
	args := []string{"-test.run=^TestManagedControllerHelper$", "--"}
	args = append(args, startArgs(db, source)...)
	args = append(args, "--timeout", "15s", "--", "/bin/bash", "-c", script)
	cmd := exec.Command(os.Args[0], args...)
	cmd.Env = append(os.Environ(), "ORCH_MANAGED_HELPER=1")
	var output bytes.Buffer
	cmd.Stdout = &output
	cmd.Stderr = &output
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if cmd.ProcessState == nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	})
	return cmd, &output
}

func waitRunning(t *testing.T, db string) execution.Record {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		st, err := sqlite.Open(db)
		if err == nil {
			r, loadErr := st.LoadRun(context.Background(), "M-1", "R-1")
			st.Close()
			if loadErr == nil && r.State == "Running" {
				if _, err := os.Stat(filepath.Join(r.Workspace, "worker.ready")); err == nil {
					t.Cleanup(func() {
						ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
						defer cancel()
						_ = execution.Stop(ctx, r.Process, 0)
					})
					return r
				}
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("worker did not reach persisted Running and readiness marker")
	return execution.Record{}
}

func TestManagedCrashReconciliationDoesNotReplay(t *testing.T) {
	db, source := managedFixture(t)
	cmd, _ := controller(t, db, source, "printf ready > worker.ready; sleep 30")
	r := waitRunning(t, db)
	code, env, _ := run(t, append(startArgs(db, source), "--run", "R-2", "--assignment", "A-2", "--", "/bin/true")...)
	if code != ExitInconsistent || env.Error == nil || env.Error.Kind != "controller_busy" {
		t.Fatalf("duplicate controller: %d %+v", code, env)
	}
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = cmd.Wait()
	code, env, _ = run(t, "--json", "--db", db, "mission", "run", "reconcile", "--id", "M-1", "--run", "R-1")
	if code != ExitInconsistent {
		t.Fatalf("live orphan falsely reconciled: %d %+v", code, env)
	}
	result := env.Result.(map[string]any)
	if result["run"].(map[string]any)["termination_confirmed"] != false {
		t.Fatalf("live orphan marked terminated: %+v", result)
	}
	m := result["mission"].(map[string]any)
	revision := int64(m["revision"].(float64))
	code, env, _ = run(t, "--json", "--db", db, "mission", "transition", "--id", "M-1", "--to", "Ready", "--expect", fmt.Sprint(revision))
	if code != 0 {
		t.Fatalf("prepare redispatch test: %d %+v", code, env)
	}
	args := append(startArgs(db, source), "--run", "R-2", "--assignment", "A-2", "--expect", fmt.Sprint(revision+1), "--", "/bin/bash", "-c", "touch replayed")
	code, env, _ = run(t, args...)
	if code != ExitInconsistent {
		t.Fatalf("unknown effects replayed: %d %+v", code, env)
	}
	if _, err := os.Stat(filepath.Join(db+".runtime", "workspaces", "M-1", "A-2", "repo", "replayed")); !os.IsNotExist(err) {
		t.Fatalf("replayed worker effect: %v", err)
	}
	code, env, _ = run(t, "--json", "--db", db, "mission", "run", "reconcile", "--id", "M-1", "--run", "R-1", "--stop")
	if code != 0 || env.Result.(map[string]any)["run"].(map[string]any)["termination_confirmed"] != true {
		t.Fatalf("explicit recovery stop: %d %+v", code, env)
	}
	status, err := execution.Inspect(r.Process)
	if err != nil || status != "gone" {
		t.Fatalf("orphan remains: %s %v", status, err)
	}
}

func TestManagedCancellationDistinguishesRequestAndConfirmation(t *testing.T) {
	db, source := managedFixture(t)
	cmd, output := controller(t, db, source, "printf ready > worker.ready; sleep 30")
	waitRunning(t, db)
	code, env, _ := run(t, "--json", "--db", db, "mission", "run", "cancel", "--id", "M-1", "--run", "R-1")
	if code != 0 {
		t.Fatalf("cancel request: %d %+v", code, env)
	}
	request := env.Result.(map[string]any)
	if request["requested"] != true || request["termination_confirmed"] != false {
		t.Fatalf("request falsely confirmed: %+v", request)
	}
	if err := cmd.Wait(); err == nil {
		t.Fatalf("cancelled command unexpectedly succeeded: %s", output)
	}
	code, env, _ = run(t, "--json", "--db", db, "mission", "run", "show", "--id", "M-1", "--run", "R-1")
	if code != 0 {
		t.Fatalf("cancel inspection: %d %+v", code, env)
	}
	r := env.Result.(map[string]any)
	if r["termination_confirmed"] != true || r["reason"] != "cancelled" {
		t.Fatalf("termination not confirmed: %+v", r)
	}
}

func TestManagedUnknownLaunchStaysUnresolved(t *testing.T) {
	db, _ := managedFixture(t)
	st, err := sqlite.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	r := execution.Record{SchemaVersion: "1", Revision: 1, ID: "R-1", MissionID: "M-1", AssignmentID: "A-1", Workspace: t.TempDir(), StateDir: t.TempDir(), State: "Intent", Deadline: time.Now().Add(time.Minute), Argv: []string{"/bin/true"}}
	if err := st.BeginRun(context.Background(), 2, r, time.Now()); err != nil {
		t.Fatal(err)
	}
	st.Close()
	for _, extra := range [][]string{nil, {"--stop"}} {
		args := []string{"--json", "--db", db, "mission", "run", "reconcile", "--id", "M-1", "--run", "R-1"}
		code, env, _ := run(t, append(args, extra...)...)
		if code != ExitInconsistent {
			t.Fatalf("unknown launch confirmed: %d %+v", code, env)
		}
		result := env.Result.(map[string]any)["run"].(map[string]any)
		if result["reason"] != "launch_unknown" || result["termination_confirmed"] != false {
			t.Fatalf("unknown launch result: %+v", result)
		}
	}
}

func TestManagedRefusesTaskGraphDispatch(t *testing.T) {
	db, source := managedFixture(t)
	code, env, _ := run(t, "--json", "--db", db, "mission", "task", "add", "--id", "M-1", "--task", "T-1")
	if code != 0 {
		t.Fatalf("task setup: %d %+v", code, env)
	}
	code, env, _ = run(t, append(startArgs(db, source), "--", "/bin/true")...)
	if code != ExitUnsupported {
		t.Fatalf("task graph silently ignored: %d %+v", code, env)
	}
}

func TestManagedReconcilesGoneWorkerWithoutClaimingItsExit(t *testing.T) {
	db, source := managedFixture(t)
	cmd, _ := controller(t, db, source, "printf ready > worker.ready; sleep 0.2")
	r := waitRunning(t, db)
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = cmd.Wait()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		status, err := execution.Inspect(r.Process)
		if err == nil && status == "gone" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	code, env, _ := run(t, "--json", "--db", db, "mission", "run", "reconcile", "--id", "M-1", "--run", "R-1")
	if code != 0 {
		t.Fatalf("gone worker reconciliation: %d %+v", code, env)
	}
	result := env.Result.(map[string]any)
	if result["mission"].(map[string]any)["state"] != "Interrupted" || result["run"].(map[string]any)["reason"] != "controller_crash" {
		t.Fatalf("unknown exit inferred as success: %+v", result)
	}
}

func startArgs(db, source string) []string {
	return []string{"--json", "--db", db, "mission", "run", "start", "--id", "M-1", "--run", "R-1", "--assignment", "A-1", "--source", source, "--expect", "2", "--advisory", "--timeout", "5s"}
}

func TestManagedFixtureAdvancesOnlyToVerification(t *testing.T) {
	db, source := managedFixture(t)
	args := append(startArgs(db, source), "--", "/bin/bash", "-c", "./tests/acceptance.sh && ./tests/regression.sh")
	code, env, _ := run(t, args...)
	if code != ExitOK || !env.OK {
		t.Fatalf("managed run: code=%d %+v", code, env)
	}
	result := env.Result.(map[string]any)
	m := result["mission"].(map[string]any)
	r := result["run"].(map[string]any)
	if m["state"] != "Verifying" || r["state"] != "Finished" || r["termination_confirmed"] != true || r["reason"] != "exited" {
		t.Fatalf("result=%+v", result)
	}
	log, err := os.ReadFile(filepath.Join(r["state_dir"].(string), "stdout.log"))
	if err != nil || len(log) == 0 {
		t.Fatalf("log=%s %v", log, err)
	}
	code, env, _ = run(t, "--json", "--db", db, "mission", "run", "show", "--id", "M-1", "--run", "R-1")
	if code != 0 || env.Result.(map[string]any)["state"] != "Finished" {
		t.Fatalf("restart inspection: %d %+v", code, env)
	}
}

func TestManagedRunEnforcementAndTimeout(t *testing.T) {
	t.Run("mandatory isolation", func(t *testing.T) {
		db, source := managedFixture(t)
		args := append(startArgs(db, source), "--require-isolation", "--", "/bin/true")
		code, env, _ := run(t, args...)
		if code != ExitUnsupported || env.OK {
			t.Fatalf("unsupported: %d %+v", code, env)
		}
		if _, err := os.Stat(db + ".runtime"); !os.IsNotExist(err) {
			t.Fatalf("unsupported launch allocated runtime: %v", err)
		}
	})
	t.Run("deadline", func(t *testing.T) {
		db, source := managedFixture(t)
		args := append(startArgs(db, source), "--timeout", "100ms", "--", "/bin/bash", "-c", "sleep 10")
		code, env, _ := run(t, args...)
		if code != ExitFailed {
			t.Fatalf("timeout: %d %+v", code, env)
		}
		result := env.Result.(map[string]any)
		if result["mission"].(map[string]any)["state"] != "Interrupted" || result["run"].(map[string]any)["termination_confirmed"] != true {
			t.Fatalf("timeout result=%+v", result)
		}
	})
}
