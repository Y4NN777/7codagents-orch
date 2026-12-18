package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Y4NN777/7codagents-orch/internal/store/sqlite"
)

// runDB runs the CLI against an isolated state database.
func runDB(t *testing.T, db string, args ...string) (int, Envelope) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	app := newTestApp(&stdout, &stderr)
	app.DBPath = db
	code := app.Run(append([]string{"--json"}, args...))
	var env Envelope
	if stdout.Len() > 0 {
		if err := json.Unmarshal(stdout.Bytes(), &env); err != nil {
			t.Fatalf("stdout is not one JSON envelope: %v\n%s", err, stdout.String())
		}
	}
	return code, env
}

func resultMap(t *testing.T, env Envelope) map[string]any {
	t.Helper()
	result, ok := env.Result.(map[string]any)
	if !ok {
		t.Fatalf("result type = %T", env.Result)
	}
	return result
}

func missionField(t *testing.T, env Envelope) map[string]any {
	t.Helper()
	m, ok := resultMap(t, env)["mission"].(map[string]any)
	if !ok {
		t.Fatalf("missing mission: %+v", env)
	}
	return m
}

func dbPath(t *testing.T) string {
	return filepath.Join(t.TempDir(), "state.db")
}

func TestMissionLifecycleOverCLI(t *testing.T) {
	db := dbPath(t)
	code, env := runDB(t, db, "mission", "create",
		"--id", "M-001", "--goal", "fixture greeting",
		"--criterion", "C-1:acceptance passes", "--constraint", "no network")
	if code != ExitOK || !env.OK {
		t.Fatalf("create: exit = %d, env = %+v", code, env)
	}
	m := missionField(t, env)
	if m["state"] != "Draft" || m["revision"] != float64(1) {
		t.Fatalf("mission = %+v", m)
	}

	code, env = runDB(t, db, "mission", "transition", "--id", "M-001", "--to", "Ready", "--expect", "1")
	if code != ExitOK {
		t.Fatalf("transition: exit = %d, env = %+v", code, env)
	}
	m = missionField(t, env)
	if m["state"] != "Ready" || m["revision"] != float64(2) {
		t.Fatalf("mission = %+v", m)
	}

	code, env = runDB(t, db, "mission", "show", "--id", "M-001")
	if code != ExitOK {
		t.Fatalf("show: exit = %d", code)
	}
	if resultMap(t, env)["state"] != "Ready" {
		t.Fatalf("show = %+v", env)
	}

	code, env = runDB(t, db, "mission", "events", "--id", "M-001")
	if code != ExitOK {
		t.Fatalf("events: exit = %d", code)
	}
	events, ok := resultMap(t, env)["events"].([]any)
	if !ok || len(events) != 2 {
		t.Fatalf("events = %+v", resultMap(t, env)["events"])
	}
	first := events[0].(map[string]any)
	if first["type"] != "mission.created" || first["sequence"] != float64(1) {
		t.Fatalf("first event = %+v", first)
	}

	code, env = runDB(t, db, "mission", "events", "--id", "M-001", "--after", "1")
	if code != ExitOK {
		t.Fatalf("events after: exit = %d", code)
	}
	events, _ = resultMap(t, env)["events"].([]any)
	if len(events) != 1 {
		t.Fatalf("events after 1 = %d", len(events))
	}
}

