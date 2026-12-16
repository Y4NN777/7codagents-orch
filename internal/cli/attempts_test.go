package cli

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/Y4NN777/7codagents-orch/internal/store/sqlite"
)

func TestMissionAttemptsHistory(t *testing.T) {
	db := dbPath(t)
	readyCLI(t, db, "M-001")
	src := newSource(t)
	ws := filepath.Join(t.TempDir(), "workspace")
	sh := requireSh(t)

	code, env := runDB(t, db, "mission", "attempts", "--id", "M-001")
	if code != ExitOK || !env.OK {
		t.Fatalf("empty attempts: exit = %d, env = %+v", code, env)
	}
	if got := resultMap(t, env)["attempts"].([]any); len(got) != 0 {
		t.Fatalf("empty attempts = %+v", got)
	}

	code, env = runDB(t, db, "mission", "run", "--id", "M-001", "--source", src, "--workspace", ws,
		"--", sh, "-c", "exit 3")
	if code != ExitFailed {
		t.Fatalf("run exit = %d, env = %+v", code, env)
	}

	code, env = runDB(t, db, "mission", "attempts", "--id", "M-001")
	if code != ExitOK || !env.OK {
		t.Fatalf("attempts: exit = %d, env = %+v", code, env)
	}
	res := resultMap(t, env)
	if res["mission_id"] != "M-001" {
		t.Fatalf("mission_id = %v", res["mission_id"])
	}
	attempts := res["attempts"].([]any)
	if len(attempts) != 1 {
		t.Fatalf("attempts = %+v", attempts)
	}
	a := attempts[0].(map[string]any)
	if a["run_id"] != "M-001-run-1" || a["attempt"] != float64(1) || a["outcome"] != "failed" {
		t.Fatalf("attempt = %+v", a)
	}
	if a["exit_code"] != float64(3) || a["ended_at"] == nil || a["workspace"] != ws {
		t.Fatalf("attempt = %+v", a)
	}
	if argv, ok := a["argv"].([]any); !ok || len(argv) != 3 || argv[2] != "exit 3" {
		t.Fatalf("attempt argv = %+v", a["argv"])
	}
}

func TestMissionAttemptsActive(t *testing.T) {
	db := dbPath(t)
	ctx := context.Background()
	readyCLI(t, db, "M-001")
	st, err := sqlite.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := st.BeginRun(ctx, "M-001", 2, "/tmp/ws-live", []string{"sleep", "30"}, time.Now()); err != nil {
		st.Close()
		t.Fatal(err)
	}
	st.Close()

	code, env := runDB(t, db, "mission", "attempts", "--active")
	if code != ExitOK || !env.OK {
		t.Fatalf("active attempts: exit = %d, env = %+v", code, env)
	}
	res := resultMap(t, env)
	if res["active"] != true {
		t.Fatalf("active flag = %v", res["active"])
	}
	attempts := res["attempts"].([]any)
	if len(attempts) != 1 {
		t.Fatalf("active attempts = %+v", attempts)
	}
	a := attempts[0].(map[string]any)
	if a["mission_id"] != "M-001" || a["run_id"] != "M-001-run-1" || a["ended_at"] != nil {
		t.Fatalf("active attempt = %+v", a)
	}

	code, env = runDB(t, db, "mission", "attempts")
	if code != ExitUsage || env.Error == nil || env.Error.Kind != "usage" {
		t.Fatalf("no selector: exit = %d, env = %+v", code, env)
	}
	code, env = runDB(t, db, "mission", "attempts", "--id", "M-001", "--active")
	if code != ExitUsage || env.Error == nil || env.Error.Kind != "usage" {
		t.Fatalf("both selectors: exit = %d, env = %+v", code, env)
	}
	code, env = runDB(t, db, "mission", "attempts", "--id", "M-404")
	if code != ExitFailed || env.Error == nil || env.Error.Kind != "not_found" {
		t.Fatalf("unknown mission: exit = %d, env = %+v", code, env)
	}
}
