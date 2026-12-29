package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/Y4NN777/7codagents-orch/internal/host"
)

type resumeStub struct {
	scriptedHost
	resumed *int
}

func (s resumeStub) Probe() host.Capabilities {
	c := s.scriptedHost.Probe()
	c.Resume = host.Enforced
	return c
}
func (s resumeStub) Resume(r host.ResumeSpec) (host.RunHandle, <-chan host.Event, error) {
	if r.NativeSessionID != "sess1" {
		return host.RunHandle{}, nil, host.ErrInvalidSpec
	}
	*s.resumed++
	return s.scriptedHost.Start(host.LaunchSpec{MissionID: r.MissionID, RunID: r.RunID, Attempt: r.Attempt, Workspace: r.Workspace})
}

func TestDurableNativeCLI(t *testing.T) {
	db := dbPath(t)
	readyCLI(t, db, "M")
	src, ws := newSource(t), filepath.Join(t.TempDir(), "ws")
	key := filepath.Join(t.TempDir(), "key")
	if e := os.WriteFile(key, make([]byte, 32), 0600); e != nil {
		t.Fatal(e)
	}
	t.Setenv("ORCH_RESTART_KEY", key)
	d := t.TempDir()
	os.Chmod(d, 0700)
	calls, resumed := 0, 0
	adapter := resumeStub{scriptedHost{name: "claude-code", events: func(s host.LaunchSpec) []host.Event {
		calls++
		if e := os.WriteFile(filepath.Join(s.Workspace, "result"), []byte("done"), 0600); e != nil {
			t.Fatal(e)
		}
		return []host.Event{scriptEvent(s, 1, "a", "run.started", nil), scriptEvent(s, 2, "b", "run.result", map[string]any{"total_cost_usd": 0.1}), scriptEvent(s, 3, "c", "run.terminated", map[string]any{"outcome": "exited", "result": "success", "session_id": "sess1", "exit_code": 0})}
	}}, &resumed}
	run := func(want int, more ...string) {
		t.Helper()
		a := newTestApp(&bytes.Buffer{}, &bytes.Buffer{})
		a.DBPath = db
		a.Claude = adapter
		args := []string{"mission", "run", "--id", "M", "--workspace", ws, "--native-opt-in", "--host", "claude-code", "--timeout", "30s", "--prompt", "test", "--checkpoint-dir", d, "--native-model", "haiku", "--budget-nusd", "200000000"}
		code, env := runApp(t, a, append(args, more...)...)
		if code != want {
			t.Fatalf("want %d got %d %+v", want, code, env)
		}
	}
	run(0, "--source", src, "--reserve-nusd", "150000000")
	run(ExitBlocked, "--resume-from", "M-run-1", "--reserve-nusd", "150000000")
	if e := os.WriteFile(filepath.Join(ws, "result"), []byte("changed"), 0600); e != nil {
		t.Fatal(e)
	}
	run(ExitBlocked, "--resume-from", "M-run-1", "--reserve-nusd", "100000000")
	if e := os.WriteFile(filepath.Join(ws, "result"), []byte("done"), 0600); e != nil {
		t.Fatal(e)
	}
	run(0, "--resume-from", "M-run-1", "--reserve-nusd", "100000000")
	run(ExitBlocked, "--resume-from", "M-run-1", "--reserve-nusd", "1")
	if calls != 2 || resumed != 1 {
		t.Fatal(calls, resumed)
	}
}

func TestRejectControllerFilesInSource(t *testing.T) {
	src := t.TempDir()
	t.Setenv("ORCH_RESTART_KEY", filepath.Join(src, "key"))
	d := durableRun{dir: t.TempDir(), model: "haiku", limit: 100, reserve: 50}
	if d.validate("claude-code", src, "") == nil {
		t.Fatal("key could be materialized")
	}
}