func TestMissionErrorsAreMapped(t *testing.T) {
	db := dbPath(t)
	if code, _ := runDB(t, db, "mission", "create", "--id", "M-001", "--goal", "g", "--criterion", "c"); code != ExitOK {
		t.Fatalf("create exit = %d", code)
	}

	t.Run("stale revision", func(t *testing.T) {
		code, env := runDB(t, db, "mission", "transition", "--id", "M-001", "--to", "Ready", "--expect", "9")
		if code != ExitInconsistent {
			t.Fatalf("exit = %d", code)
		}
		if env.Error == nil || env.Error.Kind != "stale_revision" {
			t.Fatalf("error = %+v", env.Error)
		}
	})

	t.Run("invalid transition", func(t *testing.T) {
		code, env := runDB(t, db, "mission", "transition", "--id", "M-001", "--to", "Succeeded", "--expect", "1")
		if code != ExitFailed {
			t.Fatalf("exit = %d", code)
		}
		if env.Error == nil || env.Error.Kind != "invalid_transition" {
			t.Fatalf("error = %+v", env.Error)
		}
	})

	t.Run("reason required", func(t *testing.T) {
		if code, _ := runDB(t, db, "mission", "transition", "--id", "M-001", "--to", "Ready", "--expect", "1"); code != ExitOK {
			t.Fatalf("ready exit = %d", code)
		}
		if code, _ := runDB(t, db, "mission", "transition", "--id", "M-001", "--to", "Running", "--expect", "2"); code != ExitOK {
			t.Fatalf("running exit = %d", code)
		}
		code, env := runDB(t, db, "mission", "transition", "--id", "M-001", "--to", "Failed", "--expect", "3")
		if code != ExitUsage {
			t.Fatalf("exit = %d", code)
		}
		if env.Error == nil || env.Error.Kind != "reason_required" {
			t.Fatalf("error = %+v", env.Error)
		}
	})

	t.Run("unknown mission", func(t *testing.T) {
		code, env := runDB(t, db, "mission", "show", "--id", "M-404")
		if code != ExitFailed {
			t.Fatalf("exit = %d", code)
		}
		if env.Error == nil || env.Error.Kind != "not_found" {
			t.Fatalf("error = %+v", env.Error)
		}
	})

	t.Run("unknown state", func(t *testing.T) {
		code, env := runDB(t, db, "mission", "transition", "--id", "M-001", "--to", "Sleeping")
		if code != ExitUsage {
			t.Fatalf("exit = %d", code)
		}
		if env.Error == nil || env.Error.Kind != "usage" {
			t.Fatalf("error = %+v", env.Error)
		}
	})
}

func TestMissionDAGOverCLI(t *testing.T) {
	db := dbPath(t)
	if code, _ := runDB(t, db, "mission", "create", "--id", "M-002", "--goal", "g", "--criterion", "C-1:c"); code != ExitOK {
		t.Fatalf("create exit = %d", code)
	}
	for _, args := range [][]string{
		{"mission", "task", "add", "--id", "M-002", "--task", "T-0"},
		{"mission", "task", "add", "--id", "M-002", "--task", "T-1", "--needs", "T-0=greeting.txt"},
	} {
		if code, env := runDB(t, db, args...); code != ExitOK {
			t.Fatalf("%v: exit = %d, env = %+v", args, code, env)
		}
	}

	code, env := runDB(t, db, "mission", "dag", "--id", "M-002")
	if code != ExitOK {
		t.Fatalf("dag exit = %d", code)
	}
	order, _ := resultMap(t, env)["order"].([]any)
	if len(order) != 2 || order[0] != "T-0" || order[1] != "T-1" {
		t.Fatalf("order = %+v", order)
	}

	code, env = runDB(t, db, "mission", "task", "add", "--id", "M-002", "--task", "T-9", "--needs", "T-404")
	if code != ExitFailed {
		t.Fatalf("missing prerequisite exit = %d", code)
	}
	if env.Error == nil || env.Error.Kind != "invalid_dag" {
		t.Fatalf("error = %+v", env.Error)
	}

	code, env = runDB(t, db, "mission", "task", "add", "--id", "M-002", "--task", "-T")
	if code != ExitUsage || env.Error == nil || env.Error.Kind != "invalid_task" {
		t.Fatalf("invalid task id: exit = %d, env = %+v", code, env)
	}
}

