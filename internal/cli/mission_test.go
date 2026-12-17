package cli

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"testing"
)

// runDB runs the CLI against an isolated state database.
func runDB(t *testing.T, db string, args ...string) (int, Envelope) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	app := New(&stdout, &stderr)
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
