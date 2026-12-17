package cli

import (
	"database/sql"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func requireSh(t *testing.T) string {
	t.Helper()
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("sh not installed")
	}
	return sh
}

func newSource(t *testing.T) string {
	t.Helper()
	src := filepath.Join(t.TempDir(), "source")
	if err := os.MkdirAll(filepath.Join(src, "tests"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "input.txt"), []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "greet.sh"), []byte("#!/bin/sh\ncat input.txt\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return src
}

func readyCLI(t *testing.T, db, id string) {
	t.Helper()
	code, env := runDB(t, db, "mission", "create", "--id", id,
		"--goal", "run a worker", "--criterion", "C-1:worker completes")
	if code != ExitOK {
		t.Fatalf("create: exit = %d, env = %+v", code, env)
	}
	code, env = runDB(t, db, "mission", "transition", "--id", id, "--to", "Ready", "--expect", "1")
	if code != ExitOK {
		t.Fatalf("ready: exit = %d, env = %+v", code, env)
	}
}

func TestMissionRunSuccess(t *testing.T) {
	db := dbPath(t)
	readyCLI(t, db, "M-001")
	src := newSource(t)
	ws := filepath.Join(t.TempDir(), "workspace")
	sh := requireSh(t)

	code, env := runDB(t, db, "mission", "run", "--id", "M-001", "--source", src, "--workspace", ws,
		"--", sh, "-c", "cp input.txt output.txt && ./greet.sh")
	if code != ExitOK || !env.OK {
		t.Fatalf("run: exit = %d, env = %+v", code, env)
	}
	res := resultMap(t, env)
	if res["outcome"] != "exited" {
		t.Fatalf("outcome = %v", res["outcome"])
	}
	m := res["mission"].(map[string]any)
	if m["state"] != "Verifying" || m["revision"] != float64(4) {
		t.Fatalf("mission = %+v", m)
	}
	att := res["attempt"].(map[string]any)
	if att["run_id"] != "M-001-run-1" || att["attempt"] != float64(1) || att["outcome"] != "exited" {
		t.Fatalf("attempt = %+v", att)
	}
	if att["exit_code"] != float64(0) || att["pid_start"] == nil || att["ended_at"] == nil {
		t.Fatalf("attempt result = %+v", att)
	}
	ev := res["event"].(map[string]any)
	if ev["type"] != "run.terminated" || ev["run_id"] != "M-001-run-1" || ev["attempt"] != float64(1) {
		t.Fatalf("event = %+v", ev)
	}

	data, err := os.ReadFile(filepath.Join(ws, "output.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "hello\n" {
		t.Fatalf("output.txt = %q", data)
	}
	stdout, err := os.ReadFile(filepath.Join(ws, ".orch", "stdout.log"))
	if err != nil {
		t.Fatal(err)
	}
	if string(stdout) != "hello\n" {
		t.Fatalf("stdout log = %q", stdout)
	}
	if _, err := os.Stat(filepath.Join(ws, ".orch-workspace")); err != nil {
		t.Fatalf("workspace marker missing: %v", err)
	}

	code, env = runDB(t, db, "mission", "events", "--id", "M-001")
	if code != ExitOK {
		t.Fatalf("events exit = %d", code)
	}
	events := resultMap(t, env)["events"].([]any)
	wantTypes := []string{
		"mission.created", "mission.transitioned", "mission.transitioned",
		"run.started", "mission.transitioned", "run.terminated",
	}
	if len(events) != len(wantTypes) {
		t.Fatalf("events = %d, want %d", len(events), len(wantTypes))
	}
	for i, want := range wantTypes {
		got := events[i].(map[string]any)
		if got["type"] != want {
			t.Fatalf("event %d type = %v, want %s", i, got["type"], want)
		}
	}
	started := events[3].(map[string]any)
	if started["run_id"] != "M-001-run-1" || started["attempt"] != float64(1) {
		t.Fatalf("run.started = %+v", started)
	}
	first := events[0].(map[string]any)
	if _, present := first["run_id"]; present {
		t.Fatalf("mission.created carries run_id: %+v", first)
	}
	if _, present := first["attempt"]; present {
		t.Fatalf("mission.created carries attempt: %+v", first)
	}

	code, env = runDB(t, db, "mission", "show", "--id", "M-001")
	if code != ExitOK || resultMap(t, env)["state"] != "Verifying" {
		t.Fatalf("show: exit = %d, env = %+v", code, env)
	}
}

func TestMissionRunWorkerFailure(t *testing.T) {
	db := dbPath(t)
	readyCLI(t, db, "M-001")
	src := newSource(t)
	ws := filepath.Join(t.TempDir(), "workspace")
	sh := requireSh(t)

	code, env := runDB(t, db, "mission", "run", "--id", "M-001", "--source", src, "--workspace", ws,
		"--", sh, "-c", "echo oops >&2; exit 7")
	if code != ExitFailed {
		t.Fatalf("exit = %d, env = %+v", code, env)
	}
	if env.OK || env.Error == nil || env.Error.Kind != "worker_failed" {
		t.Fatalf("envelope = %+v", env)
	}
	res := resultMap(t, env)
	if res["outcome"] != "failed" {
		t.Fatalf("outcome = %v", res["outcome"])
	}
	m := res["mission"].(map[string]any)
	if m["state"] != "Failed" || m["reason"] != "worker exited with code 7" {
		t.Fatalf("mission = %+v", m)
	}
	att := res["attempt"].(map[string]any)
	if att["outcome"] != "failed" || att["exit_code"] != float64(7) {
		t.Fatalf("attempt = %+v", att)
	}
	ev := res["event"].(map[string]any)
	payload := ev["payload"].(map[string]any)
	if payload["outcome"] != "failed" || payload["exit_code"] != float64(7) {
		t.Fatalf("payload = %+v", payload)
	}
	stderr, err := os.ReadFile(filepath.Join(ws, ".orch", "stderr.log"))
	if err != nil {
		t.Fatal(err)
	}
	if string(stderr) != "oops\n" {
		t.Fatalf("stderr log = %q", stderr)
	}
}

func TestMissionRunCommandNotFound(t *testing.T) {
	db := dbPath(t)
	readyCLI(t, db, "M-001")
	src := newSource(t)
	ws := filepath.Join(t.TempDir(), "workspace")

	code, env := runDB(t, db, "mission", "run", "--id", "M-001", "--source", src, "--workspace", ws,
		"--", "/nonexistent/orch-worker")
	if code != ExitFailed {
		t.Fatalf("exit = %d, env = %+v", code, env)
	}
	if env.Error == nil || env.Error.Kind != "worker_failed" {
		t.Fatalf("error = %+v", env.Error)
	}
	res := resultMap(t, env)
	if res["outcome"] != "failed" {
		t.Fatalf("outcome = %v", res["outcome"])
	}
	m := res["mission"].(map[string]any)
	if m["state"] != "Failed" {
		t.Fatalf("mission = %+v", m)
	}
	att := res["attempt"].(map[string]any)
	if att["outcome"] != "failed" || !strings.Contains(att["reason"].(string), "worker could not run") {
		t.Fatalf("attempt = %+v", att)
	}
}

func TestMissionRunTimeout(t *testing.T) {
	db := dbPath(t)
	readyCLI(t, db, "M-001")
	src := newSource(t)
	ws := filepath.Join(t.TempDir(), "workspace")
	sh := requireSh(t)

	start := time.Now()
	code, env := runDB(t, db, "mission", "run", "--id", "M-001", "--source", src, "--workspace", ws,
		"--timeout", "150ms", "--", sh, "-c", "sleep 30")
	if code != ExitFailed {
		t.Fatalf("exit = %d, env = %+v", code, env)
	}
	if env.Error == nil || env.Error.Kind != "worker_timed_out" {
		t.Fatalf("error = %+v", env.Error)
	}
	res := resultMap(t, env)
	if res["outcome"] != "timed_out" {
		t.Fatalf("outcome = %v", res["outcome"])
	}
	m := res["mission"].(map[string]any)
	if m["state"] != "Failed" || m["reason"] != "worker timed out after 150ms" {
		t.Fatalf("mission = %+v", m)
	}
	att := res["attempt"].(map[string]any)
	if att["outcome"] != "timed_out" || att["ended_at"] == nil {
		t.Fatalf("attempt = %+v", att)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("timed-out run took %v", elapsed)
	}
}

func TestMissionRunRefusals(t *testing.T) {
	db := dbPath(t)
	sh := requireSh(t)
	src := newSource(t)

	_, env := runDB(t, db, "mission", "create", "--id", "M-DRAFT",
		"--goal", "draft", "--criterion", "C-1:not ready")
	if env.Error != nil {
		t.Fatalf("create: %+v", env)
	}
	ws := filepath.Join(t.TempDir(), "ws-draft")
	code, env := runDB(t, db, "mission", "run", "--id", "M-DRAFT", "--source", src, "--workspace", ws, "--", sh, "-c", "true")
	if code != ExitFailed || env.Error == nil || env.Error.Kind != "invalid_transition" {
		t.Fatalf("draft mission: exit = %d, env = %+v", code, env)
	}
	if _, err := os.Stat(ws); !os.IsNotExist(err) {
		t.Fatalf("workspace created for a Draft mission: %v", err)
	}

	readyCLI(t, db, "M-001")
	wsReady := filepath.Join(t.TempDir(), "ws-ready")

	code, env = runDB(t, db, "mission", "run", "--id", "M-001", "--source", src)
	if code != ExitUsage {
		t.Fatalf("missing workspace exit = %d", code)
	}
	code, env = runDB(t, db, "mission", "run", "--id", "M-001", "--source", src, "--workspace", wsReady)
	if code != ExitUsage {
		t.Fatalf("missing argv exit = %d", code)
	}
	code, env = runDB(t, db, "mission", "run", "--id", "M-001", "--source", src, "--workspace", wsReady,
		"--timeout", "-1s", "--", sh, "-c", "true")
	if code != ExitUsage {
		t.Fatalf("negative timeout exit = %d", code)
	}
	code, env = runDB(t, db, "mission", "run", "--id", "M-404", "--source", src, "--workspace", wsReady, "--", sh, "-c", "true")
	if code != ExitFailed || env.Error == nil || env.Error.Kind != "not_found" {
		t.Fatalf("unknown mission: exit = %d, env = %+v", code, env)
	}
	code, env = runDB(t, db, "mission", "run", "--id", "M-001", "--source", filepath.Join(t.TempDir(), "nope"),
		"--workspace", wsReady, "--", sh, "-c", "true")
	if code != ExitUsage || env.Error == nil || env.Error.Kind != "invalid_workspace" {
		t.Fatalf("missing source: exit = %d, env = %+v", code, env)
	}

	existing := filepath.Join(t.TempDir(), "existing")
	if err := os.Mkdir(existing, 0o755); err != nil {
		t.Fatal(err)
	}
	code, env = runDB(t, db, "mission", "run", "--id", "M-001", "--source", src, "--workspace", existing, "--", sh, "-c", "true")
	if code != ExitFailed || env.Error == nil || env.Error.Kind != "workspace_exists" {
		t.Fatalf("existing workspace: exit = %d, env = %+v", code, env)
	}

	linked := newSource(t)
	if err := os.Symlink("/etc/passwd", filepath.Join(linked, "escape")); err == nil {
		code, env = runDB(t, db, "mission", "run", "--id", "M-001", "--source", linked, "--workspace", wsReady, "--", sh, "-c", "true")
		if code != ExitUnsupported || env.Error == nil || env.Error.Kind != "unsupported_source" {
			t.Fatalf("symlink source: exit = %d, env = %+v", code, env)
		}
	}

	code, env = runDB(t, db, "mission", "show", "--id", "M-001")
	if code != ExitOK || resultMap(t, env)["state"] != "Ready" || resultMap(t, env)["revision"] != float64(2) {
		t.Fatalf("mission changed by refusals: %+v", env)
	}
	code, env = runDB(t, db, "mission", "events", "--id", "M-001")
	if code != ExitOK {
		t.Fatal("events failed")
	}
	if events := resultMap(t, env)["events"].([]any); len(events) != 2 {
		t.Fatalf("refusals wrote events: %d", len(events))
	}
	if _, err := os.Stat(wsReady); !os.IsNotExist(err) {
		t.Fatalf("workspace created by a refused run: %v", err)
	}
}

func TestMissionRunAgainFromVerifying(t *testing.T) {
	db := dbPath(t)
	readyCLI(t, db, "M-001")
	src := newSource(t)
	sh := requireSh(t)
	for i, wantRevision := range []float64{4, 6} {
		ws := filepath.Join(t.TempDir(), "workspace")
		code, env := runDB(t, db, "mission", "run", "--id", "M-001", "--source", src, "--workspace", ws,
			"--", sh, "-c", "cp input.txt output.txt")
		if code != ExitOK || !env.OK {
			t.Fatalf("run %d: exit = %d, env = %+v", i+1, code, env)
		}
		res := resultMap(t, env)
		m := res["mission"].(map[string]any)
		if m["state"] != "Verifying" || m["revision"] != wantRevision {
			t.Fatalf("run %d mission = %+v", i+1, m)
		}
		att := res["attempt"].(map[string]any)
		if att["attempt"] != float64(i+1) || att["run_id"] != fmt.Sprintf("M-001-run-%d", i+1) {
			t.Fatalf("run %d attempt = %+v", i+1, att)
		}
	}
	code, env := runDB(t, db, "mission", "attempts", "--id", "M-001")
	if code != ExitOK {
		t.Fatalf("attempts: exit = %d", code)
	}
	if got := resultMap(t, env)["attempts"].([]any); len(got) != 2 {
		t.Fatalf("attempts = %+v", got)
	}
}

func TestMissionRunCleansWorkspaceWhenBeginRunFails(t *testing.T) {
	db := dbPath(t)
	readyCLI(t, db, "M-001")
	src := newSource(t)
	sh := requireSh(t)
	ws := filepath.Join(t.TempDir(), "workspace")

	// A foreign active attempt makes BeginRun fail after the workspace has
	// been materialised: the unique open-attempt index rejects the insert and
	// the transaction rolls back.
	raw, err := sql.Open("sqlite", db)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	if _, err := raw.Exec(
		`INSERT INTO attempts(mission_id, attempt, run_id, workspace, argv_json, pid, pid_start,
			outcome, exit_code, signal, reason, started_at, ended_at)
		 VALUES ('M-001', 1, 'M-001-run-1', '/tmp/foreign', '["true"]', 0, '',
			'', 0, 0, '', ?, '')`, time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		t.Fatal(err)
	}

	code, env := runDB(t, db, "mission", "run", "--id", "M-001", "--source", src, "--workspace", ws,
		"--", sh, "-c", "true")
	if code == ExitOK || env.OK {
		t.Fatalf("run with conflicting active attempt succeeded: %+v", env)
	}
	if env.Error == nil || env.Error.Kind != "store" {
		t.Fatalf("error = %+v", env.Error)
	}
	if _, err := os.Stat(ws); !os.IsNotExist(err) {
		t.Fatalf("fresh workspace left behind after BeginRun failure: %v", err)
	}
	code, env = runDB(t, db, "mission", "show", "--id", "M-001")
	if code != ExitOK || resultMap(t, env)["state"] != "Ready" || resultMap(t, env)["revision"] != float64(2) {
		t.Fatalf("mission changed by failed BeginRun: %+v", env)
	}
	code, env = runDB(t, db, "mission", "events", "--id", "M-001")
	if code != ExitOK {
		t.Fatal("events failed")
	}
	if events := resultMap(t, env)["events"].([]any); len(events) != 2 {
		t.Fatalf("failed BeginRun wrote events: %d", len(events))
	}
}