func TestMissionStateSurvivesProcessRestart(t *testing.T) {
	db := dbPath(t)
	if code, _ := runDB(t, db, "mission", "create", "--id", "M-003", "--goal", "g", "--criterion", "c"); code != ExitOK {
		t.Fatalf("create exit = %d", code)
	}
	if code, _ := runDB(t, db, "mission", "transition", "--id", "M-003", "--to", "Ready", "--expect", "1"); code != ExitOK {
		t.Fatalf("transition exit = %d", code)
	}
	code, env := runDB(t, db, "mission", "show", "--id", "M-003")
	if code != ExitOK {
		t.Fatalf("show exit = %d", code)
	}
	if resultMap(t, env)["revision"] != float64(2) {
		t.Fatalf("show = %+v", env)
	}
}

func runHuman(t *testing.T, db string, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	app := newTestApp(&stdout, &stderr)
	app.DBPath = db
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	app.Root = root
	code := app.Run(args)
	return code, stdout.String(), stderr.String()
}

func TestHumanRenderingsForEveryCommand(t *testing.T) {
	db := dbPath(t)
	mustContain := func(name, text string, needles ...string) {
		t.Helper()
		for _, needle := range needles {
			if !strings.Contains(text, needle) {
				t.Errorf("%s: missing %q in:\n%s", name, needle, text)
			}
		}
	}

	code, out, errOut := runHuman(t, db, "version")
	if code != ExitOK || errOut != "" {
		t.Fatalf("version: exit=%d stderr=%q", code, errOut)
	}
	mustContain("version", out, "version: "+Version, "go: "+runtime.Version(), "schema_version: 1")

	code, out, _ = runHuman(t, db, "doctor")
	if code != ExitOK {
		t.Fatalf("doctor exit = %d", code)
	}
	mustContain("doctor", out, "ok: true", "go: ok (", "git: ok (", "schema:mission.schema.json: ok")

	code, out, _ = runHuman(t, db, "host", "list")
	if code != ExitOK {
		t.Fatalf("host list exit = %d", code)
	}
	mustContain("host list", out, "host: fake", "resume: unsupported", "event_stream: enforced")

	code, out, _ = runHuman(t, db, "host", "probe")
	if code != ExitOK {
		t.Fatalf("host probe exit = %d", code)
	}
	mustContain("host probe", out, "host: fake", "launch: enforced")

	code, out, _ = runHuman(t, db, "host", "simulate", "--mission", "M-001", "--assignment", "A-001")
	if code != ExitOK {
		t.Fatalf("host simulate exit = %d", code)
	}
	mustContain("host simulate", out, "scenario: success", "adapter: fake", "run: run-001 attempt 1 host fake",
		"outcome: exited exit_code=0", "events: 3")

	code, out, _ = runHuman(t, db, "mission", "create", "--id", "M-001", "--goal", "human output",
		"--criterion", "C-1:works")
	if code != ExitOK {
		t.Fatalf("create exit = %d", code)
	}
	mustContain("create", out, "mission: M-001 revision 1 state Draft", "event: #1 mission.created")

	code, out, _ = runHuman(t, db, "mission", "show", "--id", "M-001")
	if code != ExitOK {
		t.Fatalf("show exit = %d", code)
	}
	mustContain("show", out, "mission: M-001", "revision: 1", "state: Draft", "goal: human output",
		"criterion: C-1: works")

	code, out, _ = runHuman(t, db, "mission", "transition", "--id", "M-001", "--to", "Ready", "--expect", "1")
	if code != ExitOK {
		t.Fatalf("transition exit = %d", code)
	}
	mustContain("transition", out, "mission: M-001 revision 2 state Ready", "event: #2 mission.transitioned")

	code, out, _ = runHuman(t, db, "mission", "task", "add", "--id", "M-001", "--task", "T-0")
	if code != ExitOK {
		t.Fatalf("task add exit = %d", code)
	}
	mustContain("task add", out, "mission: M-001", "task: T-0", "event: #3 task.created")
	code, out, _ = runHuman(t, db, "mission", "task", "add", "--id", "M-001", "--task", "T-1", "--needs", "T-0")
	if code != ExitOK {
		t.Fatalf("task add T-1 exit = %d", code)
	}
	mustContain("task add T-1", out, "task: T-1", "event: #4 task.created")

	code, out, _ = runHuman(t, db, "mission", "dag", "--id", "M-001")
	if code != ExitOK {
		t.Fatalf("dag exit = %d", code)
	}
	mustContain("dag", out, "mission: M-001 dag: valid=true order: T-0 T-1")

	code, out, _ = runHuman(t, db, "mission", "events", "--id", "M-001")
	if code != ExitOK {
		t.Fatalf("events exit = %d", code)
	}
	mustContain("events", out, "mission: M-001 events: 4", "#1 mission.created", "#2 mission.transitioned",
		"#3 task.created task_id=T-0")

	code, out, _ = runHuman(t, db, "mission", "attempts", "--active")
	if code != ExitOK {
		t.Fatalf("active attempts exit = %d", code)
	}
	mustContain("attempts --active", out, "active attempts: 0")

	src := newSource(t)
	sh := requireSh(t)
	ws := filepath.Join(t.TempDir(), "workspace")
	code, out, _ = runHuman(t, db, "mission", "run", "--id", "M-001", "--source", src, "--workspace", ws,
		"--", sh, "-c", "true")
	if code != ExitOK {
		t.Fatalf("run exit = %d", code)
	}
	mustContain("run", out, "mission: M-001 revision 4 state Verifying",
		"attempt: 1 run_id=M-001-run-1 outcome=exited", "workspace: "+ws, "stdout: "+filepath.Join(ws, ".orch", "stdout.log"),
		"stderr: "+filepath.Join(ws, ".orch", "stderr.log"), "event: #8 run.terminated")

	code, out, _ = runHuman(t, db, "mission", "attempts", "--id", "M-001")
	if code != ExitOK {
		t.Fatalf("attempts exit = %d", code)
	}
	mustContain("attempts", out, "mission: M-001 attempts: 1",
		"attempt: 1 run_id=M-001-run-1 status=finished outcome=exited exit_code=0", "workspace="+ws)

	// A failed worker still renders its result on stdout and the error on stderr.
	readyCLI(t, db, "M-FAIL")
	wsFail := filepath.Join(t.TempDir(), "workspace-fail")
	code, out, errOut = runHuman(t, db, "mission", "run", "--id", "M-FAIL", "--source", src, "--workspace", wsFail,
		"--", sh, "-c", "exit 7")
	if code != ExitFailed {
		t.Fatalf("failed run exit = %d", code)
	}
	mustContain("run failure stdout", out, "mission: M-FAIL revision 4 state Failed reason worker exited with code 7",
		"attempt: 1 run_id=M-FAIL-run-1 outcome=failed", "event: #6 run.terminated")
	mustContain("run failure stderr", errOut, "orch: worker failed")

	// An unverifiable attempt reconciled with --force renders before the error.
	readyCLI(t, db, "M-LOST")
	ctx := context.Background()
	st, err := sqlite.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := st.BeginRun(ctx, "M-LOST", 2, "/tmp/ws", []string{"true"}, time.Now()); err != nil {
		st.Close()
		t.Fatal(err)
	}
	st.Close()
	code, out, errOut = runHuman(t, db, "mission", "reconcile", "--id", "M-LOST", "--attempt", "1", "--force")
	if code != ExitInconsistent {
		t.Fatalf("reconcile exit = %d", code)
	}
	mustContain("reconcile stdout", out, "mission: M-LOST revision 4 state Interrupted",
		"attempt: 1 run_id=M-LOST-run-1 outcome=lost", "event: #6 run.reconciled")
	mustContain("reconcile stderr", errOut, "orch: attempt reconciled as lost")

	// Errors without a result leave stdout empty.
	code, out, errOut = runHuman(t, db, "mission", "show", "--id", "M-404")
	if code != ExitFailed || out != "" || !strings.Contains(errOut, "mission not found") {
		t.Fatalf("missing mission: exit=%d stdout=%q stderr=%q", code, out, errOut)
	}
}
